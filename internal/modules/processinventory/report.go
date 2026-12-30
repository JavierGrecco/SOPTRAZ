// Package processinventory collects a bounded, read-only process snapshot.
package processinventory

import (
	"context"
	"errors"
	"math"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

var errProcessDetailUnavailable = errors.New("process detail unavailable")

const (
	SchemaVersion          = "1.0.0"
	DefaultLimit           = 25
	MinLimit               = 1
	MaxLimit               = 100
	MaxProcessesToInspect  = 1024
	maxConcurrentProcesses = 8
)

const (
	CollectionOK          = "ok"
	CollectionPartial     = "partial"
	CollectionUnavailable = "unavailable"
)

type Report struct {
	SchemaVersion    string        `json:"schema_version"`
	GeneratedAt      time.Time     `json:"generated_at"`
	CollectionStatus string        `json:"collection_status"`
	TotalProcesses   int           `json:"total_processes"`
	InspectedCount   int           `json:"inspected_count"`
	ReturnedCount    int           `json:"returned_count"`
	Limit            int           `json:"limit"`
	Truncated        bool          `json:"truncated"`
	Processes        []ProcessInfo `json:"processes"`
	Warnings         []Warning     `json:"warnings"`
	MutationsApplied bool          `json:"mutations_applied"`
	PrivacyNotice    string        `json:"privacy_notice"`
	ScopeNote        string        `json:"scope_note"`
}

type ProcessInfo struct {
	PID              int32    `json:"pid"`
	Name             string   `json:"name"`
	State            string   `json:"state"`
	RSSBytes         *uint64  `json:"rss_bytes,omitempty"`
	VirtualBytes     *uint64  `json:"virtual_bytes,omitempty"`
	ThreadCount      *int32   `json:"thread_count,omitempty"`
	CPUUserSeconds   *float64 `json:"cpu_user_seconds,omitempty"`
	CPUSystemSeconds *float64 `json:"cpu_system_seconds,omitempty"`
}

type Warning struct {
	Code    string `json:"code"`
	Count   int    `json:"count"`
	Message string `json:"message"`
}

// Source is injectable so collection behavior can be tested without querying
// or changing the host's real processes.
type Source interface {
	Processes(context.Context) ([]Process, error)
}

type Process interface {
	PID() int32
	Name(context.Context) (string, error)
	Status(context.Context) ([]string, error)
	Memory(context.Context) (uint64, uint64, error)
	Threads(context.Context) (int32, error)
	CPUTimes(context.Context) (float64, float64, error)
}

// IOCounters keeps general process I/O distinct from storage-device I/O.
// Availability flags distinguish an observed zero from an unsupported metric.
type IOCounters struct {
	ProcessReadBytes   uint64
	ProcessWriteBytes  uint64
	DiskReadBytes      uint64
	DiskWriteBytes     uint64
	ProcessIOAvailable bool
	DiskIOAvailable    bool
}

type nativeSource struct{}

// NewNativeSource returns the operating-system-backed process inventory source.
func NewNativeSource() Source { return &nativeSource{} }

// NativeProcessInventory marks the OS-backed inventory so optional platform telemetry
// is not collected for injected test or custom sources.
func (*nativeSource) NativeProcessInventory() {}

func (s *nativeSource) Processes(ctx context.Context) ([]Process, error) {
	processes, _, err := nativeProcesses(ctx)
	return processes, err
}

func (s *nativeSource) ProcessesWithStatus(ctx context.Context) ([]Process, bool, error) {
	return nativeProcesses(ctx)
}

type inspectedProcess struct {
	info     ProcessInfo
	failures []string
}

type warningCounts map[string]int

func (w warningCounts) add(code string) {
	w[code]++
}

// Collect obtains at most MaxProcessesToInspect process records with a bounded
// worker pool. It never reads command lines, environment variables, usernames,
// executable paths, open files, or network connections.
func Collect(ctx context.Context, source Source, limit int) Report {
	report := Report{
		SchemaVersion:    SchemaVersion,
		GeneratedAt:      time.Now().UTC(),
		CollectionStatus: CollectionUnavailable,
		Limit:            limit,
		Processes:        []ProcessInfo{},
		Warnings:         []Warning{},
		MutationsApplied: false,
		PrivacyNotice:    "Se recopilan PID, nombre de proceso, estado, memoria, hilos y tiempos acumulados de CPU. No se recopilan líneas de comandos, variables de entorno, usuarios, rutas ejecutables ni archivos abiertos. Revisar el informe antes de compartirlo.",
		ScopeNote:        "Instantánea local de solo lectura. No inicia, detiene, suspende ni modifica procesos; no ejecuta comandos externos ni abre conexiones de red. Los tiempos de CPU son acumulados desde el inicio del proceso, no un porcentaje instantáneo.",
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if limit < MinLimit || limit > MaxLimit {
		report.Warnings = []Warning{{Code: "invalid_limit", Count: 1, Message: "El límite solicitado está fuera del rango permitido."}}
		return report
	}
	if source == nil {
		report.Warnings = []Warning{{Code: "process_source_unavailable", Count: 1, Message: "No está disponible la fuente de inventario de procesos."}}
		return report
	}

	var items []Process
	var sourceTruncated bool
	var err error
	if detailed, ok := source.(interface {
		ProcessesWithStatus(context.Context) ([]Process, bool, error)
	}); ok {
		items, sourceTruncated, err = detailed.ProcessesWithStatus(ctx)
	} else {
		items, err = source.Processes(ctx)
	}
	if err != nil {
		report.Warnings = []Warning{{Code: "process_enumeration_failed", Count: 1, Message: "No se pudo enumerar los procesos del sistema."}}
		return report
	}
	report.TotalProcesses = len(items)
	report.Truncated = sourceTruncated
	sort.Slice(items, func(i, j int) bool {
		return items[i].PID() < items[j].PID()
	})
	if len(items) > MaxProcessesToInspect {
		items = items[:MaxProcessesToInspect]
		report.Truncated = true
	}
	report.InspectedCount = len(items)

	results := make([]inspectedProcess, len(items))
	jobs := make(chan int)
	workers := maxConcurrentProcesses
	if len(items) < workers {
		workers = len(items)
	}
	var wait sync.WaitGroup
	for worker := 0; worker < workers; worker++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			for index := range jobs {
				results[index] = inspect(ctx, items[index])
			}
		}()
	}
	for index := range items {
		jobs <- index
	}
	close(jobs)
	wait.Wait()

	failures := warningCounts{}
	for _, result := range results {
		for _, code := range result.failures {
			failures.add(code)
		}
		report.Processes = append(report.Processes, result.info)
	}
	sort.Slice(report.Processes, func(i, j int) bool {
		left, right := report.Processes[i], report.Processes[j]
		leftRSS, rightRSS := valueOrZero(left.RSSBytes), valueOrZero(right.RSSBytes)
		if leftRSS != rightRSS {
			return leftRSS > rightRSS
		}
		return left.PID < right.PID
	})
	if len(report.Processes) > limit {
		report.Processes = report.Processes[:limit]
		report.Truncated = true
	}
	report.ReturnedCount = len(report.Processes)
	for code, count := range failures {
		report.Warnings = append(report.Warnings, Warning{
			Code: code, Count: count, Message: warningMessage(code),
		})
	}
	if sourceTruncated {
		report.Warnings = append(report.Warnings, Warning{
			Code: "process_enumeration_limit_reached", Count: 1,
			Message: "La enumeración nativa alcanzó su capacidad máxima; pueden existir procesos no incluidos.",
		})
	}
	sort.Slice(report.Warnings, func(i, j int) bool { return report.Warnings[i].Code < report.Warnings[j].Code })

	switch {
	case ctx.Err() != nil || report.Truncated || len(report.Warnings) > 0:
		report.CollectionStatus = CollectionPartial
	default:
		report.CollectionStatus = CollectionOK
	}
	if len(report.Processes) == 0 && report.TotalProcesses > 0 && len(report.Warnings) > 0 {
		report.CollectionStatus = CollectionPartial
	}
	return report
}

