package ntfsread

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"time"

	libntfs "github.com/aoiflux/libntfs"
)

const (
	USNSchemaVersion       = "1.0.0"
	DefaultUSNMaxBytes     = uint64(16 << 20)
	HardUSNMaxBytes        = uint64(128 << 20)
	DefaultUSNMaxRecords   = uint64(25_000)
	HardUSNMaxRecords      = uint64(250_000)
	usnReadChunkBytes      = 64 << 10
	usnRecordAlignment     = 8
)

type USNScanOptions struct {
	// Since filters timestamped V2/V3 records. V4 records have no timestamp
	// and are retained with TimestampAvailable=false rather than guessed.
	Since time.Time
	MaxBytes uint64
	MaxRecords uint64
}

type USNIdentity struct {
	RecordNumber uint64 `json:"record_number"`
	SequenceNumber uint16 `json:"sequence_number"`
}

type USNEvent struct {
	USN int64 `json:"usn"`
	MajorVersion uint16 `json:"major_version"`
	MinorVersion uint16 `json:"minor_version"`
	Timestamp *time.Time `json:"timestamp,omitempty"`
	TimestampAvailable bool `json:"timestamp_available"`
	File USNIdentity `json:"file"`
	Parent USNIdentity `json:"parent"`
	Name string `json:"name,omitempty"`
	Directory bool `json:"directory"`
	ReasonBits uint32 `json:"reason_bits"`
	Reasons []string `json:"reasons"`
	CurrentMFTState string `json:"current_mft_state"`
	CurrentPath string `json:"current_path,omitempty"`
	ParentMFTState string `json:"parent_mft_state"`
}

type USNScanReport struct {
	SchemaVersion string `json:"schema_version"`
	GeneratedAt time.Time `json:"generated_at"`
	Status string `json:"status"`
	VolumeBytes uint64 `json:"volume_bytes"`
	JournalBytes uint64 `json:"journal_bytes"`
	BytesRead uint64 `json:"bytes_read"`
	MaxBytes uint64 `json:"max_bytes"`
	MaxRecords uint64 `json:"max_records"`
	Since *time.Time `json:"since,omitempty"`
	FirstAllocatedOffset uint64 `json:"first_allocated_offset"`
	SparseBytesSkipped uint64 `json:"sparse_bytes_skipped"`
	SparseGapsObserved uint64 `json:"sparse_gaps_observed"`
	RecordsParsed uint64 `json:"records_parsed"`
	RecordsEmitted uint64 `json:"records_emitted"`
	RecordsBeforeWindow uint64 `json:"records_before_window"`
	RecordsWithUnknownTimestamp uint64 `json:"records_with_unknown_timestamp"`
	RecordsV4 uint64 `json:"records_v4"`
	RecordsMalformed uint64 `json:"records_malformed"`
	IncompleteTailBytes uint64 `json:"incomplete_tail_bytes"`
	FirstUSN *int64 `json:"first_usn,omitempty"`
	LastUSN *int64 `json:"last_usn,omitempty"`
	EarliestObservedAt *time.Time `json:"earliest_observed_at,omitempty"`
	LatestObservedAt *time.Time `json:"latest_observed_at,omitempty"`
	MFTCurrentMatches uint64 `json:"mft_current_matches"`
	MFTSequenceMismatches uint64 `json:"mft_sequence_mismatches"`
	MFTInactiveMatches uint64 `json:"mft_inactive_matches"`
	MFTUnavailable uint64 `json:"mft_unavailable"`
	ByteLimitReached bool `json:"byte_limit_reached"`
	RecordLimitReached bool `json:"record_limit_reached"`
	LibraryReadOnly bool `json:"library_read_only"`
	DiskWritesEnabled bool `json:"disk_writes_enabled"`
	PhysicalReadOnlyProven bool `json:"physical_read_only_proven"`
	Warnings []Finding `json:"warnings"`
	ScopeNote string `json:"scope_note"`
}

