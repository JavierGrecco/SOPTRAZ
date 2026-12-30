package bootmap

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/uefiboot"
)

const (
	SchemaVersion     = "1.0.0"
	StatusAvailable   = "available"
	StatusPartial     = "partial"
	StatusUnsupported = "unsupported"
	MaxDisksInspected = 16

	ReferenceMatchedUnique             = "matched_unique"
	ReferenceMatchedObservedIncomplete = "matched_observed_incomplete"
	ReferenceAmbiguous                 = "ambiguous"
	ReferenceNotFound                  = "not_found"
	ReferenceUnresolvable              = "unresolvable"
	ReferenceMetadataMismatch          = "metadata_mismatch"
	ReferenceUnresolvedIncomplete      = "unresolved_incomplete"
)

type DiskEnumerator func(context.Context) (diskinventory.PhysicalDiskEnumeration, error)
type DiskInspector func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error)

type Finding struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type PartitionMatch struct {
	DiskNumber         uint32 `json:"disk_number"`
	DiskFingerprint    string `json:"disk_fingerprint"`
	DiskModel          string `json:"disk_model,omitempty"`
	PartitionScheme    string `json:"partition_scheme"`
	PartitionNumber    uint32 `json:"partition_number"`
	PartitionFirstLBA  uint64 `json:"partition_first_lba"`
	PartitionLastLBA   uint64 `json:"partition_last_lba"`
	PartitionName      string `json:"partition_name,omitempty"`
	PartitionTypeLabel string `json:"partition_type_label,omitempty"`
	PartitionRoleHint  string `json:"partition_role_hint,omitempty"`
}

type PartitionReference struct {
	BootOption          string           `json:"boot_option"`
	Description         string           `json:"description"`
	LoaderFamily        string           `json:"loader_family"`
	FirmwareEntryActive bool             `json:"firmware_entry_active"`
	Current             bool             `json:"current"`
	Next                bool             `json:"next"`
	DevicePathInstance  int              `json:"device_path_instance"`
	EFIPath             string           `json:"efi_path,omitempty"`
	PartitionNumber     uint32           `json:"partition_number"`
	PartitionStartLBA   uint64           `json:"partition_start_lba"`
	PartitionSizeLBA    uint64           `json:"partition_size_lba"`
	SignatureType       string           `json:"signature_type"`
	SignatureSHA256     string           `json:"signature_sha256,omitempty"`
	Status              string           `json:"status"`
	Matches             []PartitionMatch `json:"matches"`
}

type Report struct {
	SchemaVersion         string               `json:"schema_version"`
	GeneratedAt           time.Time            `json:"generated_at"`
	Status                string               `json:"status"`
	FirmwareReport        uefiboot.Report      `json:"firmware_report"`
	DiskEnumerationStatus string               `json:"disk_enumeration_status"`
	DisksInspected        int                  `json:"disks_inspected"`
	References            []PartitionReference `json:"references"`
	Findings              []Finding            `json:"findings"`
	MutationsApplied      bool                 `json:"mutations_applied"`
}

type diskObservation struct {
	candidate diskinventory.PhysicalDiskCandidate
	inventory diskinventory.PhysicalDiskPartitionInventory
}

