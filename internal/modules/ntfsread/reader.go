package ntfsread

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
	"sync"
	"time"

	libntfs "github.com/aoiflux/libntfs"
)

const (
	SchemaVersion = "1.2.0"

	StatusAvailable   = "available"
	StatusPartial     = "partial"
	StatusUnsupported = "unsupported"
	StatusCorrupt     = "corrupt"
	StatusUnavailable = "unavailable"

	DefaultMaxEntries = uint64(2_000_000)
	HardMaxEntries    = uint64(20_000_000)
	CopyChunkBytes    = 1 << 20
)

var (
	ErrInvalidSelection = errors.New("invalid NTFS partition reader selection")
	ErrReaderClosed     = errors.New("NTFS reader is closed")
	ErrScanLimit        = errors.New("NTFS scan entry limit reached")
	ErrIdentityChanged  = errors.New("NTFS file identity changed")
	ErrFileNotActive    = errors.New("NTFS MFT entry is not active")
	ErrNotRegularFile   = errors.New("NTFS MFT entry is a directory, not a regular file")
	ErrStreamUnreadable = errors.New("NTFS stream is not readable")
	ErrCopyLimit        = errors.New("NTFS stream exceeds the requested copy limit")
)

// Reader owns an NTFS volume that is opened through libntfs' enforced
// read-only API. The underlying ReaderAt is bounded to the selected partition;
// no NTFS offset can escape into an adjacent partition.
type Reader struct {
	mu               sync.RWMutex
	volume           *libntfs.Volume
	closed           bool
	volumeBytes      uint64
	strictValidation bool
}

// OpenOptions controls optional parser validation without weakening the
// enforced read-only mode.
type OpenOptions struct {
	// Strict turns structural damage tolerated by recovery mode into errors.
	// It is opt-in because a damaged volume may still yield useful partial evidence.
	Strict bool
}

// OpenReadOnly opens exactly one NTFS partition in tolerant recovery mode.
func OpenReadOnly(source io.ReaderAt, partitionBytes uint64) (*Reader, error) {
	return OpenReadOnlyWithOptions(source, partitionBytes, OpenOptions{})
}

// OpenReadOnlyWithOptions opens one bounded NTFS partition. The parser receives
// an enforced read-only handle even when the source implements io.WriterAt.
func OpenReadOnlyWithOptions(source io.ReaderAt, partitionBytes uint64, options OpenOptions) (*Reader, error) {
	if source == nil || partitionBytes < 512 || partitionBytes > math.MaxInt64 {
		return nil, ErrInvalidSelection
	}

	bounded := io.NewSectionReader(source, 0, int64(partitionBytes))
	volume, err := libntfs.OpenWithOptions(bounded, libntfs.Options{ReadOnly: true, Strict: options.Strict})
	if err != nil {
		return nil, fmt.Errorf("open NTFS partition read-only: %w", err)
	}
	if volume == nil {
		return nil, errors.New("NTFS parser returned a nil volume")
	}
	if !volume.IsReadOnly() || volume.IsWritable() {
		_ = volume.Close()
		return nil, errors.New("NTFS parser did not enforce read-only mode")
	}
	size := volume.VolumeSize()
	if size == 0 || size > partitionBytes {
		_ = volume.Close()
		return nil, fmt.Errorf("%w: NTFS volume size %d exceeds selected partition %d", ErrInvalidSelection, size, partitionBytes)
	}

	return &Reader{volume: volume, volumeBytes: size, strictValidation: options.Strict}, nil
}

// Close closes the parser volume. It does not close the caller-owned physical
// disk/image handle.
func (reader *Reader) Close() error {
	if reader == nil {
		return nil
	}
	reader.mu.Lock()
	defer reader.mu.Unlock()
	if reader.closed {
		return ErrReaderClosed
	}
	reader.closed = true
	if reader.volume == nil {
		return nil
	}
	return reader.volume.Close()
}

type ScanOptions struct {
	// MaxEntries bounds the number of parsable MFT records emitted. Zero selects
	// DefaultMaxEntries. A higher value trades more time/output for coverage.
	MaxEntries uint64
	// IncludeDeleted emits deleted MFT records as metadata-only evidence. Their
	// content is never presented as readable by this first NTFS integration.
	IncludeDeleted bool
	// IncludeStreams emits all $DATA streams, including alternate data streams.
	IncludeStreams bool
	// IncludeLinuxMetadata opt-in reads normalized WSL1/WSL2 POSIX metadata only.
	IncludeLinuxMetadata bool
	// StrictValidation must match OpenOptions.Strict used when opening the Reader.
	StrictValidation bool
	// IncludeIndexes performs a second pass over active and, unless
	// ActiveIndexesOnly is set, residual $I30 directory indexes.
	IncludeIndexes bool
	// ActiveIndexesOnly skips residual index slack recovery.
	ActiveIndexesOnly bool
	// MaxIndexEntries bounds the active and residual index evidence combined.
	MaxIndexEntries uint64
	// MaxResidualIndexAllocationBytes bounds libntfs.ReadDir allocation per directory.
	MaxResidualIndexAllocationBytes uint64
}

