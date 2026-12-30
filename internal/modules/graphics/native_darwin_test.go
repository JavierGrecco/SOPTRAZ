//go:build darwin

package graphics

import (
	"context"
	"testing"
	"time"
)

func TestNativeDarwinSnapshotIsBoundedAndDoesNotInventUsage(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	snapshot, err := NewNativeSource().Snapshot(ctx)
	if err != nil {
		if err == ErrSourceUnsupported {
			return
		}
		t.Fatalf("Snapshot() error = %v", err)
	}
	if snapshot.Source != "macos-metal-device-list" || len(snapshot.Adapters) > MaxAdapters {
		t.Fatalf("unexpected Metal inventory: %#v", snapshot)
	}
	for _, adapter := range snapshot.Adapters {
		if adapter.Vendor != "" || len(adapter.APIs) != 1 || adapter.APIs[0] != "Metal" {
			t.Errorf("Metal must not guess a manufacturer from device enumeration: %#v", adapter)
		}
		if adapter.DriverName != "" || adapter.DriverVersion != "" {
			t.Errorf("collector invented driver metadata: %#v", adapter)
		}
	}
}