type usnStreamReader interface {
	io.ReaderAt
	Size() int64
	Fragments() ([]libntfs.FileFragment, error)
	ReadSupport() libntfs.FileReadSupport
	IsCompressed() bool
	IsEncrypted() bool
}

var errUSNRecordLimit = errors.New("USN record limit reached")

// ScanUSNJournal reads the NTFS change journal as bounded, read-only evidence.
// The journal is scanned in stream order; it is never loaded into memory whole.
func (reader *Reader) ScanUSNJournal(
	ctx context.Context,
	options USNScanOptions,
	emit func(USNEvent) error,
) (USNScanReport, error) {
	report := newUSNScanReport(reader, options)
	if emit == nil {
		report.Status = StatusUnavailable
		addUSNFinding(&report, "ntfs_usn_callback_missing", "No se proporcionó un destino para la cronología USN.")
		return report, errors.New("USN scan callback is nil")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		report.Status = StatusPartial
		addUSNFinding(&report, "ntfs_usn_cancelled", "La lectura del diario se canceló antes de comenzar.")
		return report, err
	}
	if err := validateUSNOptions(&options); err != nil {
		report.Status = StatusUnsupported
		addUSNFinding(&report, "ntfs_usn_limits_invalid", "Los límites solicitados superan el rango admitido para la cronología USN.")
		return report, err
	}
	report.MaxBytes = options.MaxBytes
	report.MaxRecords = options.MaxRecords

	if reader == nil {
		report.Status = StatusUnavailable
		addUSNFinding(&report, "ntfs_reader_unavailable", "El lector NTFS no está disponible.")
		return report, ErrReaderClosed
	}

	reader.mu.RLock()
	defer reader.mu.RUnlock()
	if reader.closed || reader.volume == nil {
		report.Status = StatusUnavailable
		addUSNFinding(&report, "ntfs_reader_closed", "El lector NTFS ya está cerrado.")
		return report, ErrReaderClosed
	}
	if !reader.volume.IsReadOnly() || reader.volume.IsWritable() {
		report.Status = StatusUnavailable
		addUSNFinding(&report, "ntfs_usn_read_only_unverified", "La biblioteca no confirmó el modo de solo lectura; no se abrió el diario.")
		return report, errors.New("NTFS volume is not enforced read-only")
	}
	report.LibraryReadOnly = true

	journal, err := reader.volume.OpenUSNJournal()
	if err != nil {
		report.Status = StatusUnavailable
		addUSNFinding(&report, "ntfs_usn_journal_unavailable", "No se pudo abrir $UsnJrnl:$J; el volumen puede no tener el diario o su índice no ser legible.")
		return report, err
	}
	support := journal.ReadSupport()
	if !support.Readable || journal.IsCompressed() || journal.IsEncrypted() {
		report.Status = StatusUnsupported
		addUSNFinding(&report, "ntfs_usn_stream_unreadable", "El stream $J está cifrado, comprimido o no es legible mediante la biblioteca.")
		return report, errors.New("NTFS USN journal stream is not readable")
	}

	cache := make(map[FileIdentity]usnMFTMatch)
	scanReport, scanErr := scanUSNJournalStream(ctx, journal, options, func(record *libntfs.USNRecord) error {
		event := USNEvent{
			USN: record.USN,
			MajorVersion: record.MajorVersion,
			MinorVersion: record.MinorVersion,
			Name: record.Name,
			Directory: record.IsDirectory(),
			ReasonBits: record.Reason,
			Reasons: record.ReasonNames(),
			File: USNIdentity{RecordNumber: record.FileReference, SequenceNumber: record.FileSequence},
			Parent: USNIdentity{RecordNumber: record.ParentReference, SequenceNumber: record.ParentSequence},
			TimestampAvailable: !record.Timestamp.IsZero(),
		}
		if event.TimestampAvailable {
			stamp := record.Timestamp.UTC()
			event.Timestamp = &stamp
		}
		fileMatch := reader.resolveUSNIdentity(FileIdentity{
			RecordNumber: record.FileReference,
			SequenceNumber: record.FileSequence,
		}, cache)
		event.CurrentMFTState = fileMatch.State
		event.CurrentPath = fileMatch.Path
		parentMatch := reader.resolveUSNIdentity(FileIdentity{
			RecordNumber: record.ParentReference,
			SequenceNumber: record.ParentSequence,
		}, cache)
		event.ParentMFTState = parentMatch.State

		switch fileMatch.State {
		case "current_match":
			scanReport.MFTCurrentMatches++
		case "sequence_mismatch":
			scanReport.MFTSequenceMismatches++
		case "matching_sequence_inactive":
			scanReport.MFTInactiveMatches++
		default:
			scanReport.MFTUnavailable++
		}
		return emit(event)
	})
	mergeUSNReport(&report, scanReport)
	report.VolumeBytes = reader.volumeBytes
	if scanErr != nil {
		if errors.Is(scanErr, context.Canceled) {
			report.Status = StatusPartial
			addUSNFinding(&report, "ntfs_usn_cancelled", "La lectura del diario se canceló; los eventos emitidos y los contadores indican la cobertura obtenida.")
		} else if errors.Is(scanErr, errUSNRecordLimit) {
			report.RecordLimitReached = true
			report.Status = StatusPartial
			addUSNFinding(&report, "ntfs_usn_record_limit_reached", "Se alcanzó el máximo de registros configurado antes de terminar el diario.")
			scanErr = nil
		} else {
			report.Status = StatusPartial
			addUSNFinding(&report, "ntfs_usn_read_failed", "La lectura del diario se interrumpió; los eventos anteriores se conservan como evidencia parcial.")
		}
	}
	if report.ByteLimitReached {
		report.Status = StatusPartial
		addUSNFinding(&report, "ntfs_usn_byte_limit_reached", "Se alcanzó el presupuesto de bytes antes de terminar las regiones asignadas del diario.")
	}
	if report.SparseBytesSkipped > 0 {
		report.Status = StatusPartial
		addUSNFinding(&report, "ntfs_usn_retention_gap", "El stream $J contiene regiones sparse no leídas; el diario no conserva una cronología continua desde el inicio del volumen.")
	}
	if report.RecordsMalformed > 0 || report.IncompleteTailBytes > 0 {
		report.Status = StatusPartial
		addUSNFinding(&report, "ntfs_usn_records_incomplete", "Se encontraron registros dañados o un último registro incompleto; no se interpretaron como eventos válidos.")
	}
	if report.RecordsWithUnknownTimestamp > 0 && options.Since.IsZero() == false {
		addUSNFinding(&report, "ntfs_usn_v4_time_unavailable", "Los registros USN V4 no contienen timestamp; se incluyen identificados como tiempo no disponible y no se les aplica el filtro temporal.")
	}
	return report, scanErr
}

