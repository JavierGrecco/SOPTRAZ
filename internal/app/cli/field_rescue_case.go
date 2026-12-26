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
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/ntfsread"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/uefiboot"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsoffline"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsofflinephysical"
	"github.com/JavierGrecco/SOPTRAZ/internal/strictjson"
)

const (
	fieldRescueCaseTimeout             = 4 * time.Minute
	fieldRescueMaxNTFSPartitions       = 8
	fieldRescueMaxWindowsInstallations = 4
	fieldRescueNTFSMaxEntries          = uint64(300)
	fieldRescueNTFSMaxIndexEntries     = uint64(300)
	fieldRescueNTFSMaxJournalBytes     = uint64(8 << 20)
	fieldRescueNTFSMaxJournalRecords   = uint64(1000)
	fieldRescueMaxCaseJSONBytes        = 64 << 20
)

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
	registryMetadata, registryMetadataStatus, registryMetadataLinks, registryMutations, registryDiskWrites, registryToolsInvoked :=
		fieldRescueCollectRegistryMetadata(ctx, offlineSource, correlatedWindows, selected, selectedInventory)
	ntfsInspections, ntfsStatus, ntfsLinks, ntfsMutations, ntfsDiskWrites :=
		fieldRescueCollectNTFSEvidence(ctx, correlatedWindows, selected, selectedInventory)
	offlineStatus := offlineReport.Status
	switch {
	case offlineReport.Status == windowsoffline.StatusUnsupported:
		offlineStatus = windowsoffline.StatusUnsupported
	case offlineReport.Status == windowsoffline.StatusUnavailable:
		offlineStatus = windowsoffline.StatusUnavailable
	case len(correlatedWindows) > 0 && offlineReport.Status == windowsoffline.StatusAvailable:
		offlineStatus = "correlated"
	case len(correlatedWindows) > 0:
		offlineStatus = "partial"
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
		{"source": "windows_offline_registry_metadata", "status": registryMetadataStatus, "relation": "fresh_installation_selection_and_exact_physical_volume_extents", "matched_installations": registryMetadataLinks},
		{"source": "ntfs_evidence", "status": ntfsStatus, "relation": "exact_disk_partition_signature_and_LBA_range", "matched_inspections": ntfsLinks},
		{"source": "windows_offline_evtx", "status": "not_collected", "relation": "explicit_staging_opt_in_required"},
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
	toolsInvokedReported := offlineReport.ToolsInvoked || registryToolsInvoked
	mutationsReported := selectedInventory.MutationsApplied || firmware.MutationsApplied ||
		firmware.FirmwareWritesEnabled || bootMap.MutationsApplied ||
		offlineReport.MutationsApplied || registryMutations || ntfsMutations
	diskWritesReported := offlineReport.DiskWritesEnabled || registryDiskWrites || ntfsDiskWrites
	for _, item := range efiInspections {
		if report, ok := item["report"].(diskinventory.EFIFileSystemInspection); ok {
			mutationsReported = mutationsReported || report.MutationsApplied
			if report.BCDStoreReport != nil {
				mutationsReported = mutationsReported || report.BCDStoreReport.MutationsApplied
				toolsInvokedReported = toolsInvokedReported || report.BCDStoreReport.ToolsInvoked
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
			"exact_disk_links":  len(targetReferences) + efiCorrelatedInspections + targetBCDReferences + fieldRescueWindowsExtentCount(correlatedWindows) + registryMetadataLinks + ntfsLinks,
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
				"registry_metadata_status": registryMetadataStatus,
				"registry_metadata":        registryMetadata,
				"evtx_probe":               nil,
				"evtx_status":              "not_collected",
			},
			"ntfs": map[string]any{
				"status":      ntfsStatus,
				"relation":    "exact_disk_partition_signature_and_LBA_range",
				"reason":      "MFT, $I30, USN y $LogFile se consultan solo para particiones NTFS que coinciden con extents completos del volumen Windows y una firma física exacta; las lecturas son acotadas y de solo lectura.",
				"inspections": ntfsInspections,
			},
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
			"tools_invoked_reported_by_any_source":       toolsInvokedReported,
			"scope_note":                                 "La recolección consulta el inventario físico, referencias UEFI, particiones EFI/BCD y volúmenes Windows offline mediante handles de consulta compartidos. No demuestra exclusividad ni protección física frente a otros escritores. La captura de extents y la tabla GPT/MBR no son atómicas frente a hotplug o cambios externos; cualquier acción posterior debe volver a enumerar y revalidar el objetivo. No se ejecutan reparaciones, formateos, borrados ni cambios de particiones o arranque.",
		},
		"privacy_notice": "La huella estable SHA-256 es pseudónima y correlacionable entre informes; las referencias Volume GUID, rutas EFI, nombres y rutas de archivos NTFS, nombres de directorios e identificadores de MFT/USN/LSN son evidencia técnica sensible. El Registro incluido se limita a una allowlist de nueve campos. Revisá el expediente antes de compartirlo.",
		"scope_note":     "Captura de Field Rescue CLI. Reúne inventario físico, firmware UEFI, mapa de particiones UEFI, inspecciones EFI/BCD y volúmenes Windows offline. El Registro allowlisted y NTFS se incorporan solo cuando la instalación y el volumen completo quedan vinculados a un único extent físico exacto del disco objetivo. Para NTFS se obtienen muestras acotadas de MFT, $I30, USN y $LogFile. EVTX no se copia por defecto porque su staging escribe en el entorno temporal; requiere un paso explícito separado. La cobertura se declara parcial.",
	}

	if jsonOutput {
		return writeFieldRescueCaseJSON(stdout, stderr, report)
	}
	fmt.Fprintf(stdout, "SOPTRAZ FIELD RESCUE — CASO DE DIAGNÓSTICO\nDisco: %s\nParticionado: %s (%s)\nUEFI: %s | mapa: %s | EFI: %s | BCD: %s\nWindows offline: %s (%d instalaciones correlacionadas)\nCobertura: parcial · vínculos exactos: %d\n",
		selected.Device.Name, selectedInventory.PartitionTable.Scheme, selectedInventory.PartitionTable.Status,
		firmware.Status, uefiMapStatus, efiStatus, bcdStatus, offlineStatus, len(correlatedWindows),
		targetReferencesCount(targetReferences)+len(efiInspections)+len(bcdMaps)+fieldRescueWindowsExtentCount(correlatedWindows)+registryMetadataLinks+ntfsLinks)
	fmt.Fprintf(stdout, "Registro offline: %s | NTFS/MFT/$I30/USN/$LogFile: %s (%d particiones)\n", registryMetadataStatus, ntfsStatus, ntfsLinks)
	fmt.Fprintln(stdout, "EVTX: no recolectado (staging temporal explícito requerido).")
	fmt.Fprintln(stdout, "Reparaciones y cambios de particiones: deshabilitados; los lectores físicos mantienen permisos de consulta compartidos.")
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
		targetExtents := fieldRescueCorrelatedWindowsVolume(volume, selected, inventory)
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

func fieldRescueCorrelatedWindowsVolume(
	volume windowsoffline.Volume,
	selected diskinventory.PhysicalDiskCandidate,
	inventory diskinventory.PhysicalDiskPartitionInventory,
) []diskinventory.WindowsVolumeBackingExtent {
	if len(volume.PhysicalBacking) == 0 {
		return nil
	}
	var backing diskinventory.WindowsVolumeBackingReport
	if err := diskinventoryStrictUnmarshal(volume.PhysicalBacking, &backing); err != nil ||
		diskinventory.ValidateWindowsVolumeBackingReport(backing, volume.Ref) != nil ||
		backing.Status != diskinventory.WindowsVolumeBackingCorrelated {
		return nil
	}
	targetExtents := make([]diskinventory.WindowsVolumeBackingExtent, 0)
	for _, extent := range backing.Extents {
		if extent.DiskFingerprint == selected.Device.StableID &&
			fieldRescueExtentMatchesPartition(extent, inventory) {
			targetExtents = append(targetExtents, extent)
		}
	}
	return targetExtents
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

func fieldRescuePartitionForExtent(
	extent diskinventory.WindowsVolumeBackingExtent,
	inventory diskinventory.PhysicalDiskPartitionInventory,
) (diskinventory.PartitionTableEntry, bool) {
	if inventory.PartitionTable.Status != diskinventory.PartitionTableValid ||
		inventory.LogicalSectorSizeBytes != extent.LogicalSectorSizeBytes ||
		(extent.LogicalSectorSizeBytes != 512 && extent.LogicalSectorSizeBytes != 4096) {
		return diskinventory.PartitionTableEntry{}, false
	}
	var match diskinventory.PartitionTableEntry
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
			match = partition
			matches++
		}
	}
	return match, matches == 1
}

