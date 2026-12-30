package windowsoffline

import (
	"context"
	"errors"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	EVTXProbeSchemaVersion = "1.0.0"

	EVTXProbeAvailable   = "available"
	EVTXProbePartial     = "partial"
	EVTXProbeUnavailable = "unavailable"
	EVTXProbeUnsupported = "unsupported"

	EVTXProbeFixtureName  = "soptraz-probe.evtx"
	EVTXProbeMaxPathBytes = 32767
)

var errEVTXProbeFixturePath = errors.New("invalid EVTX probe fixture path")

type EVTXProbeReport struct {
	SchemaVersion     string                    `json:"schema_version"`
	GeneratedAt       time.Time                 `json:"generated_at"`
	Status            string                    `json:"status"`
	Platform          string                    `json:"platform"`
	Architecture      string                    `json:"architecture"`
	FileSizeBytes     int64                     `json:"file_size_bytes"`
	APIAvailable      bool                      `json:"api_available"`
	QuerySucceeded    bool                      `json:"query_succeeded"`
	EventRetrieved    bool                      `json:"event_retrieved"`
	EventRendered     bool                      `json:"event_rendered"`
	EventClosed       bool                      `json:"event_closed"`
	QueryClosed       bool                      `json:"query_closed"`
	QueryCompleted    bool                      `json:"query_completed"`
	NoEvents          bool                      `json:"no_events"`
	EventsInspected   int                       `json:"events_inspected"`
	EventsMatched     int                       `json:"events_matched"`
	ParseFailures     int                       `json:"parse_failures"`
	Truncated         bool                      `json:"truncated"`
	AnalysisStatus    string                    `json:"analysis_status"`
	Events            []OfflineEVTXEventSummary `json:"events"`
	ErrorStage        string                    `json:"error_stage,omitempty"`
	Warnings          []Warning                 `json:"warnings"`
	MutationsApplied  bool                      `json:"mutations_applied"`
	DiskWritesEnabled bool                      `json:"disk_writes_enabled"`
	ToolsInvoked      bool                      `json:"tools_invoked"`
	ScopeNote         string                    `json:"scope_note"`
}

type EVTXProbeSource interface {
	Probe(context.Context, string) EVTXProbeReport
}

type EVTXProbeEngine interface {
	EVTXProbeSource
	EVTXStagedProbeSource
}

func NewNativeEVTXProbeSource() EVTXProbeEngine {
	return nativeEVTXProbeSource{}
}

func ProbeOfflineEVTX(ctx context.Context, source EVTXProbeSource, fixturePath string) EVTXProbeReport {
	report := newEVTXProbeReport()
	if ctx == nil {
		ctx = context.Background()
	}
	if err := validateEVTXProbeFixturePath(fixturePath); err != nil {
		report.Status = EVTXProbeUnavailable
		report.ErrorStage = "fixture_validation"
		report.addProbeWarning("evtx_probe_fixture_rejected", "La ruta debe ser absoluta, local y terminar en soptraz-probe.evtx; no se aceptan rutas relativas, comodines ni rutas de red.")
		return report
	}
	if err := ctx.Err(); err != nil {
		report.Status = EVTXProbePartial
		report.ErrorStage = "cancelled"
		report.addProbeWarning("evtx_probe_interrupted", "La comprobación se interrumpió antes de llamar a la API nativa.")
		return report
	}
	if source == nil {
		report.Status = EVTXProbeUnsupported
		report.ErrorStage = "provider_unavailable"
		report.addProbeWarning("evtx_probe_provider_unsupported", "No hay un proveedor nativo de Event Log offline en esta plataforma.")
		return report
	}

	result := source.Probe(ctx, fixturePath)
	return normalizeEVTXProbeReport(result)
}

