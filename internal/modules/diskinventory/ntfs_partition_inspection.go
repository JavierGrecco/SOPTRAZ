package diskinventory

import (
	"context"
	"errors"
	"io"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/ntfsread"
)

const (
	NTFSInspectionAvailable   = "available"
	NTFSInspectionPartial     = "partial"
	NTFSInspectionUnsupported = "unsupported"
	NTFSInspectionCorrupt     = "corrupt"
	NTFSInspectionUnavailable = "unavailable"
)

var ErrInvalidNTFSInspectionReport = errors.New("NTFS physical inspection report violates read-only invariants")

type NTFSPartitionSelection struct {
	DiskFingerprint          string `json:"disk_fingerprint"`
	PartitionScheme          string `json:"partition_scheme"`
	PartitionNumber          uint32 `json:"partition_number"`
	PartitionFirstLBA        uint64 `json:"partition_first_lba"`
	PartitionLastLBA         uint64 `json:"partition_last_lba"`
	PartitionSignatureSHA256 string `json:"partition_signature_sha256"`
}

type NTFSPartitionInspection struct {
	Status                 string                    `json:"status"`
	DiskFingerprint        string                    `json:"disk_fingerprint,omitempty"`
	PartitionScheme        string                    `json:"partition_scheme,omitempty"`
	PartitionNumber        uint32                    `json:"partition_number,omitempty"`
	PartitionFirstLBA      uint64                    `json:"partition_first_lba,omitempty"`
	PartitionLastLBA       uint64                    `json:"partition_last_lba,omitempty"`
	ScanReport             ntfsread.ScanReport       `json:"scan_report"`
	IndexScanReport        *ntfsread.IndexScanReport `json:"index_scan_report,omitempty"`
	ReadOnlyHandle         bool                      `json:"read_only_handle"`
	ExclusiveAccessProven  bool                      `json:"exclusive_access_proven"`
	MutationsApplied       bool                      `json:"mutations_applied"`
	PhysicalReadOnlyProven bool                      `json:"physical_read_only_proven"`
	Findings               []Finding                 `json:"findings"`
}

type NTFSInspectionEmitter func(ntfsread.Entry) error
type NTFSIndexInspectionEmitter func(ntfsread.DirectoryIndexEvidence) error

type NTFSStreamCopyReport struct {
	Status                 string                `json:"status"`
	DiskFingerprint        string                `json:"disk_fingerprint,omitempty"`
	PartitionScheme        string                `json:"partition_scheme,omitempty"`
	PartitionNumber        uint32                `json:"partition_number,omitempty"`
	PartitionFirstLBA      uint64                `json:"partition_first_lba,omitempty"`
	PartitionLastLBA       uint64                `json:"partition_last_lba,omitempty"`
	Identity               ntfsread.FileIdentity `json:"identity"`
	StreamName             string                `json:"stream_name"`
	BytesCopied            uint64                `json:"bytes_copied"`
	SHA256                 string                `json:"sha256,omitempty"`
	ReadOnlyHandle         bool                  `json:"read_only_handle"`
	ExclusiveAccessProven  bool                  `json:"exclusive_access_proven"`
	MutationsApplied       bool                  `json:"mutations_applied"`
	PhysicalReadOnlyProven bool                  `json:"physical_read_only_proven"`
	Findings               []Finding             `json:"findings"`
}

// CopyPhysicalPartitionNTFSStream exports one MFT stream from a uniquely
// selected physical NTFS partition. The native provider revalidates the same
// disk identity and partition table after the copy; callers must discard the
// destination unless Status is available.
func CopyPhysicalPartitionNTFSStream(
	ctx context.Context,
	selection NTFSPartitionSelection,
	identity ntfsread.FileIdentity,
	streamName string,
	destination io.Writer,
	maximumBytes uint64,
) (NTFSStreamCopyReport, error) {
	report := newNTFSStreamCopyReport(selection, identity, streamName)
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		report.Status = NTFSInspectionPartial
		report.addFinding("ntfs_copy_cancelled", "La copia se canceló antes de abrir el disco físico.")
		return report, err
	}
	if !validNTFSPartitionSelection(selection) {
		report.Status = NTFSInspectionUnavailable
		report.addFinding("ntfs_copy_selection_invalid", "La selección no contiene una huella física y referencia de partición válidas.")
		return report, ErrInvalidEFIFileSystemSelection
	}
	if destination == nil || maximumBytes == 0 {
		report.Status = NTFSInspectionUnavailable
		report.addFinding("ntfs_copy_arguments_invalid", "Se requiere un destino de salida y un límite de bytes mayor que cero.")
		return report, errors.New("NTFS physical copy requires destination and maximumBytes")
	}
	return copyPhysicalPartitionNTFSStreamNative(
		ctx, selection, identity, streamName, destination, maximumBytes,
	)
}