type ScanReport struct {
	SchemaVersion                   string               `json:"schema_version"`
	GeneratedAt                     time.Time            `json:"generated_at"`
	Status                          string               `json:"status"`
	Filesystem                      string               `json:"filesystem"`
	VolumeBytes                     uint64               `json:"volume_bytes"`
	BytesPerSector                  uint32               `json:"bytes_per_sector"`
	BytesPerCluster                 uint32               `json:"bytes_per_cluster"`
	MFTRecordsAdvertised            uint64               `json:"mft_records_advertised"`
	MFTRecordsAddressable           uint64               `json:"mft_records_addressable"`
	EntriesVisited                  uint64               `json:"entries_visited"`
	EntriesParsed                   uint64               `json:"entries_parsed"`
	MFTRecordsUnparsed              uint64               `json:"mft_records_unparsed"`
	MFTRecordsUnreported            uint64               `json:"mft_records_unreported"`
	MFTDataRunsValid                bool                 `json:"mft_data_runs_valid"`
	Capabilities                    libntfs.Capabilities `json:"capabilities"`
	ChangeJournalStatus             string               `json:"change_journal_status"`
	StrictValidation                bool                 `json:"strict_validation"`
	FilesObserved                   uint64               `json:"files_observed"`
	DirectoriesObserved             uint64               `json:"directories_observed"`
	InactiveMFTRecordsObserved      uint64               `json:"inactive_mft_records_observed"`
	DeletedEntriesObserved          uint64               `json:"deleted_entries_observed"`
	OrphanedEntriesObserved         uint64               `json:"orphaned_entries_observed"`
	AlternateStreamsObserved        uint64               `json:"alternate_streams_observed"`
	UnreadableStreamsObserved       uint64               `json:"unreadable_streams_observed"`
	ErrorsObserved                  uint64               `json:"errors_observed"`
	MaxEntries                      uint64               `json:"max_entries"`
	IncludeDeleted                  bool                 `json:"include_deleted"`
	IncludeStreams                  bool                 `json:"include_streams"`
	IncludeLinuxMetadata            bool                 `json:"include_linux_metadata"`
	WSLLinuxMetadataEntriesObserved uint64               `json:"wsl_linux_metadata_entries_observed"`
	LibraryReadOnly                 bool                 `json:"library_read_only"`
	DiskWritesEnabled               bool                 `json:"disk_writes_enabled"`
	PhysicalReadOnlyProven          bool                 `json:"physical_read_only_proven"`
	Warnings                        []Finding            `json:"warnings"`
	ScopeNote                       string               `json:"scope_note"`
}

type Finding struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type FileIdentity struct {
	RecordNumber   uint64 `json:"record_number"`
	SequenceNumber uint16 `json:"sequence_number"`
}

type NameLink struct {
	Name            string     `json:"name"`
	Namespace       string     `json:"namespace"`
	ParentReference uint64     `json:"parent_reference"`
	ParentSequence  uint16     `json:"parent_sequence"`
	CreatedAt       *time.Time `json:"created_at,omitempty"`
	ModifiedAt      *time.Time `json:"modified_at,omitempty"`
	MFTChangedAt    *time.Time `json:"mft_changed_at,omitempty"`
	AccessedAt      *time.Time `json:"accessed_at,omitempty"`
}

type Stream struct {
	Name                   string `json:"name"`
	SizeBytes              uint64 `json:"size_bytes"`
	AllocatedBytes         uint64 `json:"allocated_bytes"`
	Resident               bool   `json:"resident"`
	Readability            string `json:"readability"`
	Sparse                 bool   `json:"sparse"`
	Compressed             bool   `json:"compressed"`
	Encrypted              bool   `json:"encrypted"`
	WOFCompressed          bool   `json:"wof_compressed"`
	BlockingError          string `json:"blocking_error,omitempty"`
	FragmentationAvailable bool   `json:"fragmentation_available"`
	Fragmented             bool   `json:"fragmented"`
	AllocatedExtentCount   uint32 `json:"allocated_extent_count"`
	SparseExtentCount      uint32 `json:"sparse_extent_count"`
	ResidentExtentCount    uint32 `json:"resident_extent_count"`
}

