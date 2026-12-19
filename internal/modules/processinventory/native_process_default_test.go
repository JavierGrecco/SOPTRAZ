//go:build !darwin

package processinventory

import (
	"context"
	"errors"
	"os"
	"runtime"
	"testing"
	"time"
)

func TestNativeProcessIOCountersExposePlatformSpecificScope(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		t.Skip("native process I/O scope is covered only on Linux and Windows")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	processes, _, err := nativeProcesses(ctx)
	if err != nil {
		t.Fatalf("nativeProcesses() error = %v", err)
	}
	var current Process
	for _, process := range processes {
		if process.PID() == int32(os.Getpid()) {
			current = process
			break
		}
	}
	if current == nil {
		t.Fatalf("current process PID %d was not enumerated", os.Getpid())
	}
	provider, ok := current.(interface {
		IOCounters(context.Context) (IOCounters, error)
	})
	if !ok {
		t.Fatal("native process does not expose I/O counters")
	}

	counters, err := provider.IOCounters(ctx)
	if err != nil {
		t.Fatalf("current process I/O counters: %v", err)
	}
	switch runtime.GOOS {
	case "linux":
		if !counters.ProcessIOAvailable || !counters.DiskIOAvailable {
			t.Fatalf("Linux I/O scope = %#v, want process and disk counters", counters)
		}
	case "windows":
		if !counters.ProcessIOAvailable || counters.DiskIOAvailable {
			t.Fatalf("Windows I/O scope = %#v, want process-only counters", counters)
		}
	}

	cancelled, cancelRequest := context.WithCancel(ctx)
	cancelRequest()
	if _, err := provider.IOCounters(cancelled); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled I/O request error = %v, want context.Canceled", err)
	}
}
