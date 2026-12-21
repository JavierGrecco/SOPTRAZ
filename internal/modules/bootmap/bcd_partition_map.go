package bootmap

import (
	"context"
	"encoding/hex"
	"strings"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsoffline"
)

const (
	BCDBootPartitionMapSchemaVersion = "1.0.0"
	BCDBootPartitionRoleDevice       = "boot_application_partition"
	BCDBootPartitionRoleOSDevice     = "windows_root_partition"

	maxBCDBootMapReferences = 256
	maxBCDBootMapFindings   = 32
)

// BCDBootPartitionReference maps one BCD Device or OSDevice reference to the
// current physical GPT inventory. The two reference roles are never merged.
type BCDBootPartitionReference struct {
	ObjectGUID        string           `json:"object_guid"`
	ObjectDescription string           `json:"object_description,omitempty"`
	ApplicationPath   string           `json:"application_path,omitempty"`
	ElementID         string           `json:"element_id"`
	Role              string           `json:"role"`
	BCDState          string           `json:"bcd_state"`
	DiskGUID          string           `json:"disk_guid,omitempty"`
	PartitionGUID     string           `json:"partition_guid,omitempty"`
	Status            string           `json:"status"`
	Matches           []PartitionMatch `json:"matches"`
}

// BCDBootPartitionMapReport contains only exact GUID-pair matches from
// identity-revalidated, read-only physical partition inventories.
type BCDBootPartitionMapReport struct {
	SchemaVersion          string                      `json:"schema_version"`
	GeneratedAt            time.Time                   `json:"generated_at"`
	Status                 string                      `json:"status"`
	BCDConfigurationStatus string                      `json:"bcd_configuration_status"`
	DiskEnumerationStatus  string                      `json:"disk_enumeration_status"`
	DisksInspected         int                         `json:"disks_inspected"`
	References             []BCDBootPartitionReference `json:"references"`
	Findings               []Finding                   `json:"findings"`
	MutationsApplied       bool                        `json:"mutations_applied"`
	ScopeNote              string                      `json:"scope_note"`
}

