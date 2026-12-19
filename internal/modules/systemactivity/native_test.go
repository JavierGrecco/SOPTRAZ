package systemactivity

import (
	"context"
	"testing"
	"time"

	gopsutildisk "github.com/shirou/gopsutil/v4/disk"
)

func TestNativeSourceCapturesCPUAndMemoryCounters(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	snapshot, err := NewNativeSource().Capture(ctx)
	if err != nil {
		t.Fatalf("Capture() error = %v", err)
	}
	if snapshot.CapturedAt.IsZero() {
		t.Fatal("Capture() returned an empty timestamp")
	}
	if snapshot.CPU == nil {
		t.Fatalf("CPU counters unavailable; warnings=%#v", snapshot.Warnings)
	}
	if snapshot.Memory == nil {
		t.Fatalf("memory counters unavailable; warnings=%#v", snapshot.Warnings)
	}
	if snapshot.Memory.TotalBytes == 0 {
		t.Fatal("memory total must be non-zero")
	}
	for _, item := range snapshot.Disks {
		if item.Name == "" {
			t.Fatal("disk counter name must not be empty")
		}
	}
	for _, item := range snapshot.NetworkInterfaces {
		if item.Name == "" {
			t.Fatal("network interface counter name must not be empty")
		}
	}
}

func TestDiskCountersContextOptsIntoWindowsMilliseconds(t *testing.T) {
	base := context.Background()
	got := diskCountersContext(base, "windows")
	if got.Value(gopsutildisk.WillBeDeletedOptInWindowsIOTimeMs) != true {
		t.Fatal("Windows disk counters did not opt into millisecond units")
	}
}

func TestDiskCountersContextDoesNotChangeOtherPlatforms(t *testing.T) {
	base := context.Background()
	for _, goos := range []string{"linux", "darwin", "freebsd"} {
		if got := diskCountersContext(base, goos); got != base {
			t.Errorf("disk counter context for %s was unexpectedly wrapped", goos)
		}
	}
}
