// Package activityreview turns synchronized, read-only activity samples into
// conservative technician guidance. It does not diagnose root causes.
package activityreview

import (
	"math"
	"sort"
	"strconv"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/processactivity"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/systemactivity"
)

const (
	SchemaVersion                 = "1.1.0"
	CollectionOK                  = "ok"
	CollectionPartial             = "partial"
	CollectionUnavailable         = "unavailable"
	WindowComparable              = "comparable"
	WindowInsufficientOverlap     = "insufficient_overlap"
	WindowUnavailable             = "unavailable"
	MinimumWindowOverlap          = 0.80
	HostCPUReviewThreshold        = 85.0
	HostMemoryReviewThreshold     = 90.0
	SwapReviewThreshold           = 80.0
	ProcessCPUVisibilityThreshold = 5.0
	maxObservedProcesses          = 3
	maxWarnings                   = 64
	MinimumTrendSamples           = 3
	MaximumTrendSamples           = 5
)

type WindowAlignment struct {
	Status            string    `json:"status"`
	SystemStartedAt   time.Time `json:"system_started_at,omitempty"`
	SystemFinishedAt  time.Time `json:"system_finished_at,omitempty"`
	ProcessStartedAt  time.Time `json:"process_started_at,omitempty"`
	ProcessFinishedAt time.Time `json:"process_finished_at,omitempty"`
	OverlapSeconds    float64   `json:"overlap_seconds"`
	CoveragePercent   float64   `json:"coverage_percent"`
	RequiredCoverage  float64   `json:"required_coverage_percent"`
	Note              string    `json:"note"`
}

type ObservedProcess struct {
	PID        int32   `json:"pid"`
	Name       string  `json:"name"`
	CPUPercent float64 `json:"cpu_percent,omitempty"`
	RSSBytes   uint64  `json:"rss_bytes,omitempty"`
}

type Observation struct {
	Code           string            `json:"code"`
	Severity       string            `json:"severity"`
	Category       string            `json:"category"`
	Title          string            `json:"title"`
	Evidence       string            `json:"evidence"`
	Interpretation string            `json:"interpretation"`
	Processes      []ObservedProcess `json:"processes"`
}

type Recommendation struct {
	ID       string   `json:"id"`
	Priority string   `json:"priority"`
	Title    string   `json:"title"`
	Reason   string   `json:"reason"`
	Steps    []string `json:"steps"`
}

type MeasurementSnapshot struct {
	CPUUtilizationPercent *float64 `json:"cpu_utilization_percent,omitempty"`
	MemoryUsedPercent     *float64 `json:"memory_used_percent,omitempty"`
	SwapUsedPercent       *float64 `json:"swap_used_percent,omitempty"`
}

type MetricTrend struct {
	SampleCount            int     `json:"sample_count"`
	FirstPercent           float64 `json:"first_percent"`
	LatestPercent          float64 `json:"latest_percent"`
	MinimumPercent         float64 `json:"minimum_percent"`
	MaximumPercent         float64 `json:"maximum_percent"`
	ChangePercentagePoints float64 `json:"change_percentage_points"`
}

type TrendSummary struct {
	SampleCount int          `json:"sample_count"`
	StartedAt   time.Time    `json:"started_at"`
	FinishedAt  time.Time    `json:"finished_at"`
	CPU         *MetricTrend `json:"cpu,omitempty"`
	Memory      *MetricTrend `json:"memory,omitempty"`
	Swap        *MetricTrend `json:"swap,omitempty"`
	Note        string       `json:"note"`
}

type Warning struct {
	Source  string `json:"source"`
	Code    string `json:"code"`
	Count   int    `json:"count"`
	Message string `json:"message"`
}

