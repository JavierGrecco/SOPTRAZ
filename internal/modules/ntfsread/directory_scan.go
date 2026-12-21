package ntfsread

import (
	"context"
	"errors"
	"fmt"
	"path"
	"time"

	libntfs "github.com/aoiflux/libntfs"
)

const (
	DefaultDirectoryPageLimit = uint32(100)
	MaxDirectoryPageLimit     = uint32(200)
	DefaultDirectoryMaxVisited = uint64(50_000)
	HardDirectoryMaxVisited    = uint64(100_000)
	MaxDirectoryOffset         = uint64(50_000)
)

var (
	ErrDirectoryIdentityInvalid = errors.New("NTFS directory identity is not an active directory")
	ErrDirectoryOptionsInvalid  = errors.New("NTFS directory page options are invalid")
	ErrDirectoryPageLimit       = errors.New("NTFS directory page is complete")
	ErrDirectoryVisitLimit      = errors.New("NTFS directory visit limit reached")
)

// DirectoryScanOptions selects one bounded page from the active $I30 index
// of a single MFT directory. Offset counts validated live child references,
// not raw index slots. Each request starts from the index root; clients should
// keep offsets bounded and use the returned NextOffset.
type DirectoryScanOptions struct {
	Offset     uint64
	Limit      uint32
	MaxVisited uint64
}

// DirectoryScanReport describes only the requested page. HasMore indicates
// that at least one additional active child was observed after the page.
// It deliberately does not claim a total directory item count.
type DirectoryScanReport struct {
	SchemaVersion             string       `json:"schema_version"`
	GeneratedAt               time.Time    `json:"generated_at"`
	Status                    string       `json:"status"`
	Directory                 FileIdentity `json:"directory"`
	DirectoryPath             string       `json:"directory_path"`
	Offset                    uint64       `json:"offset"`
	NextOffset                uint64       `json:"next_offset"`
	Limit                     uint32       `json:"limit"`
	IndexEntriesVisited       uint64       `json:"index_entries_visited"`
	EntriesSkippedUnavailable uint64       `json:"entries_skipped_unavailable"`
	EntriesSkippedInactive    uint64       `json:"entries_skipped_inactive"`
	SequenceMismatches        uint64       `json:"sequence_mismatches"`
	ParentMismatches          uint64       `json:"parent_mismatches"`
	EntriesEmitted            uint64       `json:"entries_emitted"`
	HasMore                   bool         `json:"has_more"`
	VisitLimitReached         bool         `json:"visit_limit_reached"`
	LibraryReadOnly           bool         `json:"library_read_only"`
	DiskWritesEnabled         bool         `json:"disk_writes_enabled"`
	PhysicalReadOnlyProven    bool         `json:"physical_read_only_proven"`
	Warnings                  []Finding    `json:"warnings"`
	ScopeNote                 string       `json:"scope_note"`
}

