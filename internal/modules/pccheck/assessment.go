// Package pccheck combines local host, process and service snapshots into a
// conservative first-pass assessment for technicians.
package pccheck

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/batteryreport"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/deviceerrors"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/eventlogreport"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/fieldinventory"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/graphics"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/processinventory"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/servicereport"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/smartreport"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/thermalreport"
)

const SchemaVersion = "1.8.0"

const deviceErrorDisplayLimit = 5

const (
	StatusAttention       = "attention"
	StatusIncomplete      = "incomplete"
	StatusNoMajorFindings = "no_major_findings"

	SeverityCritical = "critical"
	SeverityWarning  = "warning"
	SeverityInfo     = "info"
	SeverityUnknown  = "unknown"
)

type AssessmentPolicy struct {
	MemoryCriticalPercent  float64
	MemoryWarningPercent   float64
	MemoryElevatedPercent  float64
	StorageWarningPercent  float64
	StorageElevatedPercent float64
}

type AssessmentOptions struct {
	Now    func() time.Time
	Policy AssessmentPolicy
}

// DefaultAssessmentOptions returns the conservative thresholds used by the
// standard local assessment. Callers may copy it and override the thresholds
// or clock without changing the compatibility behavior of Assess.
func DefaultAssessmentOptions() AssessmentOptions {
	return AssessmentOptions{
		Now: time.Now,
		Policy: AssessmentPolicy{
			MemoryCriticalPercent:  98,
			MemoryWarningPercent:   95,
			MemoryElevatedPercent:  85,
			StorageWarningPercent:  95,
			StorageElevatedPercent: 85,
		},
	}
}

func normalizeAssessmentOptions(options AssessmentOptions) (AssessmentOptions, bool) {
	defaults := DefaultAssessmentOptions()
	if options.Now == nil {
		options.Now = defaults.Now
	}
	if options.Policy.MemoryCriticalPercent == 0 {
		options.Policy.MemoryCriticalPercent = defaults.Policy.MemoryCriticalPercent
	}
	if options.Policy.MemoryWarningPercent == 0 {
		options.Policy.MemoryWarningPercent = defaults.Policy.MemoryWarningPercent
	}
	if options.Policy.MemoryElevatedPercent == 0 {
		options.Policy.MemoryElevatedPercent = defaults.Policy.MemoryElevatedPercent
	}
	if options.Policy.StorageWarningPercent == 0 {
		options.Policy.StorageWarningPercent = defaults.Policy.StorageWarningPercent
	}
	if options.Policy.StorageElevatedPercent == 0 {
		options.Policy.StorageElevatedPercent = defaults.Policy.StorageElevatedPercent
	}
	if !validAssessmentPolicy(options.Policy) {
		defaults.Now = options.Now
		return defaults, false
	}
	return options, true
}

func validAssessmentPolicy(policy AssessmentPolicy) bool {
	values := []float64{
		policy.MemoryCriticalPercent,
		policy.MemoryWarningPercent,
		policy.MemoryElevatedPercent,
		policy.StorageWarningPercent,
		policy.StorageElevatedPercent,
	}
	for _, value := range values {
		if math.IsNaN(value) || math.IsInf(value, 0) || value <= 0 || value > 100 {
			return false
		}
	}
	return policy.MemoryElevatedPercent < policy.MemoryWarningPercent &&
		policy.MemoryWarningPercent < policy.MemoryCriticalPercent &&
		policy.StorageElevatedPercent < policy.StorageWarningPercent
}

type CollectionSummary struct {
	System       string `json:"system"`
	Processes    string `json:"processes"`
	Services     string `json:"services"`
	DeviceErrors string `json:"device_errors,omitempty"`
	Battery      string `json:"battery,omitempty"`
	Thermal      string `json:"thermal,omitempty"`
	EventLogs    string `json:"event_logs,omitempty"`
	Storage      string `json:"storage,omitempty"`
	Graphics     string `json:"graphics,omitempty"`
}

type HostSummary struct {
	OS              string `json:"os,omitempty"`
	Platform        string `json:"platform,omitempty"`
	PlatformVersion string `json:"platform_version,omitempty"`
	Architecture    string `json:"architecture,omitempty"`
	CPUModel        string `json:"cpu_model,omitempty"`
	PhysicalCores   *int   `json:"physical_cores,omitempty"`
	LogicalCores    *int   `json:"logical_cores,omitempty"`
}

type ProcessSummary struct {
	Total     int  `json:"total"`
	Inspected int  `json:"inspected"`
	Returned  int  `json:"returned"`
	Limit     int  `json:"limit"`
	Truncated bool `json:"truncated"`
}

type ServiceSummary struct {
	Inspected int  `json:"inspected"`
	Returned  int  `json:"returned"`
	Limit     int  `json:"limit"`
	Truncated bool `json:"truncated"`
}

type DeviceErrorItem struct {
	Name        string `json:"name"`
	Class       string `json:"class,omitempty"`
	ProblemCode uint32 `json:"problem_code"`
	ProblemName string `json:"problem_name"`
}

type DeviceErrorSummary struct {
	Inspected int               `json:"inspected"`
	Returned  int               `json:"returned"`
	Limit     int               `json:"limit"`
	Truncated bool              `json:"truncated"`
	Issues    []DeviceErrorItem `json:"issues"`
}

type EventLogSummary struct {
	CollectionStatus string                                     `json:"collection_status"`
	WindowHours      int                                        `json:"window_hours"`
	InspectedCount   int                                        `json:"inspected_count"`
	ReturnedCount    int                                        `json:"returned_count"`
	Truncated        bool                                       `json:"truncated"`
	CategoryCounts   map[string]int                             `json:"category_counts"`
	Recent           []eventlogreport.Event                     `json:"recent"`
	BootSequence     *eventlogreport.WindowsBootSequenceSummary `json:"boot_sequence,omitempty"`
}

type Finding struct {
	Code           string `json:"code"`
	Severity       string `json:"severity"`
	Category       string `json:"category"`
	Title          string `json:"title"`
	Evidence       string `json:"evidence"`
	Recommendation string `json:"recommendation"`
}

type Report struct {
	SchemaVersion      string                      `json:"schema_version"`
	GeneratedAt        time.Time                   `json:"generated_at"`
	Status             string                      `json:"status"`
	Summary            string                      `json:"summary"`
	Host               HostSummary                 `json:"host"`
	Memory             fieldinventory.MemoryInfo   `json:"memory"`
	Volumes            []fieldinventory.VolumeInfo `json:"volumes"`
	Processes          ProcessSummary              `json:"processes"`
	Services           ServiceSummary              `json:"services"`
	DeviceErrors       *DeviceErrorSummary         `json:"device_errors,omitempty"`
	Battery            *batteryreport.Report       `json:"battery,omitempty"`
	Thermal            *thermalreport.Report       `json:"thermal,omitempty"`
	EventLogs          *EventLogSummary            `json:"event_logs,omitempty"`
	Storage            *smartreport.Report         `json:"storage,omitempty"`
	Graphics           *graphics.Report            `json:"graphics,omitempty"`
	Collections        CollectionSummary           `json:"collections"`
	Findings           []Finding                   `json:"findings"`
	Triage             []TriageStep                `json:"triage"`
	MutationsApplied   bool                        `json:"mutations_applied"`
	ActiveNetworkTests bool                        `json:"active_network_tests"`
	ScopeNote          string                      `json:"scope_note"`
	InterpretationNote string                      `json:"interpretation_note"`

	// storageEventCandidates are retained only so an explicitly attached SMART
	// capture can be compared with storage events. They are never serialized.
	storageEventCandidates []eventlogreport.Event
}

