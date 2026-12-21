package diskinventory

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"math"
	"strings"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/bcdinspection"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/efifs"
)

const (
	EFIInspectionAvailable        = "available"
	EFIInspectionPartial          = "partial"
	EFIInspectionUnsupported      = "unsupported"
	EFIInspectionCorrupt          = "corrupt"
	EFIInspectionUnavailable      = "unavailable"
	maxEFIFileSystemArtifactBytes = uint64(128 << 20)
)

var (
	ErrInvalidEFIFileSystemSelection  = errors.New("invalid EFI filesystem partition selection")
	ErrEFIFileSystemPartitionMismatch = errors.New("EFI filesystem partition does not match the selected firmware device path")
	ErrInvalidEFIFileSystemReport     = errors.New("EFI filesystem inspection report violates read-only invariants")
)

type EFIFileSystemSelection struct {
	DiskFingerprint          string `json:"disk_fingerprint"`
	PartitionScheme          string `json:"partition_scheme"`
	PartitionNumber          uint32 `json:"partition_number"`
	PartitionFirstLBA        uint64 `json:"partition_first_lba"`
	PartitionLastLBA         uint64 `json:"partition_last_lba"`
	PartitionSignatureSHA256 string `json:"partition_signature_sha256"`
}

type EFIFileSystemInspection struct {
	Status                string                `json:"status"`
	DiskFingerprint       string                `json:"disk_fingerprint,omitempty"`
	PartitionScheme       string                `json:"partition_scheme,omitempty"`
	PartitionNumber       uint32                `json:"partition_number,omitempty"`
	PartitionFirstLBA     uint64                `json:"partition_first_lba,omitempty"`
	PartitionLastLBA      uint64                `json:"partition_last_lba,omitempty"`
	FilesystemReport      efifs.Report          `json:"filesystem_report"`
	BCDStoreReport        *bcdinspection.Report `json:"bcd_store_report,omitempty"`
	ReadOnlyHandle        bool                  `json:"read_only_handle"`
	ExclusiveAccessProven bool                  `json:"exclusive_access_proven"`
	MutationsApplied      bool                  `json:"mutations_applied"`
	Findings              []Finding             `json:"findings"`
}

// InspectPhysicalPartitionEFIPaths opens only a partition selected by the
// stable physical-disk fingerprint and the exact UEFI partition signature and
// LBA range. Windows supplies the native read-only implementation; platforms
// without that implementation report unsupported.
func InspectPhysicalPartitionEFIPaths(
	ctx context.Context,
	selection EFIFileSystemSelection,
	paths []string,
) EFIFileSystemInspection {
	report := newEFIFileSystemInspection(selection)
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		report.Status = EFIInspectionPartial
		report.addEFIInspectionFinding("efi_partition_inspection_cancelled", "La consulta se canceló antes de abrir el disco.")
		return report
	}
	if !validEFIFileSystemSelection(selection) {
		report.Status = EFIInspectionUnavailable
		report.addEFIInspectionFinding("efi_partition_selection_invalid", "La selección no contiene una huella física y una referencia de partición completas y válidas.")
		return report
	}
	return inspectPhysicalPartitionEFIPathsNative(ctx, selection, paths)
}

func newEFIFileSystemInspection(selection EFIFileSystemSelection) EFIFileSystemInspection {
	report := EFIFileSystemInspection{
		Status: EFIInspectionUnavailable,
		FilesystemReport: efifs.Report{
			SchemaVersion:    efifs.SchemaVersion,
			Status:           efifs.StatusUnavailable,
			PartitionBytes:   0,
			Artifacts:        []efifs.Artifact{},
			Findings:         []efifs.Finding{},
			VolumeMounted:    false,
			FilesExecuted:    false,
			MutationsApplied: false,
			ScopeNote:        "La inspección requiere un disco físico seleccionado por huella estable y una partición EFI correlacionada mediante su firma y rango LBA. No monta el volumen, no ejecuta archivos y no modifica el medio.",
		},
		ReadOnlyHandle:        false,
		ExclusiveAccessProven: false,
		MutationsApplied:      false,
		Findings:              []Finding{},
	}
	if validEFIFileSystemSelection(selection) {
		report.DiskFingerprint = selection.DiskFingerprint
		report.PartitionScheme = selection.PartitionScheme
		report.PartitionNumber = selection.PartitionNumber
		report.PartitionFirstLBA = selection.PartitionFirstLBA
		report.PartitionLastLBA = selection.PartitionLastLBA
	}
	return report
}

