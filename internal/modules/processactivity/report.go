package processactivity

import (
	"context"
	"math"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/processinventory"
)

const (
	SchemaVersion          = "1.2.0"
	DefaultInterval        = 3 * time.Second
	MinInterval            = time.Second
	MaxInterval            = 30 * time.Second
	CollectionOK           = "ok"
	CollectionPartial      = "partial"
	CollectionUnavailable  = "unavailable"
	StateObserved          = "observed_in_both"
	StateStarted           = "started_during_interval"
	StateFinished          = "finished_during_interval"
	maxConcurrentProcesses = 8
)

type Report struct {
	SchemaVersion            string             "json:\"schema_version\""
	GeneratedAt              time.Time          "json:\"generated_at\""
	CollectionStatus         string             "json:\"collection_status\""
	RequestedIntervalSeconds float64            "json:\"requested_interval_seconds\""
	ElapsedSeconds           float64            "json:\"elapsed_seconds\""
	LogicalCPUCount          int                "json:\"logical_cpu_count\""
	FirstProcessCount        int                "json:\"first_process_count\""
	SecondProcessCount       int                "json:\"second_process_count\""
	FirstInspectedCount      int                "json:\"first_inspected_count\""
	SecondInspectedCount     int                "json:\"second_inspected_count\""
	StartedProcessCount      int                "json:\"started_process_count\""
	FinishedProcessCount     int                "json:\"finished_process_count\""
	PIDReuseCount            int                "json:\"pid_reuse_count\""
	ReturnedCount            int                "json:\"returned_count\""
	Limit                    int                "json:\"limit\""
	Truncated                bool               "json:\"truncated\""
	Processes                []ProcessActivity  "json:\"processes\""
	Warnings                 []Warning          "json:\"warnings\""
	MutationsApplied         bool               "json:\"mutations_applied\""
	PrivacyNotice            string             "json:\"privacy_notice\""
	ScopeNote                string             "json:\"scope_note\""
	GPUActivity              *GPUActivityReport "json:\"gpu_activity,omitempty\""
}

type ProcessActivity struct {
	PID                          int32    "json:\"pid\""
	Name                         string   "json:\"name\""
	IntervalState                string   "json:\"interval_state\""
	CPUPercentTotalCapacity      *float64 "json:\"cpu_percent_total_capacity,omitempty\""
	CPUUserDeltaSeconds          *float64 "json:\"cpu_user_delta_seconds,omitempty\""
	CPUSystemDeltaSeconds        *float64 "json:\"cpu_system_delta_seconds,omitempty\""
	RSSBytes                     *uint64  "json:\"rss_bytes,omitempty\""
	RSSDeltaBytes                *int64   "json:\"rss_delta_bytes,omitempty\""
	IOCounterScope               string   "json:\"io_counter_scope,omitempty\""
	ProcessIOReadBytesDelta      *uint64  "json:\"process_io_read_bytes_delta,omitempty\""
	ProcessIOWriteBytesDelta     *uint64  "json:\"process_io_write_bytes_delta,omitempty\""
	ProcessIOReadBytesPerSecond  *float64 "json:\"process_io_read_bytes_per_second,omitempty\""
	ProcessIOWriteBytesPerSecond *float64 "json:\"process_io_write_bytes_per_second,omitempty\""
	DiskIOReadBytesDelta         *uint64  "json:\"disk_io_read_bytes_delta,omitempty\""
	DiskIOWriteBytesDelta        *uint64  "json:\"disk_io_write_bytes_delta,omitempty\""
	DiskIOReadBytesPerSecond     *float64 "json:\"disk_io_read_bytes_per_second,omitempty\""
	DiskIOWriteBytesPerSecond    *float64 "json:\"disk_io_write_bytes_per_second,omitempty\""
}

type Warning struct {
	Code    string "json:\"code\""
	Count   int    "json:\"count\""
	Message string "json:\"message\""
}

type startTimeProvider interface {
	StartTime(context.Context) (time.Time, error)
}