type usnMFTMatch struct {
	State string
	Path string
}

func (reader *Reader) resolveUSNIdentity(identity FileIdentity, cache map[FileIdentity]usnMFTMatch) usnMFTMatch {
	if identity.RecordNumber == 0 && identity.SequenceNumber == 0 {
		return usnMFTMatch{State: "not_provided"}
	}
	if match, ok := cache[identity]; ok {
		return match
	}
	entry, err := reader.volume.GetMFTEntry(identity.RecordNumber)
	if err != nil || entry == nil {
		match := usnMFTMatch{State: "unavailable"}
		cache[identity] = match
		return match
	}
	if entry.SequenceNum != identity.SequenceNumber {
		match := usnMFTMatch{State: "sequence_mismatch"}
		cache[identity] = match
		return match
	}
	if !entry.IsInUse() {
		match := usnMFTMatch{State: "matching_sequence_inactive"}
		cache[identity] = match
		return match
	}
	path, pathErr := reader.volume.PathFor(identity.RecordNumber)
	if pathErr != nil {
		path = ""
	}
	match := usnMFTMatch{State: "current_match", Path: path}
	cache[identity] = match
	return match
}

func newUSNScanReport(reader *Reader, options USNScanOptions) USNScanReport {
	report := USNScanReport{
		SchemaVersion: USNSchemaVersion,
		GeneratedAt: time.Now().UTC(),
		Status: StatusAvailable,
		LibraryReadOnly: false,
		DiskWritesEnabled: false,
		PhysicalReadOnlyProven: false,
		Warnings: []Finding{},
		ScopeNote: "La cronología proviene solo de los registros USN que permanecen en $UsnJrnl:$J y se pudieron leer dentro de los límites. USN registra motivos de cambio, no el contenido de archivos ni necesariamente cada operación individual. Los registros V4 no incluyen timestamp ni nombre. El join MFT muestra el estado actual del registro y solo coincide cuando número y secuencia son iguales; la ruta actual no es la ruta histórica. El diario puede haberse creado, rotado, truncado o borrado y no demuestra actividad anterior a la retención disponible. El parser no escribe; la exclusividad y protección física del medio no están demostradas.",
	}
	if !options.Since.IsZero() {
		since := options.Since.UTC()
		report.Since = &since
	}
	return report
}