// Assess applies intentionally conservative, transparent heuristics to
// independent read-only snapshots. A missing signal is never treated as
// evidence that a component is healthy.
func Assess(system fieldinventory.Report, processes processinventory.Report, services servicereport.Report, batteryReports ...batteryreport.Report) Report {
	return AssessWithOptions(system, processes, services, DefaultAssessmentOptions(), batteryReports...)
}

// AssessWithOptions applies the same read-only assessment with an injectable
// clock and configurable resource-pressure thresholds.
func AssessWithOptions(
	system fieldinventory.Report,
	processes processinventory.Report,
	services servicereport.Report,
	options AssessmentOptions,
	batteryReports ...batteryreport.Report,
) Report {
	var battery *batteryreport.Report
	if len(batteryReports) > 0 {
		value := batteryReports[0]
		battery = &value
	}
	return assess(system, processes, services, battery, nil, nil, options)
}

// AssessWithTelemetry keeps the public assessment compatible while allowing
// optional battery, thermal and Windows Plug and Play snapshots.
func AssessWithTelemetry(
	system fieldinventory.Report,
	processes processinventory.Report,
	services servicereport.Report,
	battery batteryreport.Report,
	thermal thermalreport.Report,
	deviceErrorReports ...deviceerrors.Report,
) Report {
	return AssessWithTelemetryOptions(
		system, processes, services, battery, thermal, DefaultAssessmentOptions(), deviceErrorReports...,
	)
}

// AssessWithTelemetryOptions applies the same policy and injectable clock to
// the full local assessment, including battery, thermal and PnP observations.
func AssessWithTelemetryOptions(
	system fieldinventory.Report,
	processes processinventory.Report,
	services servicereport.Report,
	battery batteryreport.Report,
	thermal thermalreport.Report,
	options AssessmentOptions,
	deviceErrorReports ...deviceerrors.Report,
) Report {
	var deviceErrorReport *deviceerrors.Report
	if len(deviceErrorReports) > 0 {
		value := deviceErrorReports[0]
		deviceErrorReport = &value
	}
	return assess(system, processes, services, &battery, &thermal, deviceErrorReport, options)
}

// AssessWithEventLogs combines the existing local assessment with a bounded
// native event-log snapshot. Unsupported platforms remain explicitly unknown.
func AssessWithEventLogs(
	system fieldinventory.Report,
	processes processinventory.Report,
	services servicereport.Report,
	battery batteryreport.Report,
	thermal thermalreport.Report,
	deviceErrors deviceerrors.Report,
	eventLogs eventlogreport.Report,
) Report {
	return AssessWithEventLogsOptions(
		system, processes, services, battery, thermal, deviceErrors, eventLogs, DefaultAssessmentOptions(),
	)
}

// AssessWithEventLogsOptions also applies one deterministic clock to the base
// assessment and all event-window correlation. Thresholds and chronology
// therefore cannot drift between the two stages of a single report.
func AssessWithEventLogsOptions(
	system fieldinventory.Report,
	processes processinventory.Report,
	services servicereport.Report,
	battery batteryreport.Report,
	thermal thermalreport.Report,
	deviceErrors deviceerrors.Report,
	eventLogs eventlogreport.Report,
	options AssessmentOptions,
) Report {
	report := AssessWithTelemetryOptions(system, processes, services, battery, thermal, options, deviceErrors)
	for _, item := range eventLogs.Events {
		if item.Category == eventlogreport.CategoryStorageIO && item.TimeCreated != nil {
			report.storageEventCandidates = append(report.storageEventCandidates, item)
		}
	}
	summary := EventLogSummary{
		CollectionStatus: eventLogs.CollectionStatus,
		WindowHours:      eventLogs.WindowHours,
		InspectedCount:   eventLogs.InspectedCount,
		ReturnedCount:    eventLogs.ReturnedCount,
		Truncated:        eventLogs.Truncated,
		CategoryCounts:   map[string]int{},
		Recent:           []eventlogreport.Event{},
	}
	for _, item := range eventLogs.Events {
		summary.CategoryCounts[item.Category]++
		if len(summary.Recent) < 5 {
			summary.Recent = append(summary.Recent, item)
		}
	}
	bootSequence := eventLogs.BootSequence
	if bootSequence == nil {
		bootSequence = eventlogreport.AnalyzeWindowsBootSequence(eventLogs.Source, eventLogs.CollectionStatus, eventLogs.WindowHours, eventLogs.Truncated, eventLogs.Events)
	}
	summary.BootSequence = bootSequence
	report.EventLogs = &summary
	report.Collections.EventLogs = eventLogs.CollectionStatus
	if eventLogs.CollectionStatus != eventlogreport.CollectionOK {
		report.Findings = append(report.Findings, Finding{
			Code:           "event_log_inventory_incomplete", Severity: SeverityUnknown, Category: "coverage",
			Title:          "Diagnóstico de eventos parcial o no soportado",
			Evidence:       "Estado de captura: " + nonEmpty(eventLogs.CollectionStatus, "desconocido"),
			Recommendation: "Consultar la cobertura del adaptador de registros de este sistema operativo. La ausencia de eventos no demuestra que el sistema esté sano.",
		})
	}
	addEventLogFindings(&report, eventLogs)
	addRepeatedWindowsRestartFinding(&report, bootSequence, eventLogs)
	addCrossSourceDeviceDriverFinding(&report, deviceErrors, eventLogs)
	addCrossSourceServiceFailureFinding(&report, services, eventLogs)
	finalizeAssessment(&report)
	return report
}

