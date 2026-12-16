package gpuactivity

import (
	"math"
	"testing"
	"time"
)

func TestNormalizeWindowsGPUCounterSampleFiltersAndSortsTargets(t *testing.T) {
	raw := []windowsGPUCounterRawValue{
		{InstanceName: "pid_1234_luid_0x00000000_0x0000D3A0_phys_0_eng_1_engtype_Copy", CounterStatus: windowsPDHCStatusValidData, UtilizationPercent: 12.5},
		{InstanceName: "pid_99_luid_0x00000000_0x00000001_phys_0_eng_0_engtype_3D", CounterStatus: windowsPDHCStatusValidData, UtilizationPercent: 88},
		{InstanceName: "pid_1234_luid_0x00000000_0x0000D3A0_phys_0_eng_0_engtype_3D", CounterStatus: windowsPDHCStatusNewData, UtilizationPercent: 45},
	}
	result := normalizeWindowsGPUCounterSample(raw, 3, []int32{1234}, time.Now(), 2*time.Second, false, nil)
	if result.CollectionStatus != WindowsGPUCounterCollectionOK || result.EnumeratedInstances != 3 ||
		result.ReturnedInstances != 2 || len(result.Activities) != 2 || len(result.Warnings) != 0 {
		t.Fatalf("normalized sample = %#v", result)
	}
	if result.Activities[0].Instance.EngineType != "3D" || result.Activities[1].Instance.EngineType != "Copy" {
		t.Fatalf("activities not sorted by engine identity: %#v", result.Activities)
	}
	if result.Activities[0].UtilizationPercent != 45 || result.Activities[1].UtilizationPercent != 12.5 {
		t.Fatalf("utilization values = %#v", result.Activities)
	}
}

func TestNormalizeWindowsGPUCounterSampleDoesNotInventZero(t *testing.T) {
	raw := []windowsGPUCounterRawValue{{
		InstanceName:  "pid_123_luid_0x00000000_0x00000001_phys_0_eng_0_engtype_3D",
		CounterStatus: windowsPDHCStatusValidData, UtilizationPercent: 0,
	}}
	observed := normalizeWindowsGPUCounterSample(raw, 1, []int32{123}, time.Now(), time.Second, false, nil)
	if observed.CollectionStatus != WindowsGPUCounterCollectionOK || len(observed.Activities) != 1 ||
		observed.Activities[0].UtilizationPercent != 0 {
		t.Fatalf("observed zero sample lost: %#v", observed)
	}
	missing := normalizeWindowsGPUCounterSample(nil, 0, []int32{123}, time.Now(), time.Second, false, nil)
	if missing.CollectionStatus != WindowsGPUCounterCollectionUnavailable || len(missing.Activities) != 0 ||
		!containsWindowsGPUWarning(missing.Warnings, "no_matching_gpu_engine_instances") {
		t.Fatalf("missing telemetry was not marked unavailable: %#v", missing)
	}
}

func TestNormalizeWindowsGPUCounterSampleRejectsInvalidCounterValues(t *testing.T) {
	raw := []windowsGPUCounterRawValue{
		{InstanceName:  "pid_123_luid_0x00000000_0x00000001_phys_0_eng_0_engtype_3D", CounterStatus: 7, UtilizationPercent: 20},
		{InstanceName: "pid_123_luid_0x00000000_0x00000001_phys_0_eng_1_engtype_Copy", CounterStatus: windowsPDHCStatusValidData, UtilizationPercent: 101},
		{InstanceName: "pid_123_luid_0x00000000_0x00000001_phys_0_eng_2_engtype_VideoDecode", CounterStatus: windowsPDHCStatusValidData, UtilizationPercent: math.NaN()},
		{InstanceName: "not-a-pdh-instance", CounterStatus: windowsPDHCStatusValidData, UtilizationPercent: 20},
	}
	result := normalizeWindowsGPUCounterSample(raw, 4, []int32{123}, time.Now(), time.Second, false, nil)
	for _, code := range []string{"gpu_counter_value_unavailable", "gpu_counter_value_out_of_range", "gpu_instance_name_malformed"} {
		if !containsWindowsGPUWarning(result.Warnings, code) {
			t.Errorf("missing warning %q in %#v", code, result.Warnings)
		}
	}
	if result.CollectionStatus != WindowsGPUCounterCollectionUnavailable || len(result.Activities) != 0 {
		t.Fatalf("invalid counter values leaked into report: %#v", result)
	}
}

