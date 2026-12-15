// Package graphics normalizes conservative, read-only graphics adapter observations.
package graphics

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
)

const (
	SchemaVersion = "1.0.0"
	MaxAdapters   = 16
	MaxWarnings   = 32

	CollectionAvailable        = "available"
	CollectionPartial          = "partial"
	CollectionUnavailable      = "unavailable"
	CollectionUnsupported      = "unsupported"
	CollectionPermissionDenied = "permission_denied"
	CollectionTimedOut         = "timed_out"
	CollectionCancelled        = "cancelled"

	AccelerationUnknown = "unknown"
)

var (
	ErrSourceUnavailable      = errors.New("graphics source unavailable")
	ErrSourceUnsupported      = errors.New("graphics source unsupported")
	ErrSourcePermissionDenied = errors.New("graphics source permission denied")
)

var pciIDPattern = regexp.MustCompile(\`^[0-9a-f]{4}$\`)

// Adapter contains only non-serial inventory data. Missing optional fields
// stay absent; they are never changed into false, zero, or a guessed value.
type Adapter struct {
	Name          string   \`json:"name"\`
	Vendor        string   \`json:"vendor,omitempty"\`
	VendorID      string   \`json:"vendor_id,omitempty"\`
	DeviceID      string   \`json:"device_id,omitempty"\`
	DriverName    string   \`json:"driver_name,omitempty"\`
	DriverVersion string   \`json:"driver_version,omitempty"\`
	DriverLayer   string   \`json:"driver_layer,omitempty"\`
	UnifiedMemory *bool    \`json:"unified_memory,omitempty"\`
	APIs          []string \`json:"apis"\`
	ProblemCode   *uint32  \`json:"pnp_problem_code,omitempty"\`
}

type Warning struct {
	Code    string \`json:"code"\`
	Count   int    \`json:"count"\`
	Message string \`json:"message"\`
}

type Snapshot struct {
	Source    string
	Adapters  []Adapter
	Warnings  []Warning
	Truncated bool
}

type Source interface {
	Snapshot(context.Context) (Snapshot, error)
}

type Report struct {
	SchemaVersion      string    \`json:"schema_version"\`
	GeneratedAt        time.Time \`json:"generated_at"\`
	CollectionStatus   string    \`json:"collection_status"\`
	Source             string    \`json:"source,omitempty"\`
	AdapterCount       int       \`json:"adapter_count"\`
	Adapters           []Adapter \`json:"adapters"\`
	AccelerationStatus string    \`json:"acceleration_status"\`
	Warnings           []Warning \`json:"warnings"\`
	MutationsApplied   bool      \`json:"mutations_applied"\`
	ScopeNote          string    \`json:"scope_note"\`
	InterpretationNote string    \`json:"interpretation_note"\`
}

// Collect normalizes native observations. It deliberately does not infer the
// active renderer, global GPU utilization, VRAM usage, or GPU temperature.
func Collect(ctx context.Context, source Source) Report {
	report := Report{
		SchemaVersion:      SchemaVersion,
		GeneratedAt:        time.Now().UTC(),
		CollectionStatus:   CollectionUnavailable,
		Adapters:           []Adapter{},
		AccelerationStatus: AccelerationUnknown,
		Warnings:           []Warning{},
		MutationsApplied:   false,
		ScopeNote:          "Inventario gráfico local de solo lectura. No ejecuta benchmarks ni herramientas externas; no instala, actualiza, selecciona ni desinstala controladores o ICD; no cambia frecuencias, energía, ventiladores ni configuración.",
		InterpretationNote: "La presencia de un adaptador no demuestra que una aplicación lo esté utilizando ni que la aceleración esté activa. El inventario inicial no mide utilización global, consumo global de VRAM, frecuencia, potencia ni temperatura GPU. Los datos ausentes permanecen desconocidos; la memoria unificada solo se informa cuando una API pública la confirma.",
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		report.CollectionStatus = collectionStatusForError(err)
		report.Warnings = append(report.Warnings, Warning{
			Code: "graphics_collection_interrupted", Count: 1,
			Message: "La captura gráfica fue interrumpida antes de consultar la fuente nativa.",
		})
		return report
	}
	if source == nil {
		report.Warnings = append(report.Warnings, Warning{
			Code: "graphics_source_unavailable", Count: 1,
			Message: "No está disponible el adaptador gráfico nativo de esta plataforma.",
		})
		return report
	}

	snapshot, sourceErr := source.Snapshot(ctx)
	report.Source = sanitize(snapshot.Source, 96)
	for _, warning := range snapshot.Warnings {
		if len(report.Warnings) >= MaxWarnings {
			break
		}
		warning.Code = sanitize(warning.Code, 96)
		warning.Message = sanitize(warning.Message, 512)
		if warning.Count < 1 {
			warning.Count = 1
		}
		if warning.Code != "" && warning.Message != "" {
			report.Warnings = append(report.Warnings, warning)
		}
	}
	if sourceErr != nil {
		report.CollectionStatus = collectionStatusForError(sourceErr)
		code, message := warningForSourceError(sourceErr)
		report.Warnings = appendBoundedWarning(report.Warnings, Warning{
			Code: code, Count: 1, Message: message,
		})
	}

	adapters := make([]Adapter, 0, min(len(snapshot.Adapters), MaxAdapters))
	for index, adapter := range snapshot.Adapters {
		if index >= MaxAdapters {
			snapshot.Truncated = true
			break
		}
		adapter.Name = sanitize(adapter.Name, 256)
		if adapter.Name == "" {
			adapter.Name = "Adaptador gráfico sin nombre"
		}
		adapter.Vendor = sanitize(adapter.Vendor, 128)
		adapter.VendorID = normalizePCIIdentifier(adapter.VendorID)
		adapter.DeviceID = normalizePCIIdentifier(adapter.DeviceID)
		adapter.DriverName = sanitize(adapter.DriverName, 128)
		adapter.DriverVersion = sanitize(adapter.DriverVersion, 64)
		adapter.DriverLayer = normalizeDriverLayer(adapter.DriverLayer)
		adapter.APIs = normalizeAPIs(adapter.APIs)
		if adapter.UnifiedMemory != nil {
			value := *adapter.UnifiedMemory
			adapter.UnifiedMemory = &value
		}
		if adapter.ProblemCode != nil {
			value := *adapter.ProblemCode
			adapter.ProblemCode = &value
		}
		adapters = append(adapters, adapter)
	}
	sort.Slice(adapters, func(i, j int) bool {
		left, right := adapters[i], adapters[j]
		if left.Vendor != right.Vendor {
			return left.Vendor < right.Vendor
		}
		if left.Name != right.Name {
			return left.Name < right.Name
		}
		if left.VendorID != right.VendorID {
			return left.VendorID < right.VendorID
		}
		return left.DeviceID < right.DeviceID
	})
	report.Adapters = adapters
	report.AdapterCount = len(adapters)

	if snapshot.Truncated {
		report.Warnings = appendBoundedWarning(report.Warnings, Warning{
			Code: "graphics_adapter_limit_reached", Count: 1,
			Message: "Se alcanzó el límite de adaptadores inspeccionados; el inventario puede estar incompleto.",
		})
	}

	switch {
	case sourceErr != nil && report.AdapterCount > 0:
		report.CollectionStatus = CollectionPartial
	case sourceErr != nil:
		// Keep the more precise unsupported/permission/timeout/cancelled status.
	case len(report.Warnings) > 0 || snapshot.Truncated:
		report.CollectionStatus = CollectionPartial
	case report.AdapterCount == 0:
		report.CollectionStatus = CollectionUnavailable
	default:
		report.CollectionStatus = CollectionAvailable
	}
	return report
}

func collectionStatusForError(err error) string {
	switch {
	case errors.Is(err, ErrSourceUnsupported):
		return CollectionUnsupported
	case errors.Is(err, ErrSourcePermissionDenied):
		return CollectionPermissionDenied
	case errors.Is(err, context.DeadlineExceeded):
		return CollectionTimedOut
	case errors.Is(err, context.Canceled):
		return CollectionCancelled
	default:
		return CollectionUnavailable
	}
}

func warningForSourceError(err error) (string, string) {
	switch {
	case errors.Is(err, ErrSourceUnsupported):
		return "graphics_source_unsupported", "La plataforma no expuso una fuente gráfica compatible para este inventario."
	case errors.Is(err, ErrSourcePermissionDenied):
		return "graphics_source_permission_denied", "El sistema denegó el acceso a parte o a toda la información de adaptadores gráficos."
	case errors.Is(err, context.DeadlineExceeded):
		return "graphics_collection_timeout", "Se agotó el tiempo límite al consultar la fuente gráfica nativa."
	case errors.Is(err, context.Canceled):
		return "graphics_collection_cancelled", "La captura gráfica fue cancelada."
	default:
		return "graphics_source_unavailable", "No se pudo completar la consulta de la fuente gráfica nativa."
	}
}

func appendBoundedWarning(warnings []Warning, warning Warning) []Warning {
	if len(warnings) >= MaxWarnings {
		return warnings
	}
	return append(warnings, warning)
}

func normalizePCIIdentifier(value string) string {
	value = strings.TrimSpace(strings.ToLower(value))
	value = strings.TrimPrefix(value, "0x")
	if !pciIDPattern.MatchString(value) {
		return ""
	}
	return value
}

func normalizeDriverLayer(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "kernel", "package_provider":
		return strings.ToLower(strings.TrimSpace(value))
	default:
		return ""
	}
}

func normalizeAPIs(values []string) []string {
	allowed := map[string]string{
		"metal": "Metal", "direct3d": "Direct3D", "opengl": "OpenGL",
		"opengl es": "OpenGL ES", "vulkan": "Vulkan", "opencl": "OpenCL",
	}
	seen := make(map[string]bool)
	normalized := make([]string, 0, len(values))
	for _, value := range values {
		label, ok := allowed[strings.ToLower(strings.TrimSpace(value))]
		if !ok || seen[label] {
			continue
		}
		seen[label] = true
		normalized = append(normalized, label)
	}
	sort.Strings(normalized)
	if normalized == nil {
		return []string{}
	}
	return normalized
}

func sanitize(value string, maximum int) string {
	var builder strings.Builder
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
	case '\u061c', '\u200e', '\u200f', '\u202a', '\u202b', '\u202c', '\u202d', '\u202e', '\u2066', '\u2067', '\u2068', '\u2069':
		return true
	default:
		return false
	}
}

func ValidateReport(report Report) error {
	if report.SchemaVersion != SchemaVersion {
		return fmt.Errorf("graphics schema version %q is not supported", report.SchemaVersion)
	}
	if report.AdapterCount != len(report.Adapters) || report.AdapterCount > MaxAdapters {
		return fmt.Errorf("graphics adapter count does not match the bounded inventory")
	}
	if report.MutationsApplied {
		return fmt.Errorf("graphics inventory must remain read-only")
	}
	for _, adapter := range report.Adapters {
		if strings.TrimSpace(adapter.Name) == "" {
			return fmt.Errorf("graphics adapter name is empty")
		}
		if adapter.VendorID != "" && normalizePCIIdentifier(adapter.VendorID) != adapter.VendorID {
			return fmt.Errorf("graphics vendor identifier is invalid")
		}
		if adapter.DeviceID != "" && normalizePCIIdentifier(adapter.DeviceID) != adapter.DeviceID {
			return fmt.Errorf("graphics device identifier is invalid")
		}
	}
	return nil
}