type Entry struct {
	Identity        FileIdentity      `json:"identity"`
	Path            string            `json:"path"`
	PathStatus      string            `json:"path_status"`
	ParentReference uint64            `json:"parent_reference,omitempty"`
	ParentSequence  uint16            `json:"parent_sequence,omitempty"`
	Name            string            `json:"name,omitempty"`
	Type            string            `json:"type"`
	Deleted         bool              `json:"deleted"`
	HardLinkCount   uint16            `json:"hard_link_count"`
	SizeBytes       uint64            `json:"size_bytes,omitempty"`
	Attributes      uint32            `json:"attributes,omitempty"`
	CreatedAt       *time.Time        `json:"created_at,omitempty"`
	ModifiedAt      *time.Time        `json:"modified_at,omitempty"`
	MFTChangedAt    *time.Time        `json:"mft_changed_at,omitempty"`
	AccessedAt      *time.Time        `json:"accessed_at,omitempty"`
	Names           []NameLink        `json:"names,omitempty"`
	Streams         []Stream          `json:"streams,omitempty"`
	ReparsePoint    *ReparsePointInfo `json:"reparse_point,omitempty"`
	LinuxMetadata   *WSLLinuxMetadata `json:"wsl_linux_metadata,omitempty"`
	Warnings        []Finding         `json:"warnings,omitempty"`
}

// WSLLinuxMetadata contains normalized POSIX metadata stored by WSL on NTFS.
// Raw EA values and arbitrary LXXATTR content are deliberately omitted.
type WSLLinuxMetadata struct {
	Source      string     `json:"source"`
	Version     uint16     `json:"version"`
	Mode        uint32     `json:"mode"`
	ModeString  string     `json:"mode_string"`
	Permissions uint32     `json:"permissions"`
	FileType    string     `json:"file_type"`
	UID         uint32     `json:"uid"`
	GID         uint32     `json:"gid"`
	DeviceID    uint32     `json:"device_id,omitempty"`
	AccessedAt  *time.Time `json:"accessed_at,omitempty"`
	ModifiedAt  *time.Time `json:"modified_at,omitempty"`
	ChangedAt   *time.Time `json:"changed_at,omitempty"`
}

// ReparsePointInfo exposes only the safe classification of a reparse point.
// It deliberately omits substitute/print target paths and raw reparse data.
type ReparsePointInfo struct {
	TagName         string `json:"tag_name"`
	TagValue        uint32 `json:"tag_value"`
	MicrosoftOwned  bool   `json:"microsoft_owned"`
	Relative        bool   `json:"relative"`
	TargetAvailable bool   `json:"target_available"`
}

