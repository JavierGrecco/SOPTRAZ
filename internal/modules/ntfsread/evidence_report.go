package ntfsread

import (
	"fmt"
	"sort"
	"time"
)

const (
	EvidenceReportSchemaVersion = "1.0.0"
	MaxEvidenceReportRows       = 100_000
)

type EvidenceReportInput struct {
	MFTEntries    []Entry                 `json:"mft_entries"`
	MFTReport     *ScanReport             `json:"mft_report,omitempty"`
	MFTTruncated  bool                    `json:"mft_truncated"`
	IndexEntries  []DirectoryIndexEvidence `json:"index_entries"`
	IndexReport   *IndexScanReport        `json:"index_report,omitempty"`
	IndexTruncated bool                   `json:"index_truncated"`
	USNEvents     []USNEvent              `json:"usn_events"`
	USNReport     *USNScanReport          `json:"usn_report,omitempty"`
	LogRecords      []LogFileEvent       `json:"log_records"`
	LogTransactions []LogFileTransaction `json:"log_transactions"`
	LogReport       *LogFileScanReport   `json:"log_report,omitempty"`
}

type EvidenceSourceCoverage struct {
	Status             string `json:"status"`
	ObservedRecords    uint64 `json:"observed_records"`
	RepresentedRecords uint64 `json:"represented_records"`
	Truncated          bool   `json:"truncated"`
	ScopeNote          string `json:"scope_note,omitempty"`
}

type EvidenceIdentity struct {
	RecordNumber   uint64 `json:"record_number"`
	SequenceNumber uint16 `json:"sequence_number"`
}

type EvidenceTimelineRow struct {
	Key                    string            `json:"key"`
	Source                 string            `json:"source"`
	Title                  string            `json:"title"`
	Timestamp              *time.Time        `json:"timestamp,omitempty"`
	TimestampSource        string            `json:"timestamp_source,omitempty"`
	TemporalKind           string            `json:"temporal_kind"`
	OrderLabel             string            `json:"order_label,omitempty"`
	OrderValue             string            `json:"order_value,omitempty"`
	Identity               *EvidenceIdentity `json:"identity,omitempty"`
	ParentIdentity         *EvidenceIdentity `json:"parent_identity,omitempty"`
	Name                   string            `json:"name,omitempty"`
	Path                   string            `json:"path,omitempty"`
	PathSemantics          string            `json:"path_semantics,omitempty"`
	Detail                 string            `json:"detail"`
	RelatedSources         []string          `json:"related_sources,omitempty"`
	ParentRelatedSources   []string          `json:"parent_related_sources,omitempty"`
}

type EvidenceReport struct {
	SchemaVersion          string                            `json:"schema_version"`
	GeneratedAt            time.Time                         `json:"generated_at"`
	Status                 string                            `json:"status"`
	Sources                map[string]EvidenceSourceCoverage `json:"sources"`
	Rows                   []EvidenceTimelineRow             `json:"rows"`
	LogTransactions        []LogFileTransaction               `json:"log_transactions"`
	RowsOmitted            uint64                            `json:"rows_omitted"`
	LibraryReadOnly        bool                              `json:"library_read_only"`
	DiskWritesEnabled      bool                              `json:"disk_writes_enabled"`
	PhysicalReadOnlyProven bool                              `json:"physical_read_only_proven"`
	MutationsApplied       bool                              `json:"mutations_applied"`
	Warnings               []Finding                         `json:"warnings"`
	ScopeNote              string                            `json:"scope_note"`
}

type evidenceIdentityKey struct {
	record   uint64
	sequence uint16
}

type evidenceRelations map[evidenceIdentityKey]map[string]struct{}

