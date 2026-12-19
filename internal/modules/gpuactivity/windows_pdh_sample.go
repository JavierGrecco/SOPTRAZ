package gpuactivity

import (
	"errors"
	"math"
	"sort"
	"strings"
	"time"
)

const (
	WindowsGPUCounterCollectionOK          = "ok"
	WindowsGPUCounterCollectionPartial     = "partial"
	WindowsGPUCounterCollectionUnavailable = "unavailable"
	WindowsGPUCounterMaxTargets            = 128
	WindowsGPUCounterMaxTargetInput        = 1024
	WindowsGPUCounterMaxInstances          = 4096
	windowsPDHCStatusValidData             = 0
	windowsPDHCStatusNewData               = 1
)

var ErrWindowsGPUCounterInvalidTargets = errors.New("Windows GPU counter sample requires at least one valid process ID")

type WindowsGPUCounterValue struct {
	Instance           WindowsGPUCounterInstance
	UtilizationPercent float64
}

type WindowsGPUCounterSample struct {
	CollectionStatus    string
	CapturedAt          time.Time
	Elapsed             time.Duration
	EnumeratedInstances int
	ReturnedInstances   int
	Truncated           bool
	Activities          []WindowsGPUCounterValue
	Warnings            []string
}

type windowsGPUCounterRawValue struct {
	InstanceName       string
	CounterStatus      uint32
	UtilizationPercent float64
}

func normalizeWindowsGPUCounterSample(raw []windowsGPUCounterRawValue, enumeratedInstances int, targetPIDs []int32, capturedAt time.Time, elapsed time.Duration, sourceTruncated bool, initialWarnings []string) WindowsGPUCounterSample {
	result := WindowsGPUCounterSample{
		CollectionStatus:    WindowsGPUCounterCollectionUnavailable,
		CapturedAt:          capturedAt,
		Elapsed:             elapsed,
		EnumeratedInstances: enumeratedInstances,
		Activities:          []WindowsGPUCounterValue{},
		Warnings:            []string{},
		Truncated:           sourceTruncated,
	}
	warningSet := make(map[string]struct{})
	addWarning := func(code string) {
		if code != "" {
			warningSet[code] = struct{}{}
		}
	}
	for _, code := range initialWarnings {
		addWarning(code)
	}
	if len(targetPIDs) > WindowsGPUCounterMaxTargetInput {
		targetPIDs = targetPIDs[:WindowsGPUCounterMaxTargetInput]
		result.Truncated = true
		addWarning("gpu_target_input_limit_reached")
	}
	targets := make(map[int32]struct{}, min(len(targetPIDs), WindowsGPUCounterMaxTargets))
	for _, pid := range targetPIDs {
		if pid <= 0 {
			addWarning("invalid_target_pid")
			continue
		}
		if _, exists := targets[pid]; exists {
			continue
		}
		if len(targets) >= WindowsGPUCounterMaxTargets {
			result.Truncated = true
			addWarning("gpu_target_process_limit_reached")
			continue
		}
		targets[pid] = struct{}{}
	}
	if len(targets) == 0 {
		addWarning("no_valid_target_pids")
		return finishWindowsGPUCounterSample(result, warningSet)
	}
	if elapsed < time.Second {
		addWarning("sample_interval_too_short")
		return finishWindowsGPUCounterSample(result, warningSet)
	}
	if enumeratedInstances < 0 {
		addWarning("instance_count_invalid")
		return finishWindowsGPUCounterSample(result, warningSet)
	}
	if enumeratedInstances > WindowsGPUCounterMaxInstances {
		enumeratedInstances = WindowsGPUCounterMaxInstances
		result.EnumeratedInstances = enumeratedInstances
		result.Truncated = true
		addWarning("gpu_instance_limit_reached")
	}
	if enumeratedInstances > len(raw) {
		addWarning("pdh_instance_values_incomplete")
		result.Truncated = true
	}
	if enumeratedInstances < len(raw) {
		addWarning("pdh_instance_count_inconsistent")
		result.Truncated = true
	}
	if len(raw) > WindowsGPUCounterMaxInstances {
		raw = raw[:WindowsGPUCounterMaxInstances]
		result.Truncated = true
		addWarning("gpu_instance_limit_reached")
	}
	seen := make(map[string]struct{}, len(raw))
	for _, item := range raw {
		instance, err := ParseWindowsGPUCounterInstance(item.InstanceName)
		if err != nil {
			addWarning("gpu_instance_name_malformed")
			continue
		}
		if _, wanted := targets[instance.ProcessID]; !wanted {
			continue
		}
		if item.CounterStatus != windowsPDHCStatusValidData && item.CounterStatus != windowsPDHCStatusNewData {
			addWarning("gpu_counter_value_unavailable")
			continue
		}
		value := item.UtilizationPercent
		if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value > 100 {
			addWarning("gpu_counter_value_out_of_range")
			continue
		}
		key := strings.ToLower(item.InstanceName)
		if _, duplicate := seen[key]; duplicate {
			addWarning("gpu_counter_instance_duplicate")
			continue
		}
		seen[key] = struct{}{}
		result.Activities = append(result.Activities, WindowsGPUCounterValue{Instance: instance, UtilizationPercent: value})
	}
	sort.Slice(result.Activities, func(i, j int) bool {
		left, right := result.Activities[i].Instance, result.Activities[j].Instance
		if left.ProcessID != right.ProcessID {
			return left.ProcessID < right.ProcessID
		}
		if left.AdapterLUIDHigh != right.AdapterLUIDHigh {
			return left.AdapterLUIDHigh < right.AdapterLUIDHigh
		}
		if left.AdapterLUIDLow != right.AdapterLUIDLow {
			return left.AdapterLUIDLow < right.AdapterLUIDLow
		}
		if left.PhysicalIndex != right.PhysicalIndex {
			return left.PhysicalIndex < right.PhysicalIndex
		}
		if left.EngineIndex != right.EngineIndex {
			return left.EngineIndex < right.EngineIndex
		}
		return left.EngineType < right.EngineType
	})
	result.ReturnedInstances = len(result.Activities)
	if result.ReturnedInstances == 0 && len(warningSet) == 0 {
		addWarning("no_matching_gpu_engine_instances")
	}
	return finishWindowsGPUCounterSample(result, warningSet)
}

func finishWindowsGPUCounterSample(result WindowsGPUCounterSample, warningSet map[string]struct{}) WindowsGPUCounterSample {
	for code := range warningSet {
		result.Warnings = append(result.Warnings, code)
	}
	sort.Strings(result.Warnings)
	switch {
	case len(result.Activities) == 0:
		result.CollectionStatus = WindowsGPUCounterCollectionUnavailable
	case result.Truncated || len(result.Warnings) > 0:
		result.CollectionStatus = WindowsGPUCounterCollectionPartial
	default:
		result.CollectionStatus = WindowsGPUCounterCollectionOK
	}
	return result
}
