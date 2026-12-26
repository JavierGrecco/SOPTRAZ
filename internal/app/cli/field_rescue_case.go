package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"runtime"
	"strings"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/bootmap"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/uefiboot"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsoffline"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsofflinephysical"
	"github.com/JavierGrecco/SOPTRAZ/internal/strictjson"
)

const fieldRescueCaseTimeout = 3 * time.Minute

type fieldRescueCaseDiskEnumerator func(context.Context) (diskinventory.PhysicalDiskEnumeration, error)
type fieldRescueCaseDiskInspector func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error)

func runFieldRescueCase(args []string, stdout, stderr io.Writer) int {
	if runtime.GOOS != "windows" {
		fmt.Fprintln(stderr, "field-rescue-case requiere Windows o WinPE con acceso al inventario físico nativo")
		return 2
	}
	return runFieldRescueCaseWithProviders(
		args, stdout, stderr,
		diskinventory.EnumeratePhysicalDisks,
		diskinventory.InspectPhysicalDiskPartitions,
		uefiboot.NewNativeSource(),
		windowsofflinephysical.NewNativeSource(),
	)
}

// runFieldRescueCaseWithProviders keeps the orchestration testable while the
// public CLI always supplies the native Windows/WinPE providers.
func runFieldRescueCaseWithProviders(
	args []string,
	stdout, stderr io.Writer,
	enumerate fieldRescueCaseDiskEnumerator,
	inspect fieldRescueCaseDiskInspector,
	firmwareSource uefiboot.Source,
	offlineSource windowsoffline.Source,
) int {
	stableID := ""
	jsonOutput := false
	seen := make(map[string]bool)
	for index := 1; index < len(args); index++ {
		switch args[index] {
		case "--select":
			if seen["--select"] || index+1 >= len(args) ||
				!diskinventory.ValidPhysicalDiskFingerprint(args[index+1]) {
				fmt.Fprintln(stderr, "--select requiere una única huella SHA-256 física válida")
				writeFieldRescueCaseUsage(stderr)
				return 2
			}
			seen["--select"] = true
			stableID = args[index+1]
			index++
		case "--json":
			if seen["--json"] {
				fmt.Fprintln(stderr, "opción repetida: --json")
				return 2
			}
			seen["--json"] = true
			jsonOutput = true
		case "--help", "-h":
			writeFieldRescueCaseUsage(stdout)
			return 0
		default:
			fmt.Fprintf(stderr, "opción no reconocida para field-rescue-case: %s\n", args[index])
			writeFieldRescueCaseUsage(stderr)
			return 2
		}
	}
	if stableID == "" {
		fmt.Fprintln(stderr, "debes seleccionar el disco objetivo mediante --select sha256:<huella>")
		writeFieldRescueCaseUsage(stderr)
		return 2
	}
	if enumerate == nil || inspect == nil || firmwareSource == nil || offlineSource == nil {
		fmt.Fprintln(stderr, "faltan proveedores necesarios para capturar el caso de rescate")
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), fieldRescueCaseTimeout)
	defer cancel()

	enumeration, err := enumerate(ctx)
	if err != nil {
		fmt.Fprintln(stderr, "no se pudo enumerar el almacenamiento físico")
		return 1
	}
	selected, err := diskinventory.SelectPhysicalDiskCandidate(enumeration, stableID)
	if err != nil {
		switch {
		case errors.Is(err, diskinventory.ErrPhysicalDiskEnumerationIncomplete):
			fmt.Fprintf(stderr, "inventario físico %s: no se permite seleccionar un disco con cobertura incompleta\n", enumeration.CollectionStatus)
		case errors.Is(err, diskinventory.ErrPhysicalDiskSelectionNotFound):
			fmt.Fprintln(stderr, "la huella seleccionada no aparece en el inventario físico actual")
		case errors.Is(err, diskinventory.ErrPhysicalDiskSelectionAmbiguous):
			fmt.Fprintln(stderr, "la huella seleccionada corresponde a más de un disco; no se seleccionó ninguno")
		default:
			fmt.Fprintf(stderr, "el disco seleccionado no es verificable: %v\n", err)
		}
		return 1
	}

	selectedInventory, err := inspect(ctx, selected.DiskNumber)
	if err != nil {
		fmt.Fprintln(stderr, "no se pudo inspeccionar la tabla de particiones del disco seleccionado")
		return 1
	}
	if !diskinventory.DiskSelectionMatchesInventory(selected, selectedInventory) ||
		selectedInventory.CollectionStatus != diskinventory.CollectionOK ||
		selectedInventory.PartitionTable.Status != diskinventory.PartitionTableValid ||
		(selectedInventory.PartitionTable.Scheme != diskinventory.PartitionSchemeGPT &&
			selectedInventory.PartitionTable.Scheme != diskinventory.PartitionSchemeMBR) ||
		selectedInventory.MutationsApplied || !selectedInventory.ReadOnlyHandle ||
		selectedInventory.ExclusiveAccessProven {
		fmt.Fprintln(stderr, "la identidad, la tabla o el handle de consulta del disco no superaron la revalidación")
		return 1
	}

	// Reuse the exact enumeration snapshot. The selected disk inspection is
	// cached; all other disks are independently re-read before contributing
	// any UEFI/BCD match.
	inventoryCache := map[uint32]diskinventory.PhysicalDiskPartitionInventory{
		selected.DiskNumber: selectedInventory,
	}
	inspectCached := func(ctx context.Context, diskNumber uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
		if value, ok := inventoryCache[diskNumber]; ok {
			return value, nil
		}
		value, inspectErr := inspect(ctx, diskNumber)
		if inspectErr == nil {
			inventoryCache[diskNumber] = value
		}
		return value, inspectErr
	}
	enumerateSnapshot := func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
		return enumeration, nil
	}

	firmware := uefiboot.Collect(ctx, firmwareSource)
	bootMap := bootmap.Collect(ctx, firmware, enumerateSnapshot, inspectCached)
	targetReferences := fieldRescueTargetUEFIReferences(bootMap, selected.Device.StableID)

	efiInspections := make([]map[string]any, 0, len(targetReferences))
	bcdMaps := make([]map[string]any, 0)
	seenEFI := make(map[string]struct{})
	seenBCD := make(map[string]struct{})
	for _, reference := range targetReferences {
		if err := ctx.Err(); err != nil {
			break
		}
		if reference.EFIPath == "" {
			continue
		}
		match := reference.Matches[0]
		key := fmt.Sprintf("%s:%s:%d:%d:%d:%s",
			match.DiskFingerprint, match.PartitionScheme, match.PartitionNumber,
			match.PartitionFirstLBA, match.PartitionLastLBA, reference.EFIPath)
		if _, exists := seenEFI[key]; exists {
			continue
		}
		seenEFI[key] = struct{}{}
		efiReport := diskinventory.InspectPhysicalPartitionEFIPaths(ctx, diskinventory.EFIFileSystemSelection{
			DiskFingerprint:          match.DiskFingerprint,
			PartitionScheme:          match.PartitionScheme,
			PartitionNumber:          match.PartitionNumber,
			PartitionFirstLBA:        match.PartitionFirstLBA,
			PartitionLastLBA:         match.PartitionLastLBA,
			PartitionSignatureSHA256: reference.SignatureSHA256,
		}, []string{reference.EFIPath})
		if err := diskinventory.ValidateEFIFileSystemInspectionReport(efiReport); err != nil {
			efiInspections = append(efiInspections, map[string]any{
				"boot_option": reference.BootOption,
				"efi_path":    reference.EFIPath,
				"status":      "rejected",
				"reason":      "la respuesta EFI no superó su contrato estricto de solo lectura",
			})
			continue
		}
		efiInspections = append(efiInspections, map[string]any{
			"boot_option": reference.BootOption,
			"efi_path":    reference.EFIPath,
			"reference":   reference,
			"report":      efiReport,
		})
		if efiReport.BCDStoreReport == nil || efiReport.BCDStoreReport.Configuration == nil {
			continue
		}
		configuration := efiReport.BCDStoreReport.Configuration
		if windowsoffline.ValidateBCDBootConfigurationReport(*configuration) != nil {
			continue
		}
		bcdKey := reference.BootOption + ":" + match.DiskFingerprint + ":" +
			fmt.Sprintf("%d:%d:%d", match.PartitionNumber, match.PartitionFirstLBA, match.PartitionLastLBA)
		if _, exists := seenBCD[bcdKey]; exists {
			continue
		}
		seenBCD[bcdKey] = struct{}{}
		bcdReport := bootmap.CorrelateBCDBootConfiguration(ctx, configuration, enumerateSnapshot, inspectCached)
		if err := bootmap.ValidateBCDBootPartitionMapReport(bcdReport); err != nil {
			bcdMaps = append(bcdMaps, map[string]any{
				"boot_option": reference.BootOption,
				"status":      "rejected",
				"reason":      "el mapa BCD no superó su contrato estricto de solo lectura",
			})
			continue
		}
		bcdMaps = append(bcdMaps, map[string]any{
			"boot_option":       reference.BootOption,
			"target_references": fieldRescueTargetBCDBootReferences(bcdReport, selected.Device.StableID),
			"report":            bcdReport,
		})
	}

	offlineReport := windowsoffline.Collect(ctx, offlineSource)
	correlatedWindows := fieldRescueCorrelatedWindowsInstallations(offlineReport, selected, selectedInventory)
	offlineStatus := offlineReport.Status
	switch {
	case offlineReport.Status == windowsoffline.StatusUnsupported:
		offlineStatus = windowsoffline.StatusUnsupported
	case offlineReport.Status == windowsoffline.StatusUnavailable:
		offlineStatus = windowsoffline.StatusUnavailable
	case len(correlatedWindows) > 0:
		offlineStatus = "correlated"
	case offlineReport.Status == windowsoffline.StatusAvailable || offlineReport.Status == windowsoffline.StatusPartial:
		offlineStatus = "captured_unlinked"
	}

	uefiMapStatus := "not_correlated"
	if len(targetReferences) > 0 {
		uefiMapStatus = "correlated"
	}
	efiCorrelatedInspections := 0
	for _, item := range efiInspections {
		if _, ok := item["report"].(diskinventory.EFIFileSystemInspection); ok {
			efiCorrelatedInspections++
		}
	}
	efiStatus := "not_collected"
	if len(efiInspections) > 0 {
		efiStatus = "not_correlated"
		if efiCorrelatedInspections > 0 {
			efiStatus = "correlated"
		}
	}
	targetBCDReferences := 0
	bcdStatus := "not_collected"
	if len(bcdMaps) > 0 {
		bcdStatus = "not_correlated"
		for _, item := range bcdMaps {
			if matches, ok := item["target_references"].([]bootmap.BCDBootPartitionReference); ok {
				targetBCDReferences += len(matches)
			}
		}
		if targetBCDReferences > 0 {
			bcdStatus = "correlated"
		}
	}

	sourceCoverage := []map[string]any{
		{"source": "physical_disk_inventory", "status": selectedInventory.CollectionStatus, "relation": "selected_target_disk"},
		{"source": "uefi_firmware", "status": firmware.Status, "relation": "firmware_global_state"},
		{"source": "uefi_partition_map", "status": uefiMapStatus, "relation": "exact_disk_fingerprint_and_partition_range", "matched_references": len(targetReferences)},
		{"source": "efi_filesystem_inspections", "status": efiStatus, "relation": "exact_disk_fingerprint_scheme_partition_and_lba_range", "matched_inspections": efiCorrelatedInspections},
		{"source": "bcd_partition_maps", "status": bcdStatus, "relation": "exact_efi_inspection_then_exact_gpt_partition_match", "matched_maps": targetBCDReferences},
		{"source": "windows_offline_discovery", "status": offlineStatus, "relation": "exact_volume_extents_to_selected_physical_partitions", "matched_installations": len(correlatedWindows), "matched_target_extents": fieldRescueWindowsExtentCount(correlatedWindows)},
		{"source": "ntfs_evidence", "status": "not_collected", "relation": "not_collected"},
		{"source": "rescue_readiness_guidance", "status": "not_collected", "relation": "not_collected"},
	}
	capturedSections := 0
	unlinkedSections := 0
	for _, source := range sourceCoverage {
		status, _ := source["status"].(string)
		if status != "not_collected" {
			capturedSections++
		}
		if status == "not_correlated" || status == "captured_unlinked" {
			unlinkedSections++
		}
	}
	mutationsReported := selectedInventory.MutationsApplied || firmware.MutationsApplied ||
		firmware.FirmwareWritesEnabled || bootMap.MutationsApplied || offlineReport.MutationsApplied ||
		offlineReport.DiskWritesEnabled || offlineReport.ToolsInvoked
	diskWritesReported := offlineReport.DiskWritesEnabled
	for _, item := range efiInspections {
		if report, ok := item["report"].(diskinventory.EFIFileSystemInspection); ok {
			mutationsReported = mutationsReported || report.MutationsApplied
			if report.BCDStoreReport != nil {
				mutationsReported = mutationsReported || report.BCDStoreReport.MutationsApplied
				diskWritesReported = diskWritesReported || report.BCDStoreReport.DiskWritesEnabled
			}
		}
	}
	for _, item := range bcdMaps {
		if report, ok := item["report"].(bootmap.BCDBootPartitionMapReport); ok {
			mutationsReported = mutationsReported || report.MutationsApplied
		}
	}
	if err := ctx.Err(); err != nil {
		fmt.Fprintln(stderr, "la recolección del expediente excedió el límite de tiempo; no se exportó una captura incompleta de forma silenciosa")
		return 1
	}

	report := map[string]any{
		"schema_version":  "1.0.0",
		"report_type":     "soptraz-field-rescue-case",
		"generated_at":    time.Now().UTC().Format(time.RFC3339Nano),
		"case_status":     "diagnostic_snapshot",
		"coverage_status": "partial",
		"target": map[string]any{
			"stable_id":              selected.Device.StableID,
			"name":                   selected.Device.Name,
			"capacity_bytes":         selected.Device.CapacityBytes,
			"partition_scheme":       selectedInventory.PartitionTable.Scheme,
			"partition_table_status": selectedInventory.PartitionTable.Status,
			"collection_status":      selectedInventory.CollectionStatus,
			"identity_verified":      selectedInventory.IdentityVerified,
			"physical_bus_supported": selectedInventory.PhysicalBusSupported,
			"selected_partition":     nil,
		},
		"coverage": map[string]any{
			"captured_sections": capturedSections,
			"exact_disk_links":  len(targetReferences) + efiCorrelatedInspections + targetBCDReferences + fieldRescueWindowsExtentCount(correlatedWindows),
			"unlinked_sections": unlinkedSections,
			"sources":           sourceCoverage,
		},
		"sections": map[string]any{
			"physical_disk_inventory": map[string]any{"status": "correlated", "relation": "selected_target_disk", "report": selectedInventory},
			"uefi_firmware":           map[string]any{"status": firmware.Status, "relation": "firmware_global_state", "report": firmware},
			"uefi_partition_map": map[string]any{
				"status": uefiMapStatus, "relation": "exact_disk_fingerprint_and_partition_range",
				"matched_references": targetReferences, "global_status": bootMap.Status, "findings": bootMap.Findings,
			},
			"efi_filesystem_inspections": map[string]any{"status": efiStatus, "relation": "exact_disk_fingerprint_scheme_partition_and_lba_range", "reports": efiInspections},
			"bcd_partition_maps":         map[string]any{"status": bcdStatus, "relation": "exact_efi_inspection_then_exact_gpt_partition_match", "matched_target_references": targetBCDReferences, "reports": bcdMaps},
			"windows_offline": map[string]any{
				"status":                   offlineStatus,
				"relation":                 "exact_volume_extents_to_selected_physical_partitions",
				"reason":                   "Solo se vinculan instalaciones cuyos extents completos coinciden con particiones físicas exactas y revalidadas; los demás volúmenes se conservan como evidencia sin atribución.",
				"correlated_installations": correlatedWindows,
				"discovery":                offlineReport,
				"selection":                nil,
				"registry_metadata":        nil,
				"evtx_probe":               nil,
			},
			"ntfs":             map[string]any{"status": "not_collected", "relation": "not_collected", "reason": "Esta primera versión CLI no ejecuta una inspección NTFS física; no interpreta la ausencia como un resultado limpio."},
			"rescue_readiness": map[string]any{"status": "not_collected", "relation": "not_collected"},
		},
		"safety": map[string]any{
			"case_collection_performed_disk_io":          true,
			"case_export_performed_disk_io":              false,
			"case_export_performed_disk_writes":          false,
			"repairs_authorized":                         false,
			"partition_changes_authorized":               false,
			"physical_read_only_proven":                  false,
			"exclusive_access_proven":                    false,
			"mutations_reported_by_any_source":           mutationsReported,
			"disk_writes_enabled_reported_by_any_source": diskWritesReported,
			"scope_note": "La recolección consulta el inventario físico, referencias UEFI, particiones EFI/BCD y volúmenes Windows offline mediante handles de consulta compartidos. No demuestra exclusividad ni protección física frente a otros escritores. La captura de extents y la tabla GPT/MBR no son atómicas frente a hotplug o cambios externos; cualquier acción posterior debe volver a enumerar y revalidar el objetivo. No se ejecutan reparaciones, formateos, borrados ni cambios de particiones o arranque.",
		},
		"privacy_notice": "La huella estable SHA-256 es pseudónima y correlacionable entre informes; las referencias Volume GUID, rutas EFI y metadatos de topología son evidencia técnica sensible. Revisá el expediente antes de compartirlo.",
		"scope_note":     "Primera captura de Field Rescue CLI. Reúne inventario físico, firmware UEFI, mapa de particiones UEFI, inspecciones EFI/BCD y descubrimiento Windows offline cuando están disponibles. NTFS/USN/$LogFile, Registro offline y EVTX todavía no se recolectan desde este comando y quedan explícitamente not_collected. La cobertura se declara parcial.",
	}

	if jsonOutput {
		return writeJSON(stdout, report)
	}
	fmt.Fprintf(stdout, "SOPTRAZ FIELD RESCUE — CASO DE DIAGNÓSTICO\nDisco: %s\nParticionado: %s (%s)\nUEFI: %s | mapa: %s | EFI: %s | BCD: %s\nWindows offline: %s (%d instalaciones correlacionadas)\nCobertura: parcial · vínculos exactos: %d\n",
		selected.Device.Name, selectedInventory.PartitionTable.Scheme, selectedInventory.PartitionTable.Status,
		firmware.Status, uefiMapStatus, efiStatus, bcdStatus, offlineStatus, len(correlatedWindows),
		targetReferencesCount(targetReferences)+len(efiInspections)+len(bcdMaps)+fieldRescueWindowsExtentCount(correlatedWindows))
	fmt.Fprintln(stdout, "NTFS/USN/$LogFile: no recolectado por esta primera versión CLI.")
	fmt.Fprintln(stdout, "Reparaciones, escrituras de disco y cambios de particiones: deshabilitados.")
	return 0
}

