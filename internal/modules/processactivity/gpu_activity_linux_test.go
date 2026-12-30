//go:build linux

package processactivity

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/gpuactivity"
)

func gpuCaptureFixture(t *testing.T, process LinuxTestProcess, busy uint64, capturedAt time.Time) gpuCapture {
	t.Helper()
	info, err := gpuactivity.ParseLinuxFDInfo([]byte(
		"drm-driver: i915\n" +
			"drm-pdev: 0000:03:00.0\n" +
			"drm-client-id: 42\n" +
			"drm-engine-render: " + formatLinuxTestCounter(busy) + " ns\n",
	))
	if err != nil {
		t.Fatal(err)
	}
	return gpuCapture{
		enabled:    true,
		capturedAt: capturedAt,
		data: linuxGPUCaptureData{
			collection: gpuactivity.LinuxProcCollection{
				CollectionStatus:   gpuactivity.LinuxProcCollectionOK,
				InspectedProcesses: 1,
				InspectedFDs:       1,
				DRMDescriptors:     1,
				Observations: []gpuactivity.LinuxFDObservation{{
					Process: gpuactivity.LinuxProcessIdentity{
						PID:               process.pid,
						StartTimeUnixNano: process.startedAt.UnixNano(),
					},
					Info: info,
				}},
			},
		},
	}
}

type LinuxTestProcess struct {
	pid       int32
	startedAt time.Time
}

func formatLinuxTestCounter(value uint64) string {
	return strconv.FormatUint(value, 10)
}

func TestCompareGPUActivityMapsNativeDRMActivityToProcess(t *testing.T) {
	started := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	process := LinuxTestProcess{pid: 123, startedAt: started}
	firstCapture := time.Date(2026, 12, 15, 10, 1, 0, 0, time.UTC)
	secondCapture := firstCapture.Add(2 * time.Second)
	previous := gpuCaptureFixture(t, process, 100_000_000, firstCapture)
	current := gpuCaptureFixture(t, process, 350_000_000, secondCapture)

	report := compareGPUActivity(previous, current, map[int32]processSample{
		process.pid: {pid: process.pid, name: "renderer", startedAt: started},
	})
	if report == nil || report.CollectionStatus != CollectionOK {
		t.Fatalf("GPU report status = %#v", report)
	}
	if report.MatchedClients != 1 || len(report.Activities) != 1 {
		t.Fatalf("matched clients/activities = %d/%#v", report.MatchedClients, report.Activities)
	}
	activity := report.Activities[0]
	if activity.PID != process.pid || activity.Name != "renderer" ||
		activity.PCIAddress != "0000:03:00.0" || activity.Driver != "i915" || activity.Engine != "render" ||
		activity.BusyNanosecondsDelta != 250_000_000 || activity.Capacity != 1 ||
		math.Abs(activity.UtilizationPercent-12.5) > 1e-9 || activity.ClientCount != 1 {
		t.Fatalf("unexpected GPU activity: %#v", activity)
	}
	if report.PreviousInspectedFDs != 1 || report.CurrentInspectedFDs != 1 {
		t.Fatalf("fdinfo coverage missing: %#v", report)
	}
}

func TestGPUActivityJSONDoesNotExposeInternalProcessStartTime(t *testing.T) {
	started := time.Date(2026, 12, 15, 10, 0, 0, 123, time.UTC)
	process := LinuxTestProcess{pid: 123, startedAt: started}
	report := compareGPUActivity(
		gpuCaptureFixture(t, process, 100, started),
		gpuCaptureFixture(t, process, 200, started.Add(time.Second)),
		map[int32]processSample{process.pid: {pid: process.pid, name: "renderer", startedAt: started}},
	)
	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "StartTimeUnixNano") || strings.Contains(string(encoded), strconv.FormatInt(started.UnixNano(), 10)) {
		t.Fatalf("internal process identity leaked into GPU JSON: %s", encoded)
	}
	if !strings.Contains(string(encoded), `"pid":123`) {
		t.Fatalf("GPU JSON omitted process PID: %s", encoded)
	}
}
