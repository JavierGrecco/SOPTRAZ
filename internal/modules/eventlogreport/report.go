// Package eventlogreport normalizes bounded, read-only operating-system event logs.
package eventlogreport

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"
	"unicode"
)

const (
	ChannelSystem            = "System"
	ChannelApplication       = "Application"
	ChannelUnifiedLog        = "UnifiedLog"
	ChannelJournal           = "Journal"
	ChannelDiagnosticReports = "DiagnosticReports"

	SchemaVersion              = "1.5.0"
	DefaultWindowHours         = 24
	MinWindowHours             = 1
	MaxWindowHours             = 168
	DefaultLimit               = 150
	MinLimit                   = 1
	MaxLimit                   = 500
	CollectionOK               = "ok"
	CollectionPartial          = "partial"
	CollectionUnavailable      = "unavailable"
	CollectionUnsupported      = "unsupported"
	CollectionPermissionDenied = "permission_denied"
	CollectionTimedOut         = "timed_out"
	CategoryUnexpectedShutdown = "unexpected_shutdown"
	CategoryBugcheck           = "bugcheck"
	CategoryPlannedShutdown    = "planned_shutdown"
	CategoryServiceFailure     = "service_failure"
	CategoryDeviceDriver       = "device_driver"
	CategoryStorageIO          = "storage_io"
	CategoryHardware           = "hardware"
	CategoryApplicationCrash   = "application_crash"
	CategoryKernelPanic        = "kernel_panic"
	CategorySystemUpdate       = "system_update"
	CategorySystem             = "system"
)

var (
	ErrSourceUnsupported      = errors.New("event log source unsupported")
	ErrSourceUnavailable      = errors.New("event log source unavailable")
	ErrSourcePermissionDenied = errors.New("event log source permission denied")
)

type Event struct {
	Channel        string     `json:"channel"`
	Provider       string     `json:"provider"`
	NativeCategory string     `json:"native_category,omitempty"`
	EventID        uint32     `json:"event_id,omitempty"`
	Level          uint32     `json:"level"`
	Severity       string     `json:"severity"`
	RecordID       uint64     `json:"record_id,omitempty"`
	TimeCreated    *time.Time `json:"time_created,omitempty"`
	Category       string     `json:"category"`
	Summary        string     `json:"summary"`
	Recommendation string     `json:"recommendation"`
}

type ChannelStatus struct {
	Name             string `json:"name"`
	CollectionStatus string `json:"collection_status"`
	InspectedCount   int    `json:"inspected_count"`
	Truncated        bool   `json:"truncated"`
}

type Warning struct {
	Code    string `json:"code"`
	Count   int    `json:"count"`
	Message string `json:"message"`
}

type Report struct {
	SchemaVersion    string                      `json:"schema_version"`
	GeneratedAt      time.Time                   `json:"generated_at"`
	WindowHours      int                         `json:"window_hours"`
	CollectionStatus string                      `json:"collection_status"`
	Source           string                      `json:"source,omitempty"`
	InspectedCount   int                         `json:"inspected_count"`
	ReturnedCount    int                         `json:"returned_count"`
	Limit            int                         `json:"limit"`
	Truncated        bool                        `json:"truncated"`
	Channels         []ChannelStatus             `json:"channels"`
	Events           []Event                     `json:"events"`
	Warnings         []Warning                   `json:"warnings"`
	BootSequence     *WindowsBootSequenceSummary `json:"boot_sequence,omitempty"`
	MutationsApplied bool                        `json:"mutations_applied"`
	PrivacyNotice    string                      `json:"privacy_notice"`
	ScopeNote        string                      `json:"scope_note"`
}

// RawEvent contains only fields extracted from the native event envelope.
// Rendered messages and raw event payloads are never retained in the report.
type RawEvent struct {
	Channel        string
	Provider       string
	NativeCategory string
	EventID        uint32
	Level          uint32
	Severity       string
	RecordID       uint64
	TimeCreated    *time.Time
}

type Snapshot struct {
	Source           string
	CollectionStatus string
	InspectedCount   int
	Truncated        bool
	Channels         []ChannelStatus
	Events           []RawEvent
	Warnings         []Warning
}

type Source interface {
	Snapshot(context.Context, int, int) (Snapshot, error)
}

