//go:build linux

package servicereport

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestLinuxSystemdStateNormalization(t *testing.T) {
	tests := map[string]string{
		"active":       "active",
		"inactive":     "stopped",
		"activating":   "start_pending",
		"deactivating": "stop_pending",
		"failed":       "failed",
		"reloading":    "unknown",
		"maintenance":  "unknown",
	}
	for input, want := range tests {
		if got := linuxSystemdServiceState(input); got != want {
			t.Errorf("linuxSystemdServiceState(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestNativeLinuxServiceInventoryUsesSystemBusWhenAvailable(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	snapshot, err := NewNativeSource().Snapshot(ctx, 16)
	if errors.Is(err, ErrSourceUnavailable) {
		t.Skip("systemd system D-Bus is not available on this Linux runner")
	}
	if err != nil {
		t.Fatalf("Snapshot() error = %v", err)
	}
	if snapshot.Source != linuxServiceSource {
		t.Fatalf("source = %q, want %q", snapshot.Source, linuxServiceSource)
	}
	if len(snapshot.Services) > 16 {
		t.Fatalf("returned %d services, want at most 16", len(snapshot.Services))
	}
	for _, service := range snapshot.Services {
		if service.Name == "" {
			t.Fatal("systemd returned a unit with an empty name")
		}
		if service.State == "" {
			t.Fatalf("service %q has an empty normalized state", service.Name)
		}
	}
}