func inspect(ctx context.Context, process Process) inspectedProcess {
	result := inspectedProcess{
		info: ProcessInfo{PID: process.PID(), Name: "desconocido", State: "desconocido"},
	}
	if ctx.Err() != nil {
		result.failures = append(result.failures, "collection_interrupted")
		return result
	}
	if name, err := process.Name(ctx); err == nil {
		result.info.Name = safeText(name, 128)
		if result.info.Name == "" {
			result.info.Name = "desconocido"
			result.failures = append(result.failures, "process_name_unavailable")
		}
	} else {
		result.failures = append(result.failures, "process_name_unavailable")
	}
	if statuses, err := process.Status(ctx); err == nil {
		result.info.State = processState(statuses)
		if result.info.State == "desconocido" {
			result.failures = append(result.failures, "process_state_unavailable")
		}
	} else {
		result.failures = append(result.failures, "process_state_unavailable")
	}
	if rss, virtual, err := process.Memory(ctx); err == nil {
		result.info.RSSBytes = uint64Pointer(rss)
		result.info.VirtualBytes = uint64Pointer(virtual)
	} else {
		result.failures = append(result.failures, "process_memory_unavailable")
	}
	if threads, err := process.Threads(ctx); err == nil && threads >= 0 {
		result.info.ThreadCount = int32Pointer(threads)
	} else {
		result.failures = append(result.failures, "process_threads_unavailable")
	}
	if user, system, err := process.CPUTimes(ctx); err == nil && finiteNonNegative(user) && finiteNonNegative(system) {
		result.info.CPUUserSeconds = float64Pointer(user)
		result.info.CPUSystemSeconds = float64Pointer(system)
	} else {
		result.failures = append(result.failures, "process_cpu_time_unavailable")
	}
	return result
}