type Report struct {
	SchemaVersion      string              `json:"schema_version"`
	GeneratedAt        time.Time           `json:"generated_at"`
	CollectionStatus   string              `json:"collection_status"`
	Alignment          WindowAlignment     `json:"alignment"`
	Measurements       MeasurementSnapshot `json:"measurements"`
	Trend              *TrendSummary       `json:"trend,omitempty"`
	Observations       []Observation       `json:"observations"`
	Recommendations    []Recommendation    `json:"recommendations"`
	Warnings           []Warning           `json:"warnings"`
	MutationsApplied   bool                `json:"mutations_applied"`
	ThresholdsNote     string              `json:"thresholds_note"`
	ScopeNote          string              `json:"scope_note"`
	InterpretationNote string              `json:"interpretation_note"`
}

// Analyze combines two reports only when their measured windows overlap
// sufficiently. A match in time establishes coexistence, not causation.
func Analyze(system systemactivity.Report, processes processactivity.Report) Report {
	report := Report{
		SchemaVersion:      SchemaVersion,
		GeneratedAt:        laterTime(system.GeneratedAt, processes.GeneratedAt),
		CollectionStatus:   CollectionUnavailable,
		Measurements:       measurementSnapshot(system),
		Observations:       []Observation{},
		Recommendations:    []Recommendation{},
		Warnings:           []Warning{},
		MutationsApplied:   false,
		ThresholdsNote:     "Umbrales orientativos de esta versión: CPU agregada >= 85%, RAM usada >= 90% y memoria virtual usada >= 80%. No son límites universales ni diagnósticos; deben interpretarse según el equipo, la carga y el problema informado.",
		ScopeNote:          "La muestra de procesos está limitada por el colector y puede estar truncada. Las tasas de E/S por proceso y por dispositivo no se suman ni se atribuyen entre sí: su alcance cambia entre Windows, macOS y Linux. Esta revisión no identifica discos físicos, conexiones ni destinos.",
		InterpretationNote: "La coincidencia temporal permite decir que dos señales ocurrieron durante ventanas superpuestas. No demuestra que un proceso haya causado el uso de CPU/RAM, ni que un disco, servicio o componente esté defectuoso. No recomienda finalizar procesos ni desactivar servicios.",
	}
	report.Alignment = alignWindows(system, processes)
	report.Warnings = collectWarnings(system, processes)

	if report.Alignment.Status != WindowComparable {
		if report.Alignment.Status == WindowInsufficientOverlap {
			report.Warnings = appendWarning(report.Warnings, Warning{
				Source: "correlation", Code: "measurement_windows_do_not_overlap", Count: 1,
				Message: "Las ventanas de medición no coinciden lo suficiente. Repetí ambas mediciones juntas antes de relacionar sus señales.",
			})
		} else {
			report.Warnings = appendWarning(report.Warnings, Warning{
				Source: "correlation", Code: "measurement_window_unavailable", Count: 1,
				Message: "Faltan marcas temporales o duraciones válidas para verificar la coincidencia de las mediciones.",
			})
		}
		report.Recommendations = []Recommendation{{
			ID: "repeat_synchronized_measurement", Priority: "medium",
			Title:  "Repetir la medición conjunta",
			Reason: "Sin ventanas temporales comparables no es fiable relacionar actividad del equipo y procesos.",
			Steps: []string{
				"Ejecutar nuevamente esta revisión conjunta con el mismo intervalo.",
				"Reproducir la situación que se desea investigar durante la captura.",
				"Comparar los resultados solo cuando la cobertura temporal sea suficiente.",
			},
		}}
		return report
	}

	if !usableStatus(system.CollectionStatus) || !usableStatus(processes.CollectionStatus) {
		report.Warnings = appendWarning(report.Warnings, Warning{
			Source: "collection", Code: "one_or_more_reports_unavailable", Count: 1,
			Message: "Una de las fuentes no completó una medición utilizable; las observaciones conjuntas se omiten.",
		})
		report.Recommendations = []Recommendation{{
			ID: "review_collection_coverage", Priority: "medium",
			Title:  "Revisar la cobertura de las fuentes",
			Reason: "No se dispone de dos informes utilizables para una orientación conjunta.",
			Steps: []string{
				"Revisar las advertencias de cada fuente.",
				"Comprobar permisos y compatibilidad del sistema operativo.",
				"Repetir la captura después de resolver la causa de indisponibilidad.",
			},
		}}
		return report
	}

	report.Observations = buildObservations(system, processes)
	report.Recommendations = buildRecommendations(report.Observations)
	if len(report.Warnings) > 0 || system.CollectionStatus != systemactivity.CollectionOK ||
		processes.CollectionStatus != processactivity.CollectionOK || processes.Truncated {
		report.CollectionStatus = CollectionPartial
	} else {
		report.CollectionStatus = CollectionOK
	}
	if len(report.Observations) == 0 {
		report.Observations = append(report.Observations, Observation{
			Code: "no_review_threshold_exceeded", Severity: "info", Category: "general",
			Title:          "No se superaron los umbrales orientativos",
			Evidence:       "Las métricas disponibles no superaron los umbrales de revisión de esta versión durante la ventana medida.",
			Interpretation: "Esto no descarta problemas intermitentes, picos fuera de la captura, fallas de hardware ni limitaciones de cobertura.",
			Processes:      []ObservedProcess{},
		})
	}
	if len(report.Recommendations) == 0 {
		report.Recommendations = []Recommendation{{
			ID: "repeat_under_relevant_load", Priority: "low",
			Title:  "Repetir durante el problema observado",
			Reason: "Una captura breve sin señales destacadas no descarta un problema intermitente.",
			Steps: []string{
				"Repetir la revisión mientras ocurre la lentitud o falla.",
				"Comparar varias mediciones y revisar los registros del sistema si el síntoma persiste.",
			},
		}}
	}
	return report
}