// WithGraphicsReport adds a bounded, read-only GPU inventory to an existing
// PC-check assessment. It never turns adapter presence into proof of active
// acceleration, global VRAM usage, temperature, or a healthy GPU.
func WithGraphicsReport(report Report, snapshot graphics.Report) Report {
	report.Graphics = &snapshot
	report.Collections.Graphics = snapshot.CollectionStatus
	report.ScopeNote += " Se incorporó inventario gráfico mediante fuentes nativas locales de solo lectura."
	report.InterpretationNote += " La presencia de un adaptador o un controlador no demuestra que una aplicación use aceleración por hardware. Esta fase no mide uso GPU global, actividad por motor, consumo global de VRAM, frecuencia, potencia ni temperatura; la ausencia de códigos PnP tampoco certifica que la GPU esté sana."

	if snapshot.CollectionStatus != graphics.CollectionAvailable || snapshot.AdapterCount == 0 {
		evidence := fmt.Sprintf("Estado de la fuente gráfica: %s; adaptadores observados: %d.", nonEmpty(snapshot.CollectionStatus, "desconocido"), snapshot.AdapterCount)
		report.Findings = append(report.Findings, Finding{
			Code:           "graphics_inventory_incomplete",
			Severity:       SeverityUnknown,
			Category:       "coverage",
			Title:          "Inventario gráfico incompleto o no disponible",
			Evidence:       evidence,
			Recommendation: "Revisar las advertencias y la cobertura del adaptador gráfico nativo. La falta de inventario no significa que el equipo carezca de GPU ni que esté funcionando correctamente. No instalar ni cambiar controladores por una captura incompleta.",
		})
	}
	for index, adapter := range snapshot.Adapters {
		if adapter.ProblemCode == nil || *adapter.ProblemCode == 0 {
			continue
		}
		evidence := fmt.Sprintf("%s informa código de problema PnP %d.", nonEmpty(adapter.Name, "Adaptador gráfico sin nombre"), *adapter.ProblemCode)
		if adapter.Vendor != "" {
			evidence += " Fabricante informado: " + adapter.Vendor + "."
		}
		if adapter.DriverName != "" || adapter.DriverVersion != "" {
			evidence += " Proveedor/controlador: " + nonEmpty(adapter.DriverName, "desconocido") + "; versión: " + nonEmpty(adapter.DriverVersion, "desconocida") + "."
		}
		report.Findings = append(report.Findings, Finding{
			Code:           fmt.Sprintf("graphics_pnp_problem_%02d", index+1),
			Severity:       SeverityWarning,
			Category:       "graphics",
			Title:          "Un adaptador gráfico informa un problema PnP",
			Evidence:       evidence,
			Recommendation: "Registrar el código exacto y contrastarlo con eventos del sistema, el modelo del adaptador y la versión del controlador. Verificar el controlador original publicado por el fabricante del equipo o de la GPU antes de considerar una intervención. No reinstalar, actualizar ni desinstalar controladores automáticamente.",
		})
	}
	finalizeAssessment(&report)
	return report
}

// WithStorageReport adds an explicitly supplied SMART assessment to the
// existing PC-check snapshot. It never discovers or opens a device itself.
func WithStorageReport(report Report, storage smartreport.Report) Report {
	report.Storage = &storage
	report.Collections.Storage = storage.Status

	hasCritical, hasWarning := false, false
	for index, item := range storage.Findings {
		severity := SeverityUnknown
		switch item.Severity {
		case "critical":
			severity = SeverityCritical
			hasCritical = true
		case "warning":
			severity = SeverityWarning
			hasWarning = true
		case "info":
			severity = SeverityInfo
		}
		code := strings.TrimSpace(item.Code)
		if code == "" {
			code = fmt.Sprintf("finding_%d", index+1)
		}
		title := strings.TrimSpace(item.Title)
		if title == "" {
			title = "Hallazgo SMART sin título"
		}
		evidence := strings.TrimSpace(item.Description)
		if evidence == "" {
			evidence = "La captura contiene un hallazgo SMART sin descripción."
		}
		report.Findings = append(report.Findings, Finding{
			Code:  "storage_" + code, Severity: severity, Category: "storage",
			Title: title, Evidence: evidence, Recommendation: storageFindingRecommendation(severity),
		})
	}

	switch storage.Status {
	case smartreport.StatusCritical:
		if !hasCritical {
			report.Findings = append(report.Findings, Finding{
				Code:           "storage_status_critical", Severity: SeverityCritical, Category: "storage",
				Title:          "El almacenamiento comunica una condición SMART crítica",
				Evidence:       "El informe especializado clasifica el estado como crítico, aunque no ofrece un hallazgo crítico individual para mostrar.",
				Recommendation: storageFindingRecommendation(SeverityCritical),
			})
		}
	case smartreport.StatusAttention:
		if !hasCritical && !hasWarning {
			report.Findings = append(report.Findings, Finding{
				Code:           "storage_status_attention", Severity: SeverityWarning, Category: "storage",
				Title:          "El almacenamiento requiere revisión SMART",
				Evidence:       "El informe especializado clasifica la captura como atención, pero no ofrece un hallazgo individual.",
				Recommendation: storageFindingRecommendation(SeverityWarning),
			})
		}
	case smartreport.StatusHealthy:
		if len(storage.Findings) == 0 {
			report.Findings = append(report.Findings, Finding{
				Code:           "storage_smart_no_reported_alerts", Severity: SeverityInfo, Category: "storage",
				Title:          "Sin alertas SMART en los campos disponibles",
				Evidence:       "La captura no comunica alertas en los campos SMART interpretados. Esto no garantiza que el dispositivo no vaya a fallar ni reemplaza un backup verificado.",
				Recommendation: "Conservar la captura como línea base y mantener backups periódicos verificados en otro dispositivo físico. La ausencia de alertas en los campos disponibles no certifica la salud física del dispositivo; investigar por separado cualquier síntoma de lectura, temperatura o desconexión.",
			})
		}
	default:
		if len(storage.Findings) == 0 {
			report.Findings = append(report.Findings, Finding{
				Code:           "storage_smart_not_conclusive", Severity: SeverityUnknown, Category: "storage",
				Title:          "No se puede concluir el estado SMART del almacenamiento",
				Evidence:       "La fuente no aporta datos suficientes, no está disponible o el protocolo queda fuera del alcance del analizador.",
				Recommendation: storageFindingRecommendation(SeverityUnknown),
			})
		}
	}
	report.ScopeNote += " Se incorporó una captura SMART solicitada explícitamente por el técnico; SOPTRAZ no buscó otros discos ni inició reparaciones."
	addCrossSourceStorageEventFinding(&report, storage)
	report.storageEventCandidates = nil
	finalizeAssessment(&report)
	return report
}

const storageEventCorrelationWindow = 30 * time.Minute
const storageCaptureFutureTolerance = 5 * time.Minute