func Collect(ctx context.Context, source Source, windowHours, limit int) Report {
	report := Report{
		SchemaVersion:    SchemaVersion,
		GeneratedAt:      time.Now().UTC().Round(0),
		WindowHours:      windowHours,
		CollectionStatus: CollectionUnavailable,
		Limit:            limit,
		Channels:         []ChannelStatus{},
		Events:           []Event{},
		Warnings:         []Warning{},
		MutationsApplied: false,
		PrivacyNotice:    "Se conservan proveedor/subsistema, canal, categoría nativa, identificador numérico cuando existe, severidad y fecha. Para crash reports macOS se conserva el nombre corto del proceso y el tipo/señal de excepción; para kernel panic solo una etiqueta fija y la fecha. No se exportan XML crudos, mensajes, argumentos, incident IDs, nombres de equipo, SID, nombres de usuario, rutas, PID, hilos, backtraces, cadenas de panic ni direcciones de memoria.",
		ScopeNote:        "Consulta local de solo lectura, limitada por antigüedad y cantidad, mediante Windows Event Log, macOS Unified Logging y crash reports .ips del sistema, o el journal de systemd en Linux según la plataforma. En Linux solo se consultan registros locales del sistema y kernel accesibles al usuario actual; la cobertura puede ser parcial. En macOS, los informes .ips incluyen bug_type 309 de plataforma macOS y bug_type 210 con macOSPanicString reconocible; los archivos .panic históricos y los informes en subdirectorios no se interpretan todavía. No limpia, exporta, habilita ni modifica registros; no ejecuta comandos externos ni abre conexiones de red. La ausencia de eventos no certifica que el sistema esté sano.",
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if windowHours < MinWindowHours || windowHours > MaxWindowHours {
		report.Warnings = append(report.Warnings, Warning{Code: "invalid_window", Count: 1, Message: "La ventana temporal solicitada está fuera del rango permitido."})
		return report
	}
	if limit < MinLimit || limit > MaxLimit {
		report.Warnings = append(report.Warnings, Warning{Code: "invalid_limit", Count: 1, Message: "El límite de eventos solicitado está fuera del rango permitido."})
		return report
	}
	if source == nil {
		report.Warnings = append(report.Warnings, Warning{Code: "event_source_unavailable", Count: 1, Message: "No está disponible la fuente de registros del sistema."})
		return report
	}
	if err := ctx.Err(); err != nil {
		report.CollectionStatus = CollectionTimedOut
		if errors.Is(err, context.Canceled) {
			report.CollectionStatus = CollectionUnavailable
		}
		report.Warnings = append(report.Warnings, Warning{Code: "collection_interrupted", Count: 1, Message: "La consulta fue interrumpida antes de leer los registros."})
		return report
	}

	snapshot, err := source.Snapshot(ctx, windowHours, limit)
	if err != nil {
		switch {
		case errors.Is(err, ErrSourceUnsupported):
			report.CollectionStatus = CollectionUnsupported
			report.Warnings = append(report.Warnings, Warning{Code: "event_source_unsupported", Count: 1, Message: "Este sistema todavía no tiene un adaptador revisado para consultar sus registros nativos."})
		case errors.Is(err, ErrSourcePermissionDenied):
			report.CollectionStatus = CollectionPermissionDenied
			report.Warnings = append(report.Warnings, Warning{Code: "event_source_permission_denied", Count: 1, Message: "El sistema denegó el acceso a los registros consultados."})
		case errors.Is(err, context.DeadlineExceeded):
			report.CollectionStatus = CollectionTimedOut
			report.Warnings = append(report.Warnings, Warning{Code: "event_collection_timeout", Count: 1, Message: "Se agotó el tiempo límite al consultar los registros."})
		default:
			report.Warnings = append(report.Warnings, Warning{Code: "event_source_unavailable", Count: 1, Message: "No se pudo consultar la fuente nativa de registros."})
		}
		return report
	}

	report.Source = sanitizeText(snapshot.Source, 96)
	report.CollectionStatus = validCollectionStatus(snapshot.CollectionStatus)
	report.InspectedCount = snapshot.InspectedCount
	if report.InspectedCount < len(snapshot.Events) {
		report.InspectedCount = len(snapshot.Events)
	}
	report.Truncated = snapshot.Truncated
	report.Channels = normalizeChannels(snapshot.Channels)
	for _, warning := range snapshot.Warnings {
		warning.Code = sanitizeText(warning.Code, 96)
		warning.Message = sanitizeText(warning.Message, 512)
		if warning.Count < 0 {
			warning.Count = 0
		}
		if warning.Code != "" && warning.Message != "" {
			report.Warnings = append(report.Warnings, warning)
		}
	}
	for _, raw := range snapshot.Events {
		event, ok := normalizeEvent(raw)
		if !ok {
			report.Warnings = append(report.Warnings, Warning{Code: "event_record_invalid", Count: 1, Message: "Se omitió un registro que no contenía los campos mínimos esperados."})
			continue
		}
		report.Events = append(report.Events, event)
	}
	sort.Slice(report.Events, func(i, j int) bool {
		left, right := report.Events[i], report.Events[j]
		if left.TimeCreated == nil || right.TimeCreated == nil {
			if left.TimeCreated == nil && right.TimeCreated != nil {
				return false
			}
			if left.TimeCreated != nil && right.TimeCreated == nil {
				return true
			}
		} else if !left.TimeCreated.Equal(*right.TimeCreated) {
			return left.TimeCreated.After(*right.TimeCreated)
		}
		if left.Channel != right.Channel {
			return left.Channel < right.Channel
		}
		return left.RecordID > right.RecordID
	})
	if len(report.Events) > limit {
		report.Events = report.Events[:limit]
		report.Truncated = true
	}
	report.ReturnedCount = len(report.Events)
	if report.InspectedCount < report.ReturnedCount {
		report.InspectedCount = report.ReturnedCount
	}
	if report.Truncated && report.CollectionStatus == CollectionOK {
		report.CollectionStatus = CollectionPartial
	}
	if len(report.Warnings) > 0 && report.CollectionStatus == CollectionOK {
		report.CollectionStatus = CollectionPartial
	}
	report.BootSequence = AnalyzeWindowsBootSequence(report.Source, report.CollectionStatus, report.WindowHours, report.Truncated, report.Events)
	return report
}

func normalizeEvent(raw RawEvent) (Event, bool) {
	channel := strings.TrimSpace(raw.Channel)
	if channel != ChannelSystem && channel != ChannelApplication && channel != ChannelUnifiedLog && channel != ChannelJournal && channel != ChannelDiagnosticReports {
		return Event{}, false
	}
	provider := sanitizeText(raw.Provider, 128)
	if provider == "" {
		provider = "Proveedor desconocido"
	}
	nativeCategory := sanitizeText(raw.NativeCategory, 128)
	severity := severityText(raw.Level)
	if raw.Severity != "" {
		severity = normalizeSeverity(raw.Severity)
	}
	var category, summary, recommendation string
	switch channel {
	case ChannelUnifiedLog:
		category, summary, recommendation = classifyUnifiedLog(provider, nativeCategory, severity)
	case ChannelJournal:
		category, summary, recommendation = classifyJournal(provider, nativeCategory, severity)
	case ChannelDiagnosticReports:
		category, summary, recommendation = classifyDiagnosticReport(provider, nativeCategory)
	default:
		category, summary, recommendation = classifyEvent(provider, raw.EventID)
	}
	return Event{
		Channel: channel, Provider: provider, NativeCategory: nativeCategory,
		EventID: raw.EventID, Level: raw.Level, Severity: severity,
		RecordID: raw.RecordID, TimeCreated: cloneTime(raw.TimeCreated),
		Category: category, Summary: summary, Recommendation: recommendation,
	}, true
}

func normalizeSeverity(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "critical":
		return "critical"
	case "error":
		return "error"
	case "warning":
		return "warning"
	case "information", "info", "notice":
		return "information"
	case "verbose", "debug":
		return "verbose"
	default:
		return "unknown"
	}
}