// SummarizeTrend describes repeated complete captures without assigning a cause
// or projecting future behavior. Reports must be supplied in chronological order.
func SummarizeTrend(reports []Report, maxGap time.Duration) *TrendSummary {
	if len(reports) < MinimumTrendSamples || maxGap <= 0 {
		return nil
	}
	if len(reports) > MaximumTrendSamples {
		reports = reports[len(reports)-MaximumTrendSamples:]
	}

	for index, report := range reports {
		if report.CollectionStatus != CollectionOK || report.Alignment.Status != WindowComparable ||
			report.Alignment.SystemStartedAt.IsZero() || report.Alignment.SystemFinishedAt.IsZero() ||
			!report.Alignment.SystemFinishedAt.After(report.Alignment.SystemStartedAt) {
			return nil
		}
		if index == 0 {
			continue
		}
		previous := reports[index-1]
		gap := report.Alignment.SystemStartedAt.Sub(previous.Alignment.SystemFinishedAt)
		if gap < 0 || gap > maxGap {
			return nil
		}
		previousDuration := previous.Alignment.SystemFinishedAt.Sub(previous.Alignment.SystemStartedAt)
		currentDuration := report.Alignment.SystemFinishedAt.Sub(report.Alignment.SystemStartedAt)
		durationDelta := currentDuration - previousDuration
		if durationDelta < 0 {
			durationDelta = -durationDelta
		}
		durationTolerance := previousDuration / 4
		if durationTolerance < 250*time.Millisecond {
			durationTolerance = 250 * time.Millisecond
		}
		if durationDelta > durationTolerance {
			return nil
		}
	}

	trend := &TrendSummary{
		SampleCount: len(reports),
		StartedAt:   reports[0].Alignment.SystemStartedAt.UTC(),
		FinishedAt:  reports[len(reports)-1].Alignment.SystemFinishedAt.UTC(),
		CPU: summarizeMetric(reports, func(item MeasurementSnapshot) *float64 {
			return item.CPUUtilizationPercent
		}),
		Memory: summarizeMetric(reports, func(item MeasurementSnapshot) *float64 {
			return item.MemoryUsedPercent
		}),
		Swap: summarizeMetric(reports, func(item MeasurementSnapshot) *float64 {
			return item.SwapUsedPercent
		}),
		Note: "Se muestran valores medidos (primero, último y rango) de capturas completas con parámetros compatibles. No es una proyección, no clasifica la causa de los cambios y no reemplaza mediciones durante el síntoma.",
	}
	if trend.CPU == nil && trend.Memory == nil && trend.Swap == nil {
		return nil
	}
	return trend
}