// addCrossSourceStorageEventFinding creates a deliberately weak temporal hint:
// the SMART source timestamp and storage I/O events are close in time, but the
// report has no verified machine or physical-device identity linking them.
func addCrossSourceStorageEventFinding(report *Report, storage smartreport.Report) {
	if storage.CapturedAt == nil || storage.CapturedAt.IsZero() || report.EventLogs == nil {
		return
	}
	if report.EventLogs.CollectionStatus != eventlogreport.CollectionOK &&
		report.EventLogs.CollectionStatus != eventlogreport.CollectionPartial {
		return
	}
	if report.GeneratedAt.IsZero() ||
		report.EventLogs.WindowHours < eventlogreport.MinWindowHours ||
		report.EventLogs.WindowHours > eventlogreport.MaxWindowHours {
		return
	}

	capturedAt := storage.CapturedAt.UTC()
	windowStart := report.GeneratedAt.Add(-time.Duration(report.EventLogs.WindowHours) * time.Hour)
	windowEnd := report.GeneratedAt.Add(storageCaptureFutureTolerance)
	if capturedAt.Before(windowStart) || capturedAt.After(windowEnd) {
		return
	}

	matches := make([]eventlogreport.Event, 0, len(report.storageEventCandidates))
	for _, item := range report.storageEventCandidates {
		if item.Category != eventlogreport.CategoryStorageIO || item.TimeCreated == nil {
			continue
		}
		delta := item.TimeCreated.Sub(capturedAt)
		if delta < -storageEventCorrelationWindow || delta > storageEventCorrelationWindow {
			continue
		}
		matches = append(matches, item)
	}
	if len(matches) == 0 {
		return
	}

	sort.SliceStable(matches, func(i, j int) bool {
		left := matches[i].TimeCreated.Sub(capturedAt)
		right := matches[j].TimeCreated.Sub(capturedAt)
		if left < 0 {
			left = -left
		}
		if right < 0 {
			right = -right
		}
		return left < right
	})

	labels := make([]string, 0, min(3, len(matches)))
	for _, item := range matches {
		if len(labels) == 3 {
			break
		}
		labels = append(labels, eventEvidenceTimestampLabel(item))
	}
	evidence := fmt.Sprintf(
		"marca temporal informada por la captura SMART: %s UTC; %d evento(s) de almacenamiento dentro de ±%d min: %s",
		capturedAt.Format(time.RFC3339),
		len(matches),
		int(storageEventCorrelationWindow/time.Minute),
		strings.Join(labels, "; "),
	)
	if report.EventLogs.CollectionStatus == eventlogreport.CollectionPartial || report.EventLogs.Truncated {
		evidence += "; la consulta de eventos fue parcial o limitada"
	}
	report.Findings = append(report.Findings, Finding{
		Code:           "cross_source_storage_event_signals",
		Severity:       SeverityInfo,
		Category:       "correlation",
		Title:          "La captura SMART y los eventos de almacenamiento coinciden temporalmente",
		Evidence:       evidence,
		Recommendation: "Verificar que el archivo SMART fue obtenido en este mismo equipo y que corresponde al dispositivo que se está inspeccionando. SOPTRAZ no dispone de una identidad de equipo/disco compartida que vincule ambas fuentes; una captura adjunta podría proceder de otro equipo. Comparar el horario UTC, el protocolo/modelo cuando estén disponibles y el síntoma reportado. La proximidad temporal no demuestra que los eventos pertenezcan al disco de la captura ni identifica una causa raíz; no autoriza reparaciones ni escrituras.",
	})
}

func storageFindingRecommendation(severity string) string {
	switch severity {
	case SeverityCritical:
		return "Detener reparaciones y escrituras sobre el origen. Confirmar la importancia de los datos, verificar un backup restaurable y evaluar preservación/imagen hacia un destino físico separado por personal capacitado. Este aviso no autoriza ejecutar ddrescue ni otra operación automáticamente."
	case SeverityWarning:
		return "Informar la advertencia, verificar un backup en un dispositivo físico separado y revisar la evidencia junto con los errores del sistema operativo antes de realizar mantenimiento con escritura."
	case SeverityInfo:
		return "Conservar la captura como línea base y mantener backups periódicos verificados. La ausencia de alertas en los campos disponibles no certifica la salud física del dispositivo."
	default:
		return "No inferir que el dispositivo está sano. Verificar acceso, protocolo, permisos y cobertura de la captura; preservar los datos importantes antes de cualquier intervención."
	}
}

func addRepeatedWindowsRestartFinding(report *Report, sequence *eventlogreport.WindowsBootSequenceSummary, events eventlogreport.Report) {
	if sequence == nil || !sequence.RepeatedUnexpectedRestartPattern {
		return
	}
	evidence := sequence.Summary
	if events.CollectionStatus != eventlogreport.CollectionOK || events.Truncated {
		evidence += " La captura de eventos no está completa."
	}
	report.Findings = append(report.Findings, Finding{
		Code:           "event_log_repeated_unexpected_restarts",
		Severity:       SeverityWarning,
		Category:       "events",
		Title:          "Se observaron señales repetidas de reinicio inesperado",
		Evidence:       evidence,
		Recommendation: "Revisar la hora de cada reinicio y los eventos cercanos de BugCheck, servicios, PnP, almacenamiento, hardware y actualizaciones. La coincidencia temporal no demuestra causa raíz ni confirma un bucle de inicio. No revertir actualizaciones, cambiar controladores ni modificar firmware sin identificar primero la evidencia y obtener aprobación.",
	})
}

func addEventLogFindings(report *Report, source eventlogreport.Report) {
	byCategory := map[string][]eventlogreport.Event{}
	for _, item := range source.Events {
		switch item.Category {
		case eventlogreport.CategoryUnexpectedShutdown,
			eventlogreport.CategoryBugcheck,
			eventlogreport.CategoryServiceFailure,
			eventlogreport.CategoryDeviceDriver,
			eventlogreport.CategoryStorageIO,
			eventlogreport.CategoryHardware,
			eventlogreport.CategoryApplicationCrash,
			eventlogreport.CategoryKernelPanic,
			eventlogreport.CategoryPlannedShutdown,
			eventlogreport.CategorySystemUpdate:
			byCategory[item.Category] = append(byCategory[item.Category], item)
		case eventlogreport.CategorySystem:
			if item.Channel == eventlogreport.ChannelUnifiedLog || item.Channel == eventlogreport.ChannelJournal {
				byCategory[item.Category] = append(byCategory[item.Category], item)
			}
		}
	}
	categories := make([]string, 0, len(byCategory))
	for category := range byCategory {
		categories = append(categories, category)
	}
	sort.Strings(categories)
	for _, category := range categories {
		items := byCategory[category]
		first := items[0]
		severity := SeverityInfo
		for _, item := range items {
			if item.Severity == "critical" {
				severity = SeverityCritical
				break
			}
			if item.Severity == "error" || item.Severity == "warning" {
				severity = SeverityWarning
			}
		}
		if severity == SeverityInfo {
			switch category {
			case eventlogreport.CategoryUnexpectedShutdown,
				eventlogreport.CategoryBugcheck,
				eventlogreport.CategoryServiceFailure,
				eventlogreport.CategoryStorageIO,
				eventlogreport.CategoryHardware,
				eventlogreport.CategoryApplicationCrash,
				eventlogreport.CategoryKernelPanic:
				severity = SeverityWarning
			}
		}
		details := make([]string, 0, min(3, len(items)))
		for _, item := range items {
			if len(details) == 3 {
				break
			}
			details = append(details, eventEvidenceLabel(item))
		}
		report.Findings = append(report.Findings, Finding{
			Code:           "event_log_" + category,
			Severity:       severity,
			Category:       "events",
			Title:          first.Summary,
			Evidence:       fmt.Sprintf("%d evento(s) en los últimos %d h; fuentes: %s", len(items), source.WindowHours, strings.Join(details, "; ")),
			Recommendation: first.Recommendation,
		})
	}
}