func fieldRescueTargetUEFIReferences(report bootmap.Report, fingerprint string) []bootmap.PartitionReference {
	result := make([]bootmap.PartitionReference, 0)
	for _, reference := range report.References {
		if reference.Status != bootmap.ReferenceMatchedUnique || len(reference.Matches) != 1 {
			continue
		}
		match := reference.Matches[0]
		if match.DiskFingerprint != fingerprint ||
			match.PartitionScheme != reference.SignatureType ||
			match.PartitionNumber != reference.PartitionNumber ||
			match.PartitionFirstLBA != reference.PartitionStartLBA ||
			reference.PartitionSizeLBA == 0 ||
			reference.PartitionStartLBA > math.MaxUint64-reference.PartitionSizeLBA {
			continue
		}
		last := reference.PartitionStartLBA + reference.PartitionSizeLBA - 1
		if match.PartitionLastLBA != last {
			continue
		}
		result = append(result, reference)
	}
	return result
}

func fieldRescueCorrelatedWindowsInstallations(
	report windowsoffline.Report,
	selected diskinventory.PhysicalDiskCandidate,
	inventory diskinventory.PhysicalDiskPartitionInventory,
) []map[string]any {
	result := make([]map[string]any, 0)
	volumes := make(map[string]windowsoffline.Volume, len(report.Volumes))
	for _, volume := range report.Volumes {
		volumes[strings.ToUpper(volume.Ref)] = volume
	}
	for _, installation := range report.Installations {
		volume, ok := volumes[strings.ToUpper(installation.VolumeRef)]
		if !ok || len(volume.PhysicalBacking) == 0 {
			continue
		}
		var backing diskinventory.WindowsVolumeBackingReport
		if err := diskinventoryStrictUnmarshal(volume.PhysicalBacking, &backing); err != nil ||
			diskinventory.ValidateWindowsVolumeBackingReport(backing, volume.Ref) != nil ||
			backing.Status != diskinventory.WindowsVolumeBackingCorrelated {
			continue
		}
		targetExtents := make([]diskinventory.WindowsVolumeBackingExtent, 0)
		for _, extent := range backing.Extents {
			if extent.DiskFingerprint == selected.Device.StableID &&
				fieldRescueExtentMatchesPartition(extent, inventory) {
				targetExtents = append(targetExtents, extent)
			}
		}
		if len(targetExtents) == 0 {
			continue
		}
		result = append(result, map[string]any{
			"installation":   installation,
			"volume":         volume,
			"backing":        backing,
			"target_extents": targetExtents,
		})
	}
	return result
}

