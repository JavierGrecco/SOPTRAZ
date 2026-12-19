package ntfsread

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	libntfs "github.com/aoiflux/libntfs"
)

const (
	LogFileSchemaVersion     = "1.0.0"
	DefaultLogFileMaxBytes   = uint64(64 << 20)
	HardLogFileMaxBytes      = uint64(128 << 20)
	DefaultLogFileMaxRecords = uint64(25_000)
	HardLogFileMaxRecords    = uint64(100_000)
	maxLogPageSizeForScan    = uint32(64 << 10)
	maxLogMFTIdentityCache   = 100_000
)

var errLogRecordLimit = errors.New("NTFS $LogFile record limit reached")

type LogFileScanOptions struct {
	MaxBytes   uint64
	MaxRecords uint64
}

type LogFileIdentity struct {
	RecordNumber   uint64 `json:"record_number"`
	SequenceNumber uint16 `json:"sequence_number"`
}

type LogFileTarget struct {
	Identity           LogFileIdentity `json:"identity"`
	AttributeType      string          `json:"attribute_type"`
	AttributeName      string          `json:"attribute_name,omitempty"`
	AttributeSlotInUse bool            `json:"attribute_slot_in_use"`
	OpenLSN            string          `json:"open_lsn,omitempty"`
}

type LogFileEvent struct {
	LSN                 string         `json:"lsn"`
	ClientPreviousLSN   string         `json:"client_previous_lsn"`
	ClientUndoNextLSN   string         `json:"client_undo_next_lsn"`
	RecordType          string         `json:"record_type"`
	TransactionID       uint32         `json:"transaction_id"`
	RedoOperation       string         `json:"redo_operation"`
	UndoOperation       string         `json:"undo_operation"`
	TargetAttribute     uint16         `json:"target_attribute"`
	TargetVCN           string         `json:"target_vcn"`
	MFTClusterIndex     uint16         `json:"mft_cluster_index"`
	RecordOffset        uint16         `json:"record_offset"`
	AttributeOffset     uint16         `json:"attribute_offset"`
	RedoDataBytes       uint32         `json:"redo_data_bytes"`
	UndoDataBytes       uint32         `json:"undo_data_bytes"`
	TouchedClusterCount uint32         `json:"touched_cluster_count"`
	Target              *LogFileTarget `json:"target,omitempty"`
	TargetMFTState      string         `json:"target_mft_state"`
	CurrentPath         string         `json:"current_path,omitempty"`
}

type LogFileTransaction struct {
	ID          uint32   `json:"id"`
	FirstLSN    string   `json:"first_lsn"`
	LastLSN     string   `json:"last_lsn"`
	RecordCount uint64   `json:"record_count"`
	Operations  []string `json:"operations"`
	Committed   bool     `json:"committed"`
	Forgotten   bool     `json:"forgotten"`
	WindowState string   `json:"window_state"`
}

type LogFileScanReport struct {
	SchemaVersion            string    `json:"schema_version"`
	GeneratedAt              time.Time `json:"generated_at"`
	Status                   string    `json:"status"`
	VolumeBytes              uint64    `json:"volume_bytes"`
	LogFileBytes             uint64    `json:"log_file_bytes"`
	MaxBytes                 uint64    `json:"max_bytes"`
	MaxRecords               uint64    `json:"max_records"`
	LogPageSize              uint32    `json:"log_page_size"`
	CurrentLSN               string    `json:"current_lsn,omitempty"`
	ChkdskLSN                string    `json:"chkdsk_lsn,omitempty"`
	RestartOpenCount         uint32    `json:"restart_open_count"`
	RestartAreaAvailable     bool      `json:"restart_area_available"`
	BytesScanned             uint64    `json:"bytes_scanned"`
	BytesScannedMeasured     bool      `json:"bytes_scanned_measured"`
	RecordsParsed            uint64    `json:"records_parsed"`
	RecordsEmitted           uint64    `json:"records_emitted"`
	ClientRecords            uint64    `json:"client_records"`
	RestartRecords           uint64    `json:"restart_records"`
	TransactionsGrouped      uint64    `json:"transactions_grouped"`
	TransactionsOpenAtWindow uint64    `json:"transactions_open_at_window"`
	TransactionsCommitted    uint64    `json:"transactions_committed"`
	TransactionsForgotten    uint64    `json:"transactions_forgotten"`
	AttributesResolved       uint64    `json:"attributes_resolved"`
	AttributesUnresolved     uint64    `json:"attributes_unresolved"`
	MFTCurrentMatches        uint64    `json:"mft_current_matches"`
	MFTSequenceMismatches    uint64    `json:"mft_sequence_mismatches"`
	MFTInactiveMatches       uint64    `json:"mft_inactive_matches"`
	MFTUnavailable           uint64    `json:"mft_unavailable"`
	SparseBytes              uint64    `json:"sparse_bytes"`
	SparseRegions            uint64    `json:"sparse_regions"`
	RecordLimitReached       bool      `json:"record_limit_reached"`
	LibraryReadOnly          bool      `json:"library_read_only"`
	DiskWritesEnabled        bool      `json:"disk_writes_enabled"`
	PhysicalReadOnlyProven   bool      `json:"physical_read_only_proven"`
	Warnings                 []Finding `json:"warnings"`
	ScopeNote                string    `json:"scope_note"`
}