type detailedSource interface {
	ProcessesWithStatus(context.Context) ([]processinventory.Process, bool, error)
}

type ioCountersProvider interface {
	IOCounters(context.Context) (processinventory.IOCounters, error)
}

type processSample struct {
	pid        int32
	name       string
	startedAt  time.Time
	rss        uint64
	hasRSS     bool
	user       float64
	system     float64
	hasCPU     bool
	ioCounters processinventory.IOCounters
	hasIO      bool
}

type snapshot struct {
	capturedAt  time.Time
	total       int
	inspected   int
	truncated   bool
	unavailable bool
	processes   map[int32]processSample
	warnings    map[string]int
	gpu         gpuCapture
}

type sampleResult struct {
	item     processSample
	included bool
	warnings []string
}

// Collect compares two bounded read-only snapshots. CPU percentages are
// normalized to total logical CPU capacity: one fully occupied core on an
// eight-logical-CPU machine is approximately 12.5%, not 100%.
func Collect(ctx context.Context, source processinventory.Source, interval time.Duration, logicalCPUs, limit int) Report {
	report := baseReport(interval, logicalCPUs, limit)
	if ctx == nil {
		ctx = context.Background()
	}
	if interval < MinInterval || interval > MaxInterval || interval%time.Second != 0 ||
		logicalCPUs < 1 || limit < processinventory.MinLimit || limit > processinventory.MaxLimit {
		report.Warnings = []Warning{warning("invalid_configuration", 1)}
		return report
	}
	if source == nil {
		report.Warnings = []Warning{warning("source_unavailable", 1)}
		return report
	}

	gpuSession := newGPUActivitySession()
	if gpuSession != nil {
		defer func() { _ = gpuSession.Close() }()
	}
	first := capture(ctx, source, gpuSession)
	report.FirstProcessCount, report.FirstInspectedCount = first.total, first.inspected
	if first.unavailable {
		report.Warnings = warnings(first.warnings)
		return report
	}

	timer := time.NewTimer(interval)
	select {
	case <-ctx.Done():
		timer.Stop()
		first.warnings["interrupted"]++
		report.CollectionStatus = CollectionPartial
		report.Warnings = warnings(first.warnings)
		return report
	case <-timer.C:
	}

	second := capture(ctx, source, gpuSession)
	report.SecondProcessCount, report.SecondInspectedCount = second.total, second.inspected
	if second.unavailable {
		merge(first.warnings, second.warnings)
		report.CollectionStatus = CollectionPartial
		report.Warnings = warnings(first.warnings)
		return report
	}
	return compare(first, second, interval, logicalCPUs, limit)
}

func baseReport(interval time.Duration, logicalCPUs, limit int) Report {
	return Report{
		SchemaVersion:            SchemaVersion,
		GeneratedAt:              time.Now().UTC(),
		CollectionStatus:         CollectionUnavailable,
		RequestedIntervalSeconds: interval.Seconds(),
		LogicalCPUCount:          logicalCPUs,
		Limit:                    limit,
		Processes:                []ProcessActivity{},
		Warnings:                 []Warning{},
		MutationsApplied:         false,
		PrivacyNotice:            "Se recopilan PID, nombre, RSS, tiempos acumulados de CPU y contadores agregados de bytes de E/S expuestos por el sistema. El tiempo de inicio solo se utiliza para correlación interna. No se recopilan nombres de archivos, rutas, argumentos, usuarios ni variables de entorno.",
		ScopeNote:                "Compara dos capturas locales de solo lectura. CPU se normaliza contra la capacidad lógica total. Las métricas de E/S conservan su alcance: proceso en Windows/Linux y disco en macOS; Linux puede informar ambos. Los procesos nuevos o finalizados no reciben tasas inferidas. No modifica ni finaliza procesos.",
	}
}

