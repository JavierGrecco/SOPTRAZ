// Package thermalreport collects conservative, read-only thermal observations.
package thermalreport

import (
	"context"
	"errors"
	"math"
	"sort"
	"strings"
	"time"
	"unicode"
)

const (
	SchemaVersion = "1.0.0"
	MaxSensors    = 64

	CollectionAvailable        = "available"
	CollectionPartial          = "partial"
	CollectionUnavailable      = "unavailable"
	CollectionUnsupported      = "unsupported"
	CollectionPermissionDenied = "permission_denied"
	CollectionTimedOut         = "timed_out"

	StateUnknown  = "unknown"
	StateNominal  = "nominal"
	StateFair     = "fair"
	StateSerious  = "serious"
	StateCritical = "critical"
)

var (
	ErrSourceUnavailable      = errors.New("thermal source unavailable")
	ErrSourceUnsupported      = errors.New("thermal source unsupported")
	ErrSourcePermissionDenied = errors.New("thermal source permission denied")
)

type Sensor struct {
	Name         string  `json:"name"`
	TemperatureC float64 `json:"temperature_celsius"`
}

type Warning struct {
	Code    string `json:"code"`
	Count   int    `json:"count"`
	Message string `json:"message"`
}

type Snapshot struct {
	Source             string
	SystemThermalState string
	Sensors            []Sensor
	Warnings           []Warning
}

type Source interface {
	Snapshot(context.Context) (Snapshot, error)
}

type Report struct {
	SchemaVersion      string    `json:"schema_version"`
	GeneratedAt        time.Time `json:"generated_at"`
	CollectionStatus   string    `json:"collection_status"`
	Source             string    `json:"source,omitempty"`
	SystemThermalState string    `json:"system_thermal_state"`
	SensorCount        int       `json:"sensor_count"`
	Sensors            []Sensor  `json:"sensors"`
	Warnings           []Warning `json:"warnings"`
	MutationsApplied   bool      `json:"mutations_applied"`
	ScopeNote          string    `json:"scope_note"`
	InterpretationNote string    `json:"interpretation_note"`
}

// Collect normalizes native thermal observations without inventing temperatures
// or thermal states that the platform does not expose.
func Collect(ctx context.Context, source Source) Report {
	report := Report{
		SchemaVersion:      SchemaVersion,
		GeneratedAt:        time.Now().UTC(),
		CollectionStatus:   CollectionUnavailable,
		SystemThermalState: StateUnknown,
		Sensors:            []Sensor{},
		Warnings:           []Warning{},
		MutationsApplied:   false,
		ScopeNote:          "Captura local de solo lectura. No cambia perfiles de energía, ventiladores, límites térmicos ni configuración; no inicia pruebas de estrés y no ejecuta comandos externos.",
		InterpretationNote: "El estado térmico de macOS es una señal agregada del sistema, no una temperatura en grados. Las temperaturas Linux provienen de las zonas térmicas que expone el kernel; no representan todos los componentes. Los valores ausentes o no soportados permanecen desconocidos y no se interpretan como estado normal.",
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		report.CollectionStatus = collectionStatusForError(err)
		report.Warnings = []Warning{{Code: "thermal_collection_interrupted", Count: 1, Message: "La captura térmica fue interrumpida antes de consultar la fuente nativa."}}
		return report
	}
	if source == nil {
		report.Warnings = []Warning{{Code: "thermal_source_unavailable", Count: 1, Message: "No está disponible el adaptador térmico de esta plataforma."}}
		return report
	}
	snapshot, err := source.Snapshot(ctx)
	if err != nil {
		report.CollectionStatus = collectionStatusForError(err)
		switch {
		case errors.Is(err, ErrSourceUnsupported):
			report.Warnings = []Warning{{Code: "thermal_source_unsupported", Count: 1, Message: "Esta plataforma no dispone de un adaptador térmico público compatible en esta versión."}}
		case errors.Is(err, ErrSourcePermissionDenied):
			report.Warnings = []Warning{{Code: "thermal_source_permission_denied", Count: 1, Message: "El sistema denegó el acceso a la información térmica."}}
		case errors.Is(err, context.DeadlineExceeded):
			report.Warnings = []Warning{{Code: "thermal_collection_timeout", Count: 1, Message: "Se agotó el tiempo límite al consultar el estado térmico."}}
		default:
			report.Warnings = []Warning{{Code: "thermal_source_unavailable", Count: 1, Message: "No se pudo consultar la fuente térmica nativa."}}
		}
		return report
	}

	report.Source = sanitize(snapshot.Source, 64)
	report.SystemThermalState = normalizeThermalState(snapshot.SystemThermalState)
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
	for index, sensor := range snapshot.Sensors {
		if index >= MaxSensors {
			report.Warnings = append(report.Warnings, Warning{Code: "thermal_sensor_limit_reached", Count: 1, Message: "Se alcanzó el límite de sensores térmicos inspeccionados; el resultado está truncado."})
			break
		}
		sensor.Name = sanitize(sensor.Name, 96)
		if sensor.Name == "" {
			sensor.Name = "zona térmica"
		}
		if math.IsNaN(sensor.TemperatureC) || math.IsInf(sensor.TemperatureC, 0) || sensor.TemperatureC < -100 || sensor.TemperatureC > 300 {
			report.Warnings = append(report.Warnings, Warning{Code: "invalid_thermal_temperature", Count: 1, Message: "Se omitió una lectura de temperatura fuera del rango de validación de SOPTRAZ."})
			continue
		}
		report.Sensors = append(report.Sensors, sensor)
	}
	sort.Slice(report.Sensors, func(i, j int) bool {
		if report.Sensors[i].Name != report.Sensors[j].Name {
			return report.Sensors[i].Name < report.Sensors[j].Name
		}
		return report.Sensors[i].TemperatureC < report.Sensors[j].TemperatureC
	})
	report.SensorCount = len(report.Sensors)

	if report.SystemThermalState == StateUnknown && report.SensorCount == 0 && len(report.Warnings) == 0 {
		report.Warnings = append(report.Warnings, Warning{Code: "thermal_data_unavailable", Count: 1, Message: "La fuente no entregó un estado térmico ni lecturas de sensores."})
	}
	switch {
	case report.SensorCount == 0 && report.SystemThermalState == StateUnknown:
		report.CollectionStatus = CollectionUnavailable
	case len(report.Warnings) > 0:
		report.CollectionStatus = CollectionPartial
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
	default:
		return CollectionUnavailable
	}
}

func normalizeThermalState(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case StateNominal:
		return StateNominal
	case StateFair:
		return StateFair
	case StateSerious:
		return StateSerious
	case StateCritical:
		return StateCritical
	default:
		return StateUnknown
	}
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
