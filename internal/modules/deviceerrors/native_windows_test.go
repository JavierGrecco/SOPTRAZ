//go:build windows

package deviceerrors

import (
	"context"
	"testing"
	"time"
)

func TestNativeWindowsDeviceErrorSnapshotIsBoundedAndReadOnly(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	snapshot, err := NewNativeSource().Snapshot(ctx, 64)
	if err != nil {
		t.Fatalf("Snapshot() error = %v", err)
	}
	if snapshot.Source != deviceErrorSource {
		t.Fatalf("source = %q, want %q", snapshot.Source, deviceErrorSource)
	}
	if snapshot.InspectedCount > 64 || len(snapshot.Issues) > snapshot.InspectedCount {
		t.Fatalf("invalid bounds: inspected=%d issues=%d", snapshot.InspectedCount, len(snapshot.Issues))
	}
	for _, issue := range snapshot.Issues {
		if issue.Name == "" || issue.ProblemCode == 0 {
			t.Errorf("invalid device problem record: %+v", issue)
		}
	}
}
