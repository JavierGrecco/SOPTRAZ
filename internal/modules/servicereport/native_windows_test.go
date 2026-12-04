//go:build windows

package servicereport

import (
	"context"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestNativeWindowsServiceInventoryIsReadOnlyAndBounded(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	snapshot, err := NewNativeSource().Snapshot(ctx, 32)
	if err != nil {
		t.Fatalf("Snapshot() error = %v", err)
	}
	if snapshot.CollectionStatus != CollectionPartial || len(snapshot.Warnings) == 0 {
		t.Fatal("Windows inventory must disclose SCM per-service visibility filtering")
	}
	if snapshot.Source != windowsServiceSource {
		t.Fatalf("source = %q, want %q", snapshot.Source, windowsServiceSource)
	}
	if len(snapshot.Services) > 32 {
		t.Fatalf("returned %d services, want at most 32", len(snapshot.Services))
	}
	for _, service := range snapshot.Services {
		if service.Name == "" {
			t.Fatal("SCM returned a service with an empty name")
		}
		switch service.State {
		case "running", "stopped", "paused", "start_pending", "stop_pending", "continue_pending", "pause_pending", "unknown":
		default:
			t.Errorf("service %q has invalid normalized state %q", service.Name, service.State)
		}
		if service.ProcessID != nil && *service.ProcessID == 0 {
			t.Errorf("service %q has zero process ID pointer", service.Name)
		}
	}
}

func TestWindowsServiceStateMapping(t *testing.T) {
	tests := []struct {
		name  string
		input uint32
		want  string
	}{
		{"running", windows.SERVICE_RUNNING, "running"},
		{"stopped", windows.SERVICE_STOPPED, "stopped"},
		{"paused", windows.SERVICE_PAUSED, "paused"},
		{"start pending", windows.SERVICE_START_PENDING, "start_pending"},
		{"stop pending", windows.SERVICE_STOP_PENDING, "stop_pending"},
		{"continue pending", windows.SERVICE_CONTINUE_PENDING, "continue_pending"},
		{"pause pending", windows.SERVICE_PAUSE_PENDING, "pause_pending"},
		{"unknown", 99, "unknown"},
	}
	for _, testCase := range tests {
		if got := windowsServiceState(testCase.input); got != testCase.want {
			t.Errorf("%s: windowsServiceState(%d) = %q, want %q", testCase.name, testCase.input, got, testCase.want)
		}
	}
}