type logMFTMatch struct {
	state string
	path  string
}

type boundedLogCollection struct {
	parsed       uint64
	limitReached bool
}

func (reader *Reader) ScanLogFile(
	ctx context.Context,
	options LogFileScanOptions,
	emitRecord func(LogFileEvent) error,
	emitTransaction func(LogFileTransaction) error,
) (LogFileScanReport, error) {
	report := newLogFileScanReport(reader)
	if emitRecord == nil || emitTransaction == nil {
		report.Status = StatusUnavailable
		addLogFileFinding(&report, "ntfs_logfile_callback_missing", "No se proporcionaron destinos para los registros y transacciones.")
		return report, errors.New("$LogFile callbacks are required")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		report.Status = StatusPartial
		addLogFileFinding(&report, "ntfs_logfile_cancelled", "La inspección se canceló antes de comenzar.")
		return report, err
	}
	if err := validateLogFileOptions(&options); err != nil {
		report.Status = StatusUnsupported
		addLogFileFinding(&report, "ntfs_logfile_limits_invalid", "Los límites solicitados exceden el máximo permitido para $LogFile.")
		return report, err
	}
	report.MaxBytes = options.MaxBytes
	report.MaxRecords = options.MaxRecords
	if reader == nil {
		report.Status = StatusUnavailable
		addLogFileFinding(&report, "ntfs_reader_unavailable", "El lector NTFS no está disponible.")
		return report, ErrReaderClosed
	}

	reader.mu.RLock()
	defer reader.mu.RUnlock()
	if reader.closed || reader.volume == nil {
		report.Status = StatusUnavailable
		addLogFileFinding(&report, "ntfs_reader_closed", "El lector NTFS ya está cerrado.")
		return report, ErrReaderClosed
	}
	if !reader.volume.IsReadOnly() || reader.volume.IsWritable() {
		report.Status = StatusUnavailable
		addLogFileFinding(&report, "ntfs_logfile_read_only_unverified", "La biblioteca no confirmó el modo de solo lectura; no se abrió $LogFile.")
		return report, errors.New("NTFS volume is not enforced read-only")
	}
	report.LibraryReadOnly = true
	report.VolumeBytes = reader.volumeBytes

	logFile, err := reader.volume.OpenLogFile()
	if err != nil {
		report.Status = StatusUnavailable
		addLogFileFinding(&report, "ntfs_logfile_unavailable", "No se pudo abrir el archivo interno $LogFile.")
		return report, err
	}
	size := logFile.Size()
	if size <= 0 {
		report.Status = StatusUnavailable
		addLogFileFinding(&report, "ntfs_logfile_empty", "$LogFile no tiene un tamaño lógico legible.")
		return report, nil
	}
	report.LogFileBytes = uint64(size)
	if uint64(size) > options.MaxBytes {
		report.Status = StatusUnsupported
		addLogFileFinding(&report, "ntfs_logfile_byte_budget_exceeded", "$LogFile supera el presupuesto configurado; se rechazó antes de recorrer sus páginas.")
		return report, nil
	}
	support := logFile.ReadSupport()
	if !support.Readable || logFile.IsCompressed() || logFile.IsEncrypted() {
		report.Status = StatusUnsupported
		addLogFileFinding(&report, "ntfs_logfile_stream_unreadable", "$LogFile está cifrado, comprimido o no es legible mediante libntfs.")
		return report, nil
	}
	fragments, fragmentErr := logFile.Fragments()
	if fragmentErr != nil {
		report.Status = StatusPartial
		addLogFileFinding(&report, "ntfs_logfile_fragments_unavailable", "No se pudo verificar el mapa de asignación de $LogFile; se detuvo la lectura.")
		return report, fragmentErr
	}
	sparseBytes, sparseRegions, fragmentsErr := validateLogFileFragments(fragments, size)
	if fragmentsErr != nil {
		report.Status = StatusPartial
		addLogFileFinding(&report, "ntfs_logfile_fragment_map_invalid", "El mapa de fragmentos de $LogFile no cubre el stream de forma contigua y dentro de sus límites; se detuvo la lectura.")
		return report, fragmentsErr
	}
	report.SparseBytes = sparseBytes
	report.SparseRegions = sparseRegions

	restart, restartErr := reader.volume.LogRestartArea()
	if restartErr != nil || restart == nil {
		report.Status = StatusUnsupported
		addLogFileFinding(&report, "ntfs_logfile_restart_area_unavailable", "No se pudo validar un área de reinicio RSTR de $LogFile; no se recorrió con geometría por defecto.")
		return report, restartErr
	}
	ntfsClientFound := false
	for _, client := range restart.Clients {
		if strings.EqualFold(strings.TrimSpace(client.Name), "NTFS") {
			ntfsClientFound = true
			break
		}
	}
	if !ntfsClientFound {
		report.Status = StatusUnsupported
		addLogFileFinding(&report, "ntfs_logfile_ntfs_client_missing", "El área RSTR no contiene un cliente NTFS identificable; se rechazó el recorrido.")
		return report, nil
	}
	if !supportedLogPageSize(restart.LogPageSize) {
		report.Status = StatusUnsupported
		addLogFileFinding(&report, "ntfs_logfile_page_geometry_unsupported", "El tamaño de página declarado por RSTR no está dentro del rango validado (4 KiB–64 KiB, potencia de dos).")
		return report, nil
	}
	report.LogPageSize = restart.LogPageSize
	report.RestartAreaAvailable = true
	report.CurrentLSN = fmt.Sprintf("%d", restart.CurrentLSN)
	report.ChkdskLSN = fmt.Sprintf("%d", restart.ChkdskLSN)
	report.RestartOpenCount = restart.RestartOpenCount
	if restart.FileSize > 0 && restart.FileSize != uint64(size) {
		report.Status = StatusPartial
		addLogFileFinding(&report, "ntfs_logfile_restart_size_mismatch", "El tamaño declarado por RSTR no coincide con el stream lógico disponible; se inspecciona solo el rango realmente presente y el resultado queda parcial.")
	}
	if report.SparseBytes > 0 {
		report.Status = StatusPartial
		addLogFileFinding(&report, "ntfs_logfile_sparse_regions", "$LogFile contiene regiones sparse; el resultado no representa una secuencia continua del log.")
	}

	records, collection, walkErr := collectBoundedLogRecords(ctx, options.MaxRecords, reader.volume.EachLogRecordContext)
	report.RecordsParsed = collection.parsed
	report.RecordLimitReached = collection.limitReached
	cancelledDuringRead := errors.Is(walkErr, context.Canceled) || errors.Is(walkErr, context.DeadlineExceeded)
	if walkErr != nil {
		report.Status = StatusPartial
		if cancelledDuringRead {
			addLogFileFinding(&report, "ntfs_logfile_cancelled", "La inspección se canceló; los registros ya leídos se conservan como evidencia parcial.")
		} else {
			addLogFileFinding(&report, "ntfs_logfile_read_failed", "El recorrido de páginas de $LogFile se interrumpió.")
		}
	}
	if report.RecordLimitReached {
		report.Status = StatusPartial
		addLogFileFinding(&report, "ntfs_logfile_record_limit_reached", "Se alcanzó el máximo de registros configurado antes de terminar el log circular.")
	}
	if walkErr != nil && !cancelledDuringRead {
		return report, walkErr
	}
	if len(records) == 0 {
		if !report.RecordLimitReached && walkErr == nil {
			report.BytesScanned = uint64(size)
			report.BytesScannedMeasured = true
		}
		if report.Status == StatusAvailable {
			addLogFileFinding(&report, "ntfs_logfile_no_records", "No se encontraron registros de log interpretables dentro de la ventana retenida.")
		}
		return report, nil
	}

	attributes, attributeNames, attributeWarnings := collectLogAttributeTables(records)
	for _, warning := range attributeWarnings {
		addLogFileFinding(&report, warning.Code, warning.Message)
	}
	if len(attributeWarnings) > 0 {
		report.Status = StatusPartial
	}
	for offset, name := range attributeNames {
		if entry, ok := attributes[offset]; ok {
			entry.Name = name
			attributes[offset] = entry
		}
	}

	sort.SliceStable(records, func(i, j int) bool { return records[i].LSN < records[j].LSN })
	transactions := libntfs.GroupLogTransactions(records)
	report.TransactionsGrouped = uint64(len(transactions))
	for _, transaction := range transactions {
		if transaction.Committed {
			report.TransactionsCommitted++
		}
		if transaction.Forgotten {
			report.TransactionsForgotten++
		}
		if !transaction.Committed && !transaction.Forgotten {
			report.TransactionsOpenAtWindow++
		}
	}

	mftCache := make(map[FileIdentity]logMFTMatch)
	for _, record := range records {
		if !cancelledDuringRead {
			if err := ctx.Err(); err != nil {
				report.Status = StatusPartial
				addLogFileFinding(&report, "ntfs_logfile_cancelled", "La emisión de eventos se canceló; el resumen contiene la cobertura obtenida.")
				return report, err
			}
		}
		if !record.IsClientRecord() {
			report.RestartRecords++
		} else {
			report.ClientRecords++
		}
		event := makeLogFileEvent(record, attributes)
		if event.Target != nil {
			report.AttributesResolved++
			identity := FileIdentity{RecordNumber: event.Target.Identity.RecordNumber, SequenceNumber: event.Target.Identity.SequenceNumber}
			match := reader.resolveLogMFTIdentity(identity, mftCache)
			event.TargetMFTState = match.state
			event.CurrentPath = match.path
			switch match.state {
			case "current_match":
				report.MFTCurrentMatches++
			case "sequence_mismatch":
				report.MFTSequenceMismatches++
			case "matching_sequence_inactive":
				report.MFTInactiveMatches++
			default:
				report.MFTUnavailable++
			}
		} else if record.IsClientRecord() {
			report.AttributesUnresolved++
			event.TargetMFTState = "attribute_unresolved"
		}
		if err := emitRecord(event); err != nil {
			report.Status = StatusPartial
			addLogFileFinding(&report, "ntfs_logfile_output_failed", "El destino rechazó un evento; la emisión se detuvo y el resultado es parcial.")
			return report, fmt.Errorf("emit $LogFile record %d: %w", record.LSN, err)
		}
		report.RecordsEmitted++
	}

	for _, transaction := range transactions {
		if err := emitTransaction(LogFileTransaction{
			ID:          transaction.ID,
			FirstLSN:    fmt.Sprintf("%d", transaction.FirstLSN),
			LastLSN:     fmt.Sprintf("%d", transaction.LastLSN),
			RecordCount: uint64(len(transaction.Records)),
			Operations:  transaction.Operations(),
			Committed:   transaction.Committed,
			Forgotten:   transaction.Forgotten,
			WindowState: logTransactionWindowState(transaction),
		}); err != nil {
			report.Status = StatusPartial
			addLogFileFinding(&report, "ntfs_logfile_transaction_output_failed", "El destino rechazó un resumen de transacción; la emisión se detuvo.")
			return report, fmt.Errorf("emit $LogFile transaction %d: %w", transaction.ID, err)
		}
	}
	if !report.RecordLimitReached && walkErr == nil {
		report.BytesScanned = uint64(size)
		report.BytesScannedMeasured = true
	}
	addLogFileFinding(&report, "ntfs_logfile_circular_window", "$LogFile es un log circular: la ventana retenida puede haber sobrescrito operaciones antiguas y no representa todo el historial del volumen.")
	return report, nil
}