func validateUSNOptions(options *USNScanOptions) error {
	if options.MaxBytes == 0 {
		options.MaxBytes = DefaultUSNMaxBytes
	}
	if options.MaxRecords == 0 {
		options.MaxRecords = DefaultUSNMaxRecords
	}
	if options.MaxBytes < 1 || options.MaxBytes > HardUSNMaxBytes ||
		options.MaxRecords < 1 || options.MaxRecords > HardUSNMaxRecords {
		return fmt.Errorf("USN limits outside supported range")
	}
	if !options.Since.IsZero() {
		options.Since = options.Since.UTC()
	}
	return nil
}

func addUSNFinding(report *USNScanReport, code, message string) {
	for _, finding := range report.Warnings {
		if finding.Code == code {
			return
		}
	}
	report.Warnings = append(report.Warnings, Finding{Code: code, Message: message})
}

func mergeUSNReport(target *USNScanReport, source USNScanReport) {
	target.JournalBytes = source.JournalBytes
	target.BytesRead = source.BytesRead
	target.FirstAllocatedOffset = source.FirstAllocatedOffset
	target.SparseBytesSkipped = source.SparseBytesSkipped
	target.SparseGapsObserved = source.SparseGapsObserved
	target.RecordsParsed = source.RecordsParsed
	target.RecordsEmitted = source.RecordsEmitted
	target.RecordsBeforeWindow = source.RecordsBeforeWindow
	target.RecordsWithUnknownTimestamp = source.RecordsWithUnknownTimestamp
	target.RecordsV4 = source.RecordsV4
	target.RecordsMalformed = source.RecordsMalformed
	target.IncompleteTailBytes = source.IncompleteTailBytes
	target.FirstUSN = source.FirstUSN
	target.LastUSN = source.LastUSN
	target.EarliestObservedAt = source.EarliestObservedAt
	target.LatestObservedAt = source.LatestObservedAt
	target.ByteLimitReached = source.ByteLimitReached
	target.RecordLimitReached = source.RecordLimitReached
	target.Warnings = append(target.Warnings, source.Warnings...)
}

func (reader *Reader) scanUSNJoinPlaceholder() {
	// Kept out of the public API; joining is performed while streaming events.
}

type usnRecordStream interface {
	io.ReaderAt
	Size() int64
	Fragments() ([]libntfs.FileFragment, error)
}