// classifyDiagnosticReport classifies process crashes and kernel panics from
// allowlisted metadata only; it does not infer a hardware root cause.
func classifyDiagnosticReport(provider, exception string) (string, string, string) {
	if provider == "kernel" && exception == "kernel_panic" {
		return CategoryKernelPanic, "macOS registró un pánico del kernel.",
			"Preservar los datos y correlacionar la fecha con reinicios, temperatura, almacenamiento, dispositivos y cambios recientes. El informe no demuestra por sí solo una avería física ni identifica un controlador culpable."
	}
	summary := "macOS registró un cierre anormal del proceso " + provider + "."
	if exception != "" {
		summary += " Excepción: " + exception + "."
	}
	return CategoryApplicationCrash, summary,
		"Revisar la versión de la aplicación y correlacionar la fecha con Unified Logging, actualizaciones y cambios recientes. El crash report por sí solo no demuestra una avería de hardware."
}

// classifyJournal uses only structured metadata; journal messages and
// process identity fields are intentionally not collected.
func classifyJournal(provider, transport, severity string) (string, string, string) {
	if strings.EqualFold(strings.TrimSpace(transport), "kernel") {
		return CategorySystem,
			"Linux registró un evento del kernel con severidad " + severity + ".",
			"Correlacionar la hora con errores de almacenamiento, controladores, temperatura y reinicios. El journal conserva evidencia estructurada, no la causa raíz; revisar el registro original local si hace falta más contexto."
	}
	return CategorySystem,
		"Linux registró un evento del journal del sistema con severidad " + severity + ".",
		"Correlacionar la hora con procesos, servicios y síntomas observados. El proveedor identifica el origen del registro, pero no demuestra una causa raíz."
}