func newNTFSStreamCopyReport(
	selection NTFSPartitionSelection,
	identity ntfsread.FileIdentity,
	streamName string,
) NTFSStreamCopyReport {
	report := NTFSStreamCopyReport{
		Status:                 NTFSInspectionUnavailable,
		Identity:               identity,
		StreamName:             streamName,
		ReadOnlyHandle:         false,
		ExclusiveAccessProven:  false,
		MutationsApplied:       false,
		PhysicalReadOnlyProven: false,
		Findings:               []Finding{},
	}
	if validNTFSPartitionSelection(selection) {
		report.DiskFingerprint = selection.DiskFingerprint
		report.PartitionScheme = selection.PartitionScheme
		report.PartitionNumber = selection.PartitionNumber
		report.PartitionFirstLBA = selection.PartitionFirstLBA
		report.PartitionLastLBA = selection.PartitionLastLBA
	}
	return report
}

func (report *NTFSStreamCopyReport) addFinding(code, message string) {
	if report == nil || len(report.Findings) >= 64 {
		return
	}
	for _, finding := range report.Findings {
		if finding.Code == code {
			return
		}
	}
	report.Findings = append(report.Findings, Finding{Code: code, Severity: "blocker", Message: message})
}

func downgradeNTFSStreamCopy(report *NTFSStreamCopyReport, code, message string) {
	if report == nil {
		return
	}
	report.Status = NTFSInspectionPartial
	report.addFinding(code, message)
}

func ValidateNTFSStreamCopyReport(report NTFSStreamCopyReport) error {
	switch report.Status {
	case NTFSInspectionAvailable, NTFSInspectionPartial, NTFSInspectionUnsupported, NTFSInspectionCorrupt, NTFSInspectionUnavailable:
	default:
		return ErrInvalidNTFSInspectionReport
	}
	if report.MutationsApplied || report.ExclusiveAccessProven ||
		report.PhysicalReadOnlyProven ||
		len(report.Findings) > 64 {
		return ErrInvalidNTFSInspectionReport
	}
	if report.DiskFingerprint != "" {
		if !ValidPhysicalDiskFingerprint(report.DiskFingerprint) ||
			(report.PartitionScheme != PartitionSchemeGPT && report.PartitionScheme != PartitionSchemeMBR) ||
			report.PartitionNumber == 0 ||
			report.PartitionLastLBA < report.PartitionFirstLBA {
			return ErrInvalidNTFSInspectionReport
		}
	} else if report.PartitionScheme != "" || report.PartitionNumber != 0 ||
		report.PartitionFirstLBA != 0 || report.PartitionLastLBA != 0 {
		return ErrInvalidNTFSInspectionReport
	}
	if report.Status == NTFSInspectionAvailable && (!report.ReadOnlyHandle || len(report.SHA256) != 64) {
		return ErrInvalidNTFSInspectionReport
	}
	for _, finding := range report.Findings {
		if finding.Code == "" || finding.Message == "" || len(finding.Message) > 512 {
			return ErrInvalidNTFSInspectionReport
		}
	}
	return nil
}

// InspectPhysicalPartitionNTFS opens only an explicitly selected physical
// partition whose stable disk identity, partition signature and exact LBA
// range match the current Windows inventory. The native provider revalidates
// the same handle after the MFT scan; non-Windows providers fail closed.
func InspectPhysicalPartitionNTFS(
	ctx context.Context,
	selection NTFSPartitionSelection,
	options ntfsread.ScanOptions,
	emit NTFSInspectionEmitter,
	indexEmit ...NTFSIndexInspectionEmitter,
) (NTFSPartitionInspection, error) {
	report := newNTFSPartitionInspection(selection)
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		report.Status = NTFSInspectionPartial
		report.addNTFSInspectionFinding("ntfs_partition_inspection_cancelled", "La consulta se canceló antes de abrir el disco físico.")
		return report, err
	}
	if !validNTFSPartitionSelection(selection) {
		report.Status = NTFSInspectionUnavailable
		report.addNTFSInspectionFinding("ntfs_partition_selection_invalid", "La selección no contiene una huella física y referencia exacta de partición válidas.")
		return report, ErrInvalidEFIFileSystemSelection
	}
	if emit == nil {
		report.Status = NTFSInspectionUnavailable
		report.addNTFSInspectionFinding("ntfs_partition_scan_emitter_missing", "No se proporcionó un destino para los registros MFT.")
		return report, errors.New("NTFS scan emitter is nil")
	}
	if options.IncludeIndexes && (len(indexEmit) != 1 || indexEmit[0] == nil) {
		report.Status = NTFSInspectionUnavailable
		report.addNTFSInspectionFinding("ntfs_partition_index_emitter_missing", "La segunda pasada $I30 requiere un destino independiente para no mezclar evidencias de directorio con registros MFT.")
		return report, errors.New("NTFS index scan emitter is required when IncludeIndexes is enabled")
	}
	if !options.IncludeIndexes && len(indexEmit) > 1 {
		return report, errors.New("at most one NTFS index emitter is accepted")
	}
	var indexCallback NTFSIndexInspectionEmitter
	if len(indexEmit) == 1 {
		indexCallback = indexEmit[0]
	}
	return inspectPhysicalPartitionNTFSNative(ctx, selection, options, emit, indexCallback)
}

