package gpuactivity

import (
	"math"
	"testing"
	"time"
)

func linuxActivityClient(process LinuxProcessIdentity, engines map[string]LinuxEngineUsage) LinuxClientAggregate {
	return LinuxClientAggregate{
		Identity:  LinuxClientIdentity{PCIAddress: "0000:03:00.0", ClientID: 42},
		Driver:    "i915",
		Engines:   engines,
		Processes: []LinuxProcessIdentity{process},
	}
}

func TestCompareLinuxClientActivityNormalizesByCapacity(t *testing.T) {
	process := LinuxProcessIdentity{PID: 123, StartTimeUnixNano: 456}
	previous := linuxActivityClient(process, map[string]LinuxEngineUsage{
		"render": {BusyNanoseconds: 2_000_000_000, Capacity: 2},
		"copy":   {BusyNanoseconds: 100_000_000, Capacity: 1},
	})
	current := linuxActivityClient(process, map[string]LinuxEngineUsage{
		"render": {BusyNanoseconds: 4_000_000_000, Capacity: 2},
		"copy":   {BusyNanoseconds: 350_000_000, Capacity: 1},
	})

	result := CompareLinuxClientActivity(previous, current, time.Second)
	if result.CollectionStatus != LinuxClientActivityOK {
		t.Fatalf("status = %q, warnings = %#v", result.CollectionStatus, result.Warnings)
	}
	if result.Process != process || len(result.Engines) != 2 {
		t.Fatalf("process/engine count = %#v / %d", result.Process, len(result.Engines))
	}
	if result.Engines[0].Engine != "copy" || result.Engines[0].BusyNanosecondsDelta != 250_000_000 ||
		math.Abs(result.Engines[0].UtilizationPercent-25) > 1e-9 {
		t.Fatalf("copy activity = %#v", result.Engines[0])
	}
	if result.Engines[1].Engine != "render" || result.Engines[1].BusyNanosecondsDelta != 2_000_000_000 ||
		math.Abs(result.Engines[1].UtilizationPercent-100) > 1e-9 {
		t.Fatalf("render activity = %#v", result.Engines[1])
	}
}

func TestCompareLinuxClientActivityAcceptsObservedZeroDelta(t *testing.T) {
	process := LinuxProcessIdentity{PID: 10, StartTimeUnixNano: 100}
	previous := linuxActivityClient(process, map[string]LinuxEngineUsage{
		"render": {BusyNanoseconds: 500, Capacity: 1},
	})
	current := linuxActivityClient(process, map[string]LinuxEngineUsage{
		"render": {BusyNanoseconds: 500, Capacity: 1},
	})
	result := CompareLinuxClientActivity(previous, current, time.Second)
	if result.CollectionStatus != LinuxClientActivityOK || len(result.Engines) != 1 ||
		result.Engines[0].BusyNanosecondsDelta != 0 || result.Engines[0].UtilizationPercent != 0 {
		t.Fatalf("equal monotonic counters should represent observed zero delta: %#v", result)
	}
}

func TestCompareLinuxClientActivityDoesNotTurnCounterRegressionIntoZero(t *testing.T) {
	process := LinuxProcessIdentity{PID: 10, StartTimeUnixNano: 100}
	previous := linuxActivityClient(process, map[string]LinuxEngineUsage{
		"render": {BusyNanoseconds: 1000, Capacity: 1},
	})
	current := linuxActivityClient(process, map[string]LinuxEngineUsage{
		"render": {BusyNanoseconds: 900, Capacity: 1},
	})
	result := CompareLinuxClientActivity(previous, current, time.Second)
	if result.CollectionStatus != LinuxClientActivityPartial || len(result.Engines) != 0 ||
		!containsLinuxWarning(result.Warnings, "engine_counter_regressed") {
		t.Fatalf("regressed counter was treated as valid activity: %#v", result)
	}
}

func TestCompareLinuxClientActivityRejectsSharedOrChangedProcess(t *testing.T) {
	process := LinuxProcessIdentity{PID: 10, StartTimeUnixNano: 100}
	previous := linuxActivityClient(process, map[string]LinuxEngineUsage{
		"render": {BusyNanoseconds: 100, Capacity: 1},
	})
	current := linuxActivityClient(process, map[string]LinuxEngineUsage{
		"render": {BusyNanoseconds: 200, Capacity: 1},
	})
	current.Shared = true
	shared := CompareLinuxClientActivity(previous, current, time.Second)
	if shared.CollectionStatus != LinuxClientActivityUnavailable || shared.Process.PID != 0 ||
		!containsLinuxWarning(shared.Warnings, "shared_client_not_attributable") {
		t.Fatalf("shared client was attributed: %#v", shared)
	}

	current.Shared = false
	current.Processes[0].StartTimeUnixNano++
	reused := CompareLinuxClientActivity(previous, current, time.Second)
	if reused.CollectionStatus != LinuxClientActivityUnavailable || reused.Process.PID != 0 ||
		!containsLinuxWarning(reused.Warnings, "process_identity_changed") {
		t.Fatalf("reused PID was attributed: %#v", reused)
	}
}