func capture(ctx context.Context, source processinventory.Source, gpuSession gpuActivitySession) snapshot {
	result := snapshot{
		capturedAt: time.Now().UTC(),
		processes:  map[int32]processSample{},
		warnings:   map[string]int{},
	}
	if ctx.Err() != nil {
		result.unavailable = true
		result.warnings["interrupted"]++
		return result
	}

	var processes []processinventory.Process
	var sourceTruncated bool
	var err error
	if detailed, ok := source.(detailedSource); ok {
		processes, sourceTruncated, err = detailed.ProcessesWithStatus(ctx)
	} else {
		processes, err = source.Processes(ctx)
	}
	if err != nil {
		result.unavailable = true
		result.warnings["enumeration_failed"]++
		return result
	}

	result.total = len(processes)
	result.truncated = sourceTruncated
	sort.Slice(processes, func(i, j int) bool { return processes[i].PID() < processes[j].PID() })
	if len(processes) > processinventory.MaxProcessesToInspect {
		processes = processes[:processinventory.MaxProcessesToInspect]
		result.truncated = true
	}
	if result.truncated {
		result.warnings["enumeration_limited"]++
	}

	outcomes := make([]sampleResult, len(processes))
	workerCount := maxConcurrentProcesses
	if len(processes) < workerCount {
		workerCount = len(processes)
	}
	jobs := make(chan int)
	var wait sync.WaitGroup
	for worker := 0; worker < workerCount; worker++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			for index := range jobs {
				outcomes[index] = captureOne(ctx, processes[index])
			}
		}()
	}

	dispatched := 0
dispatch:
	for index := range processes {
		select {
		case jobs <- index:
			dispatched++
		case <-ctx.Done():
			break dispatch
		}
	}
	close(jobs)
	wait.Wait()
	result.inspected = dispatched
	for _, outcome := range outcomes {
		for _, code := range outcome.warnings {
			result.warnings[code]++
		}
		if outcome.included {
			result.processes[outcome.item.pid] = outcome.item
		}
	}
	result.capturedAt = time.Now().UTC()
	if gpuSession != nil {
		result.gpu = gpuSession.Capture(ctx, source, result.processes)
	}
	if ctx.Err() != nil {
		result.warnings["interrupted"]++
	}
	return result
}

func captureOne(ctx context.Context, process processinventory.Process) sampleResult {
	outcome := sampleResult{}
	if ctx.Err() != nil {
		outcome.warnings = append(outcome.warnings, "interrupted")
		return outcome
	}
	identity, ok := process.(startTimeProvider)
	if !ok {
		outcome.warnings = append(outcome.warnings, "start_time_unavailable")
		return outcome
	}
	startedAt, err := identity.StartTime(ctx)
	if err != nil || startedAt.IsZero() {
		outcome.warnings = append(outcome.warnings, "start_time_unavailable")
		return outcome
	}

	item := processSample{pid: process.PID(), name: "desconocido", startedAt: startedAt.UTC()}
	if name, nameErr := process.Name(ctx); nameErr == nil {
		item.name = safeName(name)
		if item.name == "" {
			item.name = "desconocido"
			outcome.warnings = append(outcome.warnings, "name_unavailable")
		}
	} else {
		outcome.warnings = append(outcome.warnings, "name_unavailable")
	}

	if rss, _, memoryErr := process.Memory(ctx); memoryErr == nil {
		item.rss, item.hasRSS = rss, true
	} else {
		outcome.warnings = append(outcome.warnings, "memory_unavailable")
	}

	if user, system, cpuErr := process.CPUTimes(ctx); cpuErr == nil && validCounter(user) && validCounter(system) {
		item.user, item.system, item.hasCPU = user, system, true
	} else {
		outcome.warnings = append(outcome.warnings, "cpu_time_unavailable")
	}
	if ioSource, ok := process.(ioCountersProvider); ok {
		if counters, ioErr := ioSource.IOCounters(ctx); ioErr == nil && (counters.ProcessIOAvailable || counters.DiskIOAvailable) {
			item.ioCounters, item.hasIO = counters, true
		} else {
			outcome.warnings = append(outcome.warnings, "io_counters_unavailable")
		}
	} else {
		outcome.warnings = append(outcome.warnings, "io_counters_unsupported")
	}
	outcome.item, outcome.included = item, true
	return outcome
}

