// Package securityevidence reads a bounded subset of existing Windows Security
// events. It never enables auditing or stores raw event XML.
package securityevidence

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/securityposture"
)

const (
	SchemaVersion      = "1.0.0"
	DefaultWindowHours = 24
	MinWindowHours     = 1
	MaxWindowHours     = 168
	DefaultLimit       = 200
	MinLimit           = 1
	MaxLimit           = 500

	CollectionOK               = "ok"
	CollectionPartial          = "partial"
	CollectionUnavailable      = "unavailable"
	CollectionUnsupported      = "unsupported"
	CollectionPermissionDenied = "permission_denied"
	CollectionTimedOut         = "timed_out"
)

var (
	ErrUnsupported      = errors.New("security evidence source unsupported")
	ErrUnavailable      = errors.New("security evidence source unavailable")
	ErrPermissionDenied = errors.New("security evidence permission denied")
)

type Identity struct {
	SID    string `json:"sid,omitempty"`
	Name   string `json:"name,omitempty"`
	Domain string `json:"domain,omitempty"`
}

type Event struct {
	EventID              uint32     `json:"event_id"`
	Provider             string     `json:"provider,omitempty"`
	RecordID             uint64     `json:"record_id,omitempty"`
	TimeCreated          time.Time  `json:"time_created"`
	PreviousTime         *time.Time `json:"previous_time,omitempty"`
	NewTime              *time.Time `json:"new_time,omitempty"`
	Category             string     `json:"category"`
	Severity             string     `json:"severity"`
	Summary              string     `json:"summary"`
	Recommendation       string     `json:"recommendation"`
	Actor                *Identity  `json:"actor,omitempty"`
	Target               *Identity  `json:"target,omitempty"`
	TargetServer         string     `json:"target_server,omitempty"`
	Member               *Identity  `json:"member,omitempty"`
	SubjectLogonID       string     `json:"subject_logon_id,omitempty"`
	TargetLogonID        string     `json:"target_logon_id,omitempty"`
	LogonType            *uint32    `json:"logon_type,omitempty"`
	LogonTypeLabel       string     `json:"logon_type_label,omitempty"`
	SourceAddress        string     `json:"source_address,omitempty"`
	Workstation          string     `json:"workstation,omitempty"`
	FailureStatus        string     `json:"failure_status,omitempty"`
	FailureSubStatus     string     `json:"failure_sub_status,omitempty"`
	ProcessID            string     `json:"process_id,omitempty"`
	CreatorProcessID     string     `json:"creator_process_id,omitempty"`
	ProcessName          string     `json:"process_name,omitempty"`
	ParentProcessName    string     `json:"parent_process_name,omitempty"`
	TokenElevationType   string     `json:"token_elevation_type,omitempty"`
	TokenElevationLabel  string     `json:"token_elevation_label,omitempty"`
	AuditCategory        string     `json:"audit_category,omitempty"`
	AuditSubcategory     string     `json:"audit_subcategory,omitempty"`
	AuditSubcategoryGUID string     `json:"audit_subcategory_guid,omitempty"`
	AuditChanges         string     `json:"audit_changes,omitempty"`
	BootStartedAt        *time.Time `json:"boot_started_at,omitempty"`
}

type Warning struct {
	Code    string `json:"code"`
	Count   int    `json:"count"`
	Message string `json:"message"`
}

type Snapshot struct {
	Source           string
	CollectionStatus string
	InspectedCount   int
	Truncated        bool
	Events           []Event
	Warnings         []Warning
}

type Provider interface {
	Snapshot(context.Context, int, int, bool) (Snapshot, error)
}

type Report struct {
	SchemaVersion    string     `json:"schema_version"`
	GeneratedAt      time.Time  `json:"generated_at"`
	WindowHours      int        `json:"window_hours"`
	Limit            int        `json:"limit"`
	Profile          string     `json:"profile"`
	ProfileName      string     `json:"profile_name"`
	IncludeProcesses bool       `json:"include_processes"`
	EventIDsQueried  []uint32   `json:"event_ids_queried"`
	Source           string     `json:"source,omitempty"`
	CollectionStatus string     `json:"collection_status"`
	InspectedCount   int        `json:"inspected_count"`
	ReturnedCount    int        `json:"returned_count"`
	Truncated        bool       `json:"truncated"`
	OldestEventAt    *time.Time `json:"oldest_event_at,omitempty"`
	NewestEventAt    *time.Time `json:"newest_event_at,omitempty"`
	Events           []Event    `json:"events"`
	Warnings         []Warning  `json:"warnings"`
	MutationsApplied bool       `json:"mutations_applied"`
	ExecutionEnabled bool       `json:"execution_enabled"`
	PrivacyNotice    string     `json:"privacy_notice"`
	ScopeNote        string     `json:"scope_note"`
}