func collectBoundedLogRecords(
	ctx context.Context,
	maxRecords uint64,
	walk func(context.Context, func(*libntfs.LogRecord) error) error,
) ([]*libntfs.LogRecord, boundedLogCollection, error) {
	var result boundedLogCollection
	var records []*libntfs.LogRecord
	if ctx == nil {
		ctx = context.Background()
	}
	err := walk(ctx, func(record *libntfs.LogRecord) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if record == nil {
			return nil
		}
		if result.parsed >= maxRecords {
			result.limitReached = true
			return errLogRecordLimit
		}
		result.parsed++
		records = append(records, record)
		if result.parsed >= maxRecords {
			result.limitReached = true
			return errLogRecordLimit
		}
		return nil
	})
	if errors.Is(err, errLogRecordLimit) {
		return records, result, nil
	}
	return records, result, err
}

func collectLogAttributeTables(records []*libntfs.LogRecord) (
	map[uint32]libntfs.LogOpenAttributeEntry,
	map[uint32]string,
	[]Finding,
) {
	attributes := make(map[uint32]libntfs.LogOpenAttributeEntry)
	names := make(map[uint32]string)
	warnings := make([]Finding, 0)
	for _, record := range records {
		if record == nil || !record.IsClientRecord() {
			continue
		}
		if record.RedoOperation == libntfs.LogOpOpenAttributeTableDump {
			entries, err := record.OpenAttributeTable()
			if err != nil {
				warnings = append(warnings, Finding{
					Code:    "ntfs_logfile_attribute_table_partial",
					Message: "Un volcado de tabla de atributos estaba dañado o truncado; se resolvieron solo las referencias disponibles.",
				})
			}
			for _, entry := range entries {
				attributes[entry.Offset] = entry
			}
		}
		if record.RedoOperation == libntfs.LogOpAttributeNamesDump {
			dumped, err := record.AttributeNames()
			if err != nil && len(dumped) == 0 {
				warnings = append(warnings, Finding{
					Code:    "ntfs_logfile_attribute_names_partial",
					Message: "Un volcado de nombres de atributos no pudo interpretarse; algunas referencias pueden quedar sin nombre.",
				})
			}
			for offset, name := range dumped {
				names[offset] = name
			}
		}
	}
	return attributes, names, warnings
}