func compare(first, second snapshot, requested time.Duration, logicalCPUs, limit int) Report {
	report := baseReport(requested, logicalCPUs, limit)
	report.FirstProcessCount, report.SecondProcessCount = first.total, second.total
	report.FirstInspectedCount, report.SecondInspectedCount = first.inspected, second.inspected
	report.ElapsedSeconds = second.capturedAt.Sub(first.capturedAt).Seconds()

	combinedWarnings := map[string]int{}
	merge(combinedWarnings, first.warnings)
	merge(combinedWarnings, second.warnings)
	if report.ElapsedSeconds <= 0 || math.IsNaN(report.ElapsedSeconds) || math.IsInf(report.ElapsedSeconds, 0) {
		combinedWarnings["elapsed_invalid"]++
	}

	activities := make([]ProcessActivity, 0, len(first.processes)+len(second.processes))
	for pid, previous := range first.processes {
		current, exists := second.processes[pid]
		if !exists {
			activities = append(activities, ended(previous))
			report.FinishedProcessCount++
			continue
		}
		if !current.startedAt.Equal(previous.startedAt) {
			activities = append(activities, ended(previous), started(current))
			report.FinishedProcessCount++
			report.StartedProcessCount++
			report.PIDReuseCount++
			combinedWarnings["pid_reused"]++
			continue
		}
		activities = append(activities, stable(previous, current, report.ElapsedSeconds, logicalCPUs, combinedWarnings))
	}
	for pid, current := range second.processes {
		if _, existed := first.processes[pid]; !existed {
			activities = append(activities, started(current))
			report.StartedProcessCount++
		}
	}

	sort.Slice(activities, func(i, j int) bool {
		a, b := activities[i], activities[j]
		if a.CPUPercentTotalCapacity != nil || b.CPUPercentTotalCapacity != nil {
			if a.CPUPercentTotalCapacity == nil {
				return false
			}
			if b.CPUPercentTotalCapacity == nil {
				return true
			}
			if *a.CPUPercentTotalCapacity != *b.CPUPercentTotalCapacity {
				return *a.CPUPercentTotalCapacity > *b.CPUPercentTotalCapacity
			}
		}
		if rssValue(a) != rssValue(b) {
			return rssValue(a) > rssValue(b)
		}
		if a.PID != b.PID {
			return a.PID < b.PID
		}
		return a.IntervalState < b.IntervalState
	})

	report.Truncated = first.truncated || second.truncated
	if len(activities) > limit {
		activities = activities[:limit]
		report.Truncated = true
		combinedWarnings["rows_limited"]++
	}
	report.Processes = activities
	report.ReturnedCount = len(activities)
	report.GeneratedAt = second.capturedAt
	report.GPUActivity = compareGPUActivity(first.gpu, second.gpu, second.processes)
	report.Warnings = warnings(combinedWarnings)
	if len(report.Warnings) > 0 || report.Truncated {
		report.CollectionStatus = CollectionPartial
	} else {
		report.CollectionStatus = CollectionOK
	}
	return report
}

func stable(previous, current processSample, elapsed float64, logicalCPUs int, counts map[string]int) ProcessActivity {
	item := ProcessActivity{PID: current.pid, Name: current.name, IntervalState: StateObserved}
	if current.hasRSS {
		rss := current.rss
		item.RSSBytes = &rss
	}
	if previous.hasRSS && current.hasRSS {
		delta, ok := rssDelta(current.rss, previous.rss)
		if ok {
			item.RSSDeltaBytes = &delta
		} else {
			counts["rss_delta_invalid"]++
		}
	}
	applyIOCounterActivity(&item, previous, current, elapsed, counts)
	if !previous.hasCPU || !current.hasCPU {
		return item
	}

	userDelta, systemDelta := current.user-previous.user, current.system-previous.system
	if !validCounter(userDelta) || !validCounter(systemDelta) {
		counts["cpu_counter_reset"]++
		return item
	}
	totalDelta := userDelta + systemDelta
	if elapsed <= 0 || totalDelta > elapsed*float64(logicalCPUs)*1.005 {
		counts["cpu_delta_out_of_range"]++
		return item
	}
	percentage := totalDelta / elapsed / float64(logicalCPUs) * 100
	if math.IsNaN(percentage) || math.IsInf(percentage, 0) || percentage < 0 || percentage > 100.5 {
		counts["cpu_percentage_invalid"]++
		return item
	}
	item.CPUUserDeltaSeconds = &userDelta
	item.CPUSystemDeltaSeconds = &systemDelta
	item.CPUPercentTotalCapacity = &percentage
	return item
}