// Scan walks parsable MFT entries without materializing a full-volume file
// list. It resolves each path from MFT parent references, so it can also report
// orphaned and deleted records. The callback receives one entry at a time;
// callers can write NDJSON or populate a database without holding the entire
// inventory in RAM.
func (reader *Reader) Scan(
	ctx context.Context,
	options ScanOptions,
	emit func(Entry) error,
) (ScanReport, error) {
	report := reader.newScanReport(options)
	if emit == nil {
		report.Status = StatusUnavailable
		report.addFinding("ntfs_scan_callback_missing", "No se proporcionó un destino para los resultados del inventario.")
		return report, errors.New("NTFS scan callback is nil")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		report.Status = StatusPartial
		report.addFinding("ntfs_scan_cancelled", "El inventario se canceló antes de comenzar.")
		return report, err
	}

	maxEntries := options.MaxEntries
	if maxEntries == 0 {
		maxEntries = DefaultMaxEntries
	}
	if maxEntries > HardMaxEntries {
		report.Status = StatusUnsupported
		report.addFinding("ntfs_scan_limit_invalid", "El límite solicitado supera el máximo absoluto de entradas admitido por esta etapa.")
		return report, nil
	}
	report.MaxEntries = maxEntries

	reader.mu.RLock()
	defer reader.mu.RUnlock()
	if reader.closed || reader.volume == nil {
		report.Status = StatusUnavailable
		report.addFinding("ntfs_reader_closed", "El lector NTFS ya está cerrado.")
		return report, ErrReaderClosed
	}
	if options.StrictValidation != reader.strictValidation {
		report.Status = StatusUnavailable
		report.addFinding("ntfs_strict_mode_mismatch", "La opción strict solicitada no coincide con el modo de apertura del lector NTFS; se rechazó el análisis.")
		return report, errors.New("NTFS strict mode does not match reader open options")
	}

	// A malformed $MFT run list invalidates the location map for every
	// record after #0. Keep the volume readable for other metadata, but do not
	// walk records through offsets derived from an untrusted map.
	if mftErr := reader.volume.MFTDataRunsError(); mftErr != nil {
		report.MFTDataRunsValid = false
		report.Status = StatusPartial
		report.addFinding("ntfs_mft_data_runs_invalid", "La lista de clusters de $MFT está fuera de los límites del volumen o es aritméticamente inválida; se detuvo el recorrido antes de seguir offsets no confiables.")
		return report, nil
	}
	report.MFTDataRunsValid = true

	// MFTEntryCount reports the capacity addressable through the allocated
	// $MFT data runs. It can exceed the logical $MFT stream length. Use the
	// actual unnamed $DATA RealSize from record 0 for the number of records
	// promised by the filesystem, while retaining addressable capacity as a
	// hard read bound.
	addressableRecords, err := reader.volume.MFTEntryCount()
	if err != nil {
		report.Status = StatusPartial
		report.addFinding("ntfs_mft_count_unavailable", "No se pudo determinar el máximo de registros MFT direccionables.")
		return report, err
	}
	report.MFTRecordsAddressable = addressableRecords

	mftEntry, err := reader.volume.GetMFTEntry(libntfs.MFTEntryMFT)
	if err != nil || mftEntry == nil {
		report.Status = StatusPartial
		report.addFinding("ntfs_mft_record_zero_unavailable", "No se pudo leer el registro 0 ($MFT) para determinar el tamaño lógico de la tabla.")
		if err == nil {
			err = errors.New("NTFS MFT record zero is unavailable")
		}
		return report, err
	}
	recordSize := uint64(reader.volume.MFTRecordSize())
	if recordSize < 512 || recordSize > 64*1024 ||
		uint64(mftEntry.AllocatedSize) != recordSize {
		report.Status = StatusPartial
		report.addFinding("ntfs_mft_record_size_invalid", "El tamaño del registro MFT del sector de arranque no coincide con el tamaño asignado declarado por el registro 0.")
		return report, nil
	}
	mftData := mftEntry.FindPrimaryNonResidentDataAttribute()
	if mftData == nil || mftData.NonResident == nil {
		report.Status = StatusPartial
		report.addFinding("ntfs_mft_data_attribute_unavailable", "El registro 0 no contiene un $DATA no residente primario interpretable.")
		return report, nil
	}
	logicalMFTBytes := mftData.NonResident.RealSize
	if logicalMFTBytes == 0 || logicalMFTBytes%recordSize != 0 ||
		logicalMFTBytes > mftData.NonResident.AllocatedSize {
		report.Status = StatusPartial
		report.addFinding("ntfs_mft_logical_size_invalid", "El tamaño lógico de $MFT es cero, no es múltiplo del registro MFT o supera su asignación.")
		return report, nil
	}
	logicalRecords := logicalMFTBytes / recordSize
	report.MFTRecordsAdvertised = logicalRecords
	if logicalRecords > addressableRecords {
		report.Status = StatusPartial
		report.MFTRecordsUnreported = logicalRecords - addressableRecords
		report.addFinding("ntfs_mft_logical_size_exceeds_runs", "El tamaño lógico de $MFT supera la capacidad direccionable por sus data runs; no se recorre fuera del límite físico.")
	}
	maxToVisit := logicalRecords
	if maxToVisit > addressableRecords {
		maxToVisit = addressableRecords
	}
	if maxToVisit > maxEntries {
		maxToVisit = maxEntries
	}

	for entryNumber := uint64(0); entryNumber < maxToVisit; entryNumber++ {
		if err := ctx.Err(); err != nil {
			report.Status = StatusPartial
			report.MFTRecordsUnreported = logicalRecords - report.EntriesVisited
			report.addFinding("ntfs_scan_cancelled", "El inventario se interrumpió antes de revisar todos los índices MFT anunciados.")
			return report, err
		}

		report.EntriesVisited++
		mftEntry, entryErr := reader.volume.GetMFTEntry(entryNumber)
		if entryErr != nil {
			if errors.Is(entryErr, libntfs.ErrVolumeClosed) {
				report.Status = StatusPartial
				report.MFTRecordsUnreported = logicalRecords - report.EntriesVisited
				report.addFinding("ntfs_volume_closed_during_scan", "El volumen NTFS se cerró durante el recorrido MFT.")
				return report, entryErr
			}
			report.MFTRecordsUnparsed++
			continue
		}
		report.EntriesParsed++

		if !mftEntry.IsInUse() {
			report.InactiveMFTRecordsObserved++
			names, _ := mftEntry.FileNames()
			streams := mftEntry.DataStreams()
			if len(names) == 0 && len(streams) == 0 {
				// An inactive/empty MFT slot is not proof of a deleted file.
				continue
			}
			// This is a deleted-metadata candidate only. Its file content can
			// already have been reused or overwritten and is not recovered here.
			report.DeletedEntriesObserved++
			if !options.IncludeDeleted {
				continue
			}
		}

		entry, include, buildErr := reader.buildEntry(entryNumber, mftEntry, options)
		if buildErr != nil {
			report.ErrorsObserved++
			report.addFinding("ntfs_entry_inspection_failed", "Una entrada MFT no pudo normalizarse; el resto del inventario continúa.")
			continue
		}
		if !include {
			continue
		}
		if err := emit(entry); err != nil {
			report.Status = StatusPartial
			report.MFTRecordsUnreported = logicalRecords - report.EntriesVisited
			report.addFinding("ntfs_scan_output_failed", "El destino de salida rechazó una entrada; el inventario se detuvo y el resultado queda parcial.")
			return report, fmt.Errorf("emit NTFS entry %d: %w", entryNumber, err)
		}
		if !entry.Deleted {
			if entry.Type == "directory" {
				report.DirectoriesObserved++
			} else {
				report.FilesObserved++
			}
		}
		if entry.LinuxMetadata != nil {
			report.WSLLinuxMetadataEntriesObserved++
		}
		if entry.PathStatus == "orphaned" {
			report.OrphanedEntriesObserved++
		}
		for _, stream := range entry.Streams {
			if stream.Name != "" {
				report.AlternateStreamsObserved++
			}
			if stream.Readability == "blocked" {
				report.UnreadableStreamsObserved++
			}
		}
	}

	if report.EntriesVisited < logicalRecords {
		report.MFTRecordsUnreported = logicalRecords - report.EntriesVisited
		report.Status = StatusPartial
		if maxEntries < logicalRecords && report.EntriesVisited >= maxEntries {
			report.addFinding("ntfs_scan_entry_limit_reached", "El inventario alcanzó el límite configurado antes de revisar todos los índices MFT lógicos anunciados; quedan registros sin inspeccionar.")
		} else if addressableRecords < logicalRecords {
			report.addFinding("ntfs_mft_addressable_capacity_short", "Los data runs permiten direccionar menos registros que los declarados por el tamaño lógico de $MFT; la lectura se detuvo en el límite seguro.")
		} else {
			report.addFinding("ntfs_scan_incomplete", "El inventario se detuvo antes de revisar todos los índices MFT lógicos anunciados.")
		}
		return report, nil
	}
	if !report.MFTDataRunsValid {
		report.Status = StatusPartial
		return report, nil
	}
	if report.ErrorsObserved > 0 {
		report.Status = StatusPartial
		report.addFinding("ntfs_entry_normalization_partial", "Una o más entradas MFT no pudieron normalizarse; los registros interpretados se conservan, pero el inventario no se declara completo.")
		return report, nil
	}
	report.Status = StatusAvailable
	report.addFinding("ntfs_scan_scope", "Se revisaron los registros lógicos declarados por $MFT::$DATA.RealSize; la capacidad asignada de los data runs se informa aparte. Los registros no interpretables se cuentan por separado; los slots inactivos sin metadatos no se consideran archivos borrados. La lista $MFT debe ser válida para declarar el recorrido completo; EFS/WOF y contenido sobrescrito siguen fuera de la recuperación.")
	return report, nil
}