func validEFIFileSystemSelection(selection EFIFileSystemSelection) bool {
	if !ValidPhysicalDiskFingerprint(selection.DiskFingerprint) ||
		selection.PartitionNumber == 0 ||
		selection.PartitionLastLBA < selection.PartitionFirstLBA ||
		(selection.PartitionScheme != PartitionSchemeGPT && selection.PartitionScheme != PartitionSchemeMBR) ||
		len(selection.PartitionSignatureSHA256) != sha256.Size*2 ||
		selection.PartitionSignatureSHA256 != strings.ToLower(selection.PartitionSignatureSHA256) {
		return false
	}
	digest := make([]byte, sha256.Size)
	if _, err := hex.Decode(digest, []byte(selection.PartitionSignatureSHA256)); err != nil {
		return false
	}
	signatureSize := 16
	if selection.PartitionScheme == PartitionSchemeMBR {
		signatureSize = 4
	}
	zeroDigest := sha256.Sum256(make([]byte, signatureSize))
	return selection.PartitionSignatureSHA256 != hex.EncodeToString(zeroDigest[:])
}

// matchEFIFileSystemPartition resolves a firmware reference only when scheme,
// partition number, exact inclusive LBA range and signature hash all agree.
func matchEFIFileSystemPartition(
	table PartitionTable,
	logicalSectorSize uint32,
	selection EFIFileSystemSelection,
) (PartitionTableEntry, uint64, uint64, error) {
	if table.Status != PartitionTableValid ||
		(logicalSectorSize != 512 && logicalSectorSize != 4096) ||
		!validEFIFileSystemSelection(selection) {
		return PartitionTableEntry{}, 0, 0, ErrInvalidEFIFileSystemSelection
	}
	var matches []PartitionTableEntry
	for _, partition := range table.Partitions {
		if partition.Number != selection.PartitionNumber ||
			partition.FirstLBA != selection.PartitionFirstLBA ||
			partition.LastLBA != selection.PartitionLastLBA ||
			table.Scheme != selection.PartitionScheme {
			continue
		}
		signature := ""
		switch selection.PartitionScheme {
		case PartitionSchemeGPT:
			signature = gptUniquePartitionGUIDSHA256(partition.UniqueGUID)
		case PartitionSchemeMBR:
			signature = table.MBRDiskSignatureSHA256()
		}
		if signature == selection.PartitionSignatureSHA256 {
			matches = append(matches, partition)
		}
	}
	if len(matches) != 1 {
		return PartitionTableEntry{}, 0, 0, ErrEFIFileSystemPartitionMismatch
	}
	sectorDifference := matches[0].LastLBA - matches[0].FirstLBA
	if sectorDifference == math.MaxUint64 {
		return PartitionTableEntry{}, 0, 0, ErrInvalidPartitionTable
	}
	sectors := sectorDifference + 1
	partitionBytes, ok := checkedPartitionMultiply(sectors, uint64(logicalSectorSize))
	if !ok || partitionBytes == 0 {
		return PartitionTableEntry{}, 0, 0, ErrInvalidPartitionTable
	}
	startOffset, ok := checkedPartitionMultiply(matches[0].FirstLBA, uint64(logicalSectorSize))
	if !ok || startOffset > table.DiskSizeBytes || partitionBytes > table.DiskSizeBytes-startOffset ||
		startOffset > math.MaxInt64 {
		return PartitionTableEntry{}, 0, 0, ErrInvalidPartitionTable
	}
	return matches[0], startOffset, partitionBytes, nil
}