func makeLogFileEvent(record *libntfs.LogRecord, attributes map[uint32]libntfs.LogOpenAttributeEntry) LogFileEvent {
	recordType := "restart"
	if record.IsClientRecord() {
		recordType = "client"
	}
	event := LogFileEvent{
		LSN:                 fmt.Sprintf("%d", record.LSN),
		ClientPreviousLSN:   fmt.Sprintf("%d", record.ClientPreviousLSN),
		ClientUndoNextLSN:   fmt.Sprintf("%d", record.ClientUndoNextLSN),
		RecordType:          recordType,
		TransactionID:       record.TransactionID,
		RedoOperation:       record.RedoOperationName(),
		UndoOperation:       record.UndoOperationName(),
		TargetAttribute:     record.TargetAttribute,
		TargetVCN:           fmt.Sprintf("%d", record.TargetVCN),
		MFTClusterIndex:     record.MFTClusterIndex,
		RecordOffset:        record.RecordOffset,
		AttributeOffset:     record.AttributeOffset,
		RedoDataBytes:       uint32(len(record.RedoData)),
		UndoDataBytes:       uint32(len(record.UndoData)),
		TouchedClusterCount: uint32(len(record.LCNs)),
		TargetMFTState:      "not_applicable",
	}
	if !record.IsClientRecord() {
		return event
	}
	if target, ok := attributes[uint32(record.TargetAttribute)]; ok {
		event.Target = &LogFileTarget{
			Identity:           LogFileIdentity{RecordNumber: target.RecordNumber, SequenceNumber: target.SequenceNumber},
			AttributeType:      target.AttributeTypeName(),
			AttributeName:      target.Name,
			AttributeSlotInUse: target.InUse,
			OpenLSN:            fmt.Sprintf("%d", target.OpenLSN),
		}
	}
	return event
}

