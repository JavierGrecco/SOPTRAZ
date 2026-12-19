package gpuactivity

import (
	"math"
	"testing"
	"time"
)

func linuxClientActivityFixture(process LinuxProcessIdentity, pci string, clientID uint64, status string, engines ...LinuxEngineActivity) LinuxClientActivity {
	return LinuxClientActivity{
		CollectionStatus: status,
		Identity:         LinuxClientIdentity{PCIAddress: pci, ClientID: clientID},
		Driver:           "i915",
		Process:          process,
		Engines:          engines,
		Warnings:         []string{},
	}
}

func TestAggregateLinuxProcessActivitySumsDistinctClientsOnOneDevice(t *testing.T) {
	process := LinuxProcessIdentity{PID: 100, StartTimeUnixNano: 1000}
	result := AggregateLinuxProcessActivity([]LinuxClientActivity{
		linuxClientActivityFixture(process, "0000:03:00.0", 1, LinuxClientActivityOK,
			LinuxEngineActivity{Engine: "render", BusyNanosecondsDelta: 200_000_000, Capacity: 2}),
		linuxClientActivityFixture(process, "0000:03:00.0", 2, LinuxClientActivityOK,
			LinuxEngineActivity{Engine: "render", BusyNanosecondsDelta: 300_000_000, Capacity: 2}),
	}, time.Second)
	if result.CollectionStatus != LinuxProcessActivityOK || len(result.Activities) != 1 {
		t.Fatalf("status/activities = %q / %#v; warnings=%#v", result.CollectionStatus, result.Activities, result.Warnings)
	}
	activity := result.Activities[0]
	if activity.Process != process || activity.PCIAddress != "0000:03:00.0" || activity.ClientScoped ||
		activity.ClientCount != 2 || activity.ClientID != 0 || activity.BusyNanosecondsDelta != 500_000_000 ||
		math.Abs(activity.UtilizationPercent-25) > 1e-9 {
		t.Fatalf("process activity = %#v", activity)
	}
}

func TestAggregateLinuxProcessActivityKeepsGPUsSeparate(t *testing.T) {
	process := LinuxProcessIdentity{PID: 100, StartTimeUnixNano: 1000}
	result := AggregateLinuxProcessActivity([]LinuxClientActivity{
		linuxClientActivityFixture(process, "0000:03:00.0", 1, LinuxClientActivityOK,
			LinuxEngineActivity{Engine: "render", BusyNanosecondsDelta: 100_000_000, Capacity: 1}),
		linuxClientActivityFixture(process, "0000:04:00.0", 2, LinuxClientActivityOK,
			LinuxEngineActivity{Engine: "render", BusyNanosecondsDelta: 200_000_000, Capacity: 1}),
	}, time.Second)
	if result.CollectionStatus != LinuxProcessActivityOK || len(result.Activities) != 2 {
		t.Fatalf("different GPUs were combined: %#v", result)
	}
	if result.Activities[0].PCIAddress == result.Activities[1].PCIAddress {
		t.Fatalf("device identities were lost: %#v", result.Activities)
	}
}

func TestAggregateLinuxProcessActivityKeepsClientsSeparateWithoutDeviceIdentity(t *testing.T) {
	process := LinuxProcessIdentity{PID: 100, StartTimeUnixNano: 1000}
	result := AggregateLinuxProcessActivity([]LinuxClientActivity{
		linuxClientActivityFixture(process, "", 7, LinuxClientActivityOK,
			LinuxEngineActivity{Engine: "render", BusyNanosecondsDelta: 100_000_000, Capacity: 1}),
		linuxClientActivityFixture(process, "", 8, LinuxClientActivityOK,
			LinuxEngineActivity{Engine: "render", BusyNanosecondsDelta: 200_000_000, Capacity: 1}),
	}, time.Second)
	if result.CollectionStatus != LinuxProcessActivityPartial || len(result.Activities) != 2 ||
		!containsLinuxWarning(result.Warnings, "device_identity_missing_client_scope") {
		t.Fatalf("clients without device identity were combined: %#v", result)
	}
	for _, activity := range result.Activities {
		if !activity.ClientScoped || activity.ClientCount != 1 || activity.PCIAddress != "" {
			t.Fatalf("missing device identity was concealed: %#v", activity)
		}
	}
}

func TestAggregateLinuxProcessActivityRejectsCapacityConflictPerEngine(t *testing.T) {
	process := LinuxProcessIdentity{PID: 100, StartTimeUnixNano: 1000}
	result := AggregateLinuxProcessActivity([]LinuxClientActivity{
		linuxClientActivityFixture(process, "0000:03:00.0", 1, LinuxClientActivityOK,
			LinuxEngineActivity{Engine: "render", BusyNanosecondsDelta: 100_000_000, Capacity: 2},
			LinuxEngineActivity{Engine: "copy", BusyNanosecondsDelta: 50_000_000, Capacity: 1}),
		linuxClientActivityFixture(process, "0000:03:00.0", 2, LinuxClientActivityOK,
			LinuxEngineActivity{Engine: "render", BusyNanosecondsDelta: 100_000_000, Capacity: 3},
			LinuxEngineActivity{Engine: "copy", BusyNanosecondsDelta: 50_000_000, Capacity: 1}),
	}, time.Second)
	if result.CollectionStatus != LinuxProcessActivityPartial || len(result.Activities) != 1 ||
		result.Activities[0].Engine != "copy" ||
		!containsLinuxWarning(result.Warnings, "process_engine_capacity_conflict") {
		t.Fatalf("capacity conflict was not isolated to render: %#v", result)
	}
}