func measurementSnapshot(system systemactivity.Report) MeasurementSnapshot {
	return MeasurementSnapshot{
		CPUUtilizationPercent: validPercentCopy(system.CPU.UtilizationPercent),
		MemoryUsedPercent:     validPercentCopy(system.Memory.UsedPercent),
		SwapUsedPercent:       validPercentCopy(system.Swap.UsedPercent),
	}
}

func validPercentCopy(value *float64) *float64 {
	if !validPercent(value) {
		return nil
	}
	copy := *value
	return &copy
}

func summarizeMetric(reports []Report, value func(MeasurementSnapshot) *float64) *MetricTrend {
	first := value(reports[0].Measurements)
	if !validPercent(first) {
		return nil
	}
	trend := &MetricTrend{
		SampleCount:    len(reports),
		FirstPercent:   *first,
		LatestPercent:  *first,
		MinimumPercent: *first,
		MaximumPercent: *first,
	}
	for _, report := range reports[1:] {
		current := value(report.Measurements)
		if !validPercent(current) {
			return nil
		}
		if *current < trend.MinimumPercent {
			trend.MinimumPercent = *current
		}
		if *current > trend.MaximumPercent {
			trend.MaximumPercent = *current
		}
		trend.LatestPercent = *current
	}
	trend.ChangePercentagePoints = trend.LatestPercent - trend.FirstPercent
	return trend
}

func alignWindows(system systemactivity.Report, processes processactivity.Report) WindowAlignment {
	result := WindowAlignment{
		Status: WindowUnavailable, RequiredCoverage: MinimumWindowOverlap * 100,
		Note: "La comparación requiere marcas temporales y duraciones válidas de ambas mediciones.",
	}
	systemDuration, processDuration := system.ElapsedSeconds, processes.ElapsedSeconds
	if !finitePositive(systemDuration) || !finitePositive(processDuration) ||
		system.GeneratedAt.IsZero() || processes.GeneratedAt.IsZero() ||
		systemDuration > 60 || processDuration > 60 {
		return result
	}
	systemEnd, processEnd := system.GeneratedAt.UTC(), processes.GeneratedAt.UTC()
	systemStart := systemEnd.Add(-time.Duration(systemDuration * float64(time.Second)))
	processStart := processEnd.Add(-time.Duration(processDuration * float64(time.Second)))
	result.SystemStartedAt, result.SystemFinishedAt = systemStart, systemEnd
	result.ProcessStartedAt, result.ProcessFinishedAt = processStart, processEnd

	start, end := laterTime(systemStart, processStart), earlierTime(systemEnd, processEnd)
	if !end.After(start) {
		result.Status = WindowInsufficientOverlap
		result.Note = "Las ventanas medidas no se superponen. No se emiten correlaciones."
		return result
	}
	overlap := end.Sub(start).Seconds()
	coverage := overlap / math.Min(systemDuration, processDuration) * 100
	if !finiteNonNegative(overlap) || !finiteNonNegative(coverage) {
		return result
	}
	result.OverlapSeconds, result.CoveragePercent = overlap, math.Min(coverage, 100)
	if coverage+1e-9 < MinimumWindowOverlap*100 {
		result.Status = WindowInsufficientOverlap
		result.Note = "Las ventanas solo se superponen parcialmente y no alcanzan la cobertura mínima del 80%. Repetí ambas mediciones juntas."
		return result
	}
	result.Status = WindowComparable
	result.Note = "Las ventanas se superponen lo suficiente para describir señales coincidentes. La superposición no demuestra causalidad."
	return result
}

