package fieldinventory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	gopsutilcpu "github.com/shirou/gopsutil/v4/cpu"
	gopsutilmem "github.com/shirou/gopsutil/v4/mem"
)

const (
	TelemetrySchemaV1 = "soptraz.telemetry.v1"

	TelemetryCollectionOK          = "ok"
	TelemetryCollectionPartial     = "partial"
	TelemetryCollectionUnavailable = "unavailable"

	TelemetryMetricAvailable   = "available"
	TelemetryMetricUnavailable = "unavailable"
	TelemetryMetricUnsupported = "unsupported"
)

const (
	telemetryScopeHost   = "host"
	telemetryMetricCount = 11
)

// TelemetrySnapshot is the versioned, privacy-minimized public export. It
// intentionally excludes host identity, network addresses, mount paths,
// process names/PIDs, raw event text and diagnostic findings.
type TelemetrySnapshot struct {
	SchemaVersion    string            `json:"schema_version"`
	GeneratedAt      time.Time         `json:"generated_at"`
	CollectionStatus string            `json:"collection_status"`
	Metrics          []TelemetryMetric `json:"metrics"`
	MutationsApplied bool              `json:"mutations_applied"`
	ScopeNote        string            `json:"scope_note"`
}

type TelemetryMetric struct {
	Name         string          `json:"name"`
	Value        json.RawMessage `json:"value"`
	Unit         string          `json:"unit"`
	Availability string          `json:"availability"`
	Scope        string          `json:"scope"`
	ObservedAt   time.Time       `json:"observed_at"`
}

type telemetryMetricDefinition struct {
	name string
	unit string
}

var telemetryMetricDefinitions = []telemetryMetricDefinition{
	{name: "system.cpu.logical_cores", unit: "cores"},
	{name: "system.cpu.physical_cores", unit: "cores"},
	{name: "system.memory.available_bytes", unit: "bytes"},
	{name: "system.memory.total_bytes", unit: "bytes"},
	{name: "system.memory.used_bytes", unit: "bytes"},
	{name: "system.memory.used_percent", unit: "percent"},
	{name: "system.process.count", unit: "count"},
	{name: "system.swap.total_bytes", unit: "bytes"},
	{name: "system.swap.used_bytes", unit: "bytes"},
	{name: "system.swap.used_percent", unit: "percent"},
	{name: "system.uptime_seconds", unit: "seconds"},
}