// PartitionSignatureSHA256 computes the same per-partition signature used by
// EFI/NTFS physical inspection. It must be derived from the freshly read table;
// callers must not trust a cached GUID or LBA tuple on its own.
func PartitionSignatureSHA256(table PartitionTable, partition PartitionTableEntry) (string, error) {
	if table.Status != PartitionTableValid || partition.Number == 0 ||
		partition.LastLBA < partition.FirstLBA {
		return "", ErrInvalidPartitionTable
	}
	found := false
	for _, candidate := range table.Partitions {
		if candidate.Number == partition.Number && candidate.FirstLBA == partition.FirstLBA &&
			candidate.LastLBA == partition.LastLBA && candidate.UniqueGUID == partition.UniqueGUID {
			found = true
			break
		}
	}
	if !found {
		return "", ErrInvalidPartitionTable
	}
	switch table.Scheme {
	case PartitionSchemeGPT:
		signature := gptUniquePartitionGUIDSHA256(partition.UniqueGUID)
		if signature == "" {
			return "", ErrInvalidPartitionTable
		}
		return signature, nil
	case PartitionSchemeMBR:
		signature := table.MBRDiskSignatureSHA256()
		if len(signature) != 64 {
			return "", ErrInvalidPartitionTable
		}
		return signature, nil
	default:
		return "", ErrUnsupportedPartitionTable
	}
}