// addCrossSourceDeviceDriverFinding highlights a useful triage relationship
// without claiming that a historical event belongs to a currently affected
// device. Event records intentionally omit device instance IDs and raw payloads.
func addCrossSourceDeviceDriverFinding(report *Report, devices deviceerrors.Report, events eventlogreport.Report) {
	if (devices.CollectionStatus != deviceerrors.CollectionOK && devices.CollectionStatus != deviceerrors.CollectionPartial) ||
		(events.CollectionStatus != eventlogreport.CollectionOK && events.CollectionStatus != eventlogreport.CollectionPartial) ||
		len(devices.Issues) == 0 {
		return
	}

	driverEventCount := 0
	eventLabels := make([]string, 0, 3)
	for _, item := range events.Events {
		if item.Category != eventlogreport.CategoryDeviceDriver {
			continue
		}
		driverEventCount++
		if len(eventLabels) < 3 {
			eventLabels = append(eventLabels, eventEvidenceTimestampLabel(item))
		}
	}
	if driverEventCount == 0 {
		return
	}

	evidence := fmt.Sprintf(
		"%d dispositivo(s) con código de problema en la captura PnP; %d evento(s) de controlador en la ventana consultada de %d h; registros: %s",
		len(devices.Issues), driverEventCount, events.WindowHours, strings.Join(eventLabels, "; "),
	)
	if devices.Truncated || events.Truncated {
		evidence += "; una o ambas fuentes tienen resultados limitados"
	}
	report.Findings = append(report.Findings, Finding{
		Code:           "cross_source_device_driver_signals",
		Severity:       SeverityInfo,
		Category:       "correlation",
		Title:          "Señales PnP y de controladores requieren revisión conjunta",
		Evidence:       evidence,
		Recommendation: "Comparar manualmente las fechas de los eventos, el dispositivo afectado y los cambios recientes de hardware/controlador. Los registros históricos no conservan aquí una identidad que permita demostrar que pertenecen al mismo dispositivo; la coincidencia no prueba causalidad ni autoriza actualizar o reemplazar un controlador.",
	})
}

// addCrossSourceServiceFailureFinding connects a current failed-service
// snapshot with historical service-failure events as a triage hint only.
// Event records do not retain a service identity, so no one-to-one match is claimed.
func addCrossSourceServiceFailureFinding(report *Report, services servicereport.Report, events eventlogreport.Report) {
	if (services.CollectionStatus != servicereport.CollectionOK && services.CollectionStatus != servicereport.CollectionPartial) ||
		(events.CollectionStatus != eventlogreport.CollectionOK && events.CollectionStatus != eventlogreport.CollectionPartial) {
		return
	}

	failedServices := make([]string, 0)
	for _, service := range services.Services {
		if service.State != "failed" {
			continue
		}
		name := strings.TrimSpace(service.Name)
		if name != "" {
			failedServices = append(failedServices, name)
		}
	}
	if len(failedServices) == 0 {
		return
	}
	sort.Strings(failedServices)

	serviceFailureEvents := 0
	eventLabels := make([]string, 0, 3)
	for _, item := range events.Events {
		if item.Category != eventlogreport.CategoryServiceFailure {
			continue
		}
		serviceFailureEvents++
		if len(eventLabels) < 3 {
			eventLabels = append(eventLabels, eventEvidenceTimestampLabel(item))
		}
	}
	if serviceFailureEvents == 0 {
		return
	}

	serviceLabels := failedServices
	if len(serviceLabels) > 5 {
		serviceLabels = serviceLabels[:5]
	}
	evidence := fmt.Sprintf(
		"%d servicio(s) en estado failed en la captura actual: %s; %d evento(s) históricos de fallo de servicio en las últimas %d h: %s",
		len(failedServices), strings.Join(serviceLabels, ", "), serviceFailureEvents, events.WindowHours, strings.Join(eventLabels, "; "),
	)
	if services.Truncated || events.Truncated {
		evidence += "; una o ambas fuentes tienen resultados limitados"
	}
	report.Findings = append(report.Findings, Finding{
		Code:           "cross_source_service_failure_signals",
		Severity:       SeverityInfo,
		Category:       "correlation",
		Title:          "Servicios fallidos y eventos históricos requieren revisión conjunta",
		Evidence:       evidence,
		Recommendation: "Revisar la función y las dependencias de cada servicio, y contrastar manualmente la hora de los eventos con el inicio del fallo observado. El evento histórico no conserva aquí una identidad que permita demostrar que corresponde al mismo servicio; un servicio detenido no equivale a uno fallido, y la coincidencia no prueba causalidad ni autoriza reiniciar o reconfigurar servicios.",
	})
}

// addMemoryProcessContextFinding links elevated system memory use with the
// largest resident process samples. RSS is contextual evidence only: it is not
// directly additive to system memory because shared pages and kernel/cache
// accounting differ, and the snapshots do not prove process-level causation.
func addMemoryProcessContextFinding(report *Report, memory fieldinventory.MemoryInfo, processes processinventory.Report) {
	if !memory.Available || memory.TotalBytes == 0 ||
		!validPercent(memory.UsedPercent) || memory.UsedPercent < 85 {
		return
	}
	if processes.CollectionStatus != processinventory.CollectionOK &&
		processes.CollectionStatus != processinventory.CollectionPartial {
		return
	}

	largest := largestProcesses(processes.Processes, 3)
	entries := make([]string, 0, len(largest))
	for _, process := range largest {
		if process.RSSBytes == nil {
			continue
		}
		name := nonEmpty(strings.TrimSpace(process.Name), "proceso sin nombre")
		entries = append(entries, fmt.Sprintf("%s (PID %d, RSS %s)", name, process.PID, formatBytes(*process.RSSBytes)))
	}
	if len(entries) == 0 {
		return
	}

	evidence := fmt.Sprintf(
		"RAM ocupada: %.1f%% (%s disponibles de %s); mayores procesos por memoria residente en la muestra: %s",
		memory.UsedPercent, formatBytes(memory.AvailableBytes), formatBytes(memory.TotalBytes), strings.Join(entries, "; "),
	)
	if processes.Truncated || processes.CollectionStatus == processinventory.CollectionPartial {
		evidence += "; el inventario de procesos fue parcial o limitado"
	}
	report.Findings = append(report.Findings, Finding{
		Code:           "cross_source_memory_process_context",
		Severity:       SeverityInfo,
		Category:       "correlation",
		Title:          "La ocupación de RAM tiene contexto en los procesos con mayor memoria residente",
		Evidence:       evidence,
		Recommendation: "El ranking de RSS no demuestra que un proceso sea la causa del síntoma; usarlo solo como punto de partida para investigar. La memoria residente de cada proceso puede incluir páginas compartidas y no equivale a una suma exacta de la RAM usada por el sistema. Repetir la medición mientras ocurre la lentitud y contrastar CPU/RAM por proceso, presión de memoria y swap con el informe de actividad. No finalizar procesos ni aplicar limpiadores de RAM por este ranking.",
	})
}

func eventEvidenceLabel(item eventlogreport.Event) string {
	if item.EventID != 0 {
		return fmt.Sprintf("%s / ID %d", item.Provider, item.EventID)
	}
	if item.NativeCategory != "" {
		return fmt.Sprintf("%s / categoría %s", item.Provider, item.NativeCategory)
	}
	return item.Provider
}

