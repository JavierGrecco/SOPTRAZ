package gpuactivity

import (
	"math"
	"sort"
	"time"
)

const (
	LinuxClientActivityOK          = "ok"
	LinuxClientActivityPartial     = "partial"
	LinuxClientActivityUnavailable = "unavailable"
)

// LinuxEngineActivity is the per-client busy-time change for one DRM engine.
// UtilizationPercent is normalized by the engine capacity reported by the driver.
type LinuxEngineActivity struct {
	Engine               string  `json:"engine"`
	BusyNanosecondsDelta uint64  `json:"busy_nanoseconds_delta"`
	Capacity             uint64  `json:"capacity"`
	UtilizationPercent   float64 `json:"utilization_percent"`
}

// LinuxClientActivity compares two observations of one DRM client. Process is
// populated only when the client is stably attributable to exactly one process.
type LinuxClientActivity struct {
	CollectionStatus string                `json:"collection_status"`
	Identity         LinuxClientIdentity   `json:"client_identity"`
	Driver           string                `json:"driver"`
	Process          LinuxProcessIdentity  `json:"process"`
	Engines          []LinuxEngineActivity `json:"engines"`
	Warnings         []string              `json:"warnings"`
}

// CompareLinuxClientActivity computes engine utilization for one DRM client.
// It deliberately does not roll multiple clients up into a process total: that
// requires device-aware aggregation so engines on different GPUs are not mixed.
func CompareLinuxClientActivity(previous, current LinuxClientAggregate, elapsed time.Duration) LinuxClientActivity {
	result := LinuxClientActivity{
		CollectionStatus: LinuxClientActivityUnavailable,
		Identity:         current.Identity,
		Driver:           current.Driver,
		Engines:          []LinuxEngineActivity{},
		Warnings:         []string{},
	}
	warningSet := map[string]struct{}{}
	addWarning := func(code string) {
		if code != "" {
			warningSet[code] = struct{}{}
		}
	}
	finish := func(status string) LinuxClientActivity {
		result.CollectionStatus = status
		for code := range warningSet {
			result.Warnings = append(result.Warnings, code)
		}
		sort.Strings(result.Warnings)
		return result
	}

	for _, code := range previous.Warnings {
		addWarning(code)
	}
	for _, code := range current.Warnings {
		addWarning(code)
	}
	if elapsed <= 0 {
		addWarning("invalid_interval")
		return finish(LinuxClientActivityUnavailable)
	}
	if previous.Identity != current.Identity {
		addWarning("client_identity_changed")
		return finish(LinuxClientActivityUnavailable)
	}
	if previous.Driver == "" || current.Driver == "" || previous.Driver != current.Driver {
		addWarning("driver_unavailable_or_changed")
		return finish(LinuxClientActivityUnavailable)
	}
	if previous.Shared || current.Shared {
		addWarning("shared_client_not_attributable")
		return finish(LinuxClientActivityUnavailable)
	}
	if len(previous.Processes) != 1 || len(current.Processes) != 1 {
		addWarning("process_identity_unavailable")
		return finish(LinuxClientActivityUnavailable)
	}
	if previous.Processes[0] != current.Processes[0] {
		addWarning("process_identity_changed")
		return finish(LinuxClientActivityUnavailable)
	}

	result.Process = current.Processes[0]
	engineNames := make(map[string]struct{}, len(previous.Engines)+len(current.Engines))
	for name := range previous.Engines {
		engineNames[name] = struct{}{}
	}
	for name := range current.Engines {
		engineNames[name] = struct{}{}
	}
	if len(engineNames) == 0 {
		addWarning("engine_metrics_unavailable")
		return finish(LinuxClientActivityUnavailable)
	}

	names := make([]string, 0, len(engineNames))
	for name := range engineNames {
		names = append(names, name)
	}
	sort.Strings(names)

	elapsedNanoseconds := float64(elapsed.Nanoseconds())
	for _, name := range names {
		first, firstOK := previous.Engines[name]
		second, secondOK := current.Engines[name]
		if !firstOK || !secondOK {
			addWarning("engine_counter_missing")
			continue
		}
		if first.Capacity == 0 || second.Capacity == 0 {
			addWarning("engine_capacity_invalid")
			continue
		}
		if first.Capacity != second.Capacity {
			addWarning("engine_capacity_changed")
			continue
		}

		effective, advanced := RetainLinuxMonotonicCounter(first.BusyNanoseconds, second.BusyNanoseconds)
		if !advanced {
			// A regressed value is not a zero-usage sample. Keep it unavailable
			// until a later observation catches up with the previous maximum.
			addWarning("engine_counter_regressed")
			continue
		}
		delta := effective - first.BusyNanoseconds
		utilization := float64(delta) / elapsedNanoseconds / float64(first.Capacity) * 100
		if math.IsNaN(utilization) || math.IsInf(utilization, 0) || utilization < 0 || utilization > 100 {
			addWarning("engine_counter_exceeds_capacity")
			continue
		}
		result.Engines = append(result.Engines, LinuxEngineActivity{
			Engine:               name,
			BusyNanosecondsDelta: delta,
			Capacity:             first.Capacity,
			UtilizationPercent:   utilization,
		})
	}

	if len(result.Engines) == 0 {
		return finish(LinuxClientActivityPartial)
	}
	if len(warningSet) > 0 {
		return finish(LinuxClientActivityPartial)
	}
	return finish(LinuxClientActivityOK)
}