func gptUniquePartitionGUIDSHA256(value string) string {
	if len(value) != 36 || value[8] != '-' || value[13] != '-' || value[18] != '-' || value[23] != '-' {
		return ""
	}
	raw, err := hex.DecodeString(strings.ReplaceAll(value, "-", ""))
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

func checkedPartitionMultiply(left, right uint64) (uint64, bool) {
	if left != 0 && right > math.MaxUint64/left {
		return 0, false
	}
	return left * right, true
}

type boundedPartitionReaderAt struct {
	source io.ReaderAt
	start  uint64
	length uint64
}

func (reader boundedPartitionReaderAt) ReadAt(buffer []byte, offset int64) (int, error) {
	if reader.source == nil || offset < 0 || uint64(offset) > reader.length ||
		uint64(len(buffer)) > reader.length-uint64(offset) ||
		uint64(offset) > math.MaxUint64-reader.start {
		return 0, io.ErrUnexpectedEOF
	}
	if len(buffer) == 0 {
		return 0, nil
	}
	absolute := reader.start + uint64(offset)
	if absolute > math.MaxInt64 {
		return 0, io.ErrUnexpectedEOF
	}
	return reader.source.ReadAt(buffer, int64(absolute))
}

func (report *EFIFileSystemInspection) addEFIInspectionFinding(code, message string) {
	if report == nil || len(report.Findings) >= 64 {
		return
	}
	for _, existing := range report.Findings {
		if existing.Code == code {
			return
		}
	}
	report.Findings = append(report.Findings, Finding{
		Code:     code,
		Severity: "blocker",
		Message:  message,
	})
}

func downgradeEFIInspection(report *EFIFileSystemInspection, code, message string) {
	if report == nil {
		return
	}
	report.Status = EFIInspectionPartial
	report.MutationsApplied = false
	report.addEFIInspectionFinding(code, message)
	if report.BCDStoreReport != nil {
		bcdinspection.Downgrade(report.BCDStoreReport, "bcd_store_source_revalidation_failed", "La fuente física no pudo revalidarse después de leer el BCD; el estado estructural queda parcial.")
	}
	for index := range report.FilesystemReport.Artifacts {
		switch report.FilesystemReport.Artifacts[index].Status {
		case efifs.ArtifactPresent:
			report.FilesystemReport.Artifacts[index].Status = efifs.ArtifactPresentObservedIncomplete
		case efifs.ArtifactNotFound:
			report.FilesystemReport.Artifacts[index].Status = efifs.ArtifactNotFoundIncomplete
		case efifs.ArtifactCorrupt:
			report.FilesystemReport.Artifacts[index].Status = efifs.ArtifactUnresolvable
		}
	}
	report.FilesystemReport.Status = efifs.StatusPartial
	const filesystemFindingCode = "efi_partition_post_read_revalidation_failed"
	hasFilesystemFinding := false
	for _, finding := range report.FilesystemReport.Findings {
		if finding.Code == filesystemFindingCode {
			hasFilesystemFinding = true
			break
		}
	}
	if !hasFilesystemFinding && len(report.FilesystemReport.Findings) < 64 {
		report.FilesystemReport.Findings = append(report.FilesystemReport.Findings, efifs.Finding{
			Code:    filesystemFindingCode,
			Message: message,
		})
	}
}

// ValidateEFIFileSystemInspectionReport checks the bounded fields and
// no-side-effect invariants before a typed report crosses a UI boundary.
// The JSON Schema remains the portable, strict contract for serialized files.
func ValidateEFIFileSystemInspectionReport(report EFIFileSystemInspection) error {
	switch report.Status {
	case EFIInspectionAvailable, EFIInspectionPartial, EFIInspectionUnsupported, EFIInspectionCorrupt, EFIInspectionUnavailable:
	default:
		return ErrInvalidEFIFileSystemReport
	}
	if report.BCDStoreReport != nil && bcdinspection.ValidateReport(*report.BCDStoreReport) != nil {
		return ErrInvalidEFIFileSystemReport
	}
	if report.ExclusiveAccessProven || report.MutationsApplied ||
		report.FilesystemReport.VolumeMounted ||
		report.FilesystemReport.FilesExecuted ||
		report.FilesystemReport.MutationsApplied ||
		len(report.Findings) > 64 ||
		len(report.FilesystemReport.Findings) > 64 ||
		len(report.FilesystemReport.Artifacts) > 256 ||
		report.FilesystemReport.SchemaVersion != efifs.SchemaVersion ||
		report.FilesystemReport.ScopeNote == "" {
		return ErrInvalidEFIFileSystemReport
	}
	if report.DiskFingerprint != "" {
		if !ValidPhysicalDiskFingerprint(report.DiskFingerprint) ||
			(report.PartitionScheme != PartitionSchemeGPT && report.PartitionScheme != PartitionSchemeMBR) ||
			report.PartitionNumber == 0 ||
			report.PartitionLastLBA < report.PartitionFirstLBA {
			return ErrInvalidEFIFileSystemReport
		}
	} else if report.PartitionScheme != "" ||
		report.PartitionNumber != 0 ||
		report.PartitionFirstLBA != 0 ||
		report.PartitionLastLBA != 0 {
		return ErrInvalidEFIFileSystemReport
	}
	switch report.FilesystemReport.Status {
	case efifs.StatusAvailable, efifs.StatusPartial, efifs.StatusUnsupported, efifs.StatusCorrupt, efifs.StatusUnavailable:
	default:
		return ErrInvalidEFIFileSystemReport
	}
	if report.FilesystemReport.FATType != "" &&
		report.FilesystemReport.FATType != efifs.FAT16 &&
		report.FilesystemReport.FATType != efifs.FAT32 {
		return ErrInvalidEFIFileSystemReport
	}
	if report.FilesystemReport.Status == efifs.StatusAvailable && !report.ReadOnlyHandle {
		return ErrInvalidEFIFileSystemReport
	}
	for _, finding := range report.Findings {
		if finding.Code == "" || finding.Message == "" || len(finding.Message) > 512 {
			return ErrInvalidEFIFileSystemReport
		}
		switch finding.Severity {
		case "info", "warning", "blocker", "critical":
		default:
			return ErrInvalidEFIFileSystemReport
		}
	}
	for _, finding := range report.FilesystemReport.Findings {
		if finding.Code == "" || finding.Message == "" || len(finding.Message) > 512 {
			return ErrInvalidEFIFileSystemReport
		}
	}
	for _, artifact := range report.FilesystemReport.Artifacts {
		if artifact.Path == "" || len(artifact.Path) > 1024 ||
			uint64(artifact.SizeBytes) > maxEFIFileSystemArtifactBytes {
			return ErrInvalidEFIFileSystemReport
		}
		switch artifact.Role {
		case "windows_boot_manager_candidate", "windows_bcd_store_candidate",
			"linux_grub_or_shim_candidate", "systemd_boot_candidate",
			"uefi_fallback_candidate", "efi_file_candidate":
		default:
			return ErrInvalidEFIFileSystemReport
		}
		switch artifact.Status {
		case efifs.ArtifactPresent, efifs.ArtifactPresentObservedIncomplete,
			efifs.ArtifactNotFound, efifs.ArtifactNotFoundIncomplete,
			efifs.ArtifactAmbiguous, efifs.ArtifactUnresolvable,
			efifs.ArtifactCorrupt, efifs.ArtifactUnsupported:
		default:
			return ErrInvalidEFIFileSystemReport
		}
	}
	return nil
}