func (reader *Reader) newScanReport(options ScanOptions) ScanReport {
	report := ScanReport{
		SchemaVersion:          SchemaVersion,
		MFTDataRunsValid:       false,
		GeneratedAt:            time.Now().UTC().Round(0),
		Status:                 StatusUnavailable,
		Filesystem:             "NTFS",
		Warnings:               []Finding{},
		IncludeDeleted:         options.IncludeDeleted,
		IncludeStreams:         options.IncludeStreams,
		IncludeLinuxMetadata:   options.IncludeLinuxMetadata,
		StrictValidation:       reader != nil && reader.strictValidation,
		LibraryReadOnly:        true,
		DiskWritesEnabled:      false,
		PhysicalReadOnlyProven: false,
		ScopeNote:              "Inventario NTFS desde una referencia acotada. Se informa la matriz de capacidades del formato y el estado observado de $UsnJrnl; la primera no demuestra que cada función esté habilitada o que se conserve historial. WSL POSIX se lee solo con IncludeLinuxMetadata y se normaliza sin exponer valores EA arbitrarios. EFS se detecta pero no se descifra sin claves; WOF/CompactOS se identifica sin reconstruir aquí el payload. Los registros borrados son metadatos candidatos, no contenido recuperado.",
	}
	if reader != nil && reader.volume != nil {
		report.VolumeBytes = reader.volumeBytes
		report.BytesPerSector = reader.volume.BytesPerSector()
		report.BytesPerCluster = reader.volume.BytesPerCluster()
		report.Capabilities = reader.volume.Capabilities()
		present, journalErr := reader.volume.HasChangeJournal()
		switch {
		case present && journalErr == nil:
			report.ChangeJournalStatus = "present"
		case errors.Is(journalErr, libntfs.ErrFileNotFound):
			report.ChangeJournalStatus = "absent"
		case journalErr != nil:
			report.ChangeJournalStatus = "unknown"
			report.addFinding("ntfs_change_journal_probe_failed", "No se pudo distinguir si $UsnJrnl está ausente o si su índice $Extend no es legible.")
		default:
			report.ChangeJournalStatus = "empty_or_sparse"
		}
	}
	return report
}

func (report *ScanReport) addFinding(code, message string) {
	if report == nil {
		return
	}
	for _, finding := range report.Warnings {
		if finding.Code == code {
			return
		}
	}
	if len(report.Warnings) < 32 {
		report.Warnings = append(report.Warnings, Finding{Code: code, Message: message})
	}
}