// Unified Logging exposes subsystem, category and level rather than a stable
// numeric Event ID. Classification uses only those structured fields.
func classifyUnifiedLog(provider, nativeCategory, severity string) (string, string, string) {
	subsystem := strings.ToLower(provider)
	category := strings.ToLower(nativeCategory)
	switch {
	case containsAny(subsystem, "apfs", "disk", "storage", "nvme", "volume") ||
		containsAny(category, "apfs", "disk", "storage", "nvme", "volume"):
		return CategoryStorageIO,
			"macOS registró un evento de error relacionado con almacenamiento.",
			"Correlacionar la hora con SMART, el inventario físico y los síntomas del volumen. Preservar los datos antes de reparar el filesystem."
	case containsAny(subsystem, "iokit", "driver") || containsAny(category, "driver", "device"):
		return CategoryDeviceDriver,
			"macOS registró un evento relacionado con un controlador o dispositivo.",
			"Correlacionar la hora con el modelo del equipo, cambios de periféricos y diagnósticos del fabricante. No sustituir controladores automáticamente."
	case containsAny(subsystem, "thermal", "smc", "power") || containsAny(category, "hardware", "thermal", "power"):
		return CategoryHardware,
			"macOS registró un evento relacionado con hardware, alimentación o térmica.",
			"Comparar la hora con temperatura, almacenamiento y alimentación. Este registro no demuestra por sí solo una avería física."
	default:
		if severity == "critical" {
			return CategorySystem,
				"macOS registró un evento Unified Logging de nivel fault.",
				"Revisar el subsistema y la categoría en Console y correlacionar la hora con reinicios, bloqueos y otros diagnósticos. El mensaje original no se conserva."
		}
		return CategorySystem,
			"macOS registró un evento Unified Logging de nivel error.",
			"Revisar el subsistema y la categoría en Console y correlacionar la hora con el síntoma observado. El mensaje original no se conserva."
	}
}

func containsAny(value string, terms ...string) bool {
	for _, term := range terms {
		if strings.Contains(value, term) {
			return true
		}
	}
	return false
}

