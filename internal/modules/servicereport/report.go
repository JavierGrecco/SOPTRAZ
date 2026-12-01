// Package servicereport collects bounded, read-only service snapshots.
package servicereport

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"
	"unicode"
)

const (
	SchemaVersion = "1.0.0"

	DefaultLimit = 100
	MinLimit     = 1
	MaxLimit     = 500

	MaxServicesToInspect = 4096
)

const (
	CollectionOK               = "ok"
	CollectionPartial          = "partial"
	CollectionUnavailable      = "unavailable"
	CollectionUnsupported      = "unsupported"
	CollectionPermissionDenied = "permission_denied"
	CollectionTimedOut         = "timed_out"
)

var (
	ErrSourceUnsupported      = errors.New("service source unsupported")
	ErrSourceUnavailable      = errors.New("service source unavailable")
	ErrSourcePermissionDenied = errors.New("service source permission denied")
)

// ServiceInfo contains only operational metadata. It deliberately excludes
// service executable paths, accounts, command lines, environment and secrets.
type ServiceInfo struct {
	Name        string  `json:"name"`
	DisplayName string  `json:"display_name,omitempty"`
	State       string  `json:"state"`
	NativeState string  `json:"native_state,omitempty"`
	ServiceType string  `json:"service_type,omitempty"`
	ProcessID   *uint32 `json:"process_id,omitempty"`
}

type Warning struct {
	Code    string `json:"code"`
	Count   int    `json:"count"`
	Message string `json:"message"`
}

type Report struct {
	SchemaVersion    string        `json:"schema_version"`
	GeneratedAt      time.Time     `json:"generated_at"`
	CollectionStatus string        `json:"collection_status"`
	Source           string        `json:"source"`
	InspectedCount   int           `json:"inspected_count"`
	ReturnedCount    int           `json:"returned_count"`
	Limit            int           `json:"limit"`
	Truncated        bool          `json:"truncated"`
	Services         []ServiceInfo `json:"services"`
	Warnings         []Warning     `json:"warnings"`
	MutationsApplied bool          `json:"mutations_applied"`
	PrivacyNotice    string        `json:"privacy_notice"`
	ScopeNote        string        `json:"scope_note"`
}

// Snapshot is the platform adapter's result before shared normalization.
type Snapshot struct {
	Source           string
	CollectionStatus string
	InspectedCount   int
	Truncated        bool
	Services         []ServiceInfo
	Warnings         []Warning
}

// Source must query the host through a native, read-only operating-system API.
type Source interface {
	Snapshot(context.Context, int) (Snapshot, error)
}