func (reader *Reader) buildEntry(
	entryNumber uint64,
	mftEntry *libntfs.MFTEntry,
	options ScanOptions,
) (Entry, bool, error) {
	if mftEntry == nil {
		return Entry{}, false, errors.New("nil MFT entry")
	}
	entry := Entry{
		Identity: FileIdentity{
			RecordNumber:   entryNumber,
			SequenceNumber: mftEntry.SequenceNum,
		},
		Type:          "file",
		Deleted:       !mftEntry.IsInUse(),
		HardLinkCount: mftEntry.HardLinkCount,
		Names:         []NameLink{},
		Warnings:      []Finding{},
	}
	if mftEntry.IsDirectory() {
		entry.Type = "directory"
	}

	filename, nameErr := mftEntry.GetFileName()
	if nameErr == nil && filename != nil {
		entry.Name = filename.Name
		entry.ParentReference = filename.ParentDirectory
		entry.ParentSequence = filename.ParentSeqNum
		var pathFinding *Finding
		entry.Path, entry.PathStatus, pathFinding = reader.resolveEntryPath(entryNumber, filename)
		if pathFinding != nil {
			entry.Warnings = append(entry.Warnings, *pathFinding)
		}
	} else {
		entry.Path = fmt.Sprintf("/$ORPHAN/%d", entryNumber)
		entry.PathStatus = "orphaned"
		entry.Warnings = append(entry.Warnings, Finding{
			Code:    "ntfs_path_reconstruction_failed",
			Message: "No se pudo leer un atributo $FILE_NAME válido; la entrada se conserva con identidad MFT y sin ruta inventada.",
		})
	}

	names, namesErr := mftEntry.FileNames()
	for _, name := range names {
		if name == nil {
			continue
		}
		entry.Names = append(entry.Names, NameLink{
			Name:            name.Name,
			Namespace:       namespaceName(name.Namespace),
			ParentReference: name.ParentDirectory,
			ParentSequence:  name.ParentSeqNum,
			CreatedAt:       nonZeroTime(name.CreateTime),
			ModifiedAt:      nonZeroTime(name.ModifyTime),
			MFTChangedAt:    nonZeroTime(name.MFTChangeTime),
			AccessedAt:      nonZeroTime(name.AccessTime),
		})
	}
	if namesErr != nil {
		entry.Warnings = append(entry.Warnings, Finding{
			Code:    "ntfs_file_name_attribute_partial",
			Message: "No se pudieron interpretar todos los atributos $FILE_NAME de esta entrada.",
		})
	}
	if si, err := mftEntry.GetStandardInformation(); err == nil && si != nil {
		entry.Attributes = si.FileAttributes
		entry.CreatedAt = nonZeroTime(si.CreateTime)
		entry.ModifiedAt = nonZeroTime(si.ModifyTime)
		entry.MFTChangedAt = nonZeroTime(si.MFTChangeTime)
		entry.AccessedAt = nonZeroTime(si.AccessTime)
	}

	if entry.Deleted {
		if options.IncludeStreams {
			entry.Streams = deletedStreamMetadata(mftEntry)
		}
		return entry, options.IncludeDeleted, nil
	}

	file, err := reader.volume.Open(entryNumber)
	if err != nil {
		entry.Warnings = append(entry.Warnings, Finding{
			Code:    "ntfs_file_open_failed",
			Message: "La entrada MFT está marcada como activa, pero no se pudo abrir su contenido.",
		})
		return entry, true, nil
	}
	if file.SequenceNumber() != entry.Identity.SequenceNumber {
		return Entry{}, false, ErrIdentityChanged
	}
	if file.Size() > 0 {
		entry.SizeBytes = uint64(file.Size())
	}
	if options.IncludeLinuxMetadata {
		attributes, metadataErr := file.LinuxAttributes()
		if metadataErr != nil {
			entry.Warnings = append(entry.Warnings, Finding{
				Code:    "ntfs_wsl_linux_metadata_unavailable",
				Message: "No se pudo interpretar la metadata POSIX WSL de esta entrada; los atributos originales no se exportaron.",
			})
		} else if attributes != nil {
			entry.LinuxMetadata = summarizeWSLLinuxMetadata(attributes)
		}
	}
	if file.IsReparsePoint() {
		reparse, reparseErr := file.ReparsePoint()
		if reparseErr != nil {
			entry.Warnings = append(entry.Warnings, Finding{
				Code:    "ntfs_reparse_point_inspection_failed",
				Message: "La entrada declara un reparse point, pero su etiqueta no pudo interpretarse; no se siguió el destino.",
			})
		} else if reparse != nil {
			_, _, targetAvailable := reparse.Target()
			entry.ReparsePoint = &ReparsePointInfo{
				TagName:         reparse.TagName(),
				TagValue:        reparse.ReparseType,
				MicrosoftOwned:  reparse.IsMicrosoft(),
				Relative:        reparse.IsRelative(),
				TargetAvailable: targetAvailable,
			}
		}
	}
	if options.IncludeStreams && !mftEntry.IsDirectory() {
		for _, stream := range file.Streams() {
			readability := "readable"
			blocking := ""
			if !stream.Support.Readable {
				readability = "blocked"
				if stream.Support.BlockingError != nil {
					blocking = stream.Support.BlockingError.Error()
				}
			}
			streamReport := Stream{
				Name:           stream.Name,
				SizeBytes:      stream.Size,
				AllocatedBytes: stream.AllocatedSize,
				Resident:       stream.Resident,
				Readability:    readability,
				Sparse:         stream.Support.Sparse,
				Compressed:     stream.Support.Compressed,
				Encrypted:      stream.Support.Encrypted,
				WOFCompressed:  stream.Support.WOFCompressed,
				BlockingError:  blocking,
			}
			streamFile, streamErr := file.OpenStream(stream.Name)
			if streamErr == nil {
				fragments, fragmentErr := streamFile.Fragments()
				if fragmentErr == nil {
					streamReport.FragmentationAvailable = true
					streamReport.Fragmented = streamFile.IsFragmented()
					for _, fragment := range fragments {
						switch {
						case fragment.Sparse:
							streamReport.SparseExtentCount++
						case fragment.Resident:
							streamReport.ResidentExtentCount++
						default:
							streamReport.AllocatedExtentCount++
						}
					}
				} else {
					entry.Warnings = append(entry.Warnings, Finding{
						Code:    "ntfs_stream_fragmentation_unavailable",
						Message: "No se pudo consultar el mapa de fragmentos de uno de los streams; se conserva el inventario de nombres y tamaños.",
					})
				}
			} else {
				entry.Warnings = append(entry.Warnings, Finding{
					Code:    "ntfs_stream_open_for_fragmentation_failed",
					Message: "No se pudo abrir un stream para inspeccionar su fragmentación; su lectura no fue modificada.",
				})
			}
			entry.Streams = append(entry.Streams, streamReport)
		}
	}
	return entry, true, nil
}