func QueriedEventIDs(includeProcesses bool) []uint32 {
	ids := []uint32{
		4608,       // Windows startup boundary for Logon ID correlation.
		4612, 4616, // Audit messages lost and system clock changes.
		1100, 1102, // Event Log service shutdown and Security log clear.
		4624, 4625, 4634, 4647, 4648, 4672,
		4719,
		4720, 4722, 4725, 4726, 4732, 4733,
	}
	if includeProcesses {
		ids = append(ids, 4688)
	}
	return ids
}

func IsSupportedEventID(id uint32, includeProcesses bool) bool {
	for _, candidate := range QueriedEventIDs(includeProcesses) {
		if candidate == id {
			return true
		}
	}
	return false
}

func Collect(ctx context.Context, provider Provider, hours, limit int, profile string, includeProcesses bool) Report {
	if !securityposture.ValidProfile(profile) {
		profile = securityposture.ProfileWorkstationStandard
	}
	report := Report{
		SchemaVersion:    SchemaVersion,
		GeneratedAt:      time.Now().UTC().Round(0),
		WindowHours:      hours,
		Limit:            limit,
		Profile:          profile,
		ProfileName:      securityposture.ProfileName(profile),
		IncludeProcesses: includeProcesses,
		EventIDsQueried:  QueriedEventIDs(includeProcesses),
		CollectionStatus: CollectionUnavailable,
		Events:           []Event{},
		Warnings:         []Warning{},
		MutationsApplied: false,
		ExecutionEnabled: false,
		PrivacyNotice:    "Este informe puede incluir nombres de cuentas, SID, dominios, direcciones IP, nombres de estaciones y rutas de ejecutables. Se procesa localmente y no se envía a terceros. No conserva XML original, mensajes de eventos, contraseñas, argumentos de procesos ni contenido de archivos.",
		ScopeNote:        "Consulta local de solo lectura del canal Security, limitada por ventana y cantidad. Incluye señales de pérdida de auditoría (4612) y cambios de hora del sistema (4616), que pueden afectar la integridad y la correlación temporal. Solo devuelve eventos existentes y retenidos. Los Logon ID se correlacionan dentro de la misma computadora y el mismo arranque; sin 4608, ese límite queda desconocido. No prueba intrusión, copia de archivos ni exfiltración. Todavía no consulta acceso a objetos 4663, PnP 6416, WFP ni correo/webmail.",
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if hours < MinWindowHours || hours > MaxWindowHours {
		report.Warnings = append(report.Warnings, Warning{Code: "invalid_window", Count: 1, Message: "La ventana debe estar entre 1 y 168 horas."})
		return report
	}
	if limit < MinLimit || limit > MaxLimit {
		report.Warnings = append(report.Warnings, Warning{Code: "invalid_limit", Count: 1, Message: "El límite debe estar entre 1 y 500 eventos."})
		return report
	}
	if err := securityposture.ValidateProfile(profile); err != nil {
		report.Warnings = append(report.Warnings, Warning{Code: "invalid_profile", Count: 1, Message: "El perfil de uso no es válido."})
		return report
	}
	if err := ctx.Err(); err != nil {
		report.CollectionStatus = CollectionTimedOut
		if errors.Is(err, context.Canceled) {
			report.CollectionStatus = CollectionUnavailable
		}
		report.Warnings = append(report.Warnings, Warning{Code: "collection_interrupted", Count: 1, Message: "La consulta se interrumpió antes de leer los registros."})
		return report
	}
	if provider == nil {
		report.Warnings = append(report.Warnings, Warning{Code: "source_unavailable", Count: 1, Message: "No hay un proveedor de evidencia de seguridad disponible para este sistema."})
		return report
	}
	snapshot, err := provider.Snapshot(ctx, hours, limit, includeProcesses)
	if err != nil {
		switch {
		case errors.Is(err, ErrUnsupported):
			report.CollectionStatus = CollectionUnsupported
			report.Warnings = append(report.Warnings, Warning{Code: "source_unsupported", Count: 1, Message: "Este sistema todavía no tiene un adaptador de evidencia de seguridad revisado."})
		case errors.Is(err, ErrPermissionDenied):
			report.CollectionStatus = CollectionPermissionDenied
			report.Warnings = append(report.Warnings, Warning{Code: "security_log_access_denied", Count: 1, Message: "Windows denegó la lectura del canal Security. SOPTRAZ no elevó privilegios ni cambió permisos."})
		case errors.Is(err, context.DeadlineExceeded):
			report.CollectionStatus = CollectionTimedOut
			report.Warnings = append(report.Warnings, Warning{Code: "collection_timeout", Count: 1, Message: "Se agotó el tiempo límite de consulta."})
		default:
			report.CollectionStatus = CollectionUnavailable
			report.Warnings = append(report.Warnings, Warning{Code: "source_unavailable", Count: 1, Message: "No se pudo consultar el canal Security."})
		}
		return report
	}

	report.Source = sanitize(snapshot.Source, 96)
	report.CollectionStatus = validCollectionStatus(snapshot.CollectionStatus)
	report.InspectedCount = max(0, snapshot.InspectedCount)
	report.Truncated = snapshot.Truncated
	for _, warning := range snapshot.Warnings {
		if warning.Count <= 0 {
			continue
		}
		code := sanitize(warning.Code, 96)
		message := sanitize(warning.Message, 400)
		if code == "" || message == "" {
			continue
		}
		report.Warnings = append(report.Warnings, Warning{Code: code, Count: warning.Count, Message: message})
	}
	for _, event := range snapshot.Events {
		if !IsSupportedEventID(event.EventID, includeProcesses) || event.TimeCreated.IsZero() {
			continue
		}
		report.Events = append(report.Events, normalizeEvent(event))
	}
	sort.Slice(report.Events, func(i, j int) bool {
		if report.Events[i].TimeCreated.Equal(report.Events[j].TimeCreated) {
			return report.Events[i].RecordID < report.Events[j].RecordID
		}
		return report.Events[i].TimeCreated.Before(report.Events[j].TimeCreated)
	})
	assignBootSessions(report.Events)
	if len(report.Events) > 0 {
		oldest := report.Events[0].TimeCreated
		newest := report.Events[len(report.Events)-1].TimeCreated
		report.OldestEventAt = &oldest
		report.NewestEventAt = &newest
	}
	report.ReturnedCount = len(report.Events)
	if report.ReturnedCount > report.Limit {
		report.Events = report.Events[:report.Limit]
		report.ReturnedCount = len(report.Events)
		report.Truncated = true
	}
	if report.Truncated || len(report.Warnings) > 0 {
		if report.CollectionStatus == CollectionOK {
			report.CollectionStatus = CollectionPartial
		}
	}
	if len(report.Events) == 0 && report.CollectionStatus == CollectionOK {
		report.Warnings = append(report.Warnings, Warning{
			Code:    "no_matching_events",
			Count:   1,
			Message: "No se encontraron eventos de los tipos consultados dentro de la ventana. Esto no demuestra que no haya existido actividad.",
		})
	}
	return report
}

func normalizeEvent(event Event) Event {
	event.Provider = sanitize(event.Provider, 96)
	event.TimeCreated = event.TimeCreated.UTC().Round(0)
	event.PreviousTime = normalizeOptionalEventTime(event.PreviousTime)
	event.NewTime = normalizeOptionalEventTime(event.NewTime)
	event.Summary = sanitize(event.Summary, 300)
	event.Recommendation = sanitize(event.Recommendation, 400)
	event.Category = sanitize(event.Category, 64)
	event.Severity = sanitize(event.Severity, 24)
	event.Actor = normalizeIdentity(event.Actor)
	event.Target = normalizeIdentity(event.Target)
	event.Member = normalizeIdentity(event.Member)
	event.SubjectLogonID = normalizeHex(event.SubjectLogonID)
	event.TargetLogonID = normalizeHex(event.TargetLogonID)
	event.SourceAddress = normalizeIP(event.SourceAddress)
	event.Workstation = sanitize(event.Workstation, 128)
	event.FailureStatus = normalizeHex(event.FailureStatus)
	event.FailureSubStatus = normalizeHex(event.FailureSubStatus)
	event.ProcessID = normalizeHex(event.ProcessID)
	event.CreatorProcessID = normalizeHex(event.CreatorProcessID)
	event.TokenElevationType = sanitize(event.TokenElevationType, 32)
	event.ProcessName = sanitize(event.ProcessName, 512)
	event.ParentProcessName = sanitize(event.ParentProcessName, 512)
	event.AuditCategory = sanitize(event.AuditCategory, 128)
	event.AuditSubcategory = sanitize(event.AuditSubcategory, 128)
	event.AuditSubcategoryGUID = sanitize(event.AuditSubcategoryGUID, 64)
	event.TargetServer = sanitize(event.TargetServer, 128)
	event.AuditChanges = sanitize(event.AuditChanges, 256)
	if event.LogonType != nil {
		event.LogonTypeLabel = LogonTypeName(*event.LogonType)
	}
	if event.TokenElevationType != "" {
		event.TokenElevationLabel = TokenElevationName(event.TokenElevationType)
	}
	return event
}

func normalizeIdentity(identity *Identity) *Identity {
	if identity == nil {
		return nil
	}
	normalized := &Identity{
		SID:    sanitize(identity.SID, 184),
		Name:   sanitize(identity.Name, 128),
		Domain: sanitize(identity.Domain, 128),
	}
	if normalized.SID == "-" {
		normalized.SID = ""
	}
	if normalized.Name == "-" {
		normalized.Name = ""
	}
	if normalized.Domain == "-" {
		normalized.Domain = ""
	}
	if normalized.SID == "" && normalized.Name == "" && normalized.Domain == "" {
		return nil
	}
	return normalized
}

func assignBootSessions(events []Event) {
	var current *time.Time
	for index := range events {
		if events[index].EventID == 4608 {
			started := events[index].TimeCreated.UTC().Round(0)
			current = &started
		}
		if current != nil {
			started := *current
			events[index].BootStartedAt = &started
		}
	}
}

func LogonTypeName(value uint32) string {
	switch value {
	case 0:
		return "Sistema"
	case 2:
		return "Interactivo"
	case 3:
		return "Red"
	case 4:
		return "Lote"
	case 5:
		return "Servicio"
	case 7:
		return "Desbloqueo"
	case 8:
		return "Red con credenciales en claro"
	case 9:
		return "Nuevas credenciales"
	case 10:
		return "Interactivo remoto (RDP)"
	case 11:
		return "Interactivo en caché"
	case 12:
		return "Interactivo remoto en caché"
	case 13:
		return "Desbloqueo en caché"
	default:
		return "Desconocido"
	}
}

func TokenElevationName(value string) string {
	switch strings.TrimSpace(value) {
	case "%%1936":
		return "Completo"
	case "%%1937":
		return "Elevado"
	case "%%1938":
		return "Limitado"
	default:
		return "Desconocido"
	}
}
func EventDefinition(id uint32) (category, severity, summary, recommendation string) {
	switch id {
	case 4608:
		return "system_startup", "info", "Windows inició una nueva sesión de arranque.", "Usar este límite para evitar correlacionar Logon ID de reinicios diferentes; no identifica por sí mismo a una persona."
	case 4612:
		return "audit_events_lost", "critical", "Windows agotó recursos de la cola de auditoría y descartó algunos mensajes.", "La cronología puede tener huecos. Revisar carga de eventos, memoria, almacenamiento y disponibilidad de Event Log; no asumir que el canal conservó todas las acciones."
	case 4616:
		return "system_time_changed", "review", "Cambió la hora del sistema.", "Comparar hora anterior/nueva, identidad y proceso. Windows Time puede realizar correcciones legítimas; un cambio no explicado afecta la correlación temporal."
	case 4624:
		return "authentication_success", "info", "Se registró un inicio de sesión correcto.", "Interpretar el tipo de inicio: puede ser interactivo, red, servicio, lote, desbloqueo o RDP; no asumir presencia física."
	case 4625:
		return "authentication_failure", "warning", "Se registró un intento de inicio de sesión fallido.", "Correlacionar cuenta objetivo, tipo de inicio, origen y códigos de estado. Un fallo aislado puede ser un error legítimo."
	case 4634:
		return "session_ended", "info", "La sesión de inicio de sesión terminó.", "Correlacionar por Logon ID con el inicio correspondiente dentro del mismo arranque."
	case 4647:
		return "user_logoff_initiated", "info", "Una cuenta inició el proceso de cierre de sesión.", "Este evento marca el inicio del cierre; 4634 registra que la sesión terminó."
	case 4648:
		return "explicit_credentials", "review", "Un proceso intentó usar credenciales explícitas.", "Puede corresponder a RunAs, tareas programadas o procesos legítimos; revisar proceso, destino y contexto."
	case 4672:
		return "special_privileges", "review", "Se asignaron privilegios especiales a una nueva sesión.", "Revisar si la identidad pertenece al conjunto de administradores o cuentas de servicio autorizadas."
	case 4719:
		return "audit_policy_changed", "high", "La política de auditoría del sistema cambió.", "Comparar categoría, subcategoría y cambios con una intervención aprobada; verificar cobertura posterior."
	case 1100:
		return "eventlog_service_shutdown", "review", "El servicio Windows Event Log se detuvo.", "Suele ocurrir durante un apagado normal; correlacionar con eventos de inicio/apagado y no tratarlo por sí solo como manipulación."
	case 1102:
		return "security_log_cleared", "critical", "Se limpió el registro Security.", "Verificar identidad, hora, cambios de política y si existe una copia central anterior."
	case 4720:
		return "account_created", "review", "Se creó una cuenta de usuario.", "Validar quién la creó, el motivo, propietario y si corresponde al inventario aprobado de la organización."
	case 4722:
		return "account_enabled", "review", "Se habilitó una cuenta de usuario.", "Confirmar que la habilitación fue aprobada y que la identidad tiene responsable."
	case 4725:
		return "account_disabled", "info", "Se deshabilitó una cuenta de usuario.", "Contrastar con el proceso de baja o mantenimiento de la organización."
	case 4726:
		return "account_deleted", "review", "Se eliminó una cuenta de usuario.", "Confirmar la baja y conservar la referencia de la identidad si existe una obligación de auditoría."
	case 4732:
		return "group_member_added", "high", "Se agregó un miembro a un grupo local de seguridad.", "Revisar el grupo, miembro e identidad que realizó el cambio, especialmente si otorga privilegios."
	case 4733:
		return "group_member_removed", "info", "Se quitó un miembro de un grupo local de seguridad.", "Confirmar que el cambio coincide con una modificación aprobada de permisos."
	case 4688:
		return "process_created", "info", "Se creó un proceso.", "Revisar ruta del ejecutable, usuario creador, proceso padre y sesión; el evento no demuestra por sí solo actividad maliciosa."
	default:
		return "unknown", "unknown", "Windows registró un evento de seguridad no clasificado.", "Revisar el identificador y su documentación oficial antes de concluir."
	}
}

func validCollectionStatus(value string) string {
	switch value {
	case CollectionOK, CollectionPartial, CollectionUnavailable, CollectionUnsupported, CollectionPermissionDenied, CollectionTimedOut:
		return value
	default:
		return CollectionUnavailable
	}
}

func sanitize(value string, maximum int) string {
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

func normalizeHex(value string) string {
	value = strings.TrimSpace(strings.ToLower(value))
	if value == "" || value == "-" {
		return ""
	}
	if !strings.HasPrefix(value, "0x") || len(value) < 3 {
		return ""
	}
	for _, character := range value[2:] {
		if !(character >= '0' && character <= '9') && !(character >= 'a' && character <= 'f') {
			return ""
		}
	}
	return value
}

func normalizeIP(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || value == "-" {
		return ""
	}
	if net.ParseIP(value) == nil {
		return ""
	}
	return value
}

func parseEventTime(value string) *time.Time {
	parsed, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(value))
	if err != nil {
		return nil
	}
	normalized := parsed.UTC().Round(0)
	return &normalized
}

func normalizeOptionalEventTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	normalized := value.UTC().Round(0)
	return &normalized
}
func parseLogonType(value string) *uint32 {
	parsed, err := strconv.ParseUint(strings.TrimSpace(value), 10, 32)
	if err != nil {
		return nil
	}
	value32 := uint32(parsed)
	return &value32
}

func parseRecordID(value string) uint64 {
	parsed, err := strconv.ParseUint(strings.TrimSpace(value), 10, 64)
	if err != nil {
		return 0
	}
	return parsed
}

func ValidateProfile(profile string) error {
	return securityposture.ValidateProfile(profile)
}

func ValidateWindow(hours, limit int) error {
	if hours < MinWindowHours || hours > MaxWindowHours {
		return fmt.Errorf("window hours outside range")
	}
	if limit < MinLimit || limit > MaxLimit {
		return fmt.Errorf("event limit outside range")
	}
	return nil
}