// CollectTelemetry reads only CPU topology, memory counters and bounded Linux
// uptime/process-count metadata. It does not enumerate disks or network
// interfaces, read addresses, inspect individual processes, start subprocesses,
// open network connections or mutate host settings. A metric that cannot be
// collected is retained with a null value and an explicit availability state.
func CollectTelemetry(ctx context.Context) TelemetrySnapshot {
	if ctx == nil {
		ctx = context.Background()
	}

	generatedAt := time.Now().UTC()
	snapshot := TelemetrySnapshot{
		SchemaVersion:    TelemetrySchemaV1,
		GeneratedAt:      generatedAt,
		CollectionStatus: TelemetryCollectionUnavailable,
		Metrics:          make([]TelemetryMetric, 0, telemetryMetricCount),
		MutationsApplied: false,
		ScopeNote:        "Snapshot local de solo lectura. No incluye identidad del host, direcciones de red, puntos de montaje, nombres/PID de procesos, eventos ni hallazgos de diagnóstico. Los valores no disponibles se conservan como null con disponibilidad explícita.",
	}

	add := func(name, unit, availability string, value any) {
		raw := json.RawMessage("null")
		if availability == TelemetryMetricAvailable {
			encoded, err := json.Marshal(value)
			if err != nil {
				availability = TelemetryMetricUnavailable
			} else {
				raw = encoded
			}
		}
		snapshot.Metrics = append(snapshot.Metrics, TelemetryMetric{
			Name:         name,
			Value:        raw,
			Unit:         unit,
			Availability: availability,
			Scope:        telemetryScopeHost,
			ObservedAt:   generatedAt,
		})
	}

	physicalCores, physicalErr := gopsutilcpu.CountsWithContext(ctx, false)
	if physicalErr == nil && physicalCores > 0 {
		add("system.cpu.physical_cores", "cores", TelemetryMetricAvailable, physicalCores)
	} else {
		add("system.cpu.physical_cores", "cores", TelemetryMetricUnavailable, nil)
	}
	logicalCores, logicalErr := gopsutilcpu.CountsWithContext(ctx, true)
	if logicalErr == nil && logicalCores > 0 {
		add("system.cpu.logical_cores", "cores", TelemetryMetricAvailable, logicalCores)
	} else {
		add("system.cpu.logical_cores", "cores", TelemetryMetricUnavailable, nil)
	}

	virtualMemory, memoryErr := gopsutilmem.VirtualMemoryWithContext(ctx)
	if memoryErr == nil && virtualMemory != nil {
		add("system.memory.available_bytes", "bytes", TelemetryMetricAvailable, virtualMemory.Available)
		add("system.memory.total_bytes", "bytes", TelemetryMetricAvailable, virtualMemory.Total)
		add("system.memory.used_bytes", "bytes", TelemetryMetricAvailable, virtualMemory.Used)
		if telemetryPercentAvailable(virtualMemory.Total, virtualMemory.UsedPercent) {
			add("system.memory.used_percent", "percent", TelemetryMetricAvailable, virtualMemory.UsedPercent)
		} else {
			add("system.memory.used_percent", "percent", TelemetryMetricUnavailable, nil)
		}
	} else {
		add("system.memory.available_bytes", "bytes", TelemetryMetricUnavailable, nil)
		add("system.memory.total_bytes", "bytes", TelemetryMetricUnavailable, nil)
		add("system.memory.used_bytes", "bytes", TelemetryMetricUnavailable, nil)
		add("system.memory.used_percent", "percent", TelemetryMetricUnavailable, nil)
	}

	if ctx.Err() == nil {
		swapMemory, swapErr := gopsutilmem.SwapMemoryWithContext(ctx)
		if swapErr == nil && swapMemory != nil {
			add("system.swap.total_bytes", "bytes", TelemetryMetricAvailable, swapMemory.Total)
			add("system.swap.used_bytes", "bytes", TelemetryMetricAvailable, swapMemory.Used)
			if telemetryPercentAvailable(swapMemory.Total, swapMemory.UsedPercent) {
				add("system.swap.used_percent", "percent", TelemetryMetricAvailable, swapMemory.UsedPercent)
			} else {
				add("system.swap.used_percent", "percent", TelemetryMetricUnavailable, nil)
			}
		} else {
			add("system.swap.total_bytes", "bytes", TelemetryMetricUnavailable, nil)
			add("system.swap.used_bytes", "bytes", TelemetryMetricUnavailable, nil)
			add("system.swap.used_percent", "percent", TelemetryMetricUnavailable, nil)
		}
	} else {
		add("system.swap.total_bytes", "bytes", TelemetryMetricUnavailable, nil)
		add("system.swap.used_bytes", "bytes", TelemetryMetricUnavailable, nil)
		add("system.swap.used_percent", "percent", TelemetryMetricUnavailable, nil)
	}

	if runtime.GOOS == "linux" {
		uptime, uptimeErr := readLinuxUptimeSeconds()
		if uptimeErr == nil {
			add("system.uptime_seconds", "seconds", TelemetryMetricAvailable, uptime)
		} else {
			add("system.uptime_seconds", "seconds", TelemetryMetricUnavailable, nil)
		}
		processCount, processErr := countLinuxProcesses()
		if processErr == nil {
			add("system.process.count", "count", TelemetryMetricAvailable, processCount)
		} else {
			add("system.process.count", "count", TelemetryMetricUnavailable, nil)
		}
	} else {
		add("system.uptime_seconds", "seconds", TelemetryMetricUnsupported, nil)
		add("system.process.count", "count", TelemetryMetricUnsupported, nil)
	}

	sort.Slice(snapshot.Metrics, func(i, j int) bool {
		return snapshot.Metrics[i].Name < snapshot.Metrics[j].Name
	})
	availableCount := 0
	for _, metric := range snapshot.Metrics {
		if metric.Availability == TelemetryMetricAvailable {
			availableCount++
		}
	}
	switch {
	case availableCount == 0:
		snapshot.CollectionStatus = TelemetryCollectionUnavailable
	case availableCount == len(snapshot.Metrics):
		snapshot.CollectionStatus = TelemetryCollectionOK
	default:
		snapshot.CollectionStatus = TelemetryCollectionPartial
	}

	return snapshot
}

