package ntfsread

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	libntfs "github.com/aoiflux/libntfs"
)

const (
	USNSchemaVersion     = "1.0.0"
	DefaultUSNMaxBytes   = uint64(16 << 20)
	HardUSNMaxBytes      = uint64(128 << 20)
	DefaultUSNMaxRecords = uint64(25_000)
	HardUSNMaxRecords    = uint64(250_000)
	usnReadChunkBytes    = 64 << 10
	usnRecordAlignment   = 8
	maxUSNIdentityCache  = 500_000
)

// USNScanOptions controls a bounded, read-only scan of $UsnJrnl:$J.
type USNScanOptions struct {
	// Since filters V2/V3 records with timestamps. V4 records have no
	// timestamp and remain visible with TimestampAvailable=false.
	Since      time.Time
	MaxBytes   uint64
	MaxRecords uint64
}

// USNIdentity is an MFT record number paired with its reuse sequence.
type USNIdentity struct {
	RecordNumber   uint64 `json:"record_number"`
	SequenceNumber uint16 `json:"sequence_number"`
}

// USNEvent is one journal record. CurrentPath is a present-day MFT lookup,
// never a claim about the path the file had when the journal event occurred.
type USNEvent struct {
	USN                int64       `json:"usn,string"`
	MajorVersion       uint16      `json:"major_version"`
	MinorVersion       uint16      `json:"minor_version"`
	Timestamp          *time.Time  `json:"timestamp,omitempty"`
	TimestampAvailable bool        `json:"timestamp_available"`
	File               USNIdentity `json:"file"`
	Parent             USNIdentity `json:"parent"`
	Name               string      `json:"name,omitempty"`
	Directory          bool        `json:"directory"`
	ReasonBits         uint32      `json:"reason_bits"`
	Reasons            []string    `json:"reasons"`
	CurrentMFTState    string      `json:"current_mft_state"`
	CurrentPath        string      `json:"current_path,omitempty"`
	ParentMFTState     string      `json:"parent_mft_state"`
}

// USNScanReport describes coverage and gaps. PhysicalReadOnlyProven remains
// false: the parser cannot prove how the caller opened the underlying device.
type USNScanReport struct {
	SchemaVersion               string     `json:"schema_version"`
	GeneratedAt                 time.Time  `json:"generated_at"`
	Status                      string     `json:"status"`
	VolumeBytes                 uint64     `json:"volume_bytes"`
	JournalBytes                uint64     `json:"journal_bytes"`
	BytesRead                   uint64     `json:"bytes_read"`
	MaxBytes                    uint64     `json:"max_bytes"`
	MaxRecords                  uint64     `json:"max_records"`
	Since                       *time.Time `json:"since,omitempty"`
	FirstAllocatedOffset        uint64     `json:"first_allocated_offset"`
	SparseBytesSkipped          uint64     `json:"sparse_bytes_skipped"`
	SparseGapsObserved          uint64     `json:"sparse_gaps_observed"`
	RecordsParsed               uint64     `json:"records_parsed"`
	RecordsEmitted              uint64     `json:"records_emitted"`
	RecordsBeforeWindow         uint64     `json:"records_before_window"`
	RecordsWithUnknownTimestamp uint64     `json:"records_with_unknown_timestamp"`
	RecordsV4                   uint64     `json:"records_v4"`
	RecordsMalformed            uint64     `json:"records_malformed"`
	IncompleteTailBytes         uint64     `json:"incomplete_tail_bytes"`
	FirstUSN                    *int64     `json:"first_usn,omitempty"`
	LastUSN                     *int64     `json:"last_usn,omitempty"`
	USNOrderRegressions          uint64     `json:"usn_order_regressions"`
	USNDuplicateValues           uint64     `json:"usn_duplicate_values"`
	EarliestObservedAt          *time.Time `json:"earliest_observed_at,omitempty"`
	LatestObservedAt            *time.Time `json:"latest_observed_at,omitempty"`
	MFTCurrentMatches           uint64     `json:"mft_current_matches"`
	MFTSequenceMismatches       uint64     `json:"mft_sequence_mismatches"`
	MFTInactiveMatches          uint64     `json:"mft_inactive_matches"`
	MFTUnavailable              uint64     `json:"mft_unavailable"`
	ByteLimitReached            bool       `json:"byte_limit_reached"`
	RecordLimitReached          bool       `json:"record_limit_reached"`
	LibraryReadOnly             bool       `json:"library_read_only"`
	DiskWritesEnabled           bool       `json:"disk_writes_enabled"`
	PhysicalReadOnlyProven      bool       `json:"physical_read_only_proven"`
	Warnings                    []Finding  `json:"warnings"`
	ScopeNote                   string     `json:"scope_note"`
}

type usnRecordStream interface {
	io.ReaderAt
	Size() int64
	Fragments() ([]libntfs.FileFragment, error)
}