// Collect correlates firmware-declared Hard Drive Device Paths with actual
// read-only partition tables. A unique match is reported only after every
// enumerated disk has a verified identity, a revalidated read-only inspection,
// and a complete partition table.
func Collect(
	ctx context.Context,
	firmware uefiboot.Report,
	enumerate DiskEnumerator,
	inspect DiskInspector,
) Report {
	report := Report{
		SchemaVersion:         SchemaVersion,
		GeneratedAt:           time.Now().UTC().Round(0),
		Status:                StatusPartial,
		FirmwareReport:        firmware,
		DiskEnumerationStatus: diskinventory.CollectionUnavailable,
		References:            []PartitionReference{},
		Findings:              []Finding{},
		MutationsApplied:      false,
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if firmware.Status == uefiboot.StatusUnsupported {
		report.Status = StatusUnsupported
		report.addFinding("uefi_firmware_unsupported", "El modo de firmware actual no admite un mapa de referencias UEFI.")
		return report
	}
	if firmware.FirmwareType != uefiboot.FirmwareUEFI {
		report.addFinding("uefi_firmware_not_confirmed", "No se confirmó firmware UEFI; no se correlacionan referencias de partición.")
		return report
	}
	if err := ctx.Err(); err != nil {
		report.addFinding("boot_map_collection_cancelled", "La consulta se canceló antes de inspeccionar los discos.")
		return report
	}
	report.References = buildReferences(firmware)
	if len(report.References) == 0 {
		if firmware.Status == uefiboot.StatusAvailable {
			report.Status = StatusAvailable
		} else {
			report.addFinding("uefi_firmware_capture_partial", "La captura UEFI fue parcial; no hay referencias de disco que puedan correlacionarse.")
		}
		return report
	}
	if firmware.Status != uefiboot.StatusAvailable {
		report.addFinding("uefi_firmware_capture_partial", "Las variables UEFI se capturaron parcialmente; una ausencia de coincidencia no podrá considerarse concluyente.")
	}
	if enumerate == nil || inspect == nil {
		report.addFinding("boot_map_disk_provider_unavailable", "No está disponible el proveedor nativo de inventario de discos y particiones.")
		markReferencesUnresolved(report.References, ReferenceUnresolvedIncomplete)
		return report
	}

	enumeration, err := enumerate(ctx)
	if err != nil {
		report.addFinding("boot_map_disk_enumeration_failed", "No se pudo enumerar el almacenamiento físico; las referencias UEFI quedan sin correlación.")
		markReferencesUnresolved(report.References, ReferenceUnresolvedIncomplete)
		return report
	}
	report.DiskEnumerationStatus = enumeration.CollectionStatus
	if enumeration.CollectionStatus != diskinventory.CollectionOK {
		report.addFinding("boot_map_disk_enumeration_partial", "La enumeración física no está completa; no se declara ninguna referencia como única ni ausente.")
		markReferencesUnresolved(report.References, ReferenceUnresolvedIncomplete)
		return report
	}
	if len(enumeration.Disks) == 0 {
		report.addFinding("boot_map_no_physical_disks", "La captura no presentó discos físicos inspeccionables; la ausencia de coincidencias no es concluyente.")
		markReferencesUnresolved(report.References, ReferenceUnresolvedIncomplete)
		return report
	}

	complete := firmware.Status == uefiboot.StatusAvailable
	candidates := enumeration.Disks
	if len(candidates) > MaxDisksInspected {
		candidates = candidates[:MaxDisksInspected]
		complete = false
		report.addFinding("boot_map_disk_limit_reached", "Se alcanzó el límite de discos inspeccionados; las coincidencias observadas no se consideran únicas.")
	}
	observations := make([]diskObservation, 0, len(candidates))
	for _, listed := range candidates {
		if err := ctx.Err(); err != nil {
			complete = false
			report.addFinding("boot_map_collection_interrupted", "La inspección se interrumpió; pueden faltar discos por revisar.")
			break
		}
		candidate, selectErr := diskinventory.SelectPhysicalDiskCandidate(enumeration, listed.Device.StableID)
		if selectErr != nil {
			complete = false
			report.addFinding("boot_map_disk_not_selectable", "Uno o más discos no tienen una huella única, identidad verificada y transporte admitido; se omitieron de la correlación.")
			continue
		}
		inventory, inspectErr := inspect(ctx, candidate.DiskNumber)
		if inspectErr != nil {
			complete = false
			report.addFinding("boot_map_disk_inspection_failed", "No se pudo leer la tabla de particiones de uno de los discos seleccionados.")
			continue
		}
		report.DisksInspected++
		if !diskinventory.DiskSelectionMatchesInventory(candidate, inventory) ||
			inventory.CollectionStatus != diskinventory.CollectionOK ||
			inventory.MutationsApplied ||
			!inventory.ReadOnlyHandle {
			complete = false
			report.addFinding("boot_map_disk_identity_revalidation_failed", "La identidad o las garantías de solo lectura no se pudieron revalidar; el disco se excluyó de la correlación.")
			continue
		}
		if inventory.PartitionTable.Status != diskinventory.PartitionTableValid {
			complete = false
			report.addFinding("boot_map_partition_table_partial", "Una o más tablas MBR/GPT están incompletas; no se declara ausencia ni unicidad concluyente.")
		}
		observations = append(observations, diskObservation{candidate: candidate, inventory: inventory})
	}
	allReferencesConclusive := true
	for index := range report.References {
		correlateReference(&report.References[index], observations, complete)
		switch report.References[index].Status {
		case ReferenceMatchedUnique, ReferenceNotFound:
		case ReferenceAmbiguous:
			allReferencesConclusive = false
			report.addFinding("boot_map_partition_match_ambiguous", "Una referencia UEFI coincide con más de una partición; no se eligió ningún disco automáticamente.")
		case ReferenceMetadataMismatch:
			allReferencesConclusive = false
			report.addFinding("boot_map_partition_metadata_mismatch", "La firma de partición coincide, pero el número o el rango LBA difiere de la referencia UEFI.")
		case ReferenceMatchedObservedIncomplete:
			allReferencesConclusive = false
			report.addFinding("boot_map_match_observed_incomplete", "Se observó una coincidencia, pero la cobertura de discos o tablas no permite declararla única.")
		default:
			allReferencesConclusive = false
			report.addFinding("boot_map_reference_unresolved", "Una referencia UEFI no pudo resolverse de manera concluyente.")
		}
	}
	if complete && allReferencesConclusive {
		report.Status = StatusAvailable
	} else {
		report.Status = StatusPartial
	}
	return report
}

func buildReferences(firmware uefiboot.Report) []PartitionReference {
	references := make([]PartitionReference, 0)
	for _, option := range firmware.Options {
		instances := make(map[int][]uefiboot.DevicePathNode)
		for _, node := range option.DevicePath {
			if node.Kind != "end_instance" {
				instances[node.Instance] = append(instances[node.Instance], node)
			}
		}
		instanceNumbers := make([]int, 0, len(instances))
		for instance := range instances {
			instanceNumbers = append(instanceNumbers, instance)
		}
		sort.Ints(instanceNumbers)
		for _, instance := range instanceNumbers {
			nodes := instances[instance]
			paths := make([]string, 0)
			for _, node := range nodes {
				if node.Kind == "file_path" && node.Path != "" {
					paths = append(paths, node.Path)
				}
			}
			for _, node := range nodes {
				if node.Kind != "hard_drive" {
					continue
				}
				references = append(references, PartitionReference{
					BootOption:          option.Number,
					Description:         option.Description,
					LoaderFamily:        option.LoaderFamily,
					FirmwareEntryActive: option.Active,
					Current:             firmware.BootCurrent == option.Number,
					Next:                firmware.BootNext == option.Number,
					DevicePathInstance:  instance,
					EFIPath:             strings.Join(paths, ""),
					PartitionNumber:     node.PartitionNumber,
					PartitionStartLBA:   node.PartitionStartLBA,
					PartitionSizeLBA:    node.PartitionSizeLBA,
					SignatureType:       node.PartitionSignatureType,
					SignatureSHA256:     node.PartitionSignatureSHA256,
					Status:              ReferenceUnresolvable,
					Matches:             []PartitionMatch{},
				})
			}
		}
	}
	return references
}

func correlateReference(reference *PartitionReference, observations []diskObservation, complete bool) {
	if reference == nil || reference.PartitionNumber == 0 || reference.PartitionSizeLBA == 0 ||
		reference.PartitionStartLBA > ^uint64(0)-reference.PartitionSizeLBA ||
		len(reference.SignatureSHA256) != 64 {
		reference.Status = ReferenceUnresolvable
		return
	}
	if reference.SignatureType != "gpt" && reference.SignatureType != "mbr" {
		reference.Status = ReferenceUnresolvable
		return
	}
	if _, err := hex.DecodeString(reference.SignatureSHA256); err != nil {
		reference.Status = ReferenceUnresolvable
		return
	}
	if isZeroSignatureDigest(reference.SignatureType, reference.SignatureSHA256) {
		reference.Status = ReferenceUnresolvable
		return
	}

	signatureObserved := false
	metadataMismatch := false
	for _, observation := range observations {
		table := observation.inventory.PartitionTable
		if table.Status == diskinventory.PartitionTablePartial {
			complete = false
		}
		if (reference.SignatureType == "gpt" && table.Scheme != diskinventory.PartitionSchemeGPT) ||
			(reference.SignatureType == "mbr" && table.Scheme != diskinventory.PartitionSchemeMBR) {
			continue
		}
		for _, partition := range table.Partitions {
			signatureHash := ""
			if reference.SignatureType == "gpt" {
				signatureHash = gptUniqueGUIDSHA256(partition.UniqueGUID)
			} else {
				signatureHash = table.MBRDiskSignatureSHA256()
			}
			if signatureHash == "" || signatureHash != reference.SignatureSHA256 {
				continue
			}
			signatureObserved = true
			size, ok := inclusivePartitionSize(partition.FirstLBA, partition.LastLBA)
			if !ok || partition.Number != reference.PartitionNumber ||
				partition.FirstLBA != reference.PartitionStartLBA ||
				size != reference.PartitionSizeLBA {
				metadataMismatch = true
				continue
			}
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
	switch len(reference.Matches) {
	case 0:
		switch {
		case metadataMismatch && complete:
			reference.Status = ReferenceMetadataMismatch
		case complete && !signatureObserved:
			reference.Status = ReferenceNotFound
		default:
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

func gptUniqueGUIDSHA256(value string) string {
	if len(value) != 36 || value[8] != '-' || value[13] != '-' || value[18] != '-' || value[23] != '-' {
		return ""
	}
	compact := strings.ReplaceAll(value, "-", "")
	raw, err := hex.DecodeString(compact)
	if err != nil || len(raw) != 16 {
		return ""
	}
	for left, right := 0, 3; left < right; left, right = left+1, right-1 {
		raw[left], raw[right] = raw[right], raw[left]
	}
	raw[4], raw[5] = raw[5], raw[4]
	raw[6], raw[7] = raw[7], raw[6]
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:])
}

func isZeroSignatureDigest(signatureType, digest string) bool {
	var signatureLength int
	switch signatureType {
	case "gpt":
		signatureLength = 16
	case "mbr":
		signatureLength = 4
	default:
		return true
	}
	zeroSignatureDigest := sha256.Sum256(make([]byte, signatureLength))
	return digest == hex.EncodeToString(zeroSignatureDigest[:])
}

func inclusivePartitionSize(first, last uint64) (uint64, bool) {
	if last < first || last-first == ^uint64(0) {
		return 0, false
	}
	return last - first + 1, true
}

func markReferencesUnresolved(references []PartitionReference, status string) {
	for index := range references {
		references[index].Status = status
	}
}

func (report *Report) addFinding(code, message string) {
	for _, existing := range report.Findings {
		if existing.Code == code {
			return
		}
	}
	report.Findings = append(report.Findings, Finding{Code: code, Message: message})
}