func BuildEvidenceReport(input EvidenceReportInput) EvidenceReport {
	report := EvidenceReport{
		SchemaVersion: EvidenceReportSchemaVersion,
		GeneratedAt:   time.Now().UTC().Round(0),
		Status:        StatusAvailable,
		Sources:       make(map[string]EvidenceSourceCoverage, 4),
		Rows:            make([]EvidenceTimelineRow, 0),
		LogTransactions: cloneEvidenceLogTransactions(input.LogTransactions),
		Warnings:        make([]Finding, 0),
		ScopeNote: "Informe correlacionado generado a partir de muestras ya recolectadas. La identidad correlacionable es el par MFT número+secuencia; una coincidencia une referencias técnicas, no prueba una acción humana. Los timestamps solo se ordenan cuando la fuente los proporciona. USN sin hora, LSN y observaciones $I30/MFT permanecen en un grupo sin timestamp comparable. CurrentPath describe una resolución actual, no una ruta histórica. El lector/parser puede estar en modo solo lectura sin demostrar exclusividad ni protección física del dispositivo.",
	}
	report.DiskWritesEnabled = false
	report.PhysicalReadOnlyProven = false
	report.MutationsApplied = false
	report.LibraryReadOnly = true
	collectedSources := 0

	report.Sources["MFT"] = evidenceMFTCoverage(input.MFTEntries, input.MFTReport, input.MFTTruncated)
	report.Sources["$I30"] = evidenceIndexCoverage(input.IndexEntries, input.IndexReport, input.IndexTruncated)
	report.Sources["USN"] = evidenceUSNCoverage(input.USNEvents, input.USNReport)
	report.Sources["$LogFile"] = evidenceLogCoverage(input.LogRecords, input.LogReport)

	for _, coverage := range report.Sources {
		if coverage.Status != StatusAvailable || coverage.Truncated {
			report.Status = StatusPartial
		}
	}

	if input.MFTReport != nil {
		collectedSources++
		report.LibraryReadOnly = report.LibraryReadOnly && input.MFTReport.LibraryReadOnly && !input.MFTReport.DiskWritesEnabled
		report.DiskWritesEnabled = report.DiskWritesEnabled || input.MFTReport.DiskWritesEnabled
		report.Warnings = appendEvidenceWarnings(report.Warnings, input.MFTReport.Warnings)
	}
	if input.IndexReport != nil {
		collectedSources++
		report.LibraryReadOnly = report.LibraryReadOnly && input.IndexReport.LibraryReadOnly && !input.IndexReport.DiskWritesEnabled
		report.DiskWritesEnabled = report.DiskWritesEnabled || input.IndexReport.DiskWritesEnabled
		report.Warnings = appendEvidenceWarnings(report.Warnings, input.IndexReport.Warnings)
	}
	if input.USNReport != nil {
		collectedSources++
		report.LibraryReadOnly = report.LibraryReadOnly && input.USNReport.LibraryReadOnly && !input.USNReport.DiskWritesEnabled
		report.DiskWritesEnabled = report.DiskWritesEnabled || input.USNReport.DiskWritesEnabled
		report.Warnings = appendEvidenceWarnings(report.Warnings, input.USNReport.Warnings)
	}
	if input.LogReport != nil {
		collectedSources++
		report.LibraryReadOnly = report.LibraryReadOnly && input.LogReport.LibraryReadOnly && !input.LogReport.DiskWritesEnabled
		report.DiskWritesEnabled = report.DiskWritesEnabled || input.LogReport.DiskWritesEnabled
		report.Warnings = appendEvidenceWarnings(report.Warnings, input.LogReport.Warnings)
	}
	if collectedSources == 0 {
		report.LibraryReadOnly = false
	} else if !report.LibraryReadOnly {
		report.Status = StatusPartial
		report.Warnings = appendEvidenceWarnings(report.Warnings, []Finding{{
			Code: "ntfs_evidence_read_only_not_confirmed",
			Message: "No todas las fuentes consultadas confirmaron que el parser estuviera en modo de solo lectura.",
		}})
	}
	if report.DiskWritesEnabled {
		report.Status = StatusPartial
		report.Warnings = appendEvidenceWarnings(report.Warnings, []Finding{{
			Code: "ntfs_evidence_source_writes_enabled",
			Message: "Al menos una fuente declara que las escrituras desde el parser están habilitadas; el informe combinado no puede considerarse solo lectura.",
		}})
	}

	relations := make(evidenceRelations)
	register := func(identity *EvidenceIdentity, source string) {
		if identity == nil || (identity.RecordNumber == 0 && identity.SequenceNumber == 0) {
			return
		}
		key := evidenceIdentityKey{record: identity.RecordNumber, sequence: identity.SequenceNumber}
		if relations[key] == nil {
			relations[key] = make(map[string]struct{})
		}
		relations[key][source] = struct{}{}
	}
	toEvidenceIdentity := func(record uint64, sequence uint16) *EvidenceIdentity {
		return &EvidenceIdentity{RecordNumber: record, SequenceNumber: sequence}
	}

	for _, entry := range input.MFTEntries {
		register(toEvidenceIdentity(entry.Identity.RecordNumber, entry.Identity.SequenceNumber), "MFT")
		if entry.ParentReference != 0 {
			register(toEvidenceIdentity(entry.ParentReference, entry.ParentSequence), "MFT_PARENT")
		}
		for _, name := range entry.Names {
			if name.ParentReference != 0 {
				register(toEvidenceIdentity(name.ParentReference, name.ParentSequence), "MFT_PARENT")
			}
		}
	}
	for _, event := range input.USNEvents {
		register(toEvidenceIdentity(event.File.RecordNumber, event.File.SequenceNumber), "USN")
		register(toEvidenceIdentity(event.Parent.RecordNumber, event.Parent.SequenceNumber), "USN_PARENT")
	}
	for _, record := range input.LogRecords {
		if record.Target != nil {
			register(toEvidenceIdentity(record.Target.Identity.RecordNumber, record.Target.Identity.SequenceNumber), "$LogFile")
		}
	}
	for _, evidence := range input.IndexEntries {
		register(toEvidenceIdentity(evidence.Target.RecordNumber, evidence.Target.SequenceNumber), "$I30")
		register(toEvidenceIdentity(evidence.Directory.RecordNumber, evidence.Directory.SequenceNumber), "$I30_PARENT")
	}

	addRow := func(row EvidenceTimelineRow) {
		if len(report.Rows) >= MaxEvidenceReportRows {
			report.RowsOmitted++
			report.Status = StatusPartial
			return
		}
		row.RelatedSources = relatedEvidenceSources(relations, row.Identity, row.Source, false)
		row.ParentRelatedSources = relatedEvidenceSources(relations, row.ParentIdentity, "", true)
		report.Rows = append(report.Rows, row)
	}

	for index, event := range input.USNEvents {
		identity := toEvidenceIdentity(event.File.RecordNumber, event.File.SequenceNumber)
		parent := toEvidenceIdentity(event.Parent.RecordNumber, event.Parent.SequenceNumber)
		var timestamp *time.Time
		temporalKind := "usn_order"
		timestampSource := ""
		if event.TimestampAvailable && event.Timestamp != nil && !event.Timestamp.IsZero() {
			stamp := event.Timestamp.UTC()
			timestamp = &stamp
			temporalKind = "timestamp"
			timestampSource = "$UsnJrnl:$J"
		}
		title := event.Name
		if title == "" {
			title = "Registro USN sin nombre (V4 o metadatos ausentes)"
		}
		detail := "Motivos: " + joinEvidenceReasons(event.Reasons) +
			" · MFT actual: " + event.CurrentMFTState +
			" · Padre actual: " + event.ParentMFTState
		addRow(EvidenceTimelineRow{
			Key:             fmt.Sprintf("usn:%d:%d", event.USN, index),
			Source:          "USN",
			Title:           title,
			Timestamp:       timestamp,
			TimestampSource: timestampSource,
			TemporalKind:    temporalKind,
			OrderLabel:      fmt.Sprintf("USN %d", event.USN),
			OrderValue:      fmt.Sprintf("%d", event.USN),
			Identity:        identity,
			ParentIdentity:  parent,
			Name:            event.Name,
			Path:            event.CurrentPath,
			PathSemantics:   "current_mft_lookup_not_historical",
			Detail:           detail,
		})
	}

	for index, record := range input.LogRecords {
		var identity *EvidenceIdentity
		if record.Target != nil {
			identity = toEvidenceIdentity(record.Target.Identity.RecordNumber, record.Target.Identity.SequenceNumber)
		}
		title := record.RedoOperation
		if title == "" {
			title = record.RecordType
		}
		if title == "" {
			title = "Registro transaccional"
		}
		detail := fmt.Sprintf("Undo: %s · MFT: %s · Payload redo/undo: %d/%d bytes (contenido no expuesto) · TX %d",
			emptyEvidenceValue(record.UndoOperation, "no disponible"),
			record.TargetMFTState,
			record.RedoDataBytes,
			record.UndoDataBytes,
			record.TransactionID,
		)
		addRow(EvidenceTimelineRow{
			Key:            "log:" + record.LSN + ":" + fmt.Sprint(index),
			Source:         "$LogFile",
			Title:          title,
			TemporalKind:   "lsn_order",
			OrderLabel:     "LSN " + record.LSN + " · TX " + fmt.Sprint(record.TransactionID),
			OrderValue:     record.LSN,
			Identity:       identity,
			Path:           record.CurrentPath,
			PathSemantics:  "current_mft_lookup_not_historical",
			Detail:         detail,
		})
	}

	for index, evidence := range input.IndexEntries {
		identity := toEvidenceIdentity(evidence.Target.RecordNumber, evidence.Target.SequenceNumber)
		parent := toEvidenceIdentity(evidence.Directory.RecordNumber, evidence.Directory.SequenceNumber)
		path := evidence.DirectoryPath
		if path == "" || path == "/" {
			path = "/" + evidence.Name
		} else {
			path = path + "/" + evidence.Name
		}
		kind := "Entrada observada en índice activo"
		if evidence.Residual {
			kind = "Entrada residual/slack"
		}
		detail := fmt.Sprintf("%s · Estado MFT: %s · Tipo: %s · Padre coincidente: %t · Namespace: %s",
			kind, evidence.MFTState, evidence.TargetType, evidence.ParentMatchesDirectory, evidence.Namespace)
		addRow(EvidenceTimelineRow{
			Key:            fmt.Sprintf("i30:%s:%d:%d:%d", evidence.Source, evidence.Target.RecordNumber, evidence.Target.SequenceNumber, index),
			Source:         "$I30",
			Title:          evidence.Name,
			TemporalKind:   "snapshot",
			OrderLabel:     evidence.Source,
			OrderValue:     evidence.Source,
			Identity:       identity,
			ParentIdentity: parent,
			Name:           evidence.Name,
			Path:           path,
			PathSemantics:  "directory_index_observation_not_historical_timestamp",
			Detail:         detail,
		})
	}

	for entryIndex, entry := range input.MFTEntries {
		identity := toEvidenceIdentity(entry.Identity.RecordNumber, entry.Identity.SequenceNumber)
		title := entry.Name
		if title == "" {
			title = entry.Path
		}
		if title == "" {
			title = fmt.Sprintf("Registro MFT %d", entry.Identity.RecordNumber)
		}
		state := "Registro activo"
		if entry.Deleted {
			state = "Slot inactivo/candidato eliminado: solo metadatos"
		}
		state += " · Tipo: " + entry.Type + fmt.Sprintf(" · Tamaño: %d bytes", entry.SizeBytes)
		hasTimestamp := false
		standardTimes := []struct {
			field string
			value *time.Time
		}{
			{field: "creación", value: entry.CreatedAt},
			{field: "modificación", value: entry.ModifiedAt},
			{field: "cambio del registro", value: entry.MFTChangedAt},
			{field: "acceso", value: entry.AccessedAt},
		}
		for _, field := range standardTimes {
			if field.value == nil || field.value.IsZero() {
				continue
			}
			hasTimestamp = true
			stamp := field.value.UTC()
			addRow(EvidenceTimelineRow{
				Key:             fmt.Sprintf("mft:%d:%d:standard:%s", entry.Identity.RecordNumber, entry.Identity.SequenceNumber, field.field),
				Source:          "MFT",
				Title:           title + " · $STANDARD_INFORMATION · " + field.field,
				Timestamp:       &stamp,
				TimestampSource: "$STANDARD_INFORMATION",
				TemporalKind:    "timestamp",
				Identity:        identity,
				Path:            entry.Path,
				PathSemantics:   "current_mft_path",
				Detail:          state + " · Metadata del registro MFT; no acredita por sí sola una acción humana.",
			})
		}
		for nameIndex, name := range entry.Names {
			parent := toEvidenceIdentity(name.ParentReference, name.ParentSequence)
			nameTimes := []struct {
				field string
				value *time.Time
			}{
				{field: "creación", value: name.CreatedAt},
				{field: "modificación", value: name.ModifiedAt},
				{field: "cambio del registro", value: name.MFTChangedAt},
				{field: "acceso", value: name.AccessedAt},
			}
			for _, field := range nameTimes {
				if field.value == nil || field.value.IsZero() {
					continue
				}
				hasTimestamp = true
				stamp := field.value.UTC()
				nameTitle := name.Name
				if nameTitle == "" {
					nameTitle = title
				}
				addRow(EvidenceTimelineRow{
					Key:             fmt.Sprintf("mft:%d:%d:filename:%d:%s", entry.Identity.RecordNumber, entry.Identity.SequenceNumber, nameIndex, field.field),
					Source:          "MFT",
					Title:           nameTitle + " · $FILE_NAME · " + field.field,
					Timestamp:       &stamp,
					TimestampSource: "$FILE_NAME",
					TemporalKind:    "timestamp",
					Identity:        identity,
					ParentIdentity:  parent,
					Name:            name.Name,
					PathSemantics:   "filename_link_without_reconstructed_historical_path",
					Detail:          state + " · Namespace " + name.Namespace + " · Padre MFT " +
						fmt.Sprintf("%d/%d", name.ParentReference, name.ParentSequence) +
						". Puede diferir de $STANDARD_INFORMATION; la diferencia no prueba manipulación ni actividad humana.",
				})
			}
		}
		if !hasTimestamp {
			addRow(EvidenceTimelineRow{
				Key:            fmt.Sprintf("mft:%d:%d:snapshot:%d", entry.Identity.RecordNumber, entry.Identity.SequenceNumber, entryIndex),
				Source:         "MFT",
				Title:          title,
				TemporalKind:   "snapshot",
				OrderLabel:     "Estado MFT observado · sin fecha",
				Identity:       identity,
				Path:           entry.Path,
				PathSemantics:  "current_mft_path",
				Detail:         state,
			})
		}
	}

	sort.SliceStable(report.Rows, func(i, j int) bool {
		left, right := report.Rows[i], report.Rows[j]
		leftTime, rightTime := evidenceTimestamp(left), evidenceTimestamp(right)
		if leftTime != nil && rightTime != nil {
			return leftTime.After(*rightTime)
		}
		if leftTime != nil {
			return true
		}
		if rightTime != nil {
			return false
		}
		leftRank, rightRank := evidenceSourceRank(left.Source), evidenceSourceRank(right.Source)
		return leftRank < rightRank
	})

	if report.RowsOmitted > 0 {
		report.Warnings = appendEvidenceWarnings(report.Warnings, []Finding{{
			Code: "ntfs_evidence_rows_limited",
			Message: fmt.Sprintf("Se omitieron %d filas al alcanzar el límite de %d observaciones; las fuentes conservan sus contadores originales.", report.RowsOmitted, MaxEvidenceReportRows),
		}})
	}
	return report
}