// Collect applies common limits, sanitization, ordering and status semantics
// to an operating-system-specific service snapshot.
func Collect(ctx context.Context, source Source, limit int) Report {
	report := Report{
		SchemaVersion:    SchemaVersion,
		GeneratedAt:      time.Now().UTC(),
		CollectionStatus: CollectionUnavailable,
		Limit:            limit,
		Services:         []ServiceInfo{},
		Warnings:         []Warning{},
		MutationsApplied: false,
		PrivacyNotice:    "Se recopilan nombre, descripción visible, estado y tipo del servicio y, cuando está disponible, su PID anfitrión. No se recopilan rutas ejecutables, argumentos, cuentas, variables de entorno, archivos de configuración ni secretos.",
		ScopeNote:        "Inventario local de solo lectura. No inicia, detiene, pausa, reanuda, elimina ni reconfigura servicios; no ejecuta comandos externos ni abre conexiones de red. La cobertura depende de la API y los permisos disponibles en cada sistema.",
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if limit < MinLimit || limit > MaxLimit {
		report.Warnings = []Warning{{Code: "invalid_limit", Count: 1, Message: "El límite solicitado está fuera del rango permitido."}}
		return report
	}
	if source == nil {
		report.Warnings = []Warning{{Code: "service_source_unavailable", Count: 1, Message: "No está disponible la fuente de inventario de servicios."}}
		return report
	}
	if err := ctx.Err(); err != nil {
		report.CollectionStatus = CollectionTimedOut
		if errors.Is(err, context.Canceled) {
			report.CollectionStatus = CollectionUnavailable
		}
		report.Warnings = []Warning{{Code: "collection_interrupted", Count: 1, Message: "La recolección fue interrumpida antes de consultar los servicios."}}
		return report
	}

	snapshot, err := source.Snapshot(ctx, MaxServicesToInspect)
	if err != nil {
		switch {
		case errors.Is(err, ErrSourceUnsupported):
			report.CollectionStatus = CollectionUnsupported
			report.Warnings = []Warning{{Code: "service_source_unsupported", Count: 1, Message: "Este sistema no ofrece un adaptador público compatible para inventariar servicios."}}
		case errors.Is(err, ErrSourcePermissionDenied):
			report.CollectionStatus = CollectionPermissionDenied
			report.Warnings = []Warning{{Code: "service_source_permission_denied", Count: 1, Message: "El sistema denegó permisos para enumerar servicios."}}
		case errors.Is(err, context.DeadlineExceeded):
			report.CollectionStatus = CollectionTimedOut
			report.Warnings = []Warning{{Code: "service_collection_timeout", Count: 1, Message: "Se agotó el tiempo límite al consultar los servicios."}}
		default:
			report.Warnings = []Warning{{Code: "service_source_unavailable", Count: 1, Message: "No se pudo consultar la fuente nativa de servicios."}}
		}
		return report
	}

	report.Source = sanitizeText(snapshot.Source, 64)
	report.CollectionStatus = validCollectionStatus(snapshot.CollectionStatus)
	report.InspectedCount = snapshot.InspectedCount
	if report.InspectedCount < len(snapshot.Services) {
		report.InspectedCount = len(snapshot.Services)
	}
	report.Truncated = snapshot.Truncated
	for _, warning := range snapshot.Warnings {
		warning.Code = sanitizeText(warning.Code, 96)
		warning.Message = sanitizeText(warning.Message, 512)
		if warning.Count < 0 {
			warning.Count = 0
		}
		if warning.Code == "" || warning.Message == "" {
			continue
		}
		report.Warnings = append(report.Warnings, warning)
	}

	items := make([]ServiceInfo, 0, len(snapshot.Services))
	for _, service := range snapshot.Services {
		service.Name = sanitizeText(service.Name, 256)
		service.DisplayName = sanitizeText(service.DisplayName, 256)
		service.NativeState = sanitizeText(service.NativeState, 96)
		service.ServiceType = sanitizeText(service.ServiceType, 64)
		service.State = normalizeState(service.State)
		if service.Name == "" {
			report.Warnings = append(report.Warnings, Warning{
				Code: "invalid_service_record", Count: 1,
				Message: "Se omitió un registro de servicio sin nombre válido.",
			})
			continue
		}
		if service.ProcessID != nil && *service.ProcessID == 0 {
			service.ProcessID = nil
		}
		items = append(items, service)
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].Name == items[j].Name {
			return items[i].DisplayName < items[j].DisplayName
		}
		return items[i].Name < items[j].Name
	})

	report.ReturnedCount = len(items)
	if report.ReturnedCount > limit {
		items = items[:limit]
		report.ReturnedCount = len(items)
		report.Truncated = true
	}
	if report.Truncated && report.CollectionStatus == CollectionOK {
		report.CollectionStatus = CollectionPartial
	}
	if report.CollectionStatus == CollectionOK && len(report.Warnings) > 0 {
		report.CollectionStatus = CollectionPartial
	}
	report.Services = items
	return report
}

func validCollectionStatus(value string) string {
	switch value {
	case CollectionOK, CollectionPartial, CollectionUnavailable,
		CollectionUnsupported, CollectionPermissionDenied, CollectionTimedOut:
		return value
	default:
		return CollectionPartial
	}
}

func normalizeState(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "running":
		return "running"
	case "active":
		return "active"
	case "stopped", "inactive":
		return "stopped"
	case "paused":
		return "paused"
	case "start_pending", "activating":
		return "start_pending"
	case "stop_pending", "deactivating":
		return "stop_pending"
	case "continue_pending":
		return "continue_pending"
	case "pause_pending":
		return "pause_pending"
	case "failed":
		return "failed"
	default:
		return "unknown"
	}
}

func sanitizeText(value string, maximum int) string {
	var builder strings.Builder
	builder.Grow(len(value))
	for _, character := range value {
		if unicode.IsControl(character) || isBidiControl(character) {
			continue
		}
		builder.WriteRune(character)
		if builder.Len() >= maximum {
			break
		}
	}
	return strings.TrimSpace(builder.String())
}

func isBidiControl(value rune) bool {
	switch value {
	case '\u061c', '\u200e', '\u200f',
		'\u202a', '\u202b', '\u202c', '\u202d', '\u202e',
		'\u2066', '\u2067', '\u2068', '\u2069':
		return true
	default:
		return false
	}
}
