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

func TestDeviceProblemCodePropertyKeyMatchesWindowsDefinition(t *testing.T) {
	key := deviceProblemCodeKey
	if key.FmtID.Data1 != 0x4340a6c5 || key.FmtID.Data2 != 0x93fa || key.FmtID.Data3 != 0x4706 {
		t.Fatalf("property GUID prefix = %08x-%04x-%04x, want 4340a6c5-93fa-4706", key.FmtID.Data1, key.FmtID.Data2, key.FmtID.Data3)
	}
	wantData4 := [8]byte{0x97, 0x2c, 0x7b, 0x64, 0x80, 0x08, 0xa5, 0xa7}
	if key.FmtID.Data4 != wantData4 {
		t.Fatalf("property GUID suffix = %x, want %x", key.FmtID.Data4, wantData4)
	}
	if key.Pid != 3 {
		t.Fatalf("property PID = %d, want 3", key.Pid)
	}
	if devpropTypeInt32 != 0x00000006 {
		t.Fatalf("property type = %#x, want DEVPROP_TYPE_INT32 (0x6)", devpropTypeInt32)
	}
}