func cloneEvidenceLogTransactions(values []LogFileTransaction) []LogFileTransaction {
	transactions := make([]LogFileTransaction, len(values))
	for index, value := range values {
		transactions[index] = value
		transactions[index].Operations = append([]string{}, value.Operations...)
	}
	return transactions
}

func evidenceMFTCoverage(entries []Entry, source *ScanReport, truncated bool) EvidenceSourceCoverage {
	coverage := EvidenceSourceCoverage{Status: "not_collected", RepresentedRecords: uint64(len(entries)), Truncated: truncated}
	if source == nil {
		return coverage
	}
	coverage.Status = source.Status
	coverage.ObservedRecords = source.EntriesVisited
	coverage.ScopeNote = source.ScopeNote
	if source.MFTRecordsUnreported > 0 {
		coverage.Truncated = true
	}
	if source.MFTRecordsUnparsed > 0 || source.ErrorsObserved > 0 {
		coverage.Status = StatusPartial
	}
	if coverage.Truncated && coverage.Status == StatusAvailable {
		coverage.Status = StatusPartial
	}
	return coverage
}

func evidenceIndexCoverage(entries []DirectoryIndexEvidence, source *IndexScanReport, truncated bool) EvidenceSourceCoverage {
	coverage := EvidenceSourceCoverage{Status: "not_collected", RepresentedRecords: uint64(len(entries)), Truncated: truncated}
	if source == nil {
		return coverage
	}
	coverage.Status = source.Status
	coverage.ObservedRecords = source.IndexEntriesVisited
	coverage.ScopeNote = source.ScopeNote
	if source.IndexEntriesEmitted > uint64(len(entries)) || source.MFTRecordsUnreported > 0 {
		coverage.Truncated = true
	}
	if source.MFTRecordsUnparsed > 0 || source.DirectoriesPartial > 0 || source.DirectoriesUnavailable > 0 {
		coverage.Status = StatusPartial
	}
	if coverage.Truncated && coverage.Status == StatusAvailable {
		coverage.Status = StatusPartial
	}
	return coverage
}

