//go:build darwin && cgo

package eventlogreport

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestDarwinUnifiedLogProviderUsesBoundedStructuredMetadata(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	snapshot, err := NewNativeSource().Snapshot(ctx, 24, 10)
	if errors.Is(err, ErrSourcePermissionDenied) {
		t.Skipf("local Unified Logging store is not readable in this runner context: %v", err)
	}
	if err != nil {
		t.Fatalf("read local Unified Logging store: %v", err)
	}
	if snapshot.Source != macOSUnifiedLogSource {
		t.Fatalf("source = %q, want %q", snapshot.Source, macOSUnifiedLogSource)
	}
	if snapshot.InspectedCount < 0 || snapshot.InspectedCount > 20001 {
		t.Fatalf("inspected count outside scan bound: %d", snapshot.InspectedCount)
	}
	if len(snapshot.Events) > 10 {
		t.Fatalf("returned %d events, want at most 10", len(snapshot.Events))
	}
	for _, event := range snapshot.Events {
		if event.Channel != ChannelUnifiedLog || event.TimeCreated == nil || event.TimeCreated.IsZero() {
			t.Fatalf("invalid native Unified Log envelope: %#v", event)
		}
		if event.EventID != 0 || event.RecordID != 0 {
			t.Fatalf("adapter invented a numeric event/record ID: %#v", event)
		}
		if event.Severity != "error" && event.Severity != "critical" {
			t.Fatalf("unexpected native severity: %#v", event)
		}
	}
}

func TestDarwinUnifiedLogSeverityUsesDocumentedLevels(t *testing.T) {
	cases := map[uint32]string{1: "verbose", 2: "information", 3: "information", 4: "error", 5: "critical", 0: "unknown"}
	for level, want := range cases {
		if got := macOSUnifiedLogSeverity(level); got != want {
			t.Errorf("level %d severity = %q, want %q", level, got, want)
		}
	}
}
