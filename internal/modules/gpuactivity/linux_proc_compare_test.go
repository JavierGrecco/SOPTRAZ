//go:build linux

package gpuactivity

import (
	"testing"
	"time"
)

func linuxProcCollectionFixture(status string, process LinuxProcessIdentity, pci string, clientID uint64, busy uint64) LinuxProcCollection {
	return LinuxProcCollection{
		CollectionStatus:   status,
		InspectedProcesses: 1,
		Observations: []LinuxFDObservation{{
			Process: process,
			Info: LinuxFDInfo{
				Driver: "i915",
				Identity: LinuxClientIdentity{
					PCIAddress: pci,
					ClientID:   clientID,
				},
				Engines: map[string]LinuxEngineUsage{
					"render": {BusyNanoseconds: busy, Capacity: 1},
				},
				clientIDPresent: true,
			},
		}},
	}
}

func TestCompareLinuxProcCollectionsProducesStableProcessActivity(t *testing.T) {
	process := LinuxProcessIdentity{PID: 100, StartTimeUnixNano: 1000}
	previous := linuxProcCollectionFixture(LinuxProcCollectionOK, process, "0000:03:00.0", 1, 100_000_000)
	current := linuxProcCollectionFixture(LinuxProcCollectionOK, process, "0000:03:00.0", 1, 350_000_000)
	result := CompareLinuxProcCollections(previous, current, time.Second)
	if result.CollectionStatus != LinuxProcessActivityOK || result.MatchedClients != 1 || len(result.ProcessActivity.Activities) != 1 {
		t.Fatalf("status/clients/activities = %q/%d/%#v warnings=%#v", result.CollectionStatus, result.MatchedClients, result.ProcessActivity.Activities, result.Warnings)
	}
	activity := result.ProcessActivity.Activities[0]
	if activity.Process != process || activity.BusyNanosecondsDelta != 250_000_000 || activity.UtilizationPercent != 25 {
		t.Fatalf("process activity = %#v", activity)
	}
}

func TestCompareLinuxProcCollectionsDoesNotInventRatesForNewOrDisappearedClients(t *testing.T) {
	process := LinuxProcessIdentity{PID: 100, StartTimeUnixNano: 1000}
	previous := linuxProcCollectionFixture(LinuxProcCollectionOK, process, "0000:03:00.0", 1, 100_000_000)
	current := linuxProcCollectionFixture(LinuxProcCollectionOK, process, "0000:03:00.0", 2, 400_000_000)
	result := CompareLinuxProcCollections(previous, current, time.Second)
	if result.CollectionStatus != LinuxProcessActivityUnavailable || len(result.ProcessActivity.Activities) != 0 ||
		!containsLinuxWarning(result.Warnings, "drm_client_disappeared") ||
		!containsLinuxWarning(result.Warnings, "drm_client_new") ||
		!containsLinuxWarning(result.Warnings, "no_comparable_drm_clients") {
		t.Fatalf("new/disappeared client got an inferred rate: %#v", result)
	}
}

func TestCompareLinuxProcCollectionsPropagatesPartialCoverageWithValidMetrics(t *testing.T) {
	process := LinuxProcessIdentity{PID: 100, StartTimeUnixNano: 1000}
	previous := linuxProcCollectionFixture(LinuxProcCollectionOK, process, "0000:03:00.0", 1, 100_000_000)
	current := linuxProcCollectionFixture(LinuxProcCollectionPartial, process, "0000:03:00.0", 1, 300_000_000)
	current.PermissionDenied = 2
	current.Truncated = true
	result := CompareLinuxProcCollections(previous, current, time.Second)
	if result.CollectionStatus != LinuxProcessActivityPartial || len(result.ProcessActivity.Activities) != 1 ||
		!containsLinuxWarning(result.Warnings, "procfs_permission_denied") ||
		!containsLinuxWarning(result.Warnings, "procfs_collection_truncated") {
		t.Fatalf("partial collection was presented as complete: %#v", result)
	}
}

func TestCompareLinuxProcCollectionsRejectsUnavailableAndInvalidIntervals(t *testing.T) {
	process := LinuxProcessIdentity{PID: 100, StartTimeUnixNano: 1000}
	previous := linuxProcCollectionFixture(LinuxProcCollectionUnavailable, process, "0000:03:00.0", 1, 100)
	current := linuxProcCollectionFixture(LinuxProcCollectionOK, process, "0000:03:00.0", 1, 200)
	unavailable := CompareLinuxProcCollections(previous, current, time.Second)
	if unavailable.CollectionStatus != LinuxProcessActivityUnavailable ||
		!containsLinuxWarning(unavailable.Warnings, "procfs_collection_unavailable") {
		t.Fatalf("unavailable collection accepted: %#v", unavailable)
	}
	invalid := CompareLinuxProcCollections(current, current, 0)
	if invalid.CollectionStatus != LinuxProcessActivityUnavailable || !containsLinuxWarning(invalid.Warnings, "invalid_interval") {
		t.Fatalf("invalid interval accepted: %#v", invalid)
	}
}

func TestCompareLinuxProcCollectionsDoesNotAttributeSharedClient(t *testing.T) {
	first := LinuxProcessIdentity{PID: 100, StartTimeUnixNano: 1000}
	second := LinuxProcessIdentity{PID: 200, StartTimeUnixNano: 2000}
	previous := linuxProcCollectionFixture(LinuxProcCollectionOK, first, "0000:03:00.0", 1, 100)
	current := linuxProcCollectionFixture(LinuxProcCollectionOK, first, "0000:03:00.0", 1, 200)
	current.Observations = append(current.Observations, LinuxFDObservation{
		Process: second,
		Info:    current.Observations[0].Info,
	})
	result := CompareLinuxProcCollections(previous, current, time.Second)
	if result.CollectionStatus != LinuxProcessActivityUnavailable || len(result.ProcessActivity.Activities) != 0 ||
		!containsLinuxWarning(result.Warnings, "shared_client_not_attributable") {
		t.Fatalf("shared client was attributed to one process: %#v", result)
	}
}

func TestCompareLinuxProcCollectionsReportsUnidentifiableOrMissingEngineData(t *testing.T) {
	process := LinuxProcessIdentity{PID: 100, StartTimeUnixNano: 1000}
	previous := linuxProcCollectionFixture(LinuxProcCollectionOK, process, "0000:03:00.0", 1, 100)
	current := linuxProcCollectionFixture(LinuxProcCollectionOK, process, "0000:03:00.0", 1, 200)
	current.Observations = append(current.Observations, LinuxFDObservation{
		Process: process,
		Info: LinuxFDInfo{
			Driver:  "i915",
			Engines: map[string]LinuxEngineUsage{},
		},
	})
	current.NoEngineMetricDescriptors = 1
	current.UnidentifiableDRMDescriptors = 1
	result := CompareLinuxProcCollections(previous, current, time.Second)
	if result.CollectionStatus != LinuxProcessActivityPartial || len(result.ProcessActivity.Activities) != 1 ||
		!containsLinuxWarning(result.Warnings, "drm_client_identity_missing") ||
		!containsLinuxWarning(result.Warnings, "drm_engine_metrics_missing") {
		t.Fatalf("optional missing fields disappeared from coverage report: %#v", result)
	}
}
