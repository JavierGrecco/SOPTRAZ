package ntfsread

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	libntfs "github.com/aoiflux/libntfs"
)

const (
	DefaultMaxIndexEntries                 = uint64(250_000)
	HardMaxIndexEntries                    = uint64(2_000_000)
	DefaultMaxResidualIndexAllocationBytes = uint64(16 << 20)
	HardMaxResidualIndexAllocationBytes    = uint64(32 << 20)
)

var ErrIndexScanLimit = errors.New("NTFS directory index entry limit reached")

type IndexScanOptions struct {
	// MaxMFTEntries bounds the directory discovery pass over raw MFT indexes.
	// Zero selects DefaultMaxEntries, shared with the normal MFT scan.
	MaxMFTEntries uint64
	// MaxIndexEntries bounds all active and residual $I30 evidence combined.
	// Zero selects DefaultMaxIndexEntries.
	MaxIndexEntries uint64
	// SkipResidual disables libntfs.ReadDir recovery of names retained in
	// index slack or blocks no longer belonging to the active B-tree.
	SkipResidual bool
	// MaxResidualIndexAllocationBytes bounds the full allocation that ReadDir
	// may materialize for one directory. Zero selects 16 MiB; values above
	// HardMaxResidualIndexAllocationBytes are rejected.
	MaxResidualIndexAllocationBytes uint64
}

// DirectoryIndexEvidence is a name/reference observed in an active or
// residual NTFS directory index. It remains separate from the MFT Entry model
// so that an index key is never silently treated as proof of a live file or
// recoverable content.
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
	Residual               bool         `json:"residual"`
	Depth                  int          `json:"depth"`
	BlockVCN               int64        `json:"block_vcn"`
	BlockType              string       `json:"block_type"`
}

type IndexScanReport struct {
	SchemaVersion                   string    `json:"schema_version"`
	GeneratedAt                     time.Time `json:"generated_at"`
	Status                          string    `json:"status"`
	Filesystem                      string    `json:"filesystem"`
	VolumeBytes                     uint64    `json:"volume_bytes"`
	MFTRecordsAdvertised            uint64    `json:"mft_records_advertised"`
	MFTRecordsAddressable           uint64    `json:"mft_records_addressable"`
	MFTRecordsVisited               uint64    `json:"mft_records_visited"`
	MFTRecordsUnparsed              uint64    `json:"mft_records_unparsed"`
	MFTRecordsUnreported            uint64    `json:"mft_records_unreported"`
	DirectoriesDiscovered           uint64    `json:"directories_discovered"`
	DirectoriesVisited              uint64    `json:"directories_visited"`
	DirectoriesUnavailable          uint64    `json:"directories_unavailable"`
	DirectoriesPartial              uint64    `json:"directories_partial"`
	IndexEntriesVisited             uint64    `json:"index_entries_visited"`
	IndexEntriesEmitted             uint64    `json:"index_entries_emitted"`
	IndexEntriesFromRoot            uint64    `json:"index_entries_from_root"`
	IndexEntriesFromBlocks          uint64    `json:"index_entries_from_blocks"`
	IndexEntriesFromResidual        uint64    `json:"index_entries_from_residual"`
	IndexEntriesWithoutName         uint64    `json:"index_entries_without_name"`
	ResidualDirectoriesVisited      uint64    `json:"residual_directories_visited"`
	ResidualDirectoriesSkipped      uint64    `json:"residual_directories_skipped"`
	ResidualEntriesVisited          uint64    `json:"residual_entries_visited"`
	ResidualEntriesEmitted          uint64    `json:"residual_entries_emitted"`
	ResidualAllocationBytesVisited  uint64    `json:"residual_allocation_bytes_visited"`
	ResidualEnabled                 bool      `json:"residual_enabled"`
	MFTReferencesActive             uint64    `json:"mft_references_active"`
	MFTReferencesInactive           uint64    `json:"mft_references_inactive"`
	MFTReferencesSequenceMismatch   uint64    `json:"mft_references_sequence_mismatch"`
	MFTReferencesUnavailable        uint64    `json:"mft_references_unavailable"`
	MFTReferencesOutsideLogicalMFT  uint64    `json:"mft_references_outside_logical_mft"`
	ParentReferencesMismatch        uint64    `json:"parent_references_mismatch"`
	MaxMFTEntries                   uint64    `json:"max_mft_entries"`
	MaxIndexEntries                 uint64    `json:"max_index_entries"`
	MaxResidualIndexAllocationBytes uint64    `json:"max_residual_index_allocation_bytes"`
	LibraryReadOnly                 bool      `json:"library_read_only"`
	DiskWritesEnabled               bool      `json:"disk_writes_enabled"`
	PhysicalReadOnlyProven          bool      `json:"physical_read_only_proven"`
	Warnings                        []Finding `json:"warnings"`
	ScopeNote                       string    `json:"scope_note"`
}

