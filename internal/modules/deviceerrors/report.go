// Package deviceerrors reports Plug and Play devices with a Windows problem code.
package deviceerrors

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"
	"unicode"
)

const (
	SchemaVersion              = "1.0.0"
	DefaultLimit               = 50
	MinLimit                   = 1
	MaxLimit                   = 100
	MaxDevicesToInspect        = 4096
	CollectionOK               = "ok"
	CollectionPartial          = "partial"
	CollectionUnsupported      = "unsupported"
	CollectionUnavailable      = "unavailable"
	CollectionPermissionDenied = "permission_denied"
	CollectionTimedOut         = "timed_out"
)

var (
	ErrSourceUnsupported      = errors.New("device error source unsupported")
	ErrSourceUnavailable      = errors.New("device error source unavailable")
	ErrSourcePermissionDenied = errors.New("device error source permission denied")
)

type DeviceIssue struct {
	Name        string `json:"name"`
	Class       string `json:"class,omitempty"`
	ProblemCode uint32 `json:"problem_code"`
	ProblemName string `json:"problem_name"`
	Explanation string `json:"explanation"`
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
	Issues           []DeviceIssue
	Warnings         []Warning
}

type Report struct {
	SchemaVersion    string        `json:"schema_version"`
	GeneratedAt      time.Time     `json:"generated_at"`
	CollectionStatus string        `json:"collection_status"`
	Source           string        `json:"source,omitempty"`
	InspectedCount   int           `json:"inspected_count"`
	ReturnedCount    int           `json:"returned_count"`
	Limit            int           `json:"limit"`
	Truncated        bool          `json:"truncated"`
	Issues           []DeviceIssue `json:"issues"`
	Warnings         []Warning     `json:"warnings"`
	MutationsApplied bool          `json:"mutations_applied"`
	PrivacyNotice    string        `json:"privacy_notice"`
	ScopeNote        string        `json:"scope_note"`
}

type Source interface {
	Snapshot(context.Context, int) (Snapshot, error)
}

type problemDetail struct {
	Name        string
	Explanation string
}