// ScanDirectory reads one active directory index without scanning the full
// MFT. Only $I30 entries whose parent record and sequence match the requested
// directory and whose target MFT record is active with the same sequence are
// exposed as children. It never follows reparse points or reads file content.
func (reader *Reader) ScanDirectory(
	ctx context.Context,
	directoryIdentity FileIdentity,
	options DirectoryScanOptions,
	emit func(Entry) error,
) (DirectoryScanReport, error) {
	report := DirectoryScanReport{
		SchemaVersion:          "1.0.0",
		GeneratedAt:            time.Now().UTC().Round(0),
		Status:                 StatusUnavailable,
		Directory:              directoryIdentity,
		LibraryReadOnly:        true,
		DiskWritesEnabled:      false,
		PhysicalReadOnlyProven: false,
		Warnings:               []Finding{},
		ScopeNote:              "Consulta paginada del árbol $I30 activo de una carpeta NTFS. Cada hijo se contrasta con el número y la secuencia actuales de MFT y con la referencia/secuencia del padre. No recorre todo el MFT, no consulta nombres residuales y no sigue reparse points. El contenido de archivos no se lee ni se modifica; la vista no es un snapshot atómico.",
	}
	if emit == nil {
		report.addFinding("ntfs_directory_callback_missing", "No se proporcionó un destino para los elementos del directorio.")
		return report, errors.New("NTFS directory callback is nil")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		report.Status = StatusPartial
		report.addFinding("ntfs_directory_cancelled", "La consulta del directorio se canceló antes de comenzar.")
		return report, err
	}

	limit := options.Limit
	if limit == 0 {
		limit = DefaultDirectoryPageLimit
	}
	maxVisited := options.MaxVisited
	if maxVisited == 0 {
		maxVisited = DefaultDirectoryMaxVisited
	}
	if directoryIdentity.RecordNumber == 0 || directoryIdentity.SequenceNumber == 0 ||
		options.Offset > MaxDirectoryOffset || limit > MaxDirectoryPageLimit ||
		maxVisited == 0 || maxVisited > HardDirectoryMaxVisited {
		report.Status = StatusUnsupported
		report.addFinding("ntfs_directory_options_invalid", "La identidad, el desplazamiento o los límites de consulta superan el contrato admitido.")
		return report, ErrDirectoryOptionsInvalid
	}
	report.Offset, report.NextOffset, report.Limit = options.Offset, options.Offset, limit

	reader.mu.RLock()
	defer reader.mu.RUnlock()
	if reader.closed || reader.volume == nil {
		report.addFinding("ntfs_reader_closed", "El lector NTFS ya está cerrado.")
		return report, ErrReaderClosed
	}
	if err := reader.volume.MFTDataRunsError(); err != nil {
		report.Status = StatusPartial
		report.addFinding("ntfs_mft_data_runs_invalid", "La lista de clusters de $MFT no es confiable; no se consultó el directorio.")
		return report, nil
	}
	mftEntry, err := reader.volume.GetMFTEntry(directoryIdentity.RecordNumber)
	if err != nil || mftEntry == nil || !mftEntry.IsInUse() ||
		!mftEntry.IsDirectory() || mftEntry.SequenceNum != directoryIdentity.SequenceNumber {
		report.Status = StatusUnavailable
		report.addFinding("ntfs_directory_identity_invalid", "La carpeta seleccionada ya no coincide con una entrada MFT activa y con la misma secuencia.")
		return report, ErrDirectoryIdentityInvalid
	}
	directory, err := reader.volume.Open(directoryIdentity.RecordNumber)
	if err != nil || directory == nil || !directory.IsDirectory() ||
		directory.SequenceNumber() != directoryIdentity.SequenceNumber {
		report.addFinding("ntfs_directory_open_failed", "No se pudo abrir la misma identidad MFT como directorio NTFS.")
		if err != nil {
			return report, fmt.Errorf("open selected NTFS directory: %w", err)
		}
		return report, ErrDirectoryIdentityInvalid
	}
	report.DirectoryPath = reader.indexDirectoryPath(directoryIdentity.RecordNumber, mftEntry)

	var eligible uint64
	var callbackErr error
	var stopErr error
	seen := make(map[string]struct{})
	walkErr := directory.WalkIndex("$I30", func(indexEntry libntfs.IndexEntry, _ int, _ int64) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if report.IndexEntriesVisited >= maxVisited {
			report.VisitLimitReached = true
			return ErrDirectoryVisitLimit
		}
		report.IndexEntriesVisited++
		fileName := indexEntry.FileName
		if fileName == nil || fileName.Name == "" || fileName.Name == "." || fileName.Name == ".." {
			return nil
		}
		if fileName.ParentDirectory != directoryIdentity.RecordNumber ||
			fileName.ParentSeqNum != directoryIdentity.SequenceNumber {
			report.ParentMismatches++
			return nil
		}
		key := fmt.Sprintf("%d:%d:%s", indexEntry.FileReference, indexEntry.SequenceNum, fileName.Name)
		if _, duplicate := seen[key]; duplicate {
			return nil
		}
		seen[key] = struct{}{}

		target, targetErr := reader.volume.GetMFTEntry(indexEntry.FileReference)
		if targetErr != nil || target == nil {
			report.EntriesSkippedUnavailable++
			return nil
		}
		if !target.IsInUse() {
			report.EntriesSkippedInactive++
			return nil
		}
		if target.SequenceNum != indexEntry.SequenceNum {
			report.SequenceMismatches++
			return nil
		}
		if eligible < options.Offset {
			eligible++
			return nil
		}
		if report.EntriesEmitted >= uint64(limit) {
			report.HasMore = true
			return ErrDirectoryPageLimit
		}

		item, include, itemErr := reader.buildEntry(
			indexEntry.FileReference,
			target,
			ScanOptions{IncludeStreams: false, IncludeDeleted: false},
		)
		if itemErr != nil {
			callbackErr = itemErr
			return itemErr
		}
		if !include || item.Deleted || item.Identity.SequenceNumber != indexEntry.SequenceNum {
			report.EntriesSkippedUnavailable++
			return nil
		}
		item.Name = fileName.Name
		item.ParentReference = fileName.ParentDirectory
		item.ParentSequence = fileName.ParentSeqNum
		item.Path = path.Join(report.DirectoryPath, fileName.Name)
		item.PathStatus = "directory_index_active_match"
		if err := emit(item); err != nil {
			callbackErr = err
			return err
		}
		report.EntriesEmitted++
		eligible++
		return nil
	})
	if callbackErr != nil {
		report.Status = StatusPartial
		report.NextOffset = options.Offset + report.EntriesEmitted
		report.addFinding("ntfs_directory_output_failed", "El destino rechazó una entrada; la página se interrumpió y queda parcial.")
		return report, fmt.Errorf("emit NTFS directory entry: %w", callbackErr)
	}
	if err := ctx.Err(); err != nil {
		report.Status = StatusPartial
		report.NextOffset = options.Offset + report.EntriesEmitted
		report.addFinding("ntfs_directory_cancelled", "La consulta del directorio se canceló; solo se conservan las entradas emitidas y revalidadas.")
		return report, err
	}
	if errors.Is(walkErr, ErrDirectoryPageLimit) {
		walkErr = nil
	}
	if errors.Is(walkErr, ErrDirectoryVisitLimit) {
		report.Status = StatusPartial
		report.NextOffset = options.Offset + report.EntriesEmitted
		report.addFinding("ntfs_directory_visit_limit", "Se alcanzó el presupuesto de entradas $I30 visitadas antes de completar esta página. La página puede continuar incompleta.")
		return report, nil
	}
	if walkErr != nil {
		report.Status = StatusPartial
		report.NextOffset = options.Offset + report.EntriesEmitted
		report.addFinding("ntfs_directory_index_partial", "El árbol $I30 estaba ausente, dañado o parcialmente ilegible; se conservan las entradas verificadas.")
		return report, nil
	}
	report.NextOffset = options.Offset + report.EntriesEmitted
	report.Status = StatusAvailable
	if report.ParentMismatches > 0 || report.SequenceMismatches > 0 || report.EntriesSkippedUnavailable > 0 {
		report.addFinding("ntfs_directory_stale_index_entries", "Se omitieron referencias $I30 cuyo padre, secuencia o registro MFT no coincide con el estado actual.")
	}
	return report, nil
}

func (report *DirectoryScanReport) addFinding(code, message string) {
	if report == nil || code == "" {
		return
	}
	for _, finding := range report.Warnings {
		if finding.Code == code {
			return
		}
	}
	if len(report.Warnings) < 16 {
		report.Warnings = append(report.Warnings, Finding{Code: code, Message: message})
	}
}