var errUSNRecordLimit = errors.New("USN record limit reached")

// ScanUSNJournal uses libntfs to open $Extend\$UsnJrnl:$J, then streams
// allocated regions through its V2/V3/V4 parser under explicit byte/record
// budgets. It never materializes the complete journal in memory.
func (reader *Reader) ScanUSNJournal(
	ctx context.Context,
	options USNScanOptions,
	emit func(USNEvent) error,
) (USNScanReport, error) {
	report := newUSNScanReport(options)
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
	report.VolumeBytes = reader.volumeBytes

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
	var scanReport USNScanReport
	var scanErr error
	scanReport, scanErr = scanUSNJournalStream(ctx, journal, options, func(record *libntfs.USNRecord) error {
		event := USNEvent{
			USN:                record.USN,
			MajorVersion:       record.MajorVersion,
			MinorVersion:       record.MinorVersion,
			Name:               record.Name,
			Directory:          record.IsDirectory(),
			ReasonBits:         record.Reason,
			Reasons:            record.ReasonNames(),
			File:               USNIdentity{RecordNumber: record.FileReference, SequenceNumber: record.FileSequence},
			Parent:             USNIdentity{RecordNumber: record.ParentReference, SequenceNumber: record.ParentSequence},
			TimestampAvailable: !record.Timestamp.IsZero(),
		}
		if event.TimestampAvailable {
			stamp := record.Timestamp.UTC()
			event.Timestamp = &stamp
		}
		fileMatch := reader.resolveUSNIdentity(FileIdentity{
			RecordNumber: record.FileReference, SequenceNumber: record.FileSequence,
		}, cache)
		event.CurrentMFTState = fileMatch.State
		event.CurrentPath = fileMatch.Path
		parentMatch := reader.resolveUSNIdentity(FileIdentity{
			RecordNumber: record.ParentReference, SequenceNumber: record.ParentSequence,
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
	if scanErr != nil {
		switch {
		case errors.Is(scanErr, context.Canceled):
			report.Status = StatusPartial
			addUSNFinding(&report, "ntfs_usn_cancelled", "La lectura del diario se canceló; los eventos emitidos y los contadores indican la cobertura obtenida.")
		case errors.Is(scanErr, errUSNRecordLimit):
			report.RecordLimitReached = true
			report.Status = StatusPartial
			addUSNFinding(&report, "ntfs_usn_record_limit_reached", "Se alcanzó el máximo de registros configurado antes de terminar el diario.")
			scanErr = nil
		default:
			report.Status = StatusPartial
			addUSNFinding(&report, "ntfs_usn_read_failed", "La lectura del diario se interrumpió; los eventos anteriores se conservan como evidencia parcial.")
		}
	}
	if scanReport.Status != StatusAvailable && report.Status == StatusAvailable {
		report.Status = scanReport.Status
	}
	if report.ByteLimitReached {
		report.Status = StatusPartial
		addUSNFinding(&report, "ntfs_usn_byte_limit_reached", "Se alcanzó el presupuesto de bytes antes de terminar las regiones asignadas del diario.")
	}
	if report.SparseBytesSkipped > 0 {
		report.Status = StatusPartial
		addUSNFinding(&report, "ntfs_usn_retention_gap", "El stream $J contiene regiones sparse u omitidas; no se afirma una cronología continua antes del primer rango asignado.")
	}
	if report.RecordsMalformed > 0 || report.IncompleteTailBytes > 0 {
		report.Status = StatusPartial
		addUSNFinding(&report, "ntfs_usn_records_incomplete", "Se encontraron registros dañados o un último registro incompleto; no se interpretaron como eventos válidos.")
	}
	if report.RecordsWithUnknownTimestamp > 0 && !options.Since.IsZero() {
		report.Status = StatusPartial
		addUSNFinding(&report, "ntfs_usn_v4_time_unavailable", "Los registros USN V4 no contienen timestamp; se incluyen identificados como tiempo no disponible y no se les aplica el filtro temporal.")
	}
	return report, scanErr
}

type usnMFTMatch struct {
	State string
	Path  string
}

func (reader *Reader) resolveUSNIdentity(identity FileIdentity, cache map[FileIdentity]usnMFTMatch) usnMFTMatch {
	if identity.RecordNumber == 0 && identity.SequenceNumber == 0 {
		return usnMFTMatch{State: "not_provided"}
	}
	if match, ok := cache[identity]; ok {
		return match
	}
	match := usnMFTMatch{State: "unavailable"}
	entry, err := reader.volume.GetMFTEntry(identity.RecordNumber)
	if err == nil && entry != nil {
		switch {
		case entry.SequenceNum != identity.SequenceNumber:
			match.State = "sequence_mismatch"
		case !entry.IsInUse():
			match.State = "matching_sequence_inactive"
		default:
			match.State = "current_match"
			match.Path, _ = reader.volume.PathFor(identity.RecordNumber)
		}
	}
	if len(cache) < maxUSNIdentityCache {
		cache[identity] = match
	}
	return match
}

func newUSNScanReport(options USNScanOptions) USNScanReport {
	report := USNScanReport{
		SchemaVersion:          USNSchemaVersion,
		GeneratedAt:            time.Now().UTC(),
		Status:                 StatusAvailable,
		DiskWritesEnabled:      false,
		PhysicalReadOnlyProven: false,
		Warnings:               []Finding{},
		ScopeNote:              "La cronología contiene solo registros conservados en $UsnJrnl:$J y leídos dentro de los límites. USN registra motivos de cambio acumulados, no contenido de archivos ni necesariamente cada operación individual. Los registros V4 no tienen timestamp ni nombre. La correlación MFT usa número+secuencia y muestra estado/ruta actual, nunca la ruta histórica. El diario puede haber rotado, perdido rangos, sido borrado o no haber estado habilitado; no demuestra actividad anterior a la retención. El parser opera en solo lectura, pero no prueba exclusividad ni protección física del medio.",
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
	if options.MaxBytes > HardUSNMaxBytes || options.MaxRecords > HardUSNMaxRecords {
		return fmt.Errorf("USN limits exceed the supported maximum")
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
	target.USNOrderRegressions = source.USNOrderRegressions
	target.USNDuplicateValues = source.USNDuplicateValues
	target.EarliestObservedAt = source.EarliestObservedAt
	target.LatestObservedAt = source.LatestObservedAt
	target.ByteLimitReached = source.ByteLimitReached
	target.RecordLimitReached = source.RecordLimitReached
	target.Warnings = append(target.Warnings, source.Warnings...)
	if source.Status != "" && source.Status != StatusAvailable {
		target.Status = source.Status
	}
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
	if ctx == nil {
		ctx = context.Background()
	}
	if err := validateUSNOptions(&options); err != nil {
		report.Status = StatusUnsupported
		return report, err
	}
	size := journal.Size()
	if size < 0 {
		report.Status = StatusCorrupt
		addUSNFinding(&report, "ntfs_usn_stream_size_invalid", "El tamaño lógico del stream $J es inválido.")
		return report, nil
	}
	report.JournalBytes = uint64(size)
	if size == 0 {
		return report, nil
	}
	fragments, err := journal.Fragments()
	if err != nil {
		report.Status = StatusPartial
		addUSNFinding(&report, "ntfs_usn_fragments_unavailable", "No se pudo validar el mapa de asignación de $J; se detuvo el escaneo.")
		return report, err
	}
	if len(fragments) == 0 {
		report.Status = StatusPartial
		addUSNFinding(&report, "ntfs_usn_fragments_missing", "El stream $J anuncia bytes pero no expone fragmentos legibles.")
		return report, nil
	}

	chunk := make([]byte, usnReadChunkBytes)
	var (
		expectedOffset int64
		carry          []byte
		stopped        bool
	)
	for index, fragment := range fragments {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		if fragment.Length <= 0 || fragment.FileOffset < 0 ||
			fragment.FileOffset > int64(^uint64(0)>>1)-fragment.Length ||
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
			report.SparseBytesSkipped += uint64(fragment.FileOffset - expectedOffset)
			report.SparseGapsObserved++
			if !allUSNZero(carry) {
				report.IncompleteTailBytes += uint64(len(carry))
			}
			carry = nil
		}
		if fragment.Sparse {
			report.SparseBytesSkipped += uint64(fragment.Length)
			report.SparseGapsObserved++
			if !allUSNZero(carry) {
				report.IncompleteTailBytes += uint64(len(carry))
			}
			carry = nil
			expectedOffset = end
			continue
		}
		if report.FirstAllocatedOffset == 0 && fragment.FileOffset > 0 {
			report.FirstAllocatedOffset = uint64(fragment.FileOffset)
		}

		nextIsContiguous := false
		if index+1 < len(fragments) {
			next := fragments[index+1]
			nextIsContiguous = !next.Sparse && next.Length > 0 && next.FileOffset == end
		}

		position := fragment.FileOffset
		for position < end {
			if err := ctx.Err(); err != nil {
				return report, err
			}
			if report.BytesRead >= options.MaxBytes {
				report.ByteLimitReached = true
				stopped = true
				break
			}
			readLength := int64(len(chunk))
			if remaining := end - position; remaining < readLength {
				readLength = remaining
			}
			if budget := options.MaxBytes - report.BytesRead; uint64(readLength) > budget {
				readLength = int64(budget)
			}
			if readLength <= 0 {
				report.ByteLimitReached = true
				stopped = true
				break
			}

			n, readErr := journal.ReadAt(chunk[:int(readLength)], position)
			if n > 0 {
				report.BytesRead += uint64(n)
				data := make([]byte, 0, len(carry)+n)
				data = append(data, carry...)
				data = append(data, chunk[:n]...)
				position += int64(n)

				atFragmentEnd := position >= end
				allowCarry := !atFragmentEnd || nextIsContiguous
				consumed, walkErr := walkUSNBuffer(ctx, data, &report, options, emit)
				if walkErr != nil {
					if errors.Is(walkErr, errUSNRecordLimit) {
						report.RecordLimitReached = true
						stopped = true
						carry = nil
						break
					}
					return report, walkErr
				}
				carry = append(carry[:0], data[consumed:]...)
				if !allowCarry && len(carry) > 0 {
					if !allUSNZero(carry) {
						report.IncompleteTailBytes += uint64(len(carry))
					}
					carry = nil
				}
			}
			if readErr != nil && !(errors.Is(readErr, io.EOF) && position >= end) {
				report.Status = StatusPartial
				addUSNFinding(&report, "ntfs_usn_short_read", "No se pudo leer completa una región asignada de $J.")
				stopped = true
				break
			}
			if n == 0 {
				report.Status = StatusPartial
				addUSNFinding(&report, "ntfs_usn_no_progress", "La lectura de $J no avanzó dentro de una región asignada.")
				stopped = true
				break
			}
			if uint64(n) < uint64(readLength) {
				report.Status = StatusPartial
				addUSNFinding(&report, "ntfs_usn_short_read", "La lectura de $J terminó antes del límite de la región asignada.")
				stopped = true
				break
			}
		}
		if stopped {
			break
		}
		expectedOffset = end
	}
	if !stopped {
		if !allUSNZero(carry) {
			report.IncompleteTailBytes += uint64(len(carry))
		}
		if expectedOffset < size {
			report.SparseBytesSkipped += uint64(size - expectedOffset)
			report.SparseGapsObserved++
		}
	}
	if report.ByteLimitReached || report.RecordLimitReached ||
		report.SparseBytesSkipped > 0 || report.RecordsMalformed > 0 || report.IncompleteTailBytes > 0 {
		report.Status = StatusPartial
	}
	if report.RecordLimitReached {
		return report, errUSNRecordLimit
	}
	return report, nil
}

func walkUSNBuffer(
	ctx context.Context,
	data []byte,
	report *USNScanReport,
	options USNScanOptions,
	emit func(*libntfs.USNRecord) error,
) (int, error) {
	offset := 0
	steps := 0
	for offset < len(data) {
		if steps%4096 == 0 {
			if err := ctx.Err(); err != nil {
				return offset, err
			}
		}
		steps++
		remaining := data[offset:]
		if len(remaining) < 4 {
			if allUSNZero(remaining) {
				return len(data), nil
			}
			return offset, nil
		}
		if len(remaining) >= usnRecordAlignment && allUSNZero(remaining[:usnRecordAlignment]) {
			offset += usnRecordAlignment
			continue
		}
		if len(remaining) < usnRecordAlignment && allUSNZero(remaining) {
			return len(data), nil
		}

		record, consumed, err := libntfs.ParseUSNRecord(remaining)
		if errors.Is(err, io.ErrUnexpectedEOF) {
			return offset, nil
		}
		if err != nil {
			report.RecordsMalformed++
			advance := usnRecordAlignment
			if consumed >= libntfs.USNRecordV4HeaderSize && consumed <= len(remaining) {
				advance = alignUSN(consumed)
			}
			if advance > len(remaining) {
				report.IncompleteTailBytes += uint64(len(remaining))
				return len(data), nil
			}
			offset += advance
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
		if report.LastUSN != nil {
			switch {
			case record.USN < *report.LastUSN:
				report.USNOrderRegressions++
				report.Status = StatusPartial
				addUSNFinding(report, "ntfs_usn_sequence_not_monotonic", "El stream contiene valores USN regresivos o repetidos; se conserva el orden leído y no se considera íntegra la cronología.")
			case record.USN == *report.LastUSN:
				report.USNDuplicateValues++
				report.Status = StatusPartial
				addUSNFinding(report, "ntfs_usn_sequence_not_monotonic", "El stream contiene valores USN regresivos o repetidos; se conserva el orden leído y no se considera íntegra la cronología.")
			}
		}
		last := record.USN
		report.LastUSN = &last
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
		advance := alignUSN(consumed)
		if advance > len(remaining) {
			return len(data), nil
		}
		offset += advance
	}
	return offset, nil
}

func allUSNZero(data []byte) bool {
	for _, value := range data {
		if value != 0 {
			return false
		}
	}
	return true
}

func alignUSN(value int) int {
	return (value + usnRecordAlignment - 1) &^ (usnRecordAlignment - 1)
}