func describeProblem(code uint32) problemDetail {
	details := map[uint32]problemDetail{
		1:  {"CM_PROB_NOT_CONFIGURED", "Windows indica que el dispositivo no está configurado correctamente."},
		3:  {"CM_PROB_OUT_OF_MEMORY", "Windows informa que el dispositivo no dispone de memoria o recursos suficientes."},
		9:  {"CM_PROB_INVALID_DATA", "Windows detectó datos de configuración no válidos para el dispositivo."},
		10: {"CM_PROB_FAILED_START", "El dispositivo no pudo iniciarse. El código no identifica por sí solo qué controlador o dependencia falló."},
		12: {"CM_PROB_NORMAL_CONFLICT", "Windows informa un conflicto o falta de recursos para iniciar el dispositivo."},
		14: {"CM_PROB_NEED_RESTART", "Se requiere reiniciar el equipo para completar la configuración del dispositivo."},
		16: {"CM_PROB_PARTIAL_LOG_CONF", "Windows no pudo identificar o asignar todos los recursos necesarios al dispositivo."},
		18: {"CM_PROB_REINSTALL", "Windows indica que el dispositivo debe reinstalarse."},
		19: {"CM_PROB_REGISTRY", "Windows detectó un problema en la configuración del Registro del dispositivo."},
		21: {"CM_PROB_WILL_BE_REMOVED", "El dispositivo está pendiente de eliminación."},
		22: {"CM_PROB_DISABLED", "El dispositivo está deshabilitado."},
		24: {"CM_PROB_DEVICE_NOT_THERE", "Windows informa que el dispositivo no está presente."},
		28: {"CM_PROB_FAILED_INSTALL", "No hay un controlador seleccionado o instalado para el dispositivo."},
		29: {"CM_PROB_HARDWARE_DISABLED", "El firmware del dispositivo lo ha deshabilitado."},
		31: {"CM_PROB_FAILED_ADD", "Windows no pudo agregar el dispositivo al sistema."},
		32: {"CM_PROB_DISABLED_SERVICE", "El servicio del controlador asociado está deshabilitado."},
		33: {"CM_PROB_TRANSLATION_FAILED", "Windows no pudo traducir o resolver los recursos del dispositivo."},
		34: {"CM_PROB_NO_SOFTCONFIG", "Windows no pudo determinar una configuración compatible para el dispositivo."},
		35: {"CM_PROB_BIOS_TABLE", "La tabla de firmware del sistema no proporciona información suficiente para configurar el dispositivo."},
		36: {"CM_PROB_IRQ_TRANSLATION_FAILED", "Windows no pudo traducir la solicitud de interrupción del dispositivo."},
		37: {"CM_PROB_FAILED_DRIVER_ENTRY", "El controlador del dispositivo no pudo inicializarse."},
		38: {"CM_PROB_DRIVER_FAILED_PRIOR_UNLOAD", "El controlador no pudo cargarse después de un intento previo de descarga."},
		39: {"CM_PROB_DRIVER_FAILED_LOAD", "Windows no pudo cargar el controlador del dispositivo."},
		40: {"CM_PROB_DRIVER_SERVICE_KEY_INVALID", "La configuración del servicio de controlador no es válida."},
		41: {"CM_PROB_LEGACY_SERVICE_NO_DEVICES", "El servicio de controlador no encontró dispositivos asociados para iniciar."},
		42: {"CM_PROB_DUPLICATE_DEVICE", "Windows detectó un conflicto por un dispositivo duplicado."},
		43: {"CM_PROB_FAILED_POST_START", "Windows detuvo el dispositivo después de que este informara un problema."},
		44: {"CM_PROB_HALTED", "El dispositivo o su controlador detuvo su operación."},
		45: {"CM_PROB_PHANTOM", "Windows registra el dispositivo como no conectado actualmente."},
		46: {"CM_PROB_SYSTEM_SHUTDOWN", "El dispositivo no está disponible porque el sistema se está apagando."},
		47: {"CM_PROB_HELD_FOR_EJECT", "El dispositivo está retenido para una expulsión segura."},
		48: {"CM_PROB_DRIVER_BLOCKED", "Windows bloqueó el controlador del dispositivo."},
		49: {"CM_PROB_REGISTRY_TOO_LARGE", "La configuración del Registro impide incluir el dispositivo."},
		50: {"CM_PROB_SETPROPERTIES_FAILED", "Windows no pudo establecer una o más propiedades del dispositivo."},
		51: {"CM_PROB_WAITING_ON_DEPENDENCY", "El dispositivo está esperando una dependencia."},
		52: {"CM_PROB_UNSIGNED_DRIVER", "Windows no pudo verificar la firma digital del controlador."},
		53: {"CM_PROB_USED_BY_DEBUGGER", "El dispositivo está reservado para el depurador."},
		54: {"CM_PROB_DEVICE_RESET", "Windows informa que el dispositivo requiere o está realizando un reinicio."},
		55: {"CM_PROB_CONSOLE_LOCKED", "El dispositivo está bloqueado por una condición de consola."},
		56: {"CM_PROB_NEED_CLASS_CONFIG", "Windows requiere configuración adicional de la clase del dispositivo."},
		57: {"CM_PROB_GUEST_ASSIGNMENT_FAILED", "No se pudo asignar el dispositivo al entorno invitado."},
	}
	if detail, ok := details[code]; ok {
		return detail
	}
	return problemDetail{Name: "CM_PROB_UNKNOWN", Explanation: "Windows informó un código no incluido en la tabla de SOPTRAZ. Conservar el valor numérico y revisarlo en el Administrador de dispositivos."}
}