// eventEvidenceTimestampLabel exposes the event's exact UTC timestamp in
// cross-source findings so technicians can compare chronology without
// implying that the records identify the same device or service.
func eventEvidenceTimestampLabel(item eventlogreport.Event) string {
	label := eventEvidenceLabel(item)
	if item.TimeCreated == nil {
		return label + " (hora no disponible)"
	}
	return fmt.Sprintf("%s @ %s", label, item.TimeCreated.UTC().Format(time.RFC3339))
}

func finalizeAssessment(report *Report) {
	sort.Slice(report.Findings, func(i, j int) bool {
		left, right := report.Findings[i], report.Findings[j]
		if severityRank(left.Severity) != severityRank(right.Severity) {
			return severityRank(left.Severity) < severityRank(right.Severity)
		}
		if left.Category != right.Category {
			return left.Category < right.Category
		}
		return left.Code < right.Code
	})
	report.Triage = buildTriage(report.Findings)
	hasAttention, hasIncomplete := false, false
	for _, finding := range report.Findings {
		if finding.Severity == SeverityCritical || finding.Severity == SeverityWarning {
			hasAttention = true
		}
		if finding.Severity == SeverityUnknown {
			hasIncomplete = true
		}
	}
	switch {
	case hasAttention:
		report.Status = StatusAttention
		report.Summary = "Se detectaron señales que conviene revisar antes de optimizar o intervenir."
	case hasIncomplete:
		report.Status = StatusIncomplete
		report.Summary = "La captura no cubre todas las fuentes; no hay base suficiente para concluir que el equipo esté sano."
	default:
		report.Status = StatusNoMajorFindings
		report.Summary = "No se detectaron señales de alta prioridad en esta captura; esto no certifica el estado general del equipo."
	}
}