func fieldRescueExtentMatchesPartition(
	extent diskinventory.WindowsVolumeBackingExtent,
	inventory diskinventory.PhysicalDiskPartitionInventory,
) bool {
	_, ok := fieldRescuePartitionForExtent(extent, inventory)
	return ok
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

func fieldRescueCollectRegistryMetadata(
	ctx context.Context,
	discovery windowsoffline.Source,
	installations []map[string]any,
	selected diskinventory.PhysicalDiskCandidate,
	inventory diskinventory.PhysicalDiskPartitionInventory,
) ([]map[string]any, string, int, bool, bool, bool) {
	reports := make([]map[string]any, 0, len(installations))
	if len(installations) == 0 {
		return reports, "not_collected", 0, false, false, false
	}
	correlated := 0
	unlinked := 0
	notCollected := 0
	partialCapture := false
	mutations := false
	diskWrites := false
	toolsInvoked := false
	snapshotSource := windowsoffline.NewNativeRegistryHiveSnapshotSource()
	for index, item := range installations {
		if index >= fieldRescueMaxWindowsInstallations {
			reports = append(reports, map[string]any{
				"status": "not_collected",
				"reason": "se alcanzó el límite de instalaciones para la captura de metadatos",
			})
			notCollected++
			break
		}
		installation, ok := item["installation"].(windowsoffline.Installation)
		volume, volumeOK := item["volume"].(windowsoffline.Volume)
		backing, backingOK := item["backing"].(diskinventory.WindowsVolumeBackingReport)
		targetExtents := fieldRescueCorrelatedWindowsVolume(volume, selected, inventory)
		if !ok || installation.ID == "" || !volumeOK || !backingOK ||
			diskinventory.ValidateWindowsVolumeBackingReport(backing, volume.Ref) != nil ||
			backing.Status != diskinventory.WindowsVolumeBackingCorrelated ||
			len(backing.Extents) != 1 || len(targetExtents) != 1 {
			reports = append(reports, map[string]any{
				"installation_id": installation.ID,
				"status":          "not_collected",
				"reason":          "la captura de Registro requiere un único extent completo, perteneciente al disco seleccionado",
			})
			notCollected++
			continue
		}
		if err := ctx.Err(); err != nil {
			reports = append(reports, map[string]any{
				"installation_id": installation.ID,
				"status":          "partial",
				"reason":          "la captura se interrumpió antes de adquirir las hives",
			})
			notCollected++
			break
		}
		bundle := windowsoffline.ReadSelectedRegistryMetadataBundle(
			ctx, discovery, snapshotSource, installation.ID,
		)
		freshTargetExtents := fieldRescueCorrelatedWindowsSelection(bundle.Selection, selected, inventory)
		linked := bundle.Selection.Selected && len(freshTargetExtents) > 0
		status := bundle.Status
		relation := "fresh_installation_selection_and_exact_physical_volume_extents"
		if linked {
			correlated++
			if bundle.Status != windowsoffline.RegistryMetadataAvailable {
				partialCapture = true
			}
		} else if bundle.Selection.Selected {
			status = "captured_unlinked"
			relation = "fresh_installation_selection_without_reconfirmed_target_disk_link"
			unlinked++
		} else {
			status = "not_collected"
			relation = "installation_selection_not_revalidated"
			notCollected++
		}
		reports = append(reports, map[string]any{
			"installation_id":        installation.ID,
			"status":                 status,
			"relation":               relation,
			"matched_target_extents": len(freshTargetExtents),
			"report":                 bundle,
		})
		mutations = mutations || bundle.MutationsApplied
		diskWrites = diskWrites || bundle.DiskWritesEnabled
		toolsInvoked = toolsInvoked || bundle.ToolsInvoked
	}
	status := "not_collected"
	if correlated > 0 {
		status = "correlated"
		if unlinked > 0 || notCollected > 0 || partialCapture {
			status = "partial"
		}
	} else if unlinked > 0 {
		status = "captured_unlinked"
		if notCollected > 0 {
			status = "partial"
		}
	} else if partialCapture {
		status = "partial"
	}
	return reports, status, correlated, mutations, diskWrites, toolsInvoked
}

func fieldRescueCorrelatedWindowsSelection(
	selection windowsoffline.SelectionReport,
	selected diskinventory.PhysicalDiskCandidate,
	inventory diskinventory.PhysicalDiskPartitionInventory,
) []diskinventory.WindowsVolumeBackingExtent {
	if !selection.Selected || selection.SelectionID == "" ||
		selection.SelectionID != selection.Installation.ID ||
		selection.Installation.ID == "" || selection.Installation.VolumeRef == "" ||
		!strings.EqualFold(selection.Installation.VolumeRef, selection.Volume.Ref) {
		return nil
	}
	var backing diskinventory.WindowsVolumeBackingReport
	if err := diskinventoryStrictUnmarshal(selection.Volume.PhysicalBacking, &backing); err != nil ||
		diskinventory.ValidateWindowsVolumeBackingReport(backing, selection.Volume.Ref) != nil ||
		backing.Status != diskinventory.WindowsVolumeBackingCorrelated || len(backing.Extents) != 1 {
		return nil
	}
	targetExtents := fieldRescueCorrelatedWindowsVolume(selection.Volume, selected, inventory)
	if len(targetExtents) != 1 {
		return nil
	}
	return targetExtents
}

func fieldRescueCollectNTFSEvidence(
	ctx context.Context,
	installations []map[string]any,
	selected diskinventory.PhysicalDiskCandidate,
	inventory diskinventory.PhysicalDiskPartitionInventory,
) ([]map[string]any, string, int, bool, bool) {
	reports := make([]map[string]any, 0)
	seen := make(map[string]struct{})
	mutations := false
	diskWrites := false
	correlated := 0
	unlinked := 0
	partialEvidence := false
	limitReached := false
	for _, item := range installations {
		if limitReached {
			break
		}
		volume, ok := item["volume"].(windowsoffline.Volume)
		if !ok || !strings.EqualFold(volume.FileSystem, "NTFS") {
			continue
		}
		extents, _ := item["target_extents"].([]diskinventory.WindowsVolumeBackingExtent)
		backing, backingOK := item["backing"].(diskinventory.WindowsVolumeBackingReport)
		if !backingOK ||
			diskinventory.ValidateWindowsVolumeBackingReport(backing, volume.Ref) != nil ||
			backing.Status != diskinventory.WindowsVolumeBackingCorrelated ||
			len(backing.Extents) != 1 || len(extents) != 1 {
			reports = append(reports, map[string]any{
				"status":           "not_collected",
				"reason":           "el volumen tiene varios extents físicos; no se trata cada partición como un NTFS independiente",
				"volume_ref":       volume.Ref,
				"physical_extents": len(backing.Extents),
			})
			unlinked++
			continue
		}
		for _, extent := range extents {
			key := fmt.Sprintf("%s:%s:%d:%d:%d",
				extent.DiskFingerprint, extent.PartitionScheme, extent.PartitionNumber,
				extent.PartitionFirstLBA, extent.PartitionLastLBA)
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			if len(reports) >= fieldRescueMaxNTFSPartitions {
				reports = append(reports, map[string]any{
					"status": "not_collected",
					"reason": "se alcanzó el límite de particiones NTFS por expediente",
				})
				unlinked++
				limitReached = true
				break
			}
			if err := ctx.Err(); err != nil {
				return reports, "partial", correlated, mutations, diskWrites
			}
			if extent.DiskFingerprint != selected.Device.StableID ||
				!fieldRescueExtentMatchesPartition(extent, inventory) {
				unlinked++
				continue
			}
			partition, partitionFound := fieldRescuePartitionForExtent(extent, inventory)
			if !partitionFound {
				reports = append(reports, map[string]any{
					"status": "not_correlated",
					"reason": "la partición completa no aparece de forma única en la tabla física revalidada",
					"extent": extent,
				})
				unlinked++
				continue
			}
			signature, err := diskinventory.PartitionSignatureSHA256(inventory.PartitionTable, partition)
			if err != nil {
				reports = append(reports, map[string]any{
					"status": "not_correlated",
					"reason": "no se obtuvo una firma de partición inequívoca de la tabla física validada",
					"extent": extent,
				})
				unlinked++
				continue
			}
			selection := diskinventory.NTFSPartitionSelection{
				DiskFingerprint:          selected.Device.StableID,
				PartitionScheme:          extent.PartitionScheme,
				PartitionNumber:          extent.PartitionNumber,
				PartitionFirstLBA:        extent.PartitionFirstLBA,
				PartitionLastLBA:         extent.PartitionLastLBA,
				PartitionSignatureSHA256: signature,
			}
			if !diskinventory.ValidNTFSPartitionSelection(selection) {
				reports = append(reports, map[string]any{
					"status": "not_correlated",
					"reason": "la selección física NTFS no superó la validación de firma y rango",
					"extent": extent,
				})
				unlinked++
				continue
			}

			entries := make([]ntfsread.Entry, 0, fieldRescueNTFSMaxEntries)
			indexEvidence := make([]ntfsread.DirectoryIndexEvidence, 0, fieldRescueNTFSMaxIndexEntries)
			options := ntfsread.ScanOptions{
				MaxEntries:                      fieldRescueNTFSMaxEntries,
				IncludeDeleted:                  true,
				IncludeStreams:                  true,
				IncludeIndexes:                  true,
				MaxIndexEntries:                 fieldRescueNTFSMaxIndexEntries,
				MaxResidualIndexAllocationBytes: 8 << 20,
			}
			inspection, scanErr := diskinventory.InspectPhysicalPartitionNTFS(
				ctx, selection, options,
				func(entry ntfsread.Entry) error {
					if uint64(len(entries)) >= fieldRescueNTFSMaxEntries {
						return ntfsread.ErrScanLimit
					}
					entries = append(entries, entry)
					return nil
				},
				func(evidence ntfsread.DirectoryIndexEvidence) error {
					if uint64(len(indexEvidence)) >= fieldRescueNTFSMaxIndexEntries {
						return ntfsread.ErrIndexScanLimit
					}
					indexEvidence = append(indexEvidence, evidence)
					return nil
				},
			)
			if err := diskinventory.ValidateNTFSPartitionInspectionReport(inspection); err != nil {
				reports = append(reports, map[string]any{
					"status": "rejected",
					"reason": "el informe MFT/$I30 no superó su contrato estricto",
				})
				unlinked++
				continue
			}
			inspectionValid := inspection.DiskFingerprint == selected.Device.StableID &&
				inspection.PartitionScheme == extent.PartitionScheme &&
				inspection.PartitionNumber == extent.PartitionNumber &&
				inspection.PartitionFirstLBA == extent.PartitionFirstLBA &&
				inspection.PartitionLastLBA == extent.PartitionLastLBA
			if !inspectionValid {
				reports = append(reports, map[string]any{
					"status": "rejected",
					"reason": "la inspección NTFS no corresponde a la partición física seleccionada",
				})
				unlinked++
				continue
			}

			usnEvents := make([]ntfsread.USNEvent, 0, fieldRescueNTFSMaxJournalRecords)
			usnReport, usnErr := diskinventory.ScanPhysicalPartitionNTFSUSNJournal(
				ctx, selection,
				ntfsread.USNScanOptions{MaxBytes: fieldRescueNTFSMaxJournalBytes, MaxRecords: fieldRescueNTFSMaxJournalRecords},
				func(event ntfsread.USNEvent) error {
					if uint64(len(usnEvents)) >= fieldRescueNTFSMaxJournalRecords {
						return errors.New("field rescue USN event cap reached")
					}
					usnEvents = append(usnEvents, event)
					return nil
				},
			)
			logRecords := make([]ntfsread.LogFileEvent, 0, fieldRescueNTFSMaxJournalRecords)
			logTransactions := make([]ntfsread.LogFileTransaction, 0, fieldRescueNTFSMaxJournalRecords)
			logReport, logErr := diskinventory.ScanPhysicalPartitionNTFSLogFile(
				ctx, selection,
				ntfsread.LogFileScanOptions{MaxBytes: fieldRescueNTFSMaxJournalBytes, MaxRecords: fieldRescueNTFSMaxJournalRecords},
				func(event ntfsread.LogFileEvent) error {
					if uint64(len(logRecords)) >= fieldRescueNTFSMaxJournalRecords {
						return errors.New("field rescue $LogFile record cap reached")
					}
					logRecords = append(logRecords, event)
					return nil
				},
				func(transaction ntfsread.LogFileTransaction) error {
					if uint64(len(logTransactions)) >= fieldRescueNTFSMaxJournalRecords {
						return errors.New("field rescue $LogFile transaction cap reached")
					}
					logTransactions = append(logTransactions, transaction)
					return nil
				},
			)
			usnValid := fieldRescueValidUSNReport(usnReport, len(usnEvents))
			logValid := fieldRescueValidLogFileReport(logReport, len(logRecords), len(logTransactions))
			usnEvidence := map[string]any{"status": "rejected", "reason": "el informe USN no superó su contrato", "events": []ntfsread.USNEvent{}}
			if usnValid {
				usnEvidence = map[string]any{"status": usnReport.Status, "report": usnReport, "events": usnEvents}
			} else {
				usnEvents = []ntfsread.USNEvent{}
				usnErr = errors.New("USN report contract rejected")
			}
			logEvidence := map[string]any{
				"status": "rejected", "reason": "el informe $LogFile no superó su contrato",
				"records": []ntfsread.LogFileEvent{}, "transactions": []ntfsread.LogFileTransaction{},
			}
			if logValid {
				logEvidence = map[string]any{
					"status": logReport.Status, "report": logReport,
					"records": logRecords, "transactions": logTransactions,
				}
			} else {
				logRecords = []ntfsread.LogFileEvent{}
				logTransactions = []ntfsread.LogFileTransaction{}
				logErr = errors.New("$LogFile report contract rejected")
			}
			status := "available"
			if inspection.Status != diskinventory.NTFSInspectionAvailable ||
				scanErr != nil || usnErr != nil || logErr != nil ||
				usnReport.Status != ntfsread.StatusAvailable ||
				logReport.Status != ntfsread.StatusAvailable {
				status = "partial"
				partialEvidence = true
			}
			reports = append(reports, map[string]any{
				"status":         status,
				"relation":       "exact_disk_fingerprint_partition_signature_and_LBA_range",
				"selection":      selection,
				"inspection":     inspection,
				"mft_entries":    entries,
				"index_evidence": indexEvidence,
				"usn":            usnEvidence,
				"usn_error":      usnErr != nil,
				"log_file":       logEvidence,
				"log_file_error": logErr != nil,
			})
			correlated++
			mutations = mutations || inspection.MutationsApplied ||
				inspection.ScanReport.DiskWritesEnabled ||
				(inspection.IndexScanReport != nil && inspection.IndexScanReport.DiskWritesEnabled) ||
				usnReport.DiskWritesEnabled || logReport.DiskWritesEnabled
			diskWrites = diskWrites || inspection.ScanReport.DiskWritesEnabled ||
				usnReport.DiskWritesEnabled || logReport.DiskWritesEnabled
			if inspection.IndexScanReport != nil {
				diskWrites = diskWrites || inspection.IndexScanReport.DiskWritesEnabled
			}
			if scanErr != nil && ctx.Err() != nil {
				return reports, "partial", correlated, mutations, diskWrites
			}
		}
	}
	status := "not_collected"
	if correlated > 0 {
		status = "correlated"
	}
	if partialEvidence || unlinked > 0 || len(reports) > correlated {
		status = "partial"
	}
	return reports, status, correlated, mutations, diskWrites
}

func fieldRescueValidUSNReport(report ntfsread.USNScanReport, eventCount int) bool {
	switch report.Status {
	case ntfsread.StatusAvailable, ntfsread.StatusPartial, ntfsread.StatusUnsupported, ntfsread.StatusCorrupt, ntfsread.StatusUnavailable:
	default:
		return false
	}
	return report.SchemaVersion == ntfsread.USNSchemaVersion &&
		!report.GeneratedAt.IsZero() &&
		report.LibraryReadOnly &&
		!report.DiskWritesEnabled &&
		!report.PhysicalReadOnlyProven &&
		report.MaxBytes > 0 && report.MaxBytes <= ntfsread.HardUSNMaxBytes &&
		report.MaxRecords > 0 && report.MaxRecords <= ntfsread.HardUSNMaxRecords &&
		report.BytesRead <= report.MaxBytes &&
		report.RecordsEmitted == uint64(eventCount) &&
		report.RecordsParsed >= report.RecordsEmitted &&
		report.RecordsEmitted <= report.MaxRecords &&
		len(report.Warnings) <= 32
}

func fieldRescueValidLogFileReport(report ntfsread.LogFileScanReport, recordCount, transactionCount int) bool {
	switch report.Status {
	case ntfsread.StatusAvailable, ntfsread.StatusPartial, ntfsread.StatusUnsupported, ntfsread.StatusCorrupt, ntfsread.StatusUnavailable:
	default:
		return false
	}
	return report.SchemaVersion == ntfsread.LogFileSchemaVersion &&
		!report.GeneratedAt.IsZero() &&
		report.LibraryReadOnly &&
		!report.DiskWritesEnabled &&
		!report.PhysicalReadOnlyProven &&
		report.MaxBytes > 0 && report.MaxBytes <= ntfsread.HardLogFileMaxBytes &&
		report.MaxRecords > 0 && report.MaxRecords <= ntfsread.HardLogFileMaxRecords &&
		report.BytesScanned <= report.MaxBytes &&
		report.RecordsEmitted == uint64(recordCount) &&
		report.RecordsParsed >= report.RecordsEmitted &&
		report.RecordsEmitted <= report.MaxRecords &&
		uint64(transactionCount) <= report.MaxRecords &&
		len(report.Warnings) <= 32
}

func writeFieldRescueCaseJSON(stdout, stderr io.Writer, report any) int {
	encoded, err := json.Marshal(report)
	if err != nil {
		fmt.Fprintln(stderr, "no se pudo serializar el expediente Field Rescue")
		return 1
	}
	if len(encoded) > fieldRescueMaxCaseJSONBytes {
		fmt.Fprintf(stderr, "el expediente supera el límite de %d MiB; no se exportó un JSON parcial\n", fieldRescueMaxCaseJSONBytes>>20)
		return 1
	}
	encoded = append(encoded, '\n')
	if _, err := stdout.Write(encoded); err != nil {
		fmt.Fprintln(stderr, "no se pudo escribir el expediente Field Rescue")
		return 1
	}
	return 0
}

func writeFieldRescueCaseUsage(w io.Writer) {
	fmt.Fprintln(w, "uso: soptraz field-rescue-case --select sha256:<huella> [--json]")
	fmt.Fprintln(w, "Windows/WinPE. Captura inventario físico, UEFI, EFI/BCD, Windows offline, Registro allowlisted y NTFS/USN/$LogFile acotados.")
	fmt.Fprintln(w, "EVTX queda fuera por defecto porque su staging crea una copia temporal.")
	fmt.Fprintln(w, "No repara ni cambia particiones o arranque; los lectores de origen usan handles de consulta.")
}