func evidenceUSNCoverage(entries []USNEvent, source *USNScanReport) EvidenceSourceCoverage {
	coverage := EvidenceSourceCoverage{Status: "not_collected", RepresentedRecords: uint64(len(entries))}
	if source == nil {
		return coverage
	}
	coverage.Status = source.Status
	coverage.ObservedRecords = source.RecordsParsed
	coverage.ScopeNote = source.ScopeNote
	coverage.Truncated = source.ByteLimitReached || source.RecordLimitReached ||
		source.RecordsEmitted > uint64(len(entries))
	if source.SparseBytesSkipped > 0 || source.SparseGapsObserved > 0 ||
		source.RecordsMalformed > 0 || source.IncompleteTailBytes > 0 ||
		source.USNOrderRegressions > 0 || source.USNDuplicateValues > 0 {
		coverage.Status = StatusPartial
	}
	if coverage.Truncated && coverage.Status == StatusAvailable {
		coverage.Status = StatusPartial
	}
	return coverage
}

func evidenceLogCoverage(entries []LogFileEvent, source *LogFileScanReport) EvidenceSourceCoverage {
	coverage := EvidenceSourceCoverage{Status: "not_collected", RepresentedRecords: uint64(len(entries))}
	if source == nil {
		return coverage
	}
	coverage.Status = source.Status
	coverage.ObservedRecords = source.RecordsParsed
	coverage.ScopeNote = source.ScopeNote
	coverage.Truncated = source.RecordLimitReached ||
		source.RecordsEmitted > uint64(len(entries))
	if source.SparseBytes > 0 || source.SparseRegions > 0 {
		coverage.Status = StatusPartial
	}
	if coverage.Truncated && coverage.Status == StatusAvailable {
		coverage.Status = StatusPartial
	}
	return coverage
}