// ScanDirectoryIndexes walks active $I30 B-trees using libntfs.WalkIndex and
// then, by default, uses libntfs.ReadDir to recover residual names from index
// slack and unlinked allocation blocks. ReadDir materializes an entire
// $INDEX_ALLOCATION, so SOPTRAZ checks its declared RealSize against a strict
// per-directory byte budget before invoking it. Larger directories retain
// active-tree evidence but make the overall result partial.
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
		ResidualEnabled:        !options.SkipResidual,
		ScopeNote:              "Segunda fuente de evidencia NTFS: combina el árbol B activo $I30 (WalkIndex por bloques) con nombres residuales recuperados por libntfs.ReadDir dentro de un límite de asignación por directorio. Los nombres residuales son candidatos históricos, no prueba de archivo borrado ni de contenido recuperable. Cada referencia se contrasta con el número y la secuencia actuales de MFT. No modifica el volumen.",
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
	maxResidualBytes := options.MaxResidualIndexAllocationBytes
	if maxResidualBytes == 0 {
		maxResidualBytes = DefaultMaxResidualIndexAllocationBytes
	}
	if maxResidualBytes > HardMaxResidualIndexAllocationBytes {
		report.Status = StatusUnsupported
		report.addFinding("ntfs_i30_residual_limit_invalid", "El límite de asignación residual supera el máximo absoluto admitido.")
		return report, nil
	}
	report.MaxMFTEntries = maxMFTEntries
	report.MaxIndexEntries = maxIndexEntries
	report.MaxResidualIndexAllocationBytes = maxResidualBytes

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
			unallocated := false
			if entryErr != nil && mftEntry == nil {
				unallocated, err = isUnallocatedMFTRecord(reader.volume, mftData.NonResident, recordNumber, recordSize)
			}
			if !unallocated {
				partial = true
				report.addFinding("ntfs_i30_mft_entry_unparseable", "Uno o más registros MFT no pudieron interpretarse y no se identificaron como slots libres; el análisis $I30 no se declara completo.")
				if err != nil {
					report.addFinding("ntfs_i30_mft_slot_status_unavailable", "No se pudo comprobar la cabecera MFT para distinguir un slot libre de un registro dañado.")
				}
			}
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
		directoryPartial := false
		if walkErr != nil {
			directoryPartial = true
			partial = true
			report.addFinding("ntfs_i30_walk_partial", "Un árbol $I30 estaba ausente, dañado o parcialmente ilegible; se conservan las entradas emitidas, pero el índice no se declara completo.")
		}

		if !options.SkipResidual {
			indexAllocation := mftEntry.FindAttribute(libntfs.AttrTypeIndexAllocation, "$I30")
			var allocationBytes uint64
			if indexAllocation != nil && indexAllocation.NonResident != nil {
				allocationBytes = indexAllocation.NonResident.RealSize
			}
			if allocationBytes > maxResidualBytes {
				report.ResidualDirectoriesSkipped++
				directoryPartial = true
				partial = true
				report.addFinding("ntfs_i30_residual_allocation_limit", "Se omitió la recuperación residual de un directorio porque su $INDEX_ALLOCATION supera el límite de memoria por directorio; el árbol activo sí fue analizado.")
			} else {
				report.ResidualDirectoriesVisited++
				report.ResidualAllocationBytesVisited += allocationBytes
				residualEntries, residualErr := directory.ReadDir()
				if residualErr != nil {
					directoryPartial = true
					partial = true
					report.addFinding("ntfs_i30_residual_read_partial", "libntfs.ReadDir devolvió un índice residual incompleto o dañado; se conservan las entradas que pudo recuperar.")
				}
				for _, residualEntry := range residualEntries {
					if !residualEntry.Deleted {
						continue
					}
					if err := ctx.Err(); err != nil {
						report.Status = StatusPartial
						report.MFTRecordsUnreported = logicalRecords - report.MFTRecordsVisited
						report.addFinding("ntfs_i30_cancelled", "El recorrido se canceló durante la lectura de nombres residuales de un árbol $I30.")
						return report, err
					}
					if report.IndexEntriesVisited >= maxIndexEntries {
						report.Status = StatusPartial
						report.MFTRecordsUnreported = logicalRecords - report.MFTRecordsVisited
						report.addFinding("ntfs_i30_entry_limit_reached", "Se alcanzó el límite global de evidencias $I30 durante la recuperación residual; los índices restantes no se recorrieron.")
						return report, nil
					}
					report.IndexEntriesVisited++
					report.ResidualEntriesVisited++
					report.IndexEntriesFromResidual++
					if residualEntry.Name == "" {
						report.IndexEntriesWithoutName++
						continue
					}

					parentReference := libntfs.FileReferenceEntry(residualEntry.ParentReference)
					parentSequence := libntfs.FileReferenceSequence(residualEntry.ParentReference)
					parentMatches := parentReference == directoryIdentity.RecordNumber &&
						parentSequence == directoryIdentity.SequenceNumber
					if !parentMatches {
						report.ParentReferencesMismatch++
						report.addFinding("ntfs_i30_parent_reference_mismatch", "Una entrada residual $I30 declara un directorio padre o una secuencia distintos del directorio que contiene el índice.")
					}

					evidence := DirectoryIndexEvidence{
						Source:                 "ntfs_i30_residual_space",
						Directory:              directoryIdentity,
						DirectoryPath:          directoryPath,
						Target:                 FileIdentity{RecordNumber: residualEntry.EntryNum, SequenceNumber: residualEntry.SequenceNum},
						Name:                   residualEntry.Name,
						Namespace:              namespaceName(residualEntry.Namespace),
						ParentReference:        parentReference,
						ParentSequence:         parentSequence,
						ParentMatchesDirectory: parentMatches,
						Residual:               true,
						Depth:                  -1,
						BlockVCN:               -2,
						BlockType:              "residual_index_space",
					}
					switch {
					case residualEntry.EntryNum >= logicalRecords:
						evidence.MFTState = "outside_logical_mft"
						report.MFTReferencesOutsideLogicalMFT++
					default:
						target, targetErr := reader.volume.GetMFTEntry(residualEntry.EntryNum)
						switch {
						case targetErr != nil || target == nil:
							evidence.MFTState = "unavailable"
							report.MFTReferencesUnavailable++
						case !target.IsInUse():
							evidence.MFTState = "inactive"
							report.MFTReferencesInactive++
						case target.SequenceNum != residualEntry.SequenceNum:
							evidence.MFTState = "sequence_mismatch"
							report.MFTReferencesSequenceMismatch++
							report.addFinding("ntfs_i30_mft_sequence_mismatch", "Una referencia residual $I30 apunta a un número MFT cuya secuencia actual no coincide; se conserva como evidencia contradictoria.")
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
					if residualEntry.IsDirectory {
						evidence.TargetType = "directory"
					} else if evidence.TargetType == "unknown" {
						evidence.TargetType = "file"
					}

					if emitErr := emit(evidence); emitErr != nil {
						report.Status = StatusPartial
						report.MFTRecordsUnreported = logicalRecords - report.MFTRecordsVisited
						report.addFinding("ntfs_i30_output_failed", "El destino rechazó una evidencia residual $I30; el recorrido se detuvo y queda parcial.")
						return report, fmt.Errorf("emit residual NTFS directory index evidence: %w", emitErr)
					}
					report.IndexEntriesEmitted++
					report.ResidualEntriesEmitted++
				}
			}
		}
		if directoryPartial {
			report.DirectoriesPartial++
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
	if options.SkipResidual {
		report.addFinding("ntfs_i30_scope", "Se recorrieron únicamente los árboles $I30 activos encontrados dentro del límite MFT. Se omitió intencionalmente la recuperación residual; este resultado no representa una búsqueda de nombres históricos.")
	} else {
		report.addFinding("ntfs_i30_scope", "Se recorrieron árboles $I30 activos y se solicitaron nombres residuales mediante libntfs.ReadDir para los directorios cuya asignación quedó dentro del presupuesto. Los nombres residuales no prueban borrado ni contenido recuperable.")
	}
	return report, nil
}

// isUnallocatedMFTRecord distinguishes a normal ZERO/free MFT slot from a
// malformed or damaged record when GetMFTEntry cannot parse the record.
// libntfs uses ErrInvalidMFTEntry for both cases, so inspect only the four-byte
// magic through the already-validated $MFT data runs rather than parsing error
// strings or treating every free slot as corruption.
func isUnallocatedMFTRecord(
	volume *libntfs.Volume,
	mftData *libntfs.NonResidentAttribute,
	recordNumber, recordSize uint64,
) (bool, error) {
	if volume == nil || mftData == nil || recordSize == 0 ||
		recordNumber > uint64(math.MaxInt64)/recordSize {
		return false, errors.New("invalid MFT slot header selection")
	}
	offset := recordNumber * recordSize
	var header [4]byte
	n, err := volume.ReadDataRuns(mftData.DataRuns, int64(offset), header[:])
	if err != nil {
		return false, err
	}
	if n != len(header) {
		return false, errors.New("short MFT slot header read")
	}
	return libntfs.ReadUint32LE(header[:], 0) == libntfs.MFTMagicZERO, nil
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
