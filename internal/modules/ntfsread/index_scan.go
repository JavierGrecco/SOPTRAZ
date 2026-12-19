package ntfsread

import (
	"context"
	"errors"
	"fmt"
	"time"

	libntfs "github.com/aoiflux/libntfs"
)

const (
	DefaultMaxIndexEntries = uint64(250_000)
	HardMaxIndexEntries    = uint64(2_000_000)
)

var ErrIndexScanLimit = errors.New("NTFS directory index entry limit reached")

type IndexScanOptions struct {
	// MaxMFTEntries bounds the directory discovery pass over raw MFT indexes.
	// Zero selects DefaultMaxEntries, shared with the normal MFT scan.
	MaxMFTEntries uint64
	// MaxIndexEntries bounds callbacks from all active $I30 trees combined.
	// Zero selects DefaultMaxIndexEntries.
	MaxIndexEntries uint64
}

// DirectoryIndexEvidence is one name/reference observed in an active NTFS
// directory B-tree. It remains separate from the MFT Entry model so that an
// index key is never silently treated as proof of a live file or recoverable
// content.
type DirectoryIndexEvidence struct {
	Source                 string       `json:"source"`
	Directory              FileIdentity `json:"directory"`
	DirectoryPath          string       `json:"directory_path"`
	Target                 FileIdentity `json:"target"`
	Name                   string       `json:"name"`
	Namespace              string       `json:"namespace"`
	ParentReference        uint64       `json:"parent_reference"`
	ParentSequence         uint16       `json:"parent_sequence"`
	ParentMatchesDirectory bool         `json:"parent_matches_directory"`
	MFTState               string       `json:"mft_state"`
	TargetType             string       `json:"target_type"`
	Depth                  int          `json:"depth"`
	BlockVCN               int64        `json:"block_vcn"`
	BlockType              string       `json:"block_type"`
}

type IndexScanReport struct {
	SchemaVersion                  string    `json:"schema_version"`
	GeneratedAt                    time.Time `json:"generated_at"`
	Status                         string    `json:"status"`
	Filesystem                     string    `json:"filesystem"`
	VolumeBytes                    uint64    `json:"volume_bytes"`
	MFTRecordsAdvertised           uint64    `json:"mft_records_advertised"`
	MFTRecordsAddressable          uint64    `json:"mft_records_addressable"`
	MFTRecordsVisited              uint64    `json:"mft_records_visited"`
	MFTRecordsUnparsed             uint64    `json:"mft_records_unparsed"`
	MFTRecordsUnreported           uint64    `json:"mft_records_unreported"`
	DirectoriesDiscovered          uint64    `json:"directories_discovered"`
	DirectoriesVisited             uint64    `json:"directories_visited"`
	DirectoriesUnavailable         uint64    `json:"directories_unavailable"`
	DirectoriesPartial             uint64    `json:"directories_partial"`
	IndexEntriesVisited            uint64    `json:"index_entries_visited"`
	IndexEntriesEmitted            uint64    `json:"index_entries_emitted"`
	IndexEntriesFromRoot           uint64    `json:"index_entries_from_root"`
	IndexEntriesFromBlocks         uint64    `json:"index_entries_from_blocks"`
	IndexEntriesWithoutName        uint64    `json:"index_entries_without_name"`
	MFTReferencesActive            uint64    `json:"mft_references_active"`
	MFTReferencesInactive          uint64    `json:"mft_references_inactive"`
	MFTReferencesSequenceMismatch  uint64    `json:"mft_references_sequence_mismatch"`
	MFTReferencesUnavailable       uint64    `json:"mft_references_unavailable"`
	MFTReferencesOutsideLogicalMFT uint64    `json:"mft_references_outside_logical_mft"`
	ParentReferencesMismatch       uint64    `json:"parent_references_mismatch"`
	MaxMFTEntries                  uint64    `json:"max_mft_entries"`
	MaxIndexEntries                uint64    `json:"max_index_entries"`
	LibraryReadOnly                bool      `json:"library_read_only"`
	DiskWritesEnabled              bool      `json:"disk_writes_enabled"`
	PhysicalReadOnlyProven         bool      `json:"physical_read_only_proven"`
	Warnings                       []Finding `json:"warnings"`
	ScopeNote                      string    `json:"scope_note"`
}