func buildObservations(system systemactivity.Report, processes processactivity.Report) []Observation {
	observations := make([]Observation, 0, 4)
	if value := system.CPU.UtilizationPercent; validPercent(value) && *value >= HostCPUReviewThreshold {
		observed := observedCPUProcesses(processes.Processes)
		interpretation := "El uso agregado de CPU fue elevado durante la ventana. Los procesos listados también registraron actividad en una ventana coincidente, pero esto no demuestra que alguno de ellos sea la causa ni que la muestra incluya todos los procesos."
		if len(observed) == 0 {
			interpretation = "El uso agregado de CPU fue elevado, pero no hay valores de CPU por proceso suficientemente válidos para mostrar en esta muestra."
		}
		observations = append(observations, Observation{
			Code: "host_cpu_review", Severity: "warning", Category: "cpu",
			Title:          "Uso agregado de CPU elevado",
			Evidence:       formatPercent(*value) + " de capacidad lógica total durante la ventana medida.",
			Interpretation: interpretation, Processes: observed,
		})
	}
	if value := system.Memory.UsedPercent; validPercent(value) && *value >= HostMemoryReviewThreshold {
		observations = append(observations, Observation{
			Code: "host_memory_occupancy_review", Severity: "warning", Category: "memory",
			Title:          "Ocupación de RAM elevada",
			Evidence:       formatPercent(*value) + " de RAM usada en la segunda muestra.",
			Interpretation: "La ocupación alta no demuestra por sí sola presión de memoria, una fuga ni falta de RAM. La caché y el comportamiento del sistema operativo influyen en estos valores. Los procesos listados son solo los incluidos en la muestra acotada.",
			Processes:      observedRSSProcesses(processes.Processes),
		})
	}
	if value := system.Swap.UsedPercent; validPercent(value) && *value >= SwapReviewThreshold {
		observations = append(observations, Observation{
			Code: "host_swap_occupancy_review", Severity: "review", Category: "memory",
			Title:          "Uso elevado de memoria virtual",
			Evidence:       formatPercent(*value) + " de memoria virtual usada en la segunda muestra.",
			Interpretation: "El uso de swap/memoria virtual no demuestra por sí solo lentitud ni presión activa. Revisar paginación y respuesta del equipo durante el síntoma.",
			Processes:      []ObservedProcess{},
		})
	}
	if value := system.CPU.UtilizationPercent; validPercent(value) && *value < HostCPUReviewThreshold {
		observed := observedCPUProcessesAbove(processes.Processes, ProcessCPUVisibilityThreshold)
		if len(observed) > 0 {
			observations = append(observations, Observation{
				Code: "process_cpu_activity_observed", Severity: "info", Category: "cpu",
				Title:          "Actividad de CPU visible por proceso",
				Evidence:       "Se observó actividad superior al umbral de visibilidad por proceso en la muestra devuelta.",
				Interpretation: "Estos valores describen actividad durante el intervalo y no implican que el proceso sea anómalo o responsable de un síntoma.",
				Processes:      observed,
			})
		}
	}
	return observations
}

func buildRecommendations(observations []Observation) []Recommendation {
	result := make([]Recommendation, 0, len(observations))
	for _, item := range observations {
		switch item.Code {
		case "host_cpu_review":
			result = append(result, Recommendation{
				ID: "review_cpu_activity", Priority: "high", Title: "Investigar la actividad de CPU",
				Reason: "La CPU agregada superó el umbral orientativo durante una ventana coincidente.",
				Steps: []string{
					"Revisar los procesos observados y comprobar si su actividad coincide con la tarea que ejecutaba el usuario.",
					"Repetir la medición mientras ocurre el síntoma para confirmar si el patrón se mantiene.",
					"Contrastar con temperatura, estado térmico y eventos del sistema antes de atribuir una causa.",
				},
			})
		case "host_memory_occupancy_review":
			result = append(result, Recommendation{
				ID: "review_memory_occupancy", Priority: "high", Title: "Investigar la ocupación de memoria",
				Reason: "La RAM usada alcanzó el umbral orientativo; hace falta más evidencia para distinguir caché, carga legítima o presión real.",
				Steps: []string{
					"Revisar los valores RSS de los procesos devueltos, teniendo en cuenta el límite y posible truncamiento.",
					"Observar swap/memoria virtual y repetir la medición durante el síntoma.",
					"Revisar eventos del sistema y evolución temporal antes de concluir que existe una fuga.",
				},
			})
		case "host_swap_occupancy_review":
			result = append(result, Recommendation{
				ID: "review_virtual_memory", Priority: "medium", Title: "Revisar la actividad de memoria virtual",
				Reason: "El porcentaje de memoria virtual usada merece contraste con la respuesta observada del equipo.",
				Steps: []string{
					"Comparar uso de RAM y memoria virtual en varias capturas.",
					"Consultar si hay paginación y lentitud percibida durante el mismo período.",
					"No desactivar el archivo de paginación ni cambiar su tamaño como respuesta automática.",
				},
			})
		}
	}
	return result
}

