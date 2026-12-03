// Package batteryreport collects conservative, read-only power and battery snapshots.
package batteryreport

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"
	"unicode"
)

const (
	SchemaVersion = "1.0.0"
	MaxBatteries  = 16

	CollectionAvailable        = "available"
	CollectionPartial          = "partial"
	CollectionUnavailable      = "unavailable"
	CollectionUnsupported      = "unsupported"
	CollectionPermissionDenied = "permission_denied"
	CollectionTimedOut         = "timed_out"

	PowerSourceAC      = "ac"
	PowerSourceBattery = "battery"
	PowerSourceUPS     = "ups"
	PowerSourceUnknown = "unknown"

	StateCharging    = "charging"
	StateDischarging = "discharging"
	StateFull        = "full"
	StateNotCharging = "not_charging"
	StateUnknown     = "unknown"
)

var (
	ErrSourceUnavailable      = errors.New("battery source unavailable")
	ErrSourceUnsupported      = errors.New("battery source unsupported")
	ErrSourcePermissionDenied = errors.New("battery source permission denied")
)

type Battery struct {
	Name          string   `json:"name"`
	State         string   `json:"state"`
	ChargePercent *float64 `json:"charge_percent,omitempty"`
	IsCharging    *bool    `json:"is_charging,omitempty"`
}

type Warning struct {
	Code    string `json:"code"`
	Count   int    `json:"count"`
	Message string `json:"message"`
}

type Snapshot struct {
	Source         string
	PowerSource    string
	BatteryPresent *bool
	Batteries      []Battery
	Warnings       []Warning
}

type Source interface {
	Snapshot(context.Context) (Snapshot, error)
}

type Report struct {
	SchemaVersion      string    `json:"schema_version"`
	GeneratedAt        time.Time `json:"generated_at"`
	CollectionStatus   string    `json:"collection_status"`
	Source             string    `json:"source,omitempty"`
	PowerSource        string    `json:"power_source"`
	BatteryPresent     *bool     `json:"battery_present,omitempty"`
	BatteryCount       int       `json:"battery_count"`
	Batteries          []Battery `json:"batteries"`
	Warnings           []Warning `json:"warnings"`
	MutationsApplied   bool      `json:"mutations_applied"`
	ScopeNote          string    `json:"scope_note"`
	InterpretationNote string    `json:"interpretation_note"`
}

// Collect normalizes a single native snapshot. Missing health/cycle information
// remains absent; charge level is not a measure of battery health.
func Collect(ctx context.Context, source Source) Report {
	report := Report{
		SchemaVersion:      SchemaVersion,
		GeneratedAt:        time.Now().UTC(),
		CollectionStatus:   CollectionUnavailable,
		PowerSource:        PowerSourceUnknown,
		Batteries:          []Battery{},
		Warnings:           []Warning{},
		MutationsApplied:   false,
		ScopeNote:          "Captura local de solo lectura. No cambia la alimentación, no inicia pruebas de batería, no modifica límites de carga y no ejecuta comandos externos.",
		InterpretationNote: "El porcentaje representa carga disponible, no salud ni capacidad original. Ciclos, capacidad de diseño, capacidad máxima, autonomía y degradación no se infieren cuando la API no los expone. Un valor ausente o desconocido no indica una batería sana ni defectuosa.",
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		report.CollectionStatus = collectionStatusForError(err)
		report.Warnings = []Warning{{Code: "battery_collection_interrupted", Count: 1, Message: "La captura fue interrumpida antes de consultar la fuente de energía."}}
		return report
	}
	if source == nil {
		report.Warnings = []Warning{{Code: "battery_source_unavailable", Count: 1, Message: "No está disponible el adaptador de energía de esta plataforma."}}
		return report
	}
	snapshot, err := source.Snapshot(ctx)
	if err != nil {
		report.CollectionStatus = collectionStatusForError(err)
		switch {
		case errors.Is(err, ErrSourceUnsupported):
			report.Warnings = []Warning{{Code: "battery_source_unsupported", Count: 1, Message: "Esta plataforma no dispone de un adaptador público compatible para consultar la batería."}}
		case errors.Is(err, ErrSourcePermissionDenied):
			report.Warnings = []Warning{{Code: "battery_source_permission_denied", Count: 1, Message: "El sistema denegó el acceso al estado de energía."}}
		case errors.Is(err, context.DeadlineExceeded):
			report.Warnings = []Warning{{Code: "battery_collection_timeout", Count: 1, Message: "Se agotó el tiempo límite al consultar el estado de energía."}}
		default:
			report.Warnings = []Warning{{Code: "battery_source_unavailable", Count: 1, Message: "No se pudo consultar la fuente nativa de energía."}}
		}
		return report
	}

	report.Source = sanitize(snapshot.Source, 64)
	report.PowerSource = normalizePowerSource(snapshot.PowerSource)
	report.BatteryPresent = snapshot.BatteryPresent
	if report.BatteryPresent == nil && len(snapshot.Batteries) > 0 {
		present := true
		report.BatteryPresent = &present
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
	for index, battery := range snapshot.Batteries {
		if index >= MaxBatteries {
			report.Warnings = append(report.Warnings, Warning{Code: "battery_limit_reached", Count: 1, Message: "Se alcanzó el límite de baterías inspeccionadas; el resultado está truncado."})
			break
		}
		battery.Name = sanitize(battery.Name, 96)
		if battery.Name == "" {
			battery.Name = "batería"
		}
		battery.State = normalizeBatteryState(battery.State)
		if battery.ChargePercent != nil && (math.IsNaN(*battery.ChargePercent) || math.IsInf(*battery.ChargePercent, 0) || *battery.ChargePercent < 0 || *battery.ChargePercent > 100) {
			battery.ChargePercent = nil
			report.Warnings = append(report.Warnings, Warning{Code: "invalid_battery_percentage", Count: 1, Message: "Se omitió un porcentaje de carga fuera del rango válido."})
		}
		report.Batteries = append(report.Batteries, battery)
	}
	report.BatteryCount = len(report.Batteries)
	report.CollectionStatus = CollectionAvailable
	if len(report.Warnings) > 0 {
		report.CollectionStatus = CollectionPartial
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

func normalizePowerSource(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case PowerSourceAC:
		return PowerSourceAC
	case PowerSourceBattery:
		return PowerSourceBattery
	case PowerSourceUPS:
		return PowerSourceUPS
	default:
		return PowerSourceUnknown
	}
}

func normalizeBatteryState(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case StateCharging:
		return StateCharging
	case StateDischarging:
		return StateDischarging
	case StateFull:
		return StateFull
	case StateNotCharging:
		return StateNotCharging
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

// PercentFromValues returns a percentage only when the denominator is valid.
// It deliberately does not clamp implausible values into a healthy-looking 100%.
func PercentFromValues(current, maximum uint64) *float64 {
	if maximum == 0 || current > maximum {
		return nil
	}
	value := float64(current) / float64(maximum) * 100
	return &value
}