func assess(
	system fieldinventory.Report,
	processes processinventory.Report,
	services servicereport.Report,
	battery *batteryreport.Report,
	thermal *thermalreport.Report,
	deviceErrorReport *deviceerrors.Report,
	options AssessmentOptions,
) Report {
	options, policyValid := normalizeAssessmentOptions(options)
	report := Report{
		SchemaVersion: SchemaVersion,
		GeneratedAt:   options.Now().UTC().Round(0),
		Status:        StatusNoMajorFindings,
		Host: HostSummary{
			OS:              system.Host.OS,
			Platform:        system.Host.Platform,
			PlatformVersion: system.Host.PlatformVersion,
			Architecture:    system.Host.Architecture,
			PhysicalCores:   system.CPU.PhysicalCores,
			LogicalCores:    system.CPU.LogicalCores,
		},
		Memory:  system.Memory,
		Volumes: append([]fieldinventory.VolumeInfo{}, system.Volumes...),
		Processes: ProcessSummary{
			Total:    processes.TotalProcesses, Inspected: processes.InspectedCount,
			Returned: processes.ReturnedCount, Limit: processes.Limit, Truncated: processes.Truncated,
		},
		Services: ServiceSummary{
			Inspected: services.InspectedCount, Returned: services.ReturnedCount,
			Limit:     services.Limit, Truncated: services.Truncated,
		},
		Collections: CollectionSummary{
			System:    system.CollectionStatus,
			Processes: processes.CollectionStatus,
			Services:  services.CollectionStatus,
		},
		Findings:           []Finding{},
		MutationsApplied:   false,
		ActiveNetworkTests: false,
		ScopeNote:          "Primera evaluación local y de solo lectura. No requiere Internet, no ejecuta comandos externos, no realiza pruebas DNS/TCP ni modifica archivos, procesos, servicios, discos o configuración. No inicia reparaciones.",
		InterpretationNote: "Los umbrales son señales orientativas de una única captura, no un diagnóstico definitivo. Una carga de batería de 15% o menos solo genera una alerta si el sistema está usando batería; 5% o menos se marca crítica. El estado térmico serious/critical de macOS genera una señal operativa, no una temperatura en grados. Los sensores Linux se muestran sin umbrales universales. Esto no mide salud de batería ni autonomía; un resultado sin alertas no certifica que el equipo esté sano.",
	}
	if !policyValid {
		report.Findings = append(report.Findings, Finding{
			Code:           "assessment_policy_invalid",
			Severity:       SeverityUnknown,
			Category:       "configuration",
			Title:          "Política de evaluación inválida",
			Evidence:       "Uno o más umbrales no forman una secuencia válida entre 0 y 100.",
			Recommendation: "Se usaron los umbrales conservadores predeterminados. Corregir la configuración antes de comparar resultados entre equipos.",
		})
	}
	if len(system.CPU.ModelNames) > 0 {
		report.Host.CPUModel = system.CPU.ModelNames[0]
	}
	if battery != nil {
		report.Battery = battery
		report.Collections.Battery = battery.CollectionStatus
		addBatteryFindings(&report, *battery)
	}
	if thermal != nil {
		report.Thermal = thermal
		report.Collections.Thermal = thermal.CollectionStatus
		addThermalFindings(&report, *thermal)
	}
	if deviceErrorReport != nil {
		summary := summarizeDeviceErrors(*deviceErrorReport)
		report.DeviceErrors = &summary
		report.Collections.DeviceErrors = deviceErrorReport.CollectionStatus
		addDeviceErrorFindings(&report, *deviceErrorReport, summary)
	}

	if system.CollectionStatus != fieldinventory.CollectionOK {
		report.Findings = append(report.Findings, Finding{
			Code:           "system_inventory_incomplete", Severity: SeverityUnknown, Category: "coverage",
			Title:          "Inventario del equipo incompleto",
			Evidence:       "Estado de captura: " + nonEmpty(system.CollectionStatus, "desconocido"),
			Recommendation: "Revisar las advertencias del informe técnico específico. No asumir que los campos no disponibles están en buen estado.",
		})
	}
	if processes.CollectionStatus != processinventory.CollectionOK {
		report.Findings = append(report.Findings, Finding{
			Code:           "process_inventory_incomplete", Severity: SeverityUnknown, Category: "coverage",
			Title:          "Inventario de procesos incompleto",
			Evidence:       "Estado de captura: " + nonEmpty(processes.CollectionStatus, "desconocido"),
			Recommendation: "Repetir la captura y revisar permisos o límites informados. No finalizar procesos solo por ausencia de datos.",
		})
	}
	if services.CollectionStatus != servicereport.CollectionOK {
		report.Findings = append(report.Findings, Finding{
			Code:           "service_inventory_incomplete", Severity: SeverityUnknown, Category: "coverage",
			Title:          "Inventario de servicios parcial o no soportado",
			Evidence:       "Estado de captura: " + nonEmpty(services.CollectionStatus, "desconocido"),
			Recommendation: "Consultar la cobertura específica de este sistema operativo. Un servicio que no aparece no se considera inexistente ni detenido.",
		})
	}

	if system.Memory.Available && system.Memory.TotalBytes > 0 && validPercent(system.Memory.UsedPercent) {
		switch {
		case system.Memory.AvailableBytes == 0 || system.Memory.UsedPercent >= options.Policy.MemoryCriticalPercent:
			report.Findings = append(report.Findings, Finding{
				Code:           "memory_availability_critical", Severity: SeverityCritical, Category: "memory",
				Title:          "Disponibilidad de RAM extremadamente baja",
				Evidence:       fmt.Sprintf("%.1f%% de RAM ocupada; %s disponibles de %s", system.Memory.UsedPercent, formatBytes(system.Memory.AvailableBytes), formatBytes(system.Memory.TotalBytes)),
				Recommendation: "Revisar primero los procesos de mayor memoria y la carga de trabajo. Guardar el trabajo antes de cerrar aplicaciones; SOPTRAZ no finaliza procesos automáticamente.",
			})
		case system.Memory.UsedPercent >= options.Policy.MemoryWarningPercent:
			report.Findings = append(report.Findings, Finding{
				Code:           "memory_availability_low", Severity: SeverityWarning, Category: "memory",
				Title:          "Poca RAM disponible en esta captura",
				Evidence:       fmt.Sprintf("%.1f%% de RAM ocupada; %s disponibles", system.Memory.UsedPercent, formatBytes(system.Memory.AvailableBytes)),
				Recommendation: "Inspeccionar los procesos de mayor RSS y comprobar si la carga es sostenida. No usar limpiadores de RAM ni terminar procesos a ciegas.",
			})
		case system.Memory.UsedPercent >= options.Policy.MemoryElevatedPercent:
			report.Findings = append(report.Findings, Finding{
				Code:           "memory_usage_elevated", Severity: SeverityInfo, Category: "memory",
				Title:          "Uso de RAM elevado",
				Evidence:       fmt.Sprintf("%.1f%% de RAM ocupada", system.Memory.UsedPercent),
				Recommendation: "Comparar con una segunda captura durante la carga habitual y revisar los procesos principales si se percibe lentitud.",
			})
		}
	}

	for _, volume := range system.Volumes {
		if volume.TotalBytes == 0 || !validPercent(volume.UsedPercent) {
			continue
		}
		switch {
		case volume.FreeBytes == 0:
			report.Findings = append(report.Findings, Finding{
				Code:           "storage_volume_full", Severity: SeverityCritical, Category: "storage",
				Title:          "Volumen sin espacio libre",
				Evidence:       fmt.Sprintf("%s: 100%% ocupado", nonEmpty(volume.MountPoint, "volumen sin identificar")),
				Recommendation: "Identificar qué ocupa el espacio y verificar respaldos antes de liberar archivos. No borrar datos ni limpiar carpetas automáticamente.",
			})
		case volume.UsedPercent >= options.Policy.StorageWarningPercent:
			report.Findings = append(report.Findings, Finding{
				Code:           "storage_free_space_low", Severity: SeverityWarning, Category: "storage",
				Title:          "Espacio libre reducido",
				Evidence:       fmt.Sprintf("%s: %.1f%% ocupado; %s libres", nonEmpty(volume.MountPoint, "volumen sin identificar"), volume.UsedPercent, formatBytes(volume.FreeBytes)),
				Recommendation: "Revisar archivos grandes, temporales y respaldos con el usuario. Confirmar el destino y la copia de seguridad antes de eliminar algo.",
			})
		case volume.UsedPercent >= options.Policy.StorageElevatedPercent:
			report.Findings = append(report.Findings, Finding{
				Code:           "storage_usage_elevated", Severity: SeverityInfo, Category: "storage",
				Title:          "Volumen con espacio en descenso",
				Evidence:       fmt.Sprintf("%s: %.1f%% ocupado", nonEmpty(volume.MountPoint, "volumen sin identificar"), volume.UsedPercent),
				Recommendation: "Vigilar la evolución del espacio y planificar una limpieza revisada, sin borrado automático.",
			})
		}
	}

	failedServices := make([]string, 0)
	for _, service := range services.Services {
		if service.State == "failed" {
			name := strings.TrimSpace(service.Name)
			if name != "" {
				failedServices = append(failedServices, name)
			}
		}
	}
	sort.Strings(failedServices)
	if len(failedServices) > 0 {
		display := failedServices
		if len(display) > 8 {
			display = display[:8]
		}
		report.Findings = append(report.Findings, Finding{
			Code:           "service_reported_failed", Severity: SeverityWarning, Category: "services",
			Title:          "Hay servicios informados en estado fallido",
			Evidence:       fmt.Sprintf("%d servicio(s): %s", len(failedServices), strings.Join(display, ", ")),
			Recommendation: "Verificar la función del servicio y sus eventos/logs antes de decidir una intervención. No iniciar, detener ni reconfigurar servicios automáticamente.",
		})
	}

	largest := largestProcesses(processes.Processes, 5)
	if len(largest) > 0 {
		entries := make([]string, 0, len(largest))
		for _, process := range largest {
			if process.RSSBytes == nil {
				continue
			}
			name := nonEmpty(strings.TrimSpace(process.Name), "proceso sin nombre")
			entries = append(entries, fmt.Sprintf("%s (PID %d, %s)", name, process.PID, formatBytes(*process.RSSBytes)))
		}
		if len(entries) > 0 {
			report.Findings = append(report.Findings, Finding{
				Code:           "largest_processes_observed", Severity: SeverityInfo, Category: "processes",
				Title:          "Principales consumidores de memoria observados",
				Evidence:       strings.Join(entries, "; "),
				Recommendation: "Confirmar si estas aplicaciones corresponden al trabajo esperado. El ranking por RAM no demuestra una falla y no justifica finalizar procesos.",
			})
		}
	}
	addMemoryProcessContextFinding(&report, system.Memory, processes)

	finalizeAssessment(&report)
	return report
}

func summarizeDeviceErrors(source deviceerrors.Report) DeviceErrorSummary {
	summary := DeviceErrorSummary{
		Inspected: source.InspectedCount,
		Returned:  source.ReturnedCount,
		Limit:     source.Limit,
		Truncated: source.Truncated,
		Issues:    []DeviceErrorItem{},
	}
	if summary.Returned < len(source.Issues) {
		summary.Returned = len(source.Issues)
	}
	for index, issue := range source.Issues {
		if index >= deviceErrorDisplayLimit {
			summary.Truncated = true
			break
		}
		summary.Issues = append(summary.Issues, DeviceErrorItem{
			Name: issue.Name, Class: issue.Class, ProblemCode: issue.ProblemCode, ProblemName: issue.ProblemName,
		})
	}
	if summary.Returned > len(summary.Issues) {
		summary.Truncated = true
	}
	return summary
}