func validateEVTXProbeFixturePath(path string) error {
	if path == "" || len(path) > EVTXProbeMaxPathBytes ||
		strings.ContainsAny(path, "*\x00\r\n") ||
		filepath.Clean(path) != path ||
		!filepath.IsAbs(path) ||
		!strings.EqualFold(filepath.Ext(path), ".evtx") ||
		!strings.EqualFold(filepath.Base(path), EVTXProbeFixtureName) {
		return errEVTXProbeFixturePath
	}
	lower := strings.ToLower(path)
	if strings.HasPrefix(path, `\\`) {
		volumePath := strings.HasPrefix(lower, `\\?\volume{`)
		extendedDrivePath := len(lower) >= 7 &&
			strings.HasPrefix(lower, `\\?\`) &&
			lower[4] >= 'a' && lower[4] <= 'z' &&
			lower[5] == ':' && lower[6] == '\\'
		if !volumePath && !extendedDrivePath {
			return errEVTXProbeFixturePath
		}
	}
	return nil
}

func newEVTXProbeReport() EVTXProbeReport {
	return EVTXProbeReport{
		SchemaVersion:     EVTXProbeSchemaVersion,
		GeneratedAt:       time.Now().UTC().Round(0),
		Status:            EVTXProbeUnavailable,
		Platform:          runtime.GOOS,
		Architecture:      runtime.GOARCH,
		Warnings:          []Warning{},
		Events:            []OfflineEVTXEventSummary{},
		AnalysisStatus:    "not_started",
		EventClosed:       true,
		MutationsApplied:  false,
		DiskWritesEnabled: false,
		ToolsInvoked:      false,
		ScopeNote:         "Consulta una copia privada del EVTX y analiza una muestra acotada de hasta 128 eventos recientes y 8 MiB de XML renderizado. Solo conserva resúmenes de una allowlist cerrada de proveedores/IDs; el XML, mensajes localizados, usuarios, rutas, SIDs y líneas de comandos se descartan. Sin coincidencias no significa que no haya fallos: solo que la muestra no contiene eventos de la allowlist. El archivo fuente se abre read-only y no recibe escrituras; el staging temporal sí escribe en un volumen distinto del volumen Windows seleccionado. La consulta es síncrona y la cancelación se comprueba entre llamadas nativas; un evento o API bloqueados no pueden interrumpirse desde el contexto Go.",
	}
}

func (report *EVTXProbeReport) addProbeWarning(code, message string) {
	if report == nil || len(report.Warnings) >= 16 {
		return
	}
	report.Warnings = append(report.Warnings, Warning{Code: code, Message: message})
}

func normalizeEVTXProbeReport(result EVTXProbeReport) EVTXProbeReport {
	if result.SchemaVersion == "" {
		result.SchemaVersion = EVTXProbeSchemaVersion
	}
	if result.GeneratedAt.IsZero() {
		result.GeneratedAt = time.Now().UTC().Round(0)
	}
	if result.Platform == "" {
		result.Platform = runtime.GOOS
	}
	if result.Architecture == "" {
		result.Architecture = runtime.GOARCH
	}
	if result.Warnings == nil {
		result.Warnings = []Warning{}
	}
	if result.Events == nil {
		result.Events = []OfflineEVTXEventSummary{}
	}
	result.EventsMatched = len(result.Events)
	if result.QueryCompleted {
		switch {
		case result.Truncated || result.ParseFailures > 0:
			result.AnalysisStatus = "partial"
		case result.NoEvents:
			result.AnalysisStatus = "no_events"
		case len(result.Events) == 0:
			result.AnalysisStatus = "no_matching_events"
		default:
			result.AnalysisStatus = "available"
		}
	}
	result.MutationsApplied = false
	result.DiskWritesEnabled = false
	result.ToolsInvoked = false
	if result.Status != EVTXProbeAvailable && result.Status != EVTXProbePartial &&
		result.Status != EVTXProbeUnavailable && result.Status != EVTXProbeUnsupported {
		result.Status = EVTXProbeUnavailable
		result.addProbeWarning("evtx_probe_status_invalid", "El proveedor devolvió un estado fuera del contrato; no se declara soporte.")
	}
	if result.Status == EVTXProbeAvailable &&
		(!result.APIAvailable || !result.QuerySucceeded || !result.QueryCompleted ||
			!result.EventClosed || !result.QueryClosed ||
			(result.EventRetrieved && !result.EventRendered) ||
			(!result.EventRetrieved && !result.NoEvents)) {
		result.Status = EVTXProbePartial
		result.addProbeWarning("evtx_probe_incomplete_success", "La API no completó todas las etapas requeridas; no se declara disponible.")
	}
	return result
}