func applyIOCounterActivity(item *ProcessActivity, previous, current processSample, elapsed float64, counts map[string]int) {
	if !current.hasIO {
		return
	}
	if elapsed <= 0 || math.IsNaN(elapsed) || math.IsInf(elapsed, 0) {
		counts["io_elapsed_invalid"]++
		return
	}
	switch {
	case current.ioCounters.ProcessIOAvailable && current.ioCounters.DiskIOAvailable:
		item.IOCounterScope = "process_and_disk"
	case current.ioCounters.ProcessIOAvailable:
		item.IOCounterScope = "process_io"
	case current.ioCounters.DiskIOAvailable:
		item.IOCounterScope = "disk_io"
	}
	if !previous.hasIO {
		counts["io_baseline_unavailable"]++
		return
	}
	if previous.ioCounters.ProcessIOAvailable && current.ioCounters.ProcessIOAvailable {
		if applyCounterPair(
			previous.ioCounters.ProcessReadBytes, current.ioCounters.ProcessReadBytes,
			previous.ioCounters.ProcessWriteBytes, current.ioCounters.ProcessWriteBytes,
			elapsed,
			&item.ProcessIOReadBytesDelta, &item.ProcessIOWriteBytesDelta,
			&item.ProcessIOReadBytesPerSecond, &item.ProcessIOWriteBytesPerSecond,
		) {
			counts["process_io_counter_reset"]++
		}
	}
	if previous.ioCounters.DiskIOAvailable && current.ioCounters.DiskIOAvailable {
		if applyCounterPair(
			previous.ioCounters.DiskReadBytes, current.ioCounters.DiskReadBytes,
			previous.ioCounters.DiskWriteBytes, current.ioCounters.DiskWriteBytes,
			elapsed,
			&item.DiskIOReadBytesDelta, &item.DiskIOWriteBytesDelta,
			&item.DiskIOReadBytesPerSecond, &item.DiskIOWriteBytesPerSecond,
		) {
			counts["disk_io_counter_reset"]++
		}
	}
}

func applyCounterPair(
	previousRead, currentRead, previousWrite, currentWrite uint64,
	elapsed float64,
	readDeltaTarget, writeDeltaTarget **uint64,
	readRateTarget, writeRateTarget **float64,
) bool {
	readDelta, readOK := counterDelta(previousRead, currentRead)
	if readOK {
		*readDeltaTarget = &readDelta
		*readRateTarget = ratePerSecond(readDelta, elapsed)
	}
	writeDelta, writeOK := counterDelta(previousWrite, currentWrite)
	if writeOK {
		*writeDeltaTarget = &writeDelta
		*writeRateTarget = ratePerSecond(writeDelta, elapsed)
	}
	return !readOK || !writeOK
}

func counterDelta(previous, current uint64) (uint64, bool) {
	if current < previous {
		return 0, false
	}
	return current - previous, true
}

func ratePerSecond(delta uint64, elapsed float64) *float64 {
	if elapsed <= 0 || math.IsNaN(elapsed) || math.IsInf(elapsed, 0) {
		return nil
	}
	value := float64(delta) / elapsed
	if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
		return nil
	}
	return &value
}

func started(value processSample) ProcessActivity {
	item := ProcessActivity{PID: value.pid, Name: value.name, IntervalState: StateStarted}
	if value.hasRSS {
		rss := value.rss
		item.RSSBytes = &rss
	}
	return item
}