func diskinventoryStrictUnmarshal(raw []byte, target *diskinventory.WindowsVolumeBackingReport) error {
	if target == nil || len(raw) == 0 || len(raw) > 1<<20 {
		return errors.New("invalid bounded physical backing report")
	}
	value, err := strictjson.Decode(raw)
	if err != nil {
		return err
	}
	canonical, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return json.Unmarshal(canonical, target)
}

func fieldRescueTargetBCDBootReferences(
	report bootmap.BCDBootPartitionMapReport,
	fingerprint string,
) []bootmap.BCDBootPartitionReference {
	matches := make([]bootmap.BCDBootPartitionReference, 0)
	for _, reference := range report.References {
		if reference.Status != bootmap.ReferenceMatchedUnique || len(reference.Matches) != 1 {
			continue
		}
		match := reference.Matches[0]
		if match.DiskFingerprint == fingerprint &&
			match.PartitionScheme == diskinventory.PartitionSchemeGPT {
			matches = append(matches, reference)
		}
	}
	return matches
}

func fieldRescueExtentMatchesPartition(
	extent diskinventory.WindowsVolumeBackingExtent,
	inventory diskinventory.PhysicalDiskPartitionInventory,
) bool {
	if inventory.PartitionTable.Status != diskinventory.PartitionTableValid ||
		inventory.LogicalSectorSizeBytes != extent.LogicalSectorSizeBytes ||
		(extent.LogicalSectorSizeBytes != 512 && extent.LogicalSectorSizeBytes != 4096) {
		return false
	}
	matches := 0
	for _, partition := range inventory.PartitionTable.Partitions {
		if partition.Number != extent.PartitionNumber ||
			inventory.PartitionTable.Scheme != extent.PartitionScheme ||
			partition.FirstLBA != extent.PartitionFirstLBA ||
			partition.LastLBA != extent.PartitionLastLBA ||
			partition.LastLBA < partition.FirstLBA {
			continue
		}
		sector := uint64(inventory.LogicalSectorSizeBytes)
		count := partition.LastLBA - partition.FirstLBA + 1
		if partition.FirstLBA > math.MaxUint64/sector ||
			count == 0 || count > math.MaxUint64/sector {
			continue
		}
		start := partition.FirstLBA * sector
		length := count * sector
		if partition.SizeBytes == length && extent.StartingOffset == start && extent.ExtentLength == length {
			matches++
		}
	}
	return matches == 1
}

func fieldRescueWindowsExtentCount(installations []map[string]any) int {
	total := 0
	for _, item := range installations {
		if extents, ok := item["target_extents"].([]diskinventory.WindowsVolumeBackingExtent); ok {
			total += len(extents)
		}
	}
	return total
}

func targetReferencesCount(references []bootmap.PartitionReference) int {
	return len(references)
}

func writeFieldRescueCaseUsage(w io.Writer) {
	fmt.Fprintln(w, "uso: soptraz field-rescue-case --select sha256:<huella> [--json]")
	fmt.Fprintln(w, "Windows/WinPE. Captura inventario físico, UEFI, EFI/BCD y volúmenes Windows offline.")
	fmt.Fprintln(w, "No repara, no escribe discos y no cambia particiones ni arranque.")
}