// resolveEntryPath rebuilds a path while validating each parent directory's
// MFT sequence number. libntfs.PathFor follows record numbers but does not
// validate the separate ParentSeqNum field from $FILE_NAME; a reused directory
// record must therefore degrade to an orphan path instead of a false path.
func (reader *Reader) resolveEntryPath(
	entryNumber uint64,
	filename *libntfs.FileName,
) (string, string, *Finding) {
	orphan := fmt.Sprintf("/$ORPHAN/%d", entryNumber)
	if entryNumber == libntfs.MFTEntryRoot {
		return "/", "reconstructed", nil
	}
	if filename == nil || filename.Name == "" {
		return orphan, "orphaned", &Finding{
			Code:    "ntfs_path_reconstruction_failed",
			Message: "La entrada no contiene un nombre de archivo utilizable.",
		}
	}

	parts := make([]string, 0, 8)
	parts = append(parts, filename.Name)
	parentNumber := filename.ParentDirectory
	parentSequence := filename.ParentSeqNum
	seen := map[uint64]struct{}{entryNumber: {}}

	for depth := 0; depth < maxNTFSPathDepth; depth++ {
		if _, exists := seen[parentNumber]; exists {
			return orphan, "orphaned", &Finding{
				Code:    "ntfs_parent_cycle_detected",
				Message: "La cadena de directorios contiene un ciclo; no se construyó una ruta potencialmente falsa.",
			}
		}
		seen[parentNumber] = struct{}{}

		parent, err := reader.volume.GetMFTEntry(parentNumber)
		if err != nil || parent == nil || !parent.IsInUse() ||
			parent.SequenceNum != parentSequence || !parent.IsDirectory() {
			return orphan, "orphaned", &Finding{
				Code:    "ntfs_parent_reference_stale",
				Message: "El directorio padre no existe, no está activo, no es un directorio o su secuencia MFT no coincide; la ruta no se considera confiable.",
			}
		}
		if parentNumber == libntfs.MFTEntryRoot {
			return "/" + strings.Join(reverseStrings(parts), "/"), "reconstructed", nil
		}

		parentName, err := parent.GetFileName()
		if err != nil || parentName == nil || parentName.Name == "" {
			return orphan, "orphaned", &Finding{
				Code:    "ntfs_parent_name_unavailable",
				Message: "No se pudo reconstruir el nombre de un directorio padre; la entrada se conserva sin ruta inventada.",
			}
		}
		parts = append(parts, parentName.Name)
		parentNumber = parentName.ParentDirectory
		parentSequence = parentName.ParentSeqNum
	}

	return orphan, "orphaned", &Finding{
		Code:    "ntfs_path_depth_limit_reached",
		Message: "La cadena de directorios superó el límite de profundidad; se conserva la identidad MFT sin construir una ruta parcial engañosa.",
	}
}

const maxNTFSPathDepth = 256

func reverseStrings(values []string) []string {
	reversed := make([]string, len(values))
	for index := range values {
		reversed[len(values)-1-index] = values[index]
	}
	return reversed
}