func (reader *Reader) resolveLogMFTIdentity(identity FileIdentity, cache map[FileIdentity]logMFTMatch) logMFTMatch {
	if identity.RecordNumber == 0 && identity.SequenceNumber == 0 {
		return logMFTMatch{state: "not_provided"}
	}
	if match, ok := cache[identity]; ok {
		return match
	}
	match := logMFTMatch{state: "unavailable"}
	entry, err := reader.volume.GetMFTEntry(identity.RecordNumber)
	if err == nil && entry != nil {
		switch {
		case entry.SequenceNum != identity.SequenceNumber:
			match.state = "sequence_mismatch"
		case !entry.IsInUse():
			match.state = "matching_sequence_inactive"
		default:
			match.state = "current_match"
			match.path, _ = reader.volume.PathFor(identity.RecordNumber)
		}
	}
	if len(cache) < maxLogMFTIdentityCache {
		cache[identity] = match
	}
	return match
}

func newLogFileScanReport(reader *Reader) LogFileScanReport {
	report := LogFileScanReport{
		SchemaVersion:          LogFileSchemaVersion,
		GeneratedAt:            time.Now().UTC(),
		Status:                 StatusAvailable,
		LibraryReadOnly:        false,
		DiskWritesEnabled:      false,
		PhysicalReadOnlyProven: false,
		Warnings:               []Finding{},
		ScopeNote:              "La evidencia procede exclusivamente de la ventana circular actualmente retenida en $LogFile. Se informan LSN y orden de operaciones, nunca fechas de calendario: LSN no es un timestamp. Los payloads redo/undo no se exponen y no se reproducen. La tabla de atributos puede estar incompleta si sus volcados quedaron fuera de la ventana. La correlación MFT muestra el estado y la ruta actuales solo cuando coinciden número y secuencia; no reconstruye rutas históricas. La biblioteca está en solo lectura, pero el adaptador no demuestra exclusividad ni protección física del dispositivo.",
	}
	if reader != nil {
		report.VolumeBytes = reader.volumeBytes
	}
	return report
}