func TestAggregateLinuxProcessActivityDiscardsDuplicateClientResults(t *testing.T) {
	process := LinuxProcessIdentity{PID: 100, StartTimeUnixNano: 1000}
	client := linuxClientActivityFixture(process, "0000:03:00.0", 1, LinuxClientActivityOK,
		LinuxEngineActivity{Engine: "render", BusyNanosecondsDelta: 100_000_000, Capacity: 1})
	result := AggregateLinuxProcessActivity([]LinuxClientActivity{client, client}, time.Second)
	if result.CollectionStatus != LinuxProcessActivityPartial || len(result.Activities) != 0 ||
		!containsLinuxWarning(result.Warnings, "duplicate_client_result_discarded") {
		t.Fatalf("duplicate client was counted twice: %#v", result)
	}
}

func TestAggregateLinuxProcessActivitySeparatesProcessInstances(t *testing.T) {
	first := LinuxProcessIdentity{PID: 100, StartTimeUnixNano: 1000}
	second := LinuxProcessIdentity{PID: 100, StartTimeUnixNano: 2000}
	result := AggregateLinuxProcessActivity([]LinuxClientActivity{
		linuxClientActivityFixture(first, "0000:03:00.0", 1, LinuxClientActivityOK,
			LinuxEngineActivity{Engine: "render", BusyNanosecondsDelta: 100_000_000, Capacity: 1}),
		linuxClientActivityFixture(second, "0000:03:00.0", 2, LinuxClientActivityOK,
			LinuxEngineActivity{Engine: "render", BusyNanosecondsDelta: 200_000_000, Capacity: 1}),
	}, time.Second)
	if result.CollectionStatus != LinuxProcessActivityOK || len(result.Activities) != 2 ||
		result.Activities[0].Process.StartTimeUnixNano == result.Activities[1].Process.StartTimeUnixNano {
		t.Fatalf("reused PID instances were merged: %#v", result.Activities)
	}
}

func TestAggregateLinuxProcessActivityRejectsOverCapacityTotal(t *testing.T) {
	process := LinuxProcessIdentity{PID: 100, StartTimeUnixNano: 1000}
	result := AggregateLinuxProcessActivity([]LinuxClientActivity{
		linuxClientActivityFixture(process, "0000:03:00.0", 1, LinuxClientActivityOK,
			LinuxEngineActivity{Engine: "render", BusyNanosecondsDelta: 700_000_000, Capacity: 1}),
		linuxClientActivityFixture(process, "0000:03:00.0", 2, LinuxClientActivityOK,
			LinuxEngineActivity{Engine: "render", BusyNanosecondsDelta: 400_000_000, Capacity: 1}),
	}, time.Second)
	if result.CollectionStatus != LinuxProcessActivityPartial || len(result.Activities) != 0 ||
		!containsLinuxWarning(result.Warnings, "process_engine_counter_exceeds_capacity") {
		t.Fatalf("over-capacity aggregate was accepted: %#v", result)
	}
}

func TestAggregateLinuxProcessActivityKeepsPartialClientWarning(t *testing.T) {
	process := LinuxProcessIdentity{PID: 100, StartTimeUnixNano: 1000}
	client := linuxClientActivityFixture(process, "0000:03:00.0", 1, LinuxClientActivityPartial,
		LinuxEngineActivity{Engine: "render", BusyNanosecondsDelta: 100_000_000, Capacity: 1})
	client.Warnings = []string{"engine_counter_missing"}
	result := AggregateLinuxProcessActivity([]LinuxClientActivity{client}, time.Second)
	if result.CollectionStatus != LinuxProcessActivityPartial || len(result.Activities) != 1 ||
		!containsLinuxWarning(result.Warnings, "engine_counter_missing") ||
		!containsLinuxWarning(result.Warnings, "client_activity_partial") {
		t.Fatalf("partial source warning was lost: %#v", result)
	}
}

func TestAggregateLinuxProcessActivityRejectsDriverConflict(t *testing.T) {
	process := LinuxProcessIdentity{PID: 100, StartTimeUnixNano: 1000}
	first := linuxClientActivityFixture(process, "0000:03:00.0", 1, LinuxClientActivityOK,
		LinuxEngineActivity{Engine: "render", BusyNanosecondsDelta: 100_000_000, Capacity: 1})
	second := linuxClientActivityFixture(process, "0000:03:00.0", 2, LinuxClientActivityOK,
		LinuxEngineActivity{Engine: "render", BusyNanosecondsDelta: 100_000_000, Capacity: 1})
	second.Driver = "amdgpu"
	result := AggregateLinuxProcessActivity([]LinuxClientActivity{first, second}, time.Second)
	if result.CollectionStatus != LinuxProcessActivityPartial || len(result.Activities) != 0 ||
		!containsLinuxWarning(result.Warnings, "process_engine_driver_conflict") {
		t.Fatalf("conflicting drivers were combined: %#v", result)
	}
}