func processState(statuses []string) string {
	if len(statuses) == 0 {
		return "desconocido"
	}
	value := strings.ToUpper(strings.TrimSpace(statuses[0]))
	switch value {
	case "R", "RUNNING":
		return "ejecutando"
	case "S", "SLEEP", "SLEEPING", "WAITING":
		return "en espera"
	case "D", "DISK SLEEP", "UNINTERRUPTIBLE":
		return "espera no interrumpible"
	case "BLOCKED":
		return "bloqueado"
	case "L", "LOCK":
		return "esperando bloqueo"
	case "T", "STOP", "STOPPED":
		return "detenido"
	case "W", "WAIT":
		return "en espera"
	case "Z", "ZOMBIE":
		return "zombie"
	case "I", "IDLE":
		return "inactivo"
	case "A", "DAEMON":
		return "demonio"
	case "E", "DETACHED":
		return "separado"
	case "Y", "SYSTEM":
		return "sistema"
	case "O", "ORPHAN":
		return "huérfano"
	case "X", "DEAD", "EXITED":
		return "finalizado"
	default:
		return "desconocido"
	}
}

func safeText(value string, maxRunes int) string {
	var builder strings.Builder
	count := 0
	for _, character := range value {
		if unicode.IsControl(character) || unicode.Is(unicode.Cf, character) {
			continue
		}
		if count >= maxRunes {
			break
		}
		builder.WriteRune(character)
		count++
	}
	return strings.TrimSpace(builder.String())
}

func warningMessage(code string) string {
	switch code {
	case "collection_interrupted":
		return "La recolección se interrumpió por el límite de tiempo o cancelación."
	case "process_name_unavailable":
		return "No se pudo obtener el nombre de uno o más procesos."
	case "process_state_unavailable":
		return "No se pudo obtener el estado de uno o más procesos."
	case "process_memory_unavailable":
		return "No se pudo obtener la memoria de uno o más procesos."
	case "process_threads_unavailable":
		return "No se pudo obtener el número de hilos de uno o más procesos."
	case "process_cpu_time_unavailable":
		return "No se pudieron obtener los tiempos de CPU de uno o más procesos."
	default:
		return "Algunos datos de procesos no están disponibles."
	}
}

func valueOrZero(value *uint64) uint64 {
	if value == nil {
		return 0
	}
	return *value
}

func uint64Pointer(value uint64) *uint64 { return &value }
func int32Pointer(value int32) *int32    { return &value }

func float64Pointer(value float64) *float64 {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return nil
	}
	return &value
}

func finiteNonNegative(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) && value >= 0
}