func relatedEvidenceSources(relations evidenceRelations, identity *EvidenceIdentity, exclude string, includeParentRelations bool) []string {
	if identity == nil {
		return nil
	}
	found := relations[evidenceIdentityKey{record: identity.RecordNumber, sequence: identity.SequenceNumber}]
	if len(found) == 0 {
		return nil
	}
	unique := make(map[string]struct{}, len(found))
	for source := range found {
		switch source {
		case "USN_PARENT":
			if includeParentRelations {
				unique["USN"] = struct{}{}
			}
		case "$I30_PARENT":
			if includeParentRelations {
				unique["$I30"] = struct{}{}
			}
		case "MFT_PARENT":
			if includeParentRelations {
				unique["MFT"] = struct{}{}
			}
		default:
			if source != exclude {
				unique[source] = struct{}{}
			}
		}
	}
	values := make([]string, 0, len(unique))
	for source := range unique {
		values = append(values, source)
	}
	sort.Strings(values)
	return values
}

func evidenceTimestamp(row EvidenceTimelineRow) *time.Time {
	if row.Timestamp == nil || row.Timestamp.IsZero() {
		return nil
	}
	return row.Timestamp
}

func evidenceSourceRank(source string) int {
	switch source {
	case "USN":
		return 0
	case "$LogFile":
		return 1
	case "$I30":
		return 2
	default:
		return 3
	}
}

func joinEvidenceReasons(reasons []string) string {
	if len(reasons) == 0 {
		return "no disponibles"
	}
	value := ""
	for index, reason := range reasons {
		if index > 0 {
			value += ", "
		}
		value += reason
	}
	return value
}

func emptyEvidenceValue(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

func appendEvidenceWarnings(target, source []Finding) []Finding {
	seen := make(map[string]struct{}, len(target)+len(source))
	for _, finding := range target {
		seen[finding.Code] = struct{}{}
	}
	for _, finding := range source {
		if finding.Code == "" {
			continue
		}
		if _, exists := seen[finding.Code]; exists {
			continue
		}
		if len(target) >= 128 {
			break
		}
		seen[finding.Code] = struct{}{}
		target = append(target, finding)
	}
	return target
}