func validateLogFileOptions(options *LogFileScanOptions) error {
	if options == nil {
		return errors.New("nil $LogFile scan options")
	}
	if options.MaxBytes == 0 {
		options.MaxBytes = DefaultLogFileMaxBytes
	}
	if options.MaxRecords == 0 {
		options.MaxRecords = DefaultLogFileMaxRecords
	}
	if options.MaxBytes > HardLogFileMaxBytes || options.MaxRecords > HardLogFileMaxRecords {
		return fmt.Errorf("$LogFile limits exceed supported maximum")
	}
	return nil
}

func validateLogFileFragments(fragments []libntfs.FileFragment, size int64) (uint64, uint64, error) {
	if size <= 0 || len(fragments) == 0 {
		return 0, 0, errors.New("$LogFile stream has no fragments")
	}
	var (
		expectedOffset int64
		sparseBytes    uint64
		sparseRegions  uint64
	)
	for _, fragment := range fragments {
		if fragment.Length <= 0 || fragment.FileOffset != expectedOffset ||
			fragment.FileOffset < 0 || fragment.FileOffset > math.MaxInt64-fragment.Length {
			return sparseBytes, sparseRegions, errors.New("$LogFile fragment map has a gap, overlap, or invalid length")
		}
		end := fragment.FileOffset + fragment.Length
		if end > size {
			return sparseBytes, sparseRegions, errors.New("$LogFile fragment exceeds the logical stream size")
		}
		if fragment.Sparse {
			sparseBytes += uint64(fragment.Length)
			sparseRegions++
		}
		expectedOffset = end
	}
	if expectedOffset != size {
		return sparseBytes, sparseRegions, errors.New("$LogFile fragment map does not cover the logical stream")
	}
	return sparseBytes, sparseRegions, nil
}

func supportedLogPageSize(size uint32) bool {
	return size >= 4<<10 && size <= maxLogPageSizeForScan && size&(size-1) == 0
}

func logTransactionWindowState(transaction libntfs.LogTransaction) string {
	if transaction.Committed || transaction.Forgotten {
		return "closed_in_window"
	}
	return "open_at_window_edge"
}

func addLogFileFinding(report *LogFileScanReport, code, message string) {
	for _, finding := range report.Warnings {
		if finding.Code == code {
			return
		}
	}
	report.Warnings = append(report.Warnings, Finding{Code: code, Message: message})
}
