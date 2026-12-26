//go:build windows

package processactivity

import (
	"testing"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/gpuactivity"
)

func TestCompareGPUActivityMapsWindowsPDHToStableProcess(t *testing.T) {
	started := time.Date(2026, 12, 16, 8, 0, 0, 0, time.UTC)
	captured := started.Add(time.Minute)
	before := gpuCapture{
		enabled: true,
		data: windowsGPUCaptureData{
			baseline:      true,
			processStarts: map[int32]time.Time{123: started},
		},
	}
	current := gpuCapture{
		enabled:    true,
		capturedAt: captured,
		data: windowsGPUCaptureData{
			processStarts: map[int32]time.Time{123: started},
			sample: gpuactivity.WindowsGPUCounterSample{
				CollectionStatus:    gpuactivity.WindowsGPUCounterCollectionOK,
				CapturedAt:          captured,
				Elapsed:             2 * time.Second,
				EnumeratedInstances: 1,
				ReturnedInstances:   1,
				Activities: []gpuactivity.WindowsGPUCounterValue{
					{
						Instance: gpuactivity.WindowsGPUCounterInstance{
							ProcessID:       123,
							AdapterLUIDHigh: 1,
							AdapterLUIDLow:  42,
							PhysicalIndex:   0,
							EngineIndex:     2,
							EngineType:      "3D",
						},
						UtilizationPercent: 37.5,
					},
				},
			},
		},
	}
	report := compareGPUActivity(before, current, map[int32]processSample{
		123: {pid: 123, name: "renderer", startedAt: started},
	})
	if report == nil || report.Source != "windows_pdh_gpu_engine" ||
		report.CollectionStatus != gpuactivity.WindowsGPUCounterCollectionOK {
		t.Fatalf("unexpected GPU report: %#v", report)
	}
	if report.MatchedClients != 1 || report.EnumeratedInstances != 1 ||
		report.ReturnedInstances != 1 || len(report.Activities) != 1 {
		t.Fatalf("coverage/activity count: %#v", report)
	}
	item := report.Activities[0]
	if item.PID != 123 || item.Name != "renderer" || item.Engine != "3D" ||
		item.Driver != "Windows PDH" || item.AdapterID == "" ||
		item.BusyTimeAvailable || item.UtilizationPercent != 37.5 {
		t.Fatalf("unexpected Windows GPU activity: %#v", item)
	}
	if item.BusyNanosecondsDelta != 0 || item.Capacity != 0 {
		t.Fatalf("PDH fabricated a busy-time delta: %#v", item)
	}
}

func TestCompareGPUActivityRejectsReusedWindowsPID(t *testing.T) {
	startedBefore := time.Date(2026, 12, 16, 8, 0, 0, 0, time.UTC)
	startedAfter := startedBefore.Add(time.Hour)
	current := gpuCapture{
		enabled: true,
		data: windowsGPUCaptureData{
			processStarts: map[int32]time.Time{123: startedAfter},
			sample: gpuactivity.WindowsGPUCounterSample{
				CollectionStatus:    gpuactivity.WindowsGPUCounterCollectionOK,
				EnumeratedInstances: 1,
				ReturnedInstances:   1,
				Activities: []gpuactivity.WindowsGPUCounterValue{
					{
						Instance: gpuactivity.WindowsGPUCounterInstance{
							ProcessID:      123,
							AdapterLUIDLow: 1,
							EngineType:     "3D",
						},
						UtilizationPercent: 80,
					},
				},
			},
		},
	}
	previous := gpuCapture{
		enabled: true,
		data: windowsGPUCaptureData{
			baseline:      true,
			processStarts: map[int32]time.Time{123: startedBefore},
		},
	}
	report := compareGPUActivity(previous, current, map[int32]processSample{
		123: {pid: 123, name: "replacement", startedAt: startedAfter},
	})
	if report == nil || len(report.Activities) != 0 ||
		report.CollectionStatus != gpuactivity.WindowsGPUCounterCollectionPartial {
		t.Fatalf("reused PID was attributed: %#v", report)
	}
	found := false
	for _, warning := range report.Warnings {
		if warning.Code == "gpu_process_identity_changed" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing PID identity warning: %#v", report.Warnings)
	}
}