func Collect(ctx context.Context, source Source, limit int) Report {
	report := Report{
		SchemaVersion: SchemaVersion, GeneratedAt: time.Now().UTC(),
		CollectionStatus: CollectionUnavailable, Limit: limit,
		Issues: []DeviceIssue{}, Warnings: []Warning{}, MutationsApplied: false,
		PrivacyNotice: "Se muestran solo nombre visible, clase y código. Se excluyen identificadores de instancia, hardware IDs, números de serie, rutas de controladores y datos de usuario.",
		ScopeNote:     "Diagnóstico local de solo lectura de dispositivos Plug and Play presentes. Los códigos reflejan el estado informado por Windows; no determinan por sí solos la causa raíz ni autorizan instalar o modificar controladores.",
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if limit < MinLimit || limit > MaxLimit {
		report.Warnings = append(report.Warnings, Warning{Code: "invalid_limit", Count: 1, Message: "El límite solicitado está fuera del rango permitido."})
		return report
	}
	if source == nil {
		report.Warnings = append(report.Warnings, Warning{Code: "device_error_source_unavailable", Count: 1, Message: "No está disponible la fuente de diagnóstico de dispositivos."})
		return report
	}
	if err := ctx.Err(); err != nil {
		report.CollectionStatus = CollectionUnavailable
		if errors.Is(err, context.DeadlineExceeded) {
			report.CollectionStatus = CollectionTimedOut
		}
		report.Warnings = append(report.Warnings, Warning{Code: "collection_interrupted", Count: 1, Message: "La captura se interrumpió antes de consultar los dispositivos."})
		return report
	}
	snapshot, err := source.Snapshot(ctx, MaxDevicesToInspect)
	if err != nil {
		switch {
		case errors.Is(err, ErrSourceUnsupported):
			report.CollectionStatus = CollectionUnsupported
			report.Warnings = append(report.Warnings, Warning{Code: "device_error_source_unsupported", Count: 1, Message: "Esta plataforma no dispone de un adaptador nativo revisado para códigos de problema PnP."})
		case errors.Is(err, ErrSourcePermissionDenied):
			report.CollectionStatus = CollectionPermissionDenied
			report.Warnings = append(report.Warnings, Warning{Code: "device_error_permission_denied", Count: 1, Message: "Windows denegó el acceso a las propiedades de los dispositivos."})
		case errors.Is(err, context.DeadlineExceeded):
			report.CollectionStatus = CollectionTimedOut
			report.Warnings = append(report.Warnings, Warning{Code: "device_error_timeout", Count: 1, Message: "Se agotó el tiempo límite al consultar los dispositivos."})
		default:
			report.Warnings = append(report.Warnings, Warning{Code: "device_error_source_unavailable", Count: 1, Message: "No se pudo consultar la fuente nativa de dispositivos."})
		}
		return report
	}
	report.Source = sanitize(snapshot.Source, 96)
	report.CollectionStatus = normalizeCollectionStatus(snapshot.CollectionStatus)
	report.InspectedCount = snapshot.InspectedCount
	if report.InspectedCount < len(snapshot.Issues) {
		report.InspectedCount = len(snapshot.Issues)
	}
	report.Truncated = snapshot.Truncated
	if report.CollectionStatus == CollectionPartial && snapshot.CollectionStatus != CollectionPartial {
		report.Warnings = append(report.Warnings, Warning{Code: "invalid_collection_status", Count: 1, Message: "El adaptador devolvió un estado no reconocido; el resultado se marca como parcial."})
	}
	for _, warning := range snapshot.Warnings {
		warning.Code = sanitize(warning.Code, 96)
		warning.Message = sanitize(warning.Message, 512)
		if warning.Count < 0 {
			warning.Count = 0
		}
		if warning.Code != "" && warning.Message != "" {
			report.Warnings = append(report.Warnings, warning)
		}
	}
	for _, issue := range snapshot.Issues {
		issue.Name = sanitize(issue.Name, 256)
		issue.Class = sanitize(issue.Class, 96)
		if issue.Name == "" || issue.ProblemCode == 0 {
			report.Warnings = append(report.Warnings, Warning{Code: "invalid_device_issue", Count: 1, Message: "Se omitió una observación sin nombre o código de problema válido."})
			continue
		}
		detail := describeProblem(issue.ProblemCode)
		issue.ProblemName, issue.Explanation = detail.Name, detail.Explanation
		report.Issues = append(report.Issues, issue)
	}
	sort.SliceStable(report.Issues, func(i, j int) bool {
		if report.Issues[i].ProblemCode != report.Issues[j].ProblemCode {
			return report.Issues[i].ProblemCode < report.Issues[j].ProblemCode
		}
		return strings.ToLower(report.Issues[i].Name) < strings.ToLower(report.Issues[j].Name)
	})
	if len(report.Issues) > limit {
		report.Issues = report.Issues[:limit]
		report.Truncated = true
		report.CollectionStatus = CollectionPartial
		report.Warnings = append(report.Warnings, Warning{Code: "device_issue_limit", Count: 1, Message: "Se alcanzó el límite de resultados; la lista está truncada."})
	}
	if report.Truncated && report.CollectionStatus == CollectionOK {
		report.CollectionStatus = CollectionPartial
	}
	if len(report.Warnings) > 0 && report.CollectionStatus == CollectionOK {
		report.CollectionStatus = CollectionPartial
	}
	report.ReturnedCount = len(report.Issues)
	return report
}

func normalizeCollectionStatus(value string) string {
	switch value {
	case CollectionOK, CollectionPartial, CollectionUnsupported, CollectionUnavailable, CollectionPermissionDenied, CollectionTimedOut:
		return value
	default:
		return CollectionPartial
	}
}

func sanitize(value string, maximum int) string {
	var builder strings.Builder
	for _, current := range strings.TrimSpace(value) {
		switch current {
		case '\u061c', '\u200e', '\u200f', '\u202a', '\u202b', '\u202c', '\u202d', '\u202e', '\u2066', '\u2067', '\u2068', '\u2069':
			continue
		}
		if unicode.IsControl(current) {
			continue
		}
		if builder.Len()+len(string(current)) > maximum {
			break
		}
		builder.WriteRune(current)
	}
	return strings.TrimSpace(builder.String())
}