func deletedStreamMetadata(entry *libntfs.MFTEntry) []Stream {
	attrs := entry.DataStreams()
	streams := make([]Stream, 0, len(attrs))
	for _, attr := range attrs {
		if attr == nil {
			continue
		}
		name := ""
		var size, allocated uint64
		resident := false
		if attr.Resident != nil {
			name = attr.Resident.Name
			size = uint64(len(attr.Resident.Value))
			allocated = size
			resident = true
		} else if attr.NonResident != nil {
			name = attr.NonResident.Name
			size = attr.NonResident.RealSize
			allocated = attr.NonResident.AllocatedSize
		}
		streams = append(streams, Stream{
			Name:           name,
			SizeBytes:      size,
			AllocatedBytes: allocated,
			Resident:       resident,
			Readability:    "not_attempted_deleted_metadata_only",
		})
	}
	return streams
}

func namespaceName(namespace uint8) string {
	switch namespace {
	case libntfs.NamespacePOSIX:
		return "posix"
	case libntfs.NamespaceWin32:
		return "win32"
	case libntfs.NamespaceDOS:
		return "dos_8_3"
	case libntfs.NamespaceWinDOS:
		return "windos"
	default:
		return "unknown"
	}
}

func nonZeroTime(value time.Time) *time.Time {
	if value.IsZero() {
		return nil
	}
	copyValue := value
	return &copyValue
}

func summarizeWSLLinuxMetadata(attributes *libntfs.LinuxAttributes) *WSLLinuxMetadata {
	if attributes == nil {
		return nil
	}
	source := "wsl2_lxattrb"
	if attributes.FromLegacyAttributes {
		source = "wsl1_legacy_attributes"
	}
	return &WSLLinuxMetadata{
		Source:      source,
		Version:     attributes.Version,
		Mode:        attributes.Mode,
		ModeString:  attributes.ModeString(),
		Permissions: attributes.Permissions(),
		FileType:    attributes.FileType(),
		UID:         attributes.UID,
		GID:         attributes.GID,
		DeviceID:    attributes.DeviceID,
		AccessedAt:  nonZeroTime(attributes.AccessTime),
		ModifiedAt:  nonZeroTime(attributes.ModifyTime),
		ChangedAt:   nonZeroTime(attributes.ChangeTime),
	}
}

// CopyStream copies one NTFS $DATA stream in bounded chunks and returns its
// SHA-256 digest. It never buffers the whole file. maximumBytes=0 means no
// content-size cap; callers should normally supply an operational policy limit.
func (reader *Reader) CopyStream(
	ctx context.Context,
	identity FileIdentity,
	streamName string,
	destination io.Writer,
	maximumBytes uint64,
) (uint64, string, error) {
	if destination == nil {
		return 0, "", errors.New("NTFS stream destination is nil")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return 0, "", err
	}

	reader.mu.RLock()
	defer reader.mu.RUnlock()
	if reader.closed || reader.volume == nil {
		return 0, "", ErrReaderClosed
	}
	entry, err := reader.volume.GetMFTEntry(identity.RecordNumber)
	if err != nil {
		return 0, "", err
	}
	if entry.SequenceNum != identity.SequenceNumber {
		return 0, "", ErrIdentityChanged
	}
	if !entry.IsInUse() {
		return 0, "", ErrFileNotActive
	}
	if entry.IsDirectory() {
		return 0, "", ErrNotRegularFile
	}
	file, err := reader.volume.Open(identity.RecordNumber)
	if err != nil {
		return 0, "", err
	}
	if file.SequenceNumber() != identity.SequenceNumber {
		return 0, "", ErrIdentityChanged
	}
	selected := file
	if streamName != "" {
		selected, err = file.OpenStream(streamName)
		if err != nil {
			return 0, "", err
		}
	}
	support := selected.ReadSupport()
	if !support.Readable {
		if support.BlockingError != nil {
			return 0, "", fmt.Errorf("%w: %v", ErrStreamUnreadable, support.BlockingError)
		}
		return 0, "", ErrStreamUnreadable
	}
	if selected.Size() < 0 {
		return 0, "", errors.New("NTFS stream has a negative reported size")
	}
	expected := uint64(selected.Size())
	if maximumBytes > 0 && expected > maximumBytes {
		return 0, "", ErrCopyLimit
	}

	digest := sha256.New()
	output := io.MultiWriter(destination, digest)
	buffer := make([]byte, CopyChunkBytes)
	var copied uint64
	for copied < expected {
		if err := ctx.Err(); err != nil {
			return copied, "", err
		}
		length := uint64(len(buffer))
		if remaining := expected - copied; remaining < length {
			length = remaining
		}
		n, readErr := selected.ReadAt(buffer[:int(length)], int64(copied))
		if n > 0 {
			written, writeErr := output.Write(buffer[:n])
			copied += uint64(written)
			if writeErr != nil {
				return copied, "", writeErr
			}
			if written != n {
				return copied, "", io.ErrShortWrite
			}
		}
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			return copied, "", readErr
		}
		if n == 0 {
			if errors.Is(readErr, io.EOF) {
				return copied, "", io.ErrUnexpectedEOF
			}
			return copied, "", io.ErrNoProgress
		}
	}
	return copied, hex.EncodeToString(digest.Sum(nil)), nil
}