func addDeviceErrorFindings(report *Report, source deviceerrors.Report, summary DeviceErrorSummary) {
	if source.CollectionStatus != deviceerrors.CollectionOK {
		report.Findings = append(report.Findings, Finding{
			Code:           "device_error_inventory_incomplete", Severity: SeverityUnknown, Category: "devices",
			Title:          "Diagnóstico PnP parcial o no disponible",
			Evidence:       "Estado de captura: " + nonEmpty(source.CollectionStatus, "desconocido"),
			Recommendation: "Consultar la cobertura de errores de dispositivos para este sistema operativo. La ausencia de resultados no demuestra que todos los controladores estén correctos.",
		})
	}
	if summary.Returned == 0 {
		return
	}
	display := make([]string, 0, len(summary.Issues))
	for _, issue := range summary.Issues {
		name := nonEmpty(strings.TrimSpace(issue.Name), "dispositivo sin nombre")
		problem := nonEmpty(strings.TrimSpace(issue.ProblemName), "código no catalogado")
		display = append(display, fmt.Sprintf("%s (%s, código %d)", name, problem, issue.ProblemCode))
	}
	if len(display) == 0 {
		return
	}
	evidence := fmt.Sprintf("%d dispositivo(s) con código de problema: %s", summary.Returned, strings.Join(display, "; "))
	if summary.Truncated {
		evidence += "; lista resumida"
	}
	report.Findings = append(report.Findings, Finding{
		Code:           "device_problem_codes_reported", Severity: SeverityInfo, Category: "devices",
		Title:          "Windows informa dispositivos con códigos de problema",
		Evidence:       evidence,
		Recommendation: "Abrir device-errors-report y revisar cada código junto con el modelo/controlador correspondiente. El código orienta la inspección, pero no identifica por sí solo la causa raíz ni autoriza instalar o modificar drivers.",
	})
}

func addThermalFindings(report *Report, thermal thermalreport.Report) {
	if thermal.CollectionStatus != thermalreport.CollectionAvailable {
		report.Findings = append(report.Findings, Finding{
			Code:           "thermal_collection_incomplete", Severity: SeverityUnknown, Category: "thermal",
			Title:          "Captura térmica incompleta o no soportada",
			Evidence:       "Estado de captura: " + nonEmpty(thermal.CollectionStatus, "desconocido"),
			Recommendation: "Consultar el informe térmico especializado y la cobertura del adaptador. No asumir que temperaturas no disponibles son normales.",
		})
	}
	switch thermal.SystemThermalState {
	case thermalreport.StateFair:
		report.Findings = append(report.Findings, Finding{
			Code:           "system_thermal_state_fair", Severity: SeverityInfo, Category: "thermal",
			Title:          "El sistema informa presión térmica ligeramente elevada",
			Evidence:       "ProcessInfo reportó estado térmico fair.",
			Recommendation: "Revisar ventilación y carga de trabajo; repetir la captura después de estabilizar el equipo. No interpretar este estado como una temperatura en grados.",
		})
	case thermalreport.StateSerious:
		report.Findings = append(report.Findings, Finding{
			Code:           "system_thermal_state_serious", Severity: SeverityWarning, Category: "thermal",
			Title:          "El sistema informa presión térmica elevada",
			Evidence:       "ProcessInfo reportó estado térmico serious.",
			Recommendation: "Reducir la carga intensiva, comprobar ventilación y permitir que el equipo se enfríe. No ejecutar pruebas de estrés hasta revisar la causa.",
		})
	case thermalreport.StateCritical:
		report.Findings = append(report.Findings, Finding{
			Code:           "system_thermal_state_critical", Severity: SeverityCritical, Category: "thermal",
			Title:          "El sistema informa presión térmica crítica",
			Evidence:       "ProcessInfo reportó estado térmico critical.",
			Recommendation: "Detener cargas intensivas y permitir el enfriamiento del equipo. Revisar ventilación y alimentación antes de continuar; SOPTRAZ no fuerza apagados ni modifica ventiladores.",
		})
	}
}

func addBatteryFindings(report *Report, battery batteryreport.Report) {
	if battery.CollectionStatus != batteryreport.CollectionAvailable {
		report.Findings = append(report.Findings, Finding{
			Code:           "battery_collection_incomplete", Severity: SeverityUnknown, Category: "battery",
			Title:          "Captura de batería incompleta o no soportada",
			Evidence:       "Estado de captura: " + nonEmpty(battery.CollectionStatus, "desconocido"),
			Recommendation: "Consultar las advertencias del informe de batería. No inferir salud, autonomía ni ciclos a partir de datos ausentes.",
		})
	} else if battery.BatteryPresent == nil ||
		(battery.BatteryPresent != nil && *battery.BatteryPresent && battery.BatteryCount == 0) ||
		(battery.BatteryPresent != nil && !*battery.BatteryPresent && battery.BatteryCount > 0) {
		report.Findings = append(report.Findings, Finding{
			Code:           "battery_presence_unknown", Severity: SeverityUnknown, Category: "battery",
			Title:          "No se pudo confirmar la presencia de batería",
			Evidence:       "La fuente nativa no entregó un inventario consistente de baterías.",
			Recommendation: "Revisar el informe especializado y las capacidades expuestas por el firmware/controlador. No interpretar la ausencia como batería sana o inexistente.",
		})
	}

	if battery.PowerSource != batteryreport.PowerSourceBattery {
		return
	}
	low := make([]string, 0)
	lowest := 100.0
	for _, item := range battery.Batteries {
		if item.ChargePercent == nil || *item.ChargePercent > 15 {
			continue
		}
		if item.IsCharging != nil && *item.IsCharging {
			continue
		}
		name := nonEmpty(strings.TrimSpace(item.Name), "batería")
		low = append(low, fmt.Sprintf("%s %.1f%%", name, *item.ChargePercent))
		if *item.ChargePercent < lowest {
			lowest = *item.ChargePercent
		}
	}
	if len(low) == 0 {
		return
	}
	severity := SeverityWarning
	title := "Carga de batería baja durante el uso sin alimentación externa"
	if lowest <= 5 {
		severity = SeverityCritical
		title = "Carga de batería crítica"
	}
	report.Findings = append(report.Findings, Finding{
		Code:           "battery_charge_low", Severity: severity, Category: "battery",
		Title:          title,
		Evidence:       "El sistema está utilizando batería: " + strings.Join(low, ", "),
		Recommendation: "Conectar alimentación externa o guardar el trabajo cuanto antes. SOPTRAZ no estima autonomía ni modifica límites de carga.",
	})
}

func largestProcesses(processes []processinventory.ProcessInfo, limit int) []processinventory.ProcessInfo {
	items := make([]processinventory.ProcessInfo, 0, len(processes))
	for _, process := range processes {
		if process.RSSBytes != nil {
			items = append(items, process)
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if *items[i].RSSBytes != *items[j].RSSBytes {
			return *items[i].RSSBytes > *items[j].RSSBytes
		}
		return items[i].PID < items[j].PID
	})
	if len(items) > limit {
		items = items[:limit]
	}
	return items
}

func validPercent(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) && value >= 0 && value <= 100
}

func severityRank(value string) int {
	switch value {
	case SeverityCritical:
		return 0
	case SeverityWarning:
		return 1
	case SeverityInfo:
		return 2
	default:
		return 3
	}
}

func nonEmpty(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func formatBytes(value uint64) string {
	const unit = 1024
	if value < unit {
		return fmt.Sprintf("%d B", value)
	}
	size := float64(value)
	units := []string{"KiB", "MiB", "GiB", "TiB", "PiB", "EiB"}
	for _, label := range units {
		size /= unit
		if size < unit || label == units[len(units)-1] {
			return fmt.Sprintf("%.1f %s", size, label)
		}
	}
	return fmt.Sprintf("%d B", value)
}