func TestCompareLinuxClientActivityKeepsUnaffectedEngines(t *testing.T) {
	process := LinuxProcessIdentity{PID: 10, StartTimeUnixNano: 100}
	previous := linuxActivityClient(process, map[string]LinuxEngineUsage{
		"render": {BusyNanoseconds: 100, Capacity: 1},
		"copy":   {BusyNanoseconds: 100, Capacity: 1},
	})
	current := linuxActivityClient(process, map[string]LinuxEngineUsage{
		"render": {BusyNanoseconds: 200, Capacity: 1},
	})
	result := CompareLinuxClientActivity(previous, current, time.Second)
	if result.CollectionStatus != LinuxClientActivityPartial || len(result.Engines) != 1 ||
		result.Engines[0].Engine != "render" ||
		!containsLinuxWarning(result.Warnings, "engine_counter_missing") {
		t.Fatalf("missing copy metric invalidated unrelated render metric: %#v", result)
	}
}

func TestCompareLinuxClientActivityRejectsCapacityAndImpossibleDelta(t *testing.T) {
	process := LinuxProcessIdentity{PID: 10, StartTimeUnixNano: 100}
	previous := linuxActivityClient(process, map[string]LinuxEngineUsage{
		"render": {BusyNanoseconds: 100, Capacity: 1},
	})
	current := linuxActivityClient(process, map[string]LinuxEngineUsage{
		"render": {BusyNanoseconds: 200, Capacity: 2},
	})
	capacity := CompareLinuxClientActivity(previous, current, time.Second)
	if capacity.CollectionStatus != LinuxClientActivityPartial || len(capacity.Engines) != 0 ||
		!containsLinuxWarning(capacity.Warnings, "engine_capacity_changed") {
		t.Fatalf("changed capacity was accepted: %#v", capacity)
	}

	current.Engines["render"] = LinuxEngineUsage{BusyNanoseconds: 1_000_000_101, Capacity: 1}
	impossible := CompareLinuxClientActivity(previous, current, time.Second)
	if impossible.CollectionStatus != LinuxClientActivityPartial || len(impossible.Engines) != 0 ||
		!containsLinuxWarning(impossible.Warnings, "engine_counter_exceeds_capacity") {
		t.Fatalf("over-capacity delta was accepted: %#v", impossible)
	}
}

func TestCompareLinuxClientActivityRejectsInvalidIntervalAndIdentity(t *testing.T) {
	process := LinuxProcessIdentity{PID: 10, StartTimeUnixNano: 100}
	previous := linuxActivityClient(process, map[string]LinuxEngineUsage{
		"render": {BusyNanoseconds: 100, Capacity: 1},
	})
	current := linuxActivityClient(process, map[string]LinuxEngineUsage{
		"render": {BusyNanoseconds: 200, Capacity: 1},
	})
	invalidInterval := CompareLinuxClientActivity(previous, current, 0)
	if invalidInterval.CollectionStatus != LinuxClientActivityUnavailable ||
		!containsLinuxWarning(invalidInterval.Warnings, "invalid_interval") {
		t.Fatalf("invalid interval accepted: %#v", invalidInterval)
	}

	current.Identity.ClientID++
	identityChanged := CompareLinuxClientActivity(previous, current, time.Second)
	if identityChanged.CollectionStatus != LinuxClientActivityUnavailable ||
		!containsLinuxWarning(identityChanged.Warnings, "client_identity_changed") {
		t.Fatalf("changed client identity accepted: %#v", identityChanged)
	}
}

func TestCompareLinuxClientActivityPropagatesAggregateWarnings(t *testing.T) {
	process := LinuxProcessIdentity{PID: 10, StartTimeUnixNano: 100}
	previous := linuxActivityClient(process, map[string]LinuxEngineUsage{
		"render": {BusyNanoseconds: 100, Capacity: 1},
	})
	current := linuxActivityClient(process, map[string]LinuxEngineUsage{
		"render": {BusyNanoseconds: 200, Capacity: 1},
	})
	current.Warnings = []string{"engine_capacity_conflict"}
	result := CompareLinuxClientActivity(previous, current, time.Second)
	if result.CollectionStatus != LinuxClientActivityPartial || len(result.Engines) != 1 ||
		!containsLinuxWarning(result.Warnings, "engine_capacity_conflict") {
		t.Fatalf("aggregate warning was lost: %#v", result)
	}
}