// CorrelateBCDBootConfiguration maps each Windows OS Loader Device and
// OSDevice independently. A unique match requires complete enumeration,
// valid GPT tables and post-read identity/read-only validation for every disk.
func CorrelateBCDBootConfiguration(
	ctx context.Context,
	configuration *windowsoffline.BCDBootConfigurationReport,
	enumerate DiskEnumerator,
	inspect DiskInspector,
) BCDBootPartitionMapReport {
	report := BCDBootPartitionMapReport{
		SchemaVersion:          BCDBootPartitionMapSchemaVersion,
		GeneratedAt:            time.Now().UTC().Round(0),
		Status:                 StatusPartial,
		BCDConfigurationStatus: windowsoffline.BCDBootConfigurationUnavailable,
		DiskEnumerationStatus:  diskinventory.CollectionUnavailable,
		References:             []BCDBootPartitionReference{},
		Findings:               []Finding{},
		MutationsApplied:       false,
		ScopeNote:              "Correlación independiente de Device y OSDevice contra GUID de disco y partición GPT observados en el inventario físico actual. Una coincidencia única requiere enumeración completa, tablas GPT válidas y revalidación de identidad y handle read-only de todos los discos. No usa letras de unidad, etiquetas ni números de disco como identidad. Una coincidencia no demuestra que Windows pueda iniciar; no monta, desbloquea, escribe, repara ni ejecuta herramientas.",
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if configuration == nil {
		report.Status = StatusUnsupported
		report.addBCDBootMapFinding("bcd_partition_map_configuration_unavailable", "No se recibió una configuración BCD interpretada para correlacionar.")
		return report
	}

	report.BCDConfigurationStatus = configuration.Status
	if err := windowsoffline.ValidateBCDBootConfigurationReport(*configuration); err != nil {
		report.addBCDBootMapFinding("bcd_partition_map_configuration_invalid", "La configuración BCD no satisface su contrato semántico acotado; no se utilizaron sus referencias.")
		return report
	}
	switch configuration.Status {
	case windowsoffline.BCDBootConfigurationUnsupported:
		report.Status = StatusUnsupported
		report.addBCDBootMapFinding("bcd_partition_map_configuration_unsupported", "La configuración BCD no contiene datos semánticos compatibles para correlacionar.")
		return report
	case windowsoffline.BCDBootConfigurationUnavailable:
		report.Status = StatusUnsupported
		report.addBCDBootMapFinding("bcd_partition_map_configuration_unavailable", "No hay referencias BCD disponibles para correlacionar.")
		return report
	case windowsoffline.BCDBootConfigurationAvailable, windowsoffline.BCDBootConfigurationPartial:
	default:
		report.addBCDBootMapFinding("bcd_partition_map_configuration_invalid", "El estado semántico BCD no está reconocido.")
		return report
	}

	for _, entry := range configuration.Entries {
		if entry.ObjectType == nil || *entry.ObjectType != windowsoffline.BCDBootWindowsOSLoaderObjectType {
			continue
		}
		report.References = append(report.References,
			newBCDBootPartitionReference(entry, entry.Device, "11000001", BCDBootPartitionRoleDevice),
			newBCDBootPartitionReference(entry, entry.OSDevice, "21000001", BCDBootPartitionRoleOSDevice),
		)
	}
	if len(report.References) == 0 {
		if configuration.Status == windowsoffline.BCDBootConfigurationAvailable {
			report.Status = StatusAvailable
			report.addBCDBootMapFinding("bcd_partition_map_no_windows_loader", "La configuración BCD leída no contiene entradas Windows OS Loader para correlacionar.")
		} else {
			report.addBCDBootMapFinding("bcd_partition_map_no_complete_windows_loader", "La captura BCD es parcial y no contiene entradas Windows OS Loader para correlacionar.")
		}
		return report
	}

	complete := configuration.Status == windowsoffline.BCDBootConfigurationAvailable
	if err := ctx.Err(); err != nil {
		report.addBCDBootMapFinding("bcd_partition_map_cancelled", "La consulta se canceló antes de enumerar los discos.")
		markBCDBootReferencesUnresolved(report.References)
		return report
	}
	if enumerate == nil || inspect == nil {
		report.addBCDBootMapFinding("bcd_partition_map_disk_provider_unavailable", "No está disponible el proveedor físico de discos y tablas de particiones.")
		markBCDBootReferencesUnresolved(report.References)
		return report
	}

	enumeration, err := enumerate(ctx)
	if err != nil {
		report.addBCDBootMapFinding("bcd_partition_map_disk_enumeration_failed", "No se pudo enumerar el almacenamiento físico.")
		markBCDBootReferencesUnresolved(report.References)
		return report
	}
	report.DiskEnumerationStatus = enumeration.CollectionStatus
	if enumeration.CollectionStatus != diskinventory.CollectionOK || len(enumeration.Disks) == 0 {
		report.addBCDBootMapFinding("bcd_partition_map_disk_enumeration_partial", "La enumeración física está incompleta o no presentó discos; no se puede declarar ausencia ni unicidad.")
		markBCDBootReferencesUnresolved(report.References)
		return report
	}

	candidates := enumeration.Disks
	if len(candidates) > MaxDisksInspected {
		candidates = candidates[:MaxDisksInspected]
		complete = false
		report.addBCDBootMapFinding("bcd_partition_map_disk_limit_reached", "Se alcanzó el límite de discos inspeccionados; las coincidencias observadas no se consideran únicas.")
	}
	observations := make([]diskObservation, 0, len(candidates))
	seenDiskNumbers := make(map[uint32]struct{}, len(candidates))
	for _, listed := range candidates {
		if err := ctx.Err(); err != nil {
			complete = false
			report.addBCDBootMapFinding("bcd_partition_map_interrupted", "La inspección se interrumpió; pueden faltar discos por revisar.")
			break
		}
		if _, duplicate := seenDiskNumbers[listed.DiskNumber]; duplicate {
			complete = false
			report.addBCDBootMapFinding("bcd_partition_map_duplicate_disk_number", "La enumeración contiene números de disco duplicados; no se asumió que representen un único medio.")
			continue
		}
		seenDiskNumbers[listed.DiskNumber] = struct{}{}
		candidate, selectErr := diskinventory.SelectPhysicalDiskCandidate(enumeration, listed.Device.StableID)
		if selectErr != nil {
			complete = false
			report.addBCDBootMapFinding("bcd_partition_map_disk_not_selectable", "Uno o más discos no tienen identidad estable y única; se excluyeron de la correlación.")
			continue
		}
		inventory, inspectErr := inspect(ctx, candidate.DiskNumber)
		if inspectErr != nil {
			complete = false
			report.addBCDBootMapFinding("bcd_partition_map_disk_inspection_failed", "No se pudo leer la tabla de particiones de uno de los discos seleccionados.")
			continue
		}
		report.DisksInspected++
		if !diskinventory.DiskSelectionMatchesInventory(candidate, inventory) ||
			inventory.CollectionStatus != diskinventory.CollectionOK ||
			!inventory.IdentityVerified || !inventory.PhysicalBusSupported ||
			inventory.MutationsApplied || !inventory.ReadOnlyHandle {
			complete = false
			report.addBCDBootMapFinding("bcd_partition_map_disk_revalidation_failed", "La identidad o las garantías de solo lectura no se pudieron revalidar; el disco se excluyó.")
			continue
		}
		if inventory.PartitionTable.Status != diskinventory.PartitionTableValid {
			complete = false
			report.addBCDBootMapFinding("bcd_partition_map_partition_table_partial", "Una o más tablas de particiones no son completas; no se declara ausencia ni unicidad concluyente.")
		}
		if inventory.PartitionTable.Scheme != diskinventory.PartitionSchemeGPT &&
			inventory.PartitionTable.Scheme != diskinventory.PartitionSchemeMBR {
			complete = false
			report.addBCDBootMapFinding("bcd_partition_map_partition_scheme_unsupported", "Una tabla física no tiene un esquema GPT/MBR reconocido; la cobertura queda incompleta.")
		}
		if inventory.PartitionTable.Scheme == diskinventory.PartitionSchemeGPT {
			if _, ok := normalizePartitionGUID(inventory.PartitionTable.DiskGUID); !ok {
				complete = false
				report.addBCDBootMapFinding("bcd_partition_map_gpt_disk_guid_invalid", "Una tabla GPT no proporciona un GUID de disco válido; se excluyó de conclusiones de ausencia o unicidad.")
			}
			for _, partition := range inventory.PartitionTable.Partitions {
				if _, ok := normalizePartitionGUID(partition.UniqueGUID); !ok {
					complete = false
					report.addBCDBootMapFinding("bcd_partition_map_gpt_partition_guid_invalid", "Una entrada GPT no proporciona un GUID de partición válido; la cobertura física queda incompleta.")
					break
				}
			}
		}
		observations = append(observations, diskObservation{candidate: candidate, inventory: inventory})
	}

	allConclusive := true
	for index := range report.References {
		correlateBCDBootPartitionReference(&report.References[index], observations, complete)
		switch report.References[index].Status {
		case ReferenceMatchedUnique, ReferenceNotFound:
		case ReferenceAmbiguous:
			allConclusive = false
			report.addBCDBootMapFinding("bcd_partition_map_ambiguous", "Una referencia BCD coincide con más de una identidad física; no se eligió automáticamente.")
		case ReferenceMetadataMismatch:
			allConclusive = false
			report.addBCDBootMapFinding("bcd_partition_map_metadata_mismatch", "El GUID de disco o de partición aparece por separado, pero no existe el par declarado en una misma partición GPT.")
		case ReferenceMatchedObservedIncomplete:
			allConclusive = false
			report.addBCDBootMapFinding("bcd_partition_map_match_observed_incomplete", "Se observó una coincidencia BCD, pero la cobertura física no permite declararla única.")
		default:
			allConclusive = false
			report.addBCDBootMapFinding("bcd_partition_map_reference_unresolved", "Una referencia Device/OSDevice no pudo resolverse de manera concluyente.")
		}
	}
	if complete && allConclusive {
		report.Status = StatusAvailable
	} else {
		report.Status = StatusPartial
	}
	return report
}

func newBCDBootPartitionReference(
	entry windowsoffline.BCDBootObject,
	device *windowsoffline.BCDBootDeviceReference,
	expectedElementID, role string,
) BCDBootPartitionReference {
	reference := BCDBootPartitionReference{
		ObjectGUID: entry.ID, ObjectDescription: entry.Description, ApplicationPath: entry.ApplicationPath,
		ElementID: expectedElementID, Role: role, BCDState: windowsoffline.BCDObjectPartial,
		Status: ReferenceUnresolvedIncomplete, Matches: []PartitionMatch{},
	}
	if device == nil {
		return reference
	}
	reference.ElementID = device.ElementID
	reference.BCDState = device.State
	reference.DiskGUID = device.DiskGUID
	reference.PartitionGUID = device.PartitionGUID
	return reference
}

func correlateBCDBootPartitionReference(
	reference *BCDBootPartitionReference,
	observations []diskObservation,
	complete bool,
) {
	if reference == nil {
		return
	}
	if reference.BCDState != windowsoffline.BCDBootConfigurationAvailable ||
		(reference.ElementID != "11000001" && reference.ElementID != "21000001") {
		if reference.BCDState == windowsoffline.BCDBootConfigurationUnsupported ||
			reference.BCDState == windowsoffline.BCDObjectMissing {
			reference.Status = ReferenceUnresolvable
		} else {
			reference.Status = ReferenceUnresolvedIncomplete
		}
		return
	}
	diskGUID, diskGUIDOK := normalizePartitionGUID(reference.DiskGUID)
	partitionGUID, partitionGUIDOK := normalizePartitionGUID(reference.PartitionGUID)
	if !diskGUIDOK || !partitionGUIDOK {
		reference.Status = ReferenceUnresolvable
		return
	}

	diskGUIDObserved := false
	partitionGUIDObserved := false
	for _, observation := range observations {
		table := observation.inventory.PartitionTable
		if table.Scheme != diskinventory.PartitionSchemeGPT {
			continue
		}
		observedDiskGUID, observedDiskGUIDOK := normalizePartitionGUID(table.DiskGUID)
		if observedDiskGUIDOK && observedDiskGUID == diskGUID {
			diskGUIDObserved = true
		}
		for _, partition := range table.Partitions {
			observedPartitionGUID, observedPartitionGUIDOK := normalizePartitionGUID(partition.UniqueGUID)
			if !observedPartitionGUIDOK || observedPartitionGUID != partitionGUID {
				continue
			}
			partitionGUIDObserved = true
			if !observedDiskGUIDOK || observedDiskGUID != diskGUID {
				continue
			}
			// The native GPT parser rejects duplicate unique partition GUIDs. Keep
			// this output cap as a second boundary for synthetic or alternate providers.
			if len(reference.Matches) < MaxDisksInspected {
				reference.Matches = append(reference.Matches, PartitionMatch{
					DiskNumber:         observation.candidate.DiskNumber,
					DiskFingerprint:    observation.candidate.Device.StableID,
					DiskModel:          observation.candidate.Model,
					PartitionScheme:    table.Scheme,
					PartitionNumber:    partition.Number,
					PartitionFirstLBA:  partition.FirstLBA,
					PartitionLastLBA:   partition.LastLBA,
					PartitionName:      partition.Name,
					PartitionTypeLabel: partition.TypeLabel,
					PartitionRoleHint:  partition.RoleHint,
				})
			}
		}
	}

	switch len(reference.Matches) {
	case 0:
		if diskGUIDObserved || partitionGUIDObserved {
			if complete {
				reference.Status = ReferenceMetadataMismatch
			} else {
				reference.Status = ReferenceUnresolvedIncomplete
			}
		} else if complete {
			reference.Status = ReferenceNotFound
		} else {
			reference.Status = ReferenceUnresolvedIncomplete
		}
	case 1:
		if complete {
			reference.Status = ReferenceMatchedUnique
		} else {
			reference.Status = ReferenceMatchedObservedIncomplete
		}
	default:
		reference.Status = ReferenceAmbiguous
	}
}

func normalizePartitionGUID(value string) (string, bool) {
	value = strings.TrimSpace(value)
	if len(value) == 38 && value[0] == '{' && value[37] == '}' {
		value = value[1:37]
	}
	if len(value) != 36 || value[8] != '-' || value[13] != '-' || value[18] != '-' || value[23] != '-' {
		return "", false
	}
	compact := strings.ReplaceAll(value, "-", "")
	if len(compact) != 32 {
		return "", false
	}
	if _, err := hex.DecodeString(compact); err != nil {
		return "", false
	}
	return strings.ToLower(value), true
}

func markBCDBootReferencesUnresolved(references []BCDBootPartitionReference) {
	for index := range references {
		if references[index].BCDState == windowsoffline.BCDObjectMissing ||
			references[index].BCDState == windowsoffline.BCDBootConfigurationUnsupported {
			references[index].Status = ReferenceUnresolvable
		} else {
			references[index].Status = ReferenceUnresolvedIncomplete
		}
		references[index].Matches = []PartitionMatch{}
	}
}

func (report *BCDBootPartitionMapReport) addBCDBootMapFinding(code, message string) {
	if report == nil || len(report.Findings) >= maxBCDBootMapFindings {
		return
	}
	for _, finding := range report.Findings {
		if finding.Code == code {
			return
		}
	}
	if len(message) > 512 {
		message = message[:512]
	}
	report.Findings = append(report.Findings, Finding{Code: code, Message: message})
}

// ValidateBCDBootPartitionMapReport protects the typed Desktop/CLI boundary.
func ValidateBCDBootPartitionMapReport(report BCDBootPartitionMapReport) error {
	switch report.Status {
	case StatusAvailable, StatusPartial, StatusUnsupported:
	default:
		return ErrInvalidBCDBootPartitionMapReport
	}
	switch report.BCDConfigurationStatus {
	case windowsoffline.BCDBootConfigurationAvailable, windowsoffline.BCDBootConfigurationPartial,
		windowsoffline.BCDBootConfigurationUnsupported, windowsoffline.BCDBootConfigurationUnavailable:
	default:
		return ErrInvalidBCDBootPartitionMapReport
	}
	if report.SchemaVersion != BCDBootPartitionMapSchemaVersion ||
		report.GeneratedAt.IsZero() ||
		report.MutationsApplied || report.ScopeNote == "" || len(report.ScopeNote) > 2048 ||
		report.DisksInspected < 0 || report.DisksInspected > MaxDisksInspected ||
		len(report.References) > maxBCDBootMapReferences || len(report.Findings) > maxBCDBootMapFindings {
		return ErrInvalidBCDBootPartitionMapReport
	}
	switch report.DiskEnumerationStatus {
	case "ok", "partial", "unavailable", "unsupported", "timed_out":
	default:
		return ErrInvalidBCDBootPartitionMapReport
	}
	for _, reference := range report.References {
		if !validBCDBootPartitionReference(reference) {
			return ErrInvalidBCDBootPartitionMapReport
		}
	}
	for _, finding := range report.Findings {
		if finding.Code == "" || finding.Message == "" || len(finding.Message) > 512 {
			return ErrInvalidBCDBootPartitionMapReport
		}
	}
	return nil
}

func validBCDBootPartitionReference(reference BCDBootPartitionReference) bool {
	if _, ok := normalizePartitionGUID(reference.ObjectGUID); !ok ||
		(reference.ElementID != "11000001" && reference.ElementID != "21000001") ||
		(reference.Role != BCDBootPartitionRoleDevice && reference.Role != BCDBootPartitionRoleOSDevice) ||
		(reference.BCDState != windowsoffline.BCDBootConfigurationAvailable &&
			reference.BCDState != windowsoffline.BCDObjectMissing &&
			reference.BCDState != windowsoffline.BCDObjectPartial &&
			reference.BCDState != windowsoffline.BCDBootConfigurationUnsupported) ||
		(reference.ObjectDescription != "" && len(reference.ObjectDescription) > 256) ||
		(reference.ApplicationPath != "" && len(reference.ApplicationPath) > 256) ||
		len(reference.Matches) > MaxDisksInspected {
		return false
	}
	if (reference.ElementID == "11000001" && reference.Role != BCDBootPartitionRoleDevice) ||
		(reference.ElementID == "21000001" && reference.Role != BCDBootPartitionRoleOSDevice) {
		return false
	}
	if reference.DiskGUID != "" {
		if _, ok := normalizePartitionGUID(reference.DiskGUID); !ok {
			return false
		}
	}
	if reference.PartitionGUID != "" {
		if _, ok := normalizePartitionGUID(reference.PartitionGUID); !ok {
			return false
		}
	}
	if reference.BCDState == windowsoffline.BCDBootConfigurationAvailable {
		if reference.DiskGUID == "" || reference.PartitionGUID == "" {
			return false
		}
	} else if reference.DiskGUID != "" || reference.PartitionGUID != "" {
		return false
	}
	for _, match := range reference.Matches {
		if !validBCDBootMapFingerprint(match.DiskFingerprint) ||
			match.DiskNumber > 4095 ||
			match.PartitionScheme != diskinventory.PartitionSchemeGPT ||
			match.PartitionNumber == 0 || match.PartitionNumber > 4096 ||
			match.PartitionLastLBA < match.PartitionFirstLBA ||
			len(match.DiskModel) > 256 || len(match.PartitionName) > 256 ||
			len(match.PartitionTypeLabel) > 256 || len(match.PartitionRoleHint) > 128 {
			return false
		}
	}
	switch reference.Status {
	case ReferenceMatchedUnique:
		return len(reference.Matches) == 1 && reference.BCDState == windowsoffline.BCDBootConfigurationAvailable
	case ReferenceMatchedObservedIncomplete:
		return len(reference.Matches) == 1 && reference.BCDState == windowsoffline.BCDBootConfigurationAvailable
	case ReferenceAmbiguous:
		return len(reference.Matches) >= 2 && reference.BCDState == windowsoffline.BCDBootConfigurationAvailable
	case ReferenceNotFound, ReferenceMetadataMismatch:
		return len(reference.Matches) == 0 && reference.BCDState == windowsoffline.BCDBootConfigurationAvailable
	case ReferenceUnresolvable:
		return len(reference.Matches) == 0 && reference.BCDState != windowsoffline.BCDBootConfigurationAvailable
	case ReferenceUnresolvedIncomplete:
		return len(reference.Matches) == 0
	default:
		return false
	}
}

func validBCDBootMapFingerprint(value string) bool {
	if len(value) != 71 || !strings.HasPrefix(value, "sha256:") {
		return false
	}
	_, err := hex.DecodeString(value[len("sha256:"):])
	return err == nil
}