func scanUSNJournalStream(
	ctx context.Context,
	journal usnRecordStream,
	options USNScanOptions,
	emit func(*libntfs.USNRecord) error,
) (USNScanReport, error) {
	report := USNScanReport{Status: StatusAvailable, Warnings: []Finding{}}
	if journal == nil || emit == nil {
		report.Status = StatusUnavailable
		return report, errors.New("invalid USN stream scan selection")
	}
	size := journal.Size()
	if size < 0 {
		report.Status = StatusCorrupt
		addUSNFinding(&report, "ntfs_usn_stream_size_invalid", "El tamaño lógico del stream $J es negativo.")
		return report, nil
	}
	report.JournalBytes = uint64(size)
	if size == 0 {
		return report, nil
	}
	fragments, err := journal.Fragments()
	if err != nil {
		report.Status = StatusPartial
		addUSNFinding(&report, "ntfs_usn_fragments_unavailable", "No se pudo validar el mapa de asignación de $J; no se recorrió el stream completo sin límites.")
		return report, err
	}
	if len(fragments) == 0 {
		report.Status = StatusPartial
		addUSNFinding(&report, "ntfs_usn_fragments_missing", "El stream $J anuncia bytes pero no expone fragmentos legibles.")
		return report, nil
	}

	var (
		expectedOffset int64
		carry []byte
		stop bool
	)
	chunk := make([]byte, usnReadChunkBytes)
	for fragmentIndex, fragment := range fragments {
		if stop {
			break
		}
		if err := ctx.Err(); err != nil {
			return report, err
		}
		if fragment.Length <= 0 || fragment.FileOffset < 0 ||
			fragment.FileOffset > math.MaxInt64-fragment.Length ||
			fragment.FileOffset+fragment.Length > size {
			report.Status = StatusPartial
			addUSNFinding(&report, "ntfs_usn_fragment_out_of_bounds", "El mapa de fragmentos de $J contiene una región fuera de sus límites lógicos; se omitió.")
			continue
		}
		end := fragment.FileOffset + fragment.Length
		if fragment.FileOffset < expectedOffset {
			report.Status = StatusPartial
			addUSNFinding(&report, "ntfs_usn_fragment_overlap", "El mapa de fragmentos de $J contiene regiones solapadas o fuera de orden; se omitió la región ambigua.")
			continue
		}
		if fragment.FileOffset > expectedOffset {
			gap := uint64(fragment.FileOffset - expectedOffset)
			report.SparseBytesSkipped += gap
			report.SparseGapsObserved++
			carry = nil
		}
		if fragment.Sparse {
			report.SparseBytesSkipped += uint64(fragment.Length)
			report.SparseGapsObserved++
			carry = nil
			expectedOffset = end
			continue
		}
		if report.FirstAllocatedOffset == 0 && fragment.FileOffset > 0 {
			report.FirstAllocatedOffset = uint64(fragment.FileOffset)
		}
		contiguousNext := false
		if fragmentIndex+1 < len(fragments) {
			next := fragments[fragmentIndex+1]
			contiguousNext = !next.Sparse && next.Length > 0 && next.FileOffset == end
		}

		position := fragment.FileOffset
		for position < end {
			if err := ctx.Err(); err != nil {
				return report, err
			}
			if report.BytesRead >= options.MaxBytes {
				report.ByteLimitReached = true
				stop = true
				break
			}
			remaining := end - position
			readLength := int64(len(chunk))
			if remaining < readLength {
				readLength = remaining
			}
			budget := options.MaxBytes - report.BytesRead
			if uint64(readLength) > budget {
				readLength = int64(budget)
			}
			if readLength <= 0 {
				report.ByteLimitReached = true
				stop = true
				break
			}
			n, readErr := journal.ReadAt(chunk[:int(readLength)], position)
			if n > 0 {
				report.BytesRead += uint64(n)
				data := make([]byte, 0, len(carry)+n)
				data = append(data, carry...)
				data = append(data, chunk[:n]...)
				finalChunkOfFragment := position+int64(n) >= end
				allowTail := finalChunkOfFragment && !contiguousNext
				consumed, walkErr := walkUSNBuffer(ctx, data, allowTail, &report, options, emit)
				if walkErr != nil {
					if errors.Is(walkErr, errUSNRecordLimit) {
						report.RecordLimitReached = true
						stop = true
						carry = nil
						break
					}
					return report, walkErr
				}
				carry = append(carry[:0], data[consumed:]...)
				if allowTail && len(carry) > 0 {
					report.IncompleteTailBytes += uint64(len(carry))
					carry = nil
				}
				position += int64(n)
			}
			if readErr != nil && !(errors.Is(readErr, io.EOF) && position >= end) {
				report.Status = StatusPartial
				addUSNFinding(&report, "ntfs_usn_short_read", "No se pudo leer una región asignada completa de $J.")
				stop = true
				break
			}
			if n == 0 {
				report.Status = StatusPartial
				addUSNFinding(&report, "ntfs_usn_no_progress", "La lectura de $J no avanzó dentro de una región asignada.")
				stop = true
				break
			}
			if uint64(n) < uint64(readLength) {
				report.Status = StatusPartial
				addUSNFinding(&report, "ntfs_usn_short_read", "La lectura de $J terminó antes del límite de la región asignada.")
				stop = true
				break
			}
		}
		expectedOffset = end
		if stop {
			break
		}
	}
	if !stop && len(carry) > 0 {
		report.IncompleteTailBytes += uint64(len(carry))
	}
	if !stop && expectedOffset < size {
		gap := uint64(size - expectedOffset)
		report.SparseBytesSkipped += gap
		report.SparseGapsObserved++
	}
	if report.SparseBytesSkipped > 0 || report.RecordsMalformed > 0 || report.IncompleteTailBytes > 0 {
		report.Status = StatusPartial
	}
	return report, nil
}