// Validate enforces the public v1 shape before a CLI consumer emits a record.
func (snapshot TelemetrySnapshot) Validate() error {
	if snapshot.SchemaVersion != TelemetrySchemaV1 {
		return fmt.Errorf("unsupported telemetry schema_version %q", snapshot.SchemaVersion)
	}
	if snapshot.GeneratedAt.IsZero() || !telemetryTimestampIsUTC(snapshot.GeneratedAt) {
		return errors.New("telemetry generated_at must be a valid UTC timestamp")
	}
	if snapshot.Metrics == nil || len(snapshot.Metrics) != len(telemetryMetricDefinitions) {
		return fmt.Errorf("telemetry metrics must contain exactly %d entries", len(telemetryMetricDefinitions))
	}
	if snapshot.MutationsApplied {
		return errors.New("telemetry export must remain read-only")
	}
	if strings.TrimSpace(snapshot.ScopeNote) == "" || len(snapshot.ScopeNote) > 1024 {
		return errors.New("telemetry scope_note is required and must not exceed 1024 bytes")
	}

	availableCount := 0
	for index, definition := range telemetryMetricDefinitions {
		metric := snapshot.Metrics[index]
		if metric.Name != definition.name {
			return fmt.Errorf("metrics[%d].name = %q, want %q in sorted contract order", index, metric.Name, definition.name)
		}
		if metric.Unit != definition.unit {
			return fmt.Errorf("metrics[%d].unit = %q, want %q", index, metric.Unit, definition.unit)
		}
		if metric.Scope != telemetryScopeHost {
			return fmt.Errorf("metrics[%d].scope must be %q", index, telemetryScopeHost)
		}
		if metric.ObservedAt.IsZero() || !telemetryTimestampIsUTC(metric.ObservedAt) || metric.ObservedAt.After(snapshot.GeneratedAt) {
			return fmt.Errorf("metrics[%d].observed_at must be UTC and no later than generated_at", index)
		}
		if !json.Valid(metric.Value) {
			return fmt.Errorf("metrics[%d].value must be a JSON scalar", index)
		}
		var decoded any
		if err := json.Unmarshal(metric.Value, &decoded); err != nil {
			return fmt.Errorf("metrics[%d].value is invalid JSON: %w", index, err)
		}
		switch decoded.(type) {
		case nil, bool, float64, string:
		default:
			return fmt.Errorf("metrics[%d].value must be a JSON scalar", index)
		}
		switch metric.Availability {
		case TelemetryMetricAvailable:
			if decoded == nil {
				return fmt.Errorf("metrics[%d].value must not be null when available", index)
			}
			if err := validateTelemetryNumericValue(metric.Name, metric.Value); err != nil {
				return fmt.Errorf("metrics[%d]: %w", index, err)
			}
			availableCount++
		case TelemetryMetricUnavailable, TelemetryMetricUnsupported:
			if decoded != nil {
				return fmt.Errorf("metrics[%d].value must be null when unavailable or unsupported", index)
			}
		default:
			return fmt.Errorf("metrics[%d].availability %q is unsupported", index, metric.Availability)
		}
	}
	wantStatus := TelemetryCollectionPartial
	switch {
	case availableCount == 0:
		wantStatus = TelemetryCollectionUnavailable
	case availableCount == len(snapshot.Metrics):
		wantStatus = TelemetryCollectionOK
	}
	if snapshot.CollectionStatus != wantStatus {
		return fmt.Errorf("collection_status = %q, want %q", snapshot.CollectionStatus, wantStatus)
	}
	return nil
}

func telemetryPercentAvailable(totalBytes uint64, percent float64) bool {
	return totalBytes > 0 && !math.IsNaN(percent) && !math.IsInf(percent, 0) && percent >= 0 && percent <= 100
}

func telemetryTimestampIsUTC(value time.Time) bool {
	_, offset := value.Zone()
	return offset == 0
}

func validateTelemetryNumericValue(metricName string, raw json.RawMessage) error {
	value := strings.TrimSpace(string(raw))
	switch metricName {
	case "system.memory.used_percent", "system.swap.used_percent":
		parsed, err := strconv.ParseFloat(value, 64)
		if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) || parsed < 0 || parsed > 100 {
			return fmt.Errorf("telemetry metric %q must be a finite number between 0 and 100", metricName)
		}
	default:
		if _, err := strconv.ParseUint(value, 10, 64); err != nil {
			return fmt.Errorf("telemetry metric %q must be a non-negative integer", metricName)
		}
	}
	return nil
}

func readLinuxUptimeSeconds() (uint64, error) {
	contents, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0, fmt.Errorf("read Linux uptime: %w", err)
	}
	fields := strings.Fields(string(contents))
	if len(fields) == 0 {
		return 0, errors.New("Linux uptime is empty")
	}
	seconds, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || seconds < 0 || math.IsNaN(seconds) || math.IsInf(seconds, 0) {
		return 0, errors.New("Linux uptime is invalid")
	}
	return uint64(seconds), nil
}

func countLinuxProcesses() (uint64, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return 0, fmt.Errorf("read Linux process table: %w", err)
	}
	var count uint64
	for _, entry := range entries {
		if _, err := strconv.ParseUint(entry.Name(), 10, 32); err == nil {
			count++
		}
	}
	return count, nil
}