func TestNormalizeWindowsGPUCounterSampleDeduplicatesCaseInsensitiveNames(t *testing.T) {
	raw := []windowsGPUCounterRawValue{
		{InstanceName:  "pid_123_luid_0x00000000_0x00000001_phys_0_eng_0_engtype_3D", CounterStatus: windowsPDHCStatusValidData, UtilizationPercent: 25},
		{InstanceName: "PID_123_LUID_0X00000000_0X00000001_PHYS_0_ENG_0_ENGTYPE_3D", CounterStatus: windowsPDHCStatusValidData, UtilizationPercent: 35},
	}
	result := normalizeWindowsGPUCounterSample(raw, 2, []int32{123}, time.Now(), time.Second, false, nil)
	if result.CollectionStatus != WindowsGPUCounterCollectionPartial || result.ReturnedInstances != 1 ||
		!containsWindowsGPUWarning(result.Warnings, "gpu_counter_instance_duplicate") {
		t.Fatalf("duplicate instance was not safely discarded: %#v", result)
	}
}

func TestNormalizeWindowsGPUCounterSamplePreservesPartialCoverage(t *testing.T) {
	raw := []windowsGPUCounterRawValue{{
		InstanceName:  "pid_123_luid_0x00000000_0x00000001_phys_0_eng_0_engtype_3D",
		CounterStatus: windowsPDHCStatusValidData, UtilizationPercent: 25,
	}}
	result := normalizeWindowsGPUCounterSample(raw, 1, []int32{123}, time.Now(), time.Second, true, []string{"pdh_array_truncated"})
	if result.CollectionStatus != WindowsGPUCounterCollectionPartial || result.ReturnedInstances != 1 ||
		!result.Truncated || !containsWindowsGPUWarning(result.Warnings, "pdh_array_truncated") {
		t.Fatalf("partial source was presented as complete: %#v", result)
	}
}

func TestNormalizeWindowsGPUCounterSampleRejectsInvalidTargetsAndIntervals(t *testing.T) {
	raw := []windowsGPUCounterRawValue{{
		InstanceName:  "pid_123_luid_0x00000000_0x00000001_phys_0_eng_0_engtype_3D",
		CounterStatus: windowsPDHCStatusValidData, UtilizationPercent: 20,
	}}
	invalidTargets := normalizeWindowsGPUCounterSample(raw, 1, []int32{0, -1}, time.Now(), time.Second, false, nil)
	if invalidTargets.CollectionStatus != WindowsGPUCounterCollectionUnavailable ||
		!containsWindowsGPUWarning(invalidTargets.Warnings, "no_valid_target_pids") {
		t.Fatalf("invalid target list accepted: %#v", invalidTargets)
	}
	shortInterval := normalizeWindowsGPUCounterSample(raw, 1, []int32{123}, time.Now(), 999*time.Millisecond, false, nil)
	if shortInterval.CollectionStatus != WindowsGPUCounterCollectionUnavailable ||
		!containsWindowsGPUWarning(shortInterval.Warnings, "sample_interval_too_short") {
		t.Fatalf("short sample interval accepted: %#v", shortInterval)
	}
}

func TestNormalizeWindowsGPUCounterSampleCapsTargetInput(t *testing.T) {
	targets := make([]int32, WindowsGPUCounterMaxTargetInput+100)
	for index := range targets {
		targets[index] = int32(index + 1)
	}
	result := normalizeWindowsGPUCounterSample(nil, 0, targets, time.Now(), time.Second, false, nil)
	if !result.Truncated || !containsWindowsGPUWarning(result.Warnings, "gpu_target_input_limit_reached") {
		t.Fatalf("oversized target input not reported as truncated: %#v", result)
	}
}

func containsWindowsGPUWarning(values []string, expected string) bool {
	for _, value := range values {
		if value == expected {
			return true
		}
	}
	return false
}
