//go:build !linux && !windows

package processactivity

import "testing"

func TestCompareGPUActivityReportsUnsupportedPlatform(t *testing.T) {
	report := compareGPUActivity(
		gpuCapture{enabled: true},
		gpuCapture{enabled: true},
		nil,
	)
	if report == nil || report.CollectionStatus != "unsupported" {
		t.Fatalf("non-Linux GPU status = %#v, want unsupported", report)
	}
	if report.Activities == nil || len(report.Activities) != 0 {
		t.Fatalf("unsupported platform fabricated activities: %#v", report.Activities)
	}
}