func ended(value processSample) ProcessActivity {
	item := ProcessActivity{PID: value.pid, Name: value.name, IntervalState: StateFinished}
	if value.hasRSS {
		rss := value.rss
		item.RSSBytes = &rss
	}
	return item
}

func rssDelta(current, previous uint64) (int64, bool) {
	const maximum = uint64(1<<63 - 1)
	if current >= previous {
		difference := current - previous
		if difference > maximum {
			return 0, false
		}
		return int64(difference), true
	}
	difference := previous - current
	if difference > maximum+1 {
		return 0, false
	}
	if difference == maximum+1 {
		return -int64(maximum) - 1, true
	}
	return -int64(difference), true
}

func rssValue(item ProcessActivity) uint64 {
	if item.RSSBytes == nil {
		return 0
	}
	return *item.RSSBytes
}

func safeName(value string) string {
	var builder strings.Builder
	count := 0
	for _, character := range value {
		if unicode.IsControl(character) || unicode.Is(unicode.Cf, character) {
			continue
		}
		if count >= 128 {
			break
		}
		builder.WriteRune(character)
		count++
	}
	return strings.TrimSpace(builder.String())
}

func validCounter(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) && value >= 0
}

func merge(target, source map[string]int) {
	for key, count := range source {
		target[key] += count
	}
}

func warning(code string, count int) Warning {
	messages := map[string]string{
		"invalid_configuration": "El intervalo, la cantidad de CPU o el límite están fuera del rango permitido.",
		"source_unavailable":    "No está disponible la fuente de inventario de procesos.",
	}
	return Warning{Code: code, Count: count, Message: messages[code]}
}

func warnings(counts map[string]int) []Warning {
	keys := make([]string, 0, len(counts))
	for key := range counts {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	messages := map[string]string{
		"interrupted":              "La captura o la espera entre muestras se interrumpió.",
		"enumeration_failed":       "No se pudo enumerar los procesos del sistema.",
		"enumeration_limited":      "La enumeración nativa alcanzó su límite de procesos.",
		"start_time_unavailable":   "No se pudo obtener la identidad temporal de algunos procesos; se omitieron del cálculo.",
		"name_unavailable":         "No se pudo obtener el nombre de algunos procesos.",
		"memory_unavailable":       "No se pudo obtener la memoria residente de algunos procesos.",
		"cpu_time_unavailable":     "No se pudieron obtener tiempos CPU de algunos procesos.",
		"elapsed_invalid":          "El tiempo real entre muestras no fue válido.",
		"pid_reused":               "Un PID cambió de identidad; se separó el proceso anterior del nuevo.",
		"cpu_counter_reset":        "Un contador CPU disminuyó; se dejó la tasa desconocida.",
		"cpu_delta_out_of_range":   "El delta CPU superó la capacidad lógica posible; se dejó la tasa desconocida.",
		"cpu_percentage_invalid":   "El porcentaje CPU no fue válido.",
		"rss_delta_invalid":        "La variación de RAM excedió el rango numérico permitido.",
		"io_counters_unavailable":  "El sistema no permitió consultar los contadores de E/S de algunos procesos.",
		"io_counters_unsupported":  "La fuente de procesos no ofrece contadores de E/S para algunos procesos.",
		"io_baseline_unavailable":  "No se obtuvo una primera muestra de E/S para algunos procesos; no se calculó su tasa.",
		"io_elapsed_invalid":       "El intervalo real no permitió calcular tasas de E/S.",
		"process_io_counter_reset": "Un contador de E/S del proceso disminuyó; se dejó la tasa desconocida.",
		"disk_io_counter_reset":    "Un contador de disco disminuyó; se dejó la tasa desconocida.",
		"rows_limited":             "Se alcanzó el límite de filas solicitado.",
	}
	result := make([]Warning, 0, len(keys))
	for _, key := range keys {
		message := messages[key]
		if message == "" {
			message = "Algunos datos de actividad de procesos no están disponibles."
		}
		result = append(result, Warning{Code: key, Count: counts[key], Message: message})
	}
	return result
}