// ScanDirectoryIndexes walks active $I30 B-trees using libntfs.WalkIndex. The
// library reads reachable INDX blocks one at a time; SOPTRAZ never calls
// ReadDir here because that API materializes the complete $INDEX_ALLOCATION.
//
// This first pass deliberately reports only active B-tree entries. Unallocated
// index slack and residual names require a separate bounded allocation scan;
// they are not inferred from this result.
func (reader *Reader) ScanDirectoryIndexes(
	ctx context.Context,
	options IndexScanOptions,
	emit func(DirectoryIndexEvidence) error,
) (IndexScanReport, error) {
	report := IndexScanReport{
		SchemaVersion:          "1.0.0",
		GeneratedAt:            time.Now().UTC().Round(0),
		Status:                 StatusUnavailable,
		Filesystem:             "NTFS",
		VolumeBytes:            reader.volumeBytes,
		LibraryReadOnly:        true,
		DiskWritesEnabled:      false,
		PhysicalReadOnlyProven: false,
		Warnings:               []Finding{},
		ScopeNote:              "Segunda fuente de evidencia NTFS: nombres presentes en el árbol B activo $I30. Se usa WalkIndex por bloques, sin materializar $INDEX_ALLOCATION completa. No recorre slack ni bloques no asignados, no acredita contenido recuperable y no modifica el volumen. Cada referencia se contrasta con el número y la secuencia del registro MFT actual.",
	}
	if emit == nil {
		report.addFinding("ntfs_i30_callback_missing", "No se proporcionó un destino para las evidencias de índice de directorio.")
		return report, errors.New("NTFS directory index callback is nil")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		report.Status = StatusPartial
		report.addFinding("ntfs_i30_cancelled", "El recorrido de índices se canceló antes de comenzar.")
		return report, err
	}

	maxMFTEntries := options.MaxMFTEntries
	if maxMFTEntries == 0 {
		maxMFTEntries = DefaultMaxEntries
	}
	if maxMFTEntries > HardMaxEntries {
		report.Status = StatusUnsupported
		report.addFinding("ntfs_i30_mft_limit_invalid", "El límite de descubrimiento de directorios supera el máximo absoluto admitido.")
		return report, nil
	}
	maxIndexEntries := options.MaxIndexEntries
	if maxIndexEntries == 0 {
		maxIndexEntries = DefaultMaxIndexEntries
	}
	if maxIndexEntries > HardMaxIndexEntries {
		report.Status = StatusUnsupported
		report.addFinding("ntfs_i30_entry_limit_invalid", "El límite de entradas $I30 supera el máximo absoluto admitido.")
		return report, nil
	}
	report.MaxMFTEntries = maxMFTEntries
	report.MaxIndexEntries = maxIndexEntries

	reader.mu.RLock()
	defer reader.mu.RUnlock()
	if reader.closed || reader.volume == nil {
		report.Status = StatusUnavailable
		report.addFinding("ntfs_reader_closed", "El lector NTFS ya está cerrado.")
		return report, ErrReaderClosed
	}
	if err := reader.volume.MFTDataRunsError(); err != nil {
		report.Status = StatusPartial
		report.addFinding("ntfs_mft_data_runs_invalid", "La lista de clusters de $MFT no es confiable; no se recorrieron referencias a registros.")
		return report, nil
	}

	addressableRecords, err := reader.volume.MFTEntryCount()
	if err != nil {
		report.Status = StatusPartial
		report.addFinding("ntfs_mft_count_unavailable", "No se pudo determinar la capacidad direccionable de la MFT.")
		return report, err
	}
	report.MFTRecordsAddressable = addressableRecords

	mftZero, err := reader.volume.GetMFTEntry(libntfs.MFTEntryMFT)
	if err != nil || mftZero == nil {
		report.Status = StatusPartial
		report.addFinding("ntfs_mft_record_zero_unavailable", "No se pudo leer el registro 0 ($MFT) para determinar su longitud lógica.")
		if err == nil {
			err = errors.New("NTFS MFT record zero is unavailable")
		}
		return report, err
	}
	recordSize := uint64(reader.volume.MFTRecordSize())
	if recordSize < 512 || recordSize > 64*1024 || uint64(mftZero.AllocatedSize) != recordSize {
		report.Status = StatusPartial
		report.addFinding("ntfs_mft_record_size_invalid", "El tamaño de registro MFT no coincide con el tamaño asignado declarado por el registro 0.")
		return report, nil
	}
	mftData := mftZero.FindPrimaryNonResidentDataAttribute()
	if mftData == nil || mftData.NonResident == nil {
		report.Status = StatusPartial
		report.addFinding("ntfs_mft_data_attribute_unavailable", "El registro 0 no contiene un $DATA no residente primario interpretable.")
		return report, nil
	}
	logicalBytes := mftData.NonResident.RealSize
	if logicalBytes == 0 || logicalBytes%recordSize != 0 || logicalBytes > mftData.NonResident.AllocatedSize {
		report.Status = StatusPartial
		report.addFinding("ntfs_mft_logical_size_invalid", "El tamaño lógico de $MFT es inválido o supera su asignación.")
		return report, nil
	}
	logicalRecords := logicalBytes / recordSize
	report.MFTRecordsAdvertised = logicalRecords

	maxToVisit := logicalRecords
	if maxToVisit > addressableRecords {
		maxToVisit = addressableRecords
	}
	if maxToVisit > maxMFTEntries {
		maxToVisit = maxMFTEntries
	}

	partial := false
	for recordNumber := uint64(0); recordNumber < maxToVisit; recordNumber++ {
		if err := ctx.Err(); err != nil {
			report.Status = StatusPartial
			report.MFTRecordsUnreported = logicalRecords - report.MFTRecordsVisited
			report.addFinding("ntfs_i30_cancelled", "El recorrido se canceló antes de descubrir todos los directorios anunciados por $MFT.")
			return report, err
		}
		report.MFTRecordsVisited++
		mftEntry, entryErr := reader.volume.GetMFTEntry(recordNumber)
		if entryErr != nil || mftEntry == nil {
			report.MFTRecordsUnparsed++
			continue
		}
		if !mftEntry.IsInUse() || !mftEntry.IsDirectory() {
			continue
		}
		report.DirectoriesDiscovered++

		directory, openErr := reader.volume.Open(recordNumber)
		if openErr != nil || directory == nil || !directory.IsDirectory() {
			report.DirectoriesUnavailable++
			partial = true
			report.addFinding("ntfs_i30_directory_open_failed", "Un directorio MFT activo no se pudo abrir para leer su índice; el resultado no se declara completo.")
			continue
		}

		directoryIdentity := FileIdentity{RecordNumber: recordNumber, SequenceNumber: mftEntry.SequenceNum}
		directoryPath := reader.indexDirectoryPath(recordNumber, mftEntry)
		report.DirectoriesVisited++

		limitReached := false
		var sinkErr error
		walkErr := directory.WalkIndex("$I30", func(indexEntry libntfs.IndexEntry, depth int, vcn int64) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if report.IndexEntriesVisited >= maxIndexEntries {
				limitReached = true
				return ErrIndexScanLimit
			}
			report.IndexEntriesVisited++
			if vcn < 0 {
				report.IndexEntriesFromRoot++
			} else {
				report.IndexEntriesFromBlocks++
			}
			if indexEntry.FileName == nil {
				report.IndexEntriesWithoutName++
				return nil
			}

			fileName := indexEntry.FileName
			parentMatches := fileName.ParentDirectory == directoryIdentity.RecordNumber &&
				fileName.ParentSeqNum == directoryIdentity.SequenceNumber
			if !parentMatches {
				report.ParentReferencesMismatch++
				report.addFinding("ntfs_i30_parent_reference_mismatch", "Una entrada $I30 declara un directorio padre o una secuencia distintos del directorio que contiene el índice.")
			}

			evidence := DirectoryIndexEvidence{
				Source:                 "ntfs_i30_active_tree",
				Directory:              directoryIdentity,
				DirectoryPath:          directoryPath,
				Target:                 FileIdentity{RecordNumber: indexEntry.FileReference, SequenceNumber: indexEntry.SequenceNum},
				Name:                   fileName.Name,
				Namespace:              namespaceName(fileName.Namespace),
				ParentReference:        fileName.ParentDirectory,
				ParentSequence:         fileName.ParentSeqNum,
				ParentMatchesDirectory: parentMatches,
				MFTState:               "unavailable",
				TargetType:             "unknown",
				Depth:                  depth,
				BlockVCN:               vcn,
				BlockType:              "index_allocation",
			}
			if vcn < 0 {
				evidence.BlockType = "index_root"
			}

			switch {
			case indexEntry.FileReference >= logicalRecords:
				evidence.MFTState = "outside_logical_mft"
				report.MFTReferencesOutsideLogicalMFT++
			default:
				target, targetErr := reader.volume.GetMFTEntry(indexEntry.FileReference)
				switch {
				case targetErr != nil || target == nil:
					evidence.MFTState = "unavailable"
					report.MFTReferencesUnavailable++
				case !target.IsInUse():
					evidence.MFTState = "inactive"
					report.MFTReferencesInactive++
				case target.SequenceNum != indexEntry.SequenceNum:
					evidence.MFTState = "sequence_mismatch"
					report.MFTReferencesSequenceMismatch++
					report.addFinding("ntfs_i30_mft_sequence_mismatch", "Una referencia $I30 apunta a un número MFT cuya secuencia actual no coincide; se conserva como evidencia contradictoria.")
				default:
					evidence.MFTState = "active_match"
					report.MFTReferencesActive++
					if target.IsDirectory() {
						evidence.TargetType = "directory"
					} else {
						evidence.TargetType = "file"
					}
				}
			}

			if emitErr := emit(evidence); emitErr != nil {
				sinkErr = emitErr
				return emitErr
			}
			report.IndexEntriesEmitted++
			return nil
		})

		if sinkErr != nil {
			report.Status = StatusPartial
			report.MFTRecordsUnreported = logicalRecords - report.MFTRecordsVisited
			report.addFinding("ntfs_i30_output_failed", "El destino rechazó una evidencia $I30; el recorrido se detuvo y queda parcial.")
			return report, fmt.Errorf("emit NTFS directory index evidence: %w", sinkErr)
		}
		if err := ctx.Err(); err != nil {
			report.Status = StatusPartial
			report.MFTRecordsUnreported = logicalRecords - report.MFTRecordsVisited
			report.addFinding("ntfs_i30_cancelled", "El recorrido se canceló durante la lectura de un árbol $I30.")
			return report, err
		}
		if limitReached || errors.Is(walkErr, ErrIndexScanLimit) {
			report.Status = StatusPartial
			report.MFTRecordsUnreported = logicalRecords - report.MFTRecordsVisited
			report.addFinding("ntfs_i30_entry_limit_reached", "Se alcanzó el límite global de evidencias $I30; los índices restantes no se recorrieron.")
			return report, nil
		}
		if walkErr != nil {
			report.DirectoriesPartial++
			partial = true
			report.addFinding("ntfs_i30_walk_partial", "Un árbol $I30 estaba ausente, dañado o parcialmente ilegible; se conservan las entradas emitidas, pero el índice no se declara completo.")
		}
	}

	if report.MFTRecordsVisited < logicalRecords {
		report.MFTRecordsUnreported = logicalRecords - report.MFTRecordsVisited
		partial = true
		if maxMFTEntries < logicalRecords {
			report.addFinding("ntfs_i30_mft_limit_reached", "Se alcanzó el límite de descubrimiento de directorios antes de revisar todos los índices MFT lógicos.")
		} else if addressableRecords < logicalRecords {
			report.addFinding("ntfs_i30_mft_capacity_short", "La capacidad direccionable de $MFT es menor que su longitud lógica anunciada.")
		} else {
			report.addFinding("ntfs_i30_mft_scan_incomplete", "No se revisaron todos los índices MFT lógicos anunciados.")
		}
	}
	if partial {
		report.Status = StatusPartial
		return report, nil
	}
	report.Status = StatusAvailable
	report.addFinding("ntfs_i30_scope", "Estado disponible significa que se recorrieron los árboles $I30 activos encontrados dentro del límite MFT. No incluye bloques libres, slack residual, nombres borrados fuera del árbol ni contenido de archivos.")
	return report, nil
}

func (reader *Reader) indexDirectoryPath(recordNumber uint64, entry *libntfs.MFTEntry) string {
	if recordNumber == libntfs.MFTEntryRoot {
		return "/"
	}
	if entry == nil {
		return fmt.Sprintf("/$ORPHAN/%d", recordNumber)
	}
	fileName, err := entry.GetFileName()
	if err != nil || fileName == nil {
		return fmt.Sprintf("/$ORPHAN/%d", recordNumber)
	}
	path, _, _ := reader.resolveEntryPath(recordNumber, fileName)
	return path
}

// addFinding retains a bounded set of unique findings for the directory-index
// scan without allowing damaged volumes to grow the report without limit.
func (report *IndexScanReport) addFinding(code, message string) {
	if report == nil || code == "" {
		return
	}
	for _, finding := range report.Warnings {
		if finding.Code == code {
			return
		}
	}
	if len(report.Warnings) < 32 {
		report.Warnings = append(report.Warnings, Finding{
			Code:    code,
			Message: message,
		})
	}
}