func observedCPUProcesses(items []processactivity.ProcessActivity) []ObservedProcess {
	return observedCPUProcessesAbove(items, 0)
}

func observedCPUProcessesAbove(items []processactivity.ProcessActivity, threshold float64) []ObservedProcess {
	result := make([]ObservedProcess, 0, maxObservedProcesses)
	for _, item := range items {
		if item.IntervalState != processactivity.StateObserved || item.CPUPercentTotalCapacity == nil ||
			!finiteNonNegative(*item.CPUPercentTotalCapacity) || *item.CPUPercentTotalCapacity <= threshold {
			continue
		}
		result = append(result, ObservedProcess{PID: item.PID, Name: item.Name, CPUPercent: *item.CPUPercentTotalCapacity})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].CPUPercent > result[j].CPUPercent })
	if len(result) > maxObservedProcesses {
		result = result[:maxObservedProcesses]
	}
	return result
}

func observedRSSProcesses(items []processactivity.ProcessActivity) []ObservedProcess {
	result := make([]ObservedProcess, 0, len(items))
	for _, item := range items {
		if item.IntervalState != processactivity.StateObserved || item.RSSBytes == nil {
			continue
		}
		result = append(result, ObservedProcess{PID: item.PID, Name: item.Name, RSSBytes: *item.RSSBytes})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].RSSBytes > result[j].RSSBytes })
	if len(result) > maxObservedProcesses {
		result = result[:maxObservedProcesses]
	}
	return result
}

func collectWarnings(system systemactivity.Report, processes processactivity.Report) []Warning {
	result := make([]Warning, 0, len(system.Warnings)+len(processes.Warnings)+2)
	for _, item := range system.Warnings {
		result = appendWarning(result, Warning{Source: "system", Code: item.Code, Count: positiveCount(item.Count), Message: item.Message})
	}
	for _, item := range processes.Warnings {
		result = appendWarning(result, Warning{Source: "process", Code: item.Code, Count: positiveCount(item.Count), Message: item.Message})
	}
	if processes.Truncated {
		result = appendWarning(result, Warning{
			Source: "process", Code: "process_sample_truncated", Count: 1,
			Message: "La lista de procesos está limitada; no representa necesariamente todos los procesos del equipo.",
		})
	}
	return result
}

func appendWarning(items []Warning, item Warning) []Warning {
	if len(items) >= maxWarnings {
		return items
	}
	return append(items, item)
}

func usableStatus(value string) bool {
	return value == systemactivity.CollectionOK || value == systemactivity.CollectionPartial ||
		value == processactivity.CollectionOK || value == processactivity.CollectionPartial
}

func validPercent(value *float64) bool {
	return value != nil && finiteNonNegative(*value) && *value <= 100
}

func finitePositive(value float64) bool {
	return value > 0 && !math.IsNaN(value) && !math.IsInf(value, 0)
}

func finiteNonNegative(value float64) bool {
	return value >= 0 && !math.IsNaN(value) && !math.IsInf(value, 0)
}

func positiveCount(value int) int {
	if value < 1 {
		return 1
	}
	return value
}

func formatPercent(value float64) string {
	return strconv.FormatFloat(value, 'f', 1, 64) + "%"
}

func laterTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a.UTC()
	}
	return b.UTC()
}

func earlierTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