func walkUSNBuffer(
	ctx context.Context,
	data []byte,
	allowTail bool,
	report *USNScanReport,
	options USNScanOptions,
	emit func(*libntfs.USNRecord) error,
) (int, error) {
	offset := 0
	steps := 0
	for offset+4 <= len(data) {
		if steps%4096 == 0 {
			if err := ctx.Err(); err != nil {
				return offset, err
			}
		}
		steps++
		if data[offset] == 0 && data[offset+1] == 0 && data[offset+2] == 0 && data[offset+3] == 0 {
			offset += usnRecordAlignment
			continue
		}
		record, consumed, err := libntfs.ParseUSNRecord(data[offset:])
		if errors.Is(err, io.ErrUnexpectedEOF) {
			if allowTail {
				return offset, nil
			}
			return offset, nil
		}
		if err != nil {
			report.RecordsMalformed++
			if consumed >= libntfs.USNRecordV4HeaderSize {
				offset += alignUSN(consumed)
			} else {
				offset += usnRecordAlignment
			}
			continue
		}
		if report.RecordsParsed >= options.MaxRecords {
			return offset, errUSNRecordLimit
		}
		report.RecordsParsed++
		if report.FirstUSN == nil {
			value := record.USN
			report.FirstUSN = &value
		}
		value := record.USN
		report.LastUSN = &value
		if record.MajorVersion == 4 {
			report.RecordsV4++
		}
		if !record.Timestamp.IsZero() {
			stamp := record.Timestamp.UTC()
			if report.EarliestObservedAt == nil || stamp.Before(*report.EarliestObservedAt) {
				copyStamp := stamp
				report.EarliestObservedAt = &copyStamp
			}
			if report.LatestObservedAt == nil || stamp.After(*report.LatestObservedAt) {
				copyStamp := stamp
				report.LatestObservedAt = &copyStamp
			}
			if !options.Since.IsZero() && stamp.Before(options.Since) {
				report.RecordsBeforeWindow++
				offset += alignUSN(consumed)
				continue
			}
		} else {
			report.RecordsWithUnknownTimestamp++
		}
		if err := emit(record); err != nil {
			return offset, err
		}
		report.RecordsEmitted++
		offset += alignUSN(consumed)
	}
	if offset < len(data) && allowTail && len(data)-offset < 4 {
		return offset, nil
	}
	return offset, nil
}

func alignUSN(value int) int {
	return (value + usnRecordAlignment - 1) &^ (usnRecordAlignment - 1)
}