func ValidNTFSPartitionSelection(selection NTFSPartitionSelection) bool {
	return validNTFSPartitionSelection(selection)
}

func validNTFSPartitionSelection(selection NTFSPartitionSelection) bool {
	return validEFIFileSystemSelection(EFIFileSystemSelection{
		DiskFingerprint:          selection.DiskFingerprint,
		PartitionScheme:          selection.PartitionScheme,
		PartitionNumber:          selection.PartitionNumber,
		PartitionFirstLBA:        selection.PartitionFirstLBA,
		PartitionLastLBA:         selection.PartitionLastLBA,
		PartitionSignatureSHA256: selection.PartitionSignatureSHA256,
	})
}

func newNTFSPartitionInspection(selection NTFSPartitionSelection) NTFSPartitionInspection {
	report := NTFSPartitionInspection{
		Status: NTFSInspectionUnavailable,
		ScanReport: ntfsread.ScanReport{
			SchemaVersion:          ntfsread.SchemaVersion,
			Status:                 ntfsread.StatusUnavailable,
			Filesystem:             "NTFS",
			ChangeJournalStatus:    "unknown",
			Warnings:               []ntfsread.Finding{},
			LibraryReadOnly:        true,
			DiskWritesEnabled:      false,
			PhysicalReadOnlyProven: false,
			ScopeNote:              "La inspección requiere un disco seleccionado por huella estable y una partición correlacionada por firma y rango LBA exactos. Se usa un handle físico GENERIC_READ y un lector acotado al rango. La biblioteca no escribe; la compartición del handle no demuestra exclusividad ni impide escrituras externas.",
		},
		ReadOnlyHandle:         false,
		ExclusiveAccessProven:  false,
		MutationsApplied:       false,
		PhysicalReadOnlyProven: false,
		Findings:               []Finding{},
	}
	if validNTFSPartitionSelection(selection) {
		report.DiskFingerprint = selection.DiskFingerprint
		report.PartitionScheme = selection.PartitionScheme
		report.PartitionNumber = selection.PartitionNumber
		report.PartitionFirstLBA = selection.PartitionFirstLBA
		report.PartitionLastLBA = selection.PartitionLastLBA
	}
	return report
}

func (report *NTFSPartitionInspection) addNTFSInspectionFinding(code, message string) {
	if report == nil || len(report.Findings) >= 64 {
		return
	}
	for _, existing := range report.Findings {
		if existing.Code == code {
			return
		}
	}
	report.Findings = append(report.Findings, Finding{Code: code, Severity: "blocker", Message: message})
}

func downgradeNTFSPartitionInspection(
	report *NTFSPartitionInspection,
	code, message string,
) {
	if report == nil {
		return
	}
	report.Status = NTFSInspectionPartial
	report.MutationsApplied = false
	report.addNTFSInspectionFinding(code, message)
	report.ScanReport.Status = ntfsread.StatusPartial
	report.ScanReport.PhysicalReadOnlyProven = false
	report.ScanReport.Warnings = appendBoundedNTFSWarning(report.ScanReport.Warnings,
		"ntfs_partition_post_read_revalidation_failed",
		"La identidad, geometría o tabla del disco no pudo revalidarse en el mismo handle después del inventario MFT; el resultado queda parcial.")
}

func appendBoundedNTFSWarning(warnings []ntfsread.Finding, code, message string) []ntfsread.Finding {
	for _, warning := range warnings {
		if warning.Code == code {
			return warnings
		}
	}
	if len(warnings) >= 32 {
		return warnings
	}
	return append(warnings, ntfsread.Finding{Code: code, Message: message})
}

func mapNTFSInspectionStatus(status string) string {
	switch status {
	case ntfsread.StatusAvailable:
		return NTFSInspectionAvailable
	case ntfsread.StatusPartial:
		return NTFSInspectionPartial
	case ntfsread.StatusUnsupported:
		return NTFSInspectionUnsupported
	case ntfsread.StatusCorrupt:
		return NTFSInspectionCorrupt
	default:
		return NTFSInspectionUnavailable
	}
}