// Classification always considers provider and Event ID together. An ID alone
// is not a stable diagnosis or evidence of root cause.
func classifyEvent(provider string, eventID uint32) (string, string, string) {
	lower := strings.ToLower(provider)
	switch {
	case (strings.Contains(lower, "kernel-power") && eventID == 41) || (strings.EqualFold(provider, "EventLog") && eventID == 6008):
		return CategoryUnexpectedShutdown, "Windows registró un apagado o reinicio inesperado; este evento no identifica por sí solo la causa.", "Comparar la hora con BugCheck, WHEA, almacenamiento, temperatura y cambios recientes. No atribuirlo automáticamente a la fuente de alimentación."
	case strings.Contains(lower, "wer-systemerrorreporting") && eventID == 1001:
		return CategoryBugcheck, "Windows registró un BugCheck y un posible reinicio asociado.", "Revisar el código de comprobación y el volcado indicado por Windows; correlacionar con controladores y hardware anteriores al incidente."
	case strings.EqualFold(provider, "User32") && eventID == 1074:
		return CategoryPlannedShutdown, "Windows registró una solicitud de apagado o reinicio iniciada por un proceso o usuario.", "Revisar el detalle original en el Visor de eventos y correlacionar la hora con actualizaciones o instalaciones."
	case strings.Contains(lower, "service control manager") && isServiceFailureEvent(eventID):
		return CategoryServiceFailure, "El Service Control Manager registró un fallo o una interrupción de servicio.", "Identificar el servicio en el evento original y revisar sus dependencias y registros cercanos. No iniciar, detener ni reconfigurar servicios automáticamente."
	case strings.Contains(lower, "kernel-pnp") || strings.Contains(lower, "userpnp"):
		return CategoryDeviceDriver, "Windows registró un evento relacionado con un dispositivo Plug and Play o su controlador.", "Comparar la hora con device-errors-report y revisar el dispositivo/controlador correspondiente. El evento no autoriza instalar o sustituir drivers."
	case strings.Contains(lower, "whea-logger"):
		return CategoryHardware, "Windows registró un evento de la arquitectura WHEA relacionado con hardware.", "Revisar el detalle original, firmware y pruebas específicas del componente. Un evento corregido no demuestra por sí solo una avería física."
	case isStorageProvider(lower) && isStorageEvent(eventID):
		return CategoryStorageIO, "Windows registró un evento relacionado con almacenamiento o entrada/salida.", "Correlacionar con SMART, modelo/controlador y cableado. Si el medio presenta errores, desconexiones o ruidos, preservar datos antes de reparar el filesystem."
	case (strings.Contains(lower, "application error") && eventID == 1000) || (strings.Contains(lower, "application hang") && eventID == 1002) || (strings.Contains(lower, ".net runtime") && eventID == 1026):
		return CategoryApplicationCrash, "Windows registró un bloqueo o cierre anormal de una aplicación.", "Revisar aplicación, versión y eventos coincidentes. No finalizar procesos automáticamente."
	case strings.Contains(lower, "windowsupdateclient") && eventID == 19:
		return CategorySystemUpdate, "Windows registró una instalación de actualización completada.", "Comparar la hora con reinicios, errores de servicio y cambios de controladores; la proximidad temporal no demuestra causalidad."
	case (strings.Contains(lower, "kernel-general") && (eventID == 12 || eventID == 13)) || (strings.EqualFold(provider, "EventLog") && (eventID == 6005 || eventID == 6006 || eventID == 6009)):
		return CategorySystem, "Windows registró una transición de inicio, apagado o servicio de eventos.", "Usar la secuencia temporal para reconstruir el ciclo de inicio y apagado; contrastar con eventos de reinicio inesperado."
	default:
		return CategorySystem, "Windows registró una advertencia o error en el canal consultado.", "Revisar proveedor, identificador y eventos cercanos en el Visor de eventos antes de concluir que existe una causa raíz."
	}
}

func isServiceFailureEvent(id uint32) bool {
	switch id {
	case 7000, 7001, 7009, 7011, 7023, 7024, 7031, 7034:
		return true
	default:
		return false
	}
}

func isStorageProvider(provider string) bool {
	return strings.Contains(provider, "disk") || strings.Contains(provider, "stor") || strings.Contains(provider, "ntfs") || strings.Contains(provider, "volmgr")
}

func isStorageEvent(id uint32) bool {
	switch id {
	case 7, 11, 15, 51, 55, 129, 153, 157:
		return true
	default:
		return false
	}
}

func severityText(level uint32) string {
	switch level {
	case 1:
		return "critical"
	case 2:
		return "error"
	case 3:
		return "warning"
	case 4:
		return "information"
	case 5:
		return "verbose"
	default:
		return "unknown"
	}
}

func normalizeChannels(source []ChannelStatus) []ChannelStatus {
	result := make([]ChannelStatus, 0, len(source))
	seen := make(map[string]bool)
	for _, channel := range source {
		name := strings.TrimSpace(channel.Name)
		if name != ChannelSystem && name != ChannelApplication && name != ChannelUnifiedLog && name != ChannelJournal && name != ChannelDiagnosticReports {
			continue
		}
		if seen[name] {
			continue
		}
		seen[name] = true
		channel.Name = name
		channel.CollectionStatus = validCollectionStatus(channel.CollectionStatus)
		if channel.InspectedCount < 0 {
			channel.InspectedCount = 0
		}
		result = append(result, channel)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Name < result[j].Name })
	return result
}

func validCollectionStatus(value string) string {
	switch value {
	case CollectionOK, CollectionPartial, CollectionUnavailable, CollectionUnsupported, CollectionPermissionDenied, CollectionTimedOut:
		return value
	default:
		return CollectionUnavailable
	}
}

func sanitizeText(value string, maximum int) string {
	var builder strings.Builder
	for _, r := range value {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029' {
			continue
		}
		builder.WriteRune(r)
		if builder.Len() >= maximum {
			break
		}
	}
	return strings.TrimSpace(builder.String())
}

func cloneTime(value *time.Time) *time.Time {
	if value == nil || value.IsZero() {
		return nil
	}
	copy := value.UTC().Round(0)
	return &copy
}