// ValidateNTFSPartitionInspectionReport enforces output bounds and the
// no-mutation contract before reports cross the CLI/Desktop boundary.
func ValidateNTFSPartitionInspectionReport(report NTFSPartitionInspection) error {
	switch report.Status {
	case NTFSInspectionAvailable, NTFSInspectionPartial, NTFSInspectionUnsupported, NTFSInspectionCorrupt, NTFSInspectionUnavailable:
	default:
		return ErrInvalidNTFSInspectionReport
	}
	if report.MutationsApplied || report.ExclusiveAccessProven ||
		len(report.Findings) > 64 || report.ScanReport.SchemaVersion != ntfsread.SchemaVersion ||
		report.ScanReport.Filesystem != "NTFS" || report.ScanReport.DiskWritesEnabled ||
		!report.ScanReport.LibraryReadOnly || report.ScanReport.PhysicalReadOnlyProven ||
		len(report.ScanReport.Warnings) > 32 {
		return ErrInvalidNTFSInspectionReport
	}
	if report.DiskFingerprint != "" {
		if !ValidPhysicalDiskFingerprint(report.DiskFingerprint) ||
			(report.PartitionScheme != PartitionSchemeGPT && report.PartitionScheme != PartitionSchemeMBR) ||
			report.PartitionNumber == 0 ||
			report.PartitionLastLBA < report.PartitionFirstLBA {
			return ErrInvalidNTFSInspectionReport
		}
	} else if report.PartitionScheme != "" || report.PartitionNumber != 0 ||
		report.PartitionFirstLBA != 0 || report.PartitionLastLBA != 0 {
		return ErrInvalidNTFSInspectionReport
	}
	for _, finding := range report.Findings {
		if finding.Code == "" || finding.Message == "" || len(finding.Message) > 512 {
			return ErrInvalidNTFSInspectionReport
		}
	}
	scan := report.ScanReport
	if scan.EntriesParsed > scan.EntriesVisited ||
		scan.MFTRecordsUnparsed != scan.EntriesVisited-scan.EntriesParsed ||
		scan.EntriesVisited > scan.MFTRecordsAdvertised ||
		scan.EntriesVisited > scan.MFTRecordsAddressable ||
		scan.MFTRecordsUnreported > scan.MFTRecordsAdvertised-scan.EntriesVisited ||
		(scan.MaxEntries > 0 && scan.EntriesVisited > scan.MaxEntries) ||
		scan.MaxEntries > ntfsread.HardMaxEntries {
		return ErrInvalidNTFSInspectionReport
	}
	if scan.Status == ntfsread.StatusAvailable &&
		(!scan.MFTDataRunsValid ||
			scan.EntriesVisited != scan.MFTRecordsAdvertised ||
			scan.MFTRecordsUnreported != 0 ||
			scan.ErrorsObserved != 0 ||
			scan.MFTRecordsAddressable < scan.MFTRecordsAdvertised) {
		return ErrInvalidNTFSInspectionReport
	}
	if report.Status == NTFSInspectionAvailable &&
		(!report.ReadOnlyHandle || scan.Status != ntfsread.StatusAvailable ||
			(report.IndexScanReport != nil && report.IndexScanReport.Status != ntfsread.StatusAvailable)) {
		return ErrInvalidNTFSInspectionReport
	}
	if index := report.IndexScanReport; index != nil {
		if index.Filesystem != "NTFS" || !index.LibraryReadOnly || index.DiskWritesEnabled ||
			index.PhysicalReadOnlyProven || len(index.Warnings) > 32 ||
			index.IndexEntriesEmitted > index.IndexEntriesVisited ||
			index.MFTRecordsVisited > index.MFTRecordsAdvertised ||
			index.MFTRecordsUnparsed > index.MFTRecordsVisited {
			return ErrInvalidNTFSInspectionReport
		}
		switch index.Status {
		case ntfsread.StatusAvailable, ntfsread.StatusPartial, ntfsread.StatusUnsupported, ntfsread.StatusCorrupt, ntfsread.StatusUnavailable:
		default:
			return ErrInvalidNTFSInspectionReport
		}
	}
	if report.ScanReport.Status != ntfsread.StatusAvailable &&
		report.ScanReport.Status != ntfsread.StatusPartial &&
		report.ScanReport.Status != ntfsread.StatusUnsupported &&
		report.ScanReport.Status != ntfsread.StatusCorrupt &&
		report.ScanReport.Status != ntfsread.StatusUnavailable {
		return ErrInvalidNTFSInspectionReport
	}
	return nil
}
