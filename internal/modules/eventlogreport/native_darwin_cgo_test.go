//go:build darwin && cgo

package eventlogreport

import (
	"context"
	"errors"
	"strings"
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
	if !strings.Contains(snapshot.Source, macOSUnifiedLogSource) || !strings.Contains(snapshot.Source, macOSDiagnosticReportsSource) {
		t.Fatalf("combined source = %q, expected Unified Logging and Diagnostic Reports", snapshot.Source)
	}
	channelNames := map[string]bool{}
	for _, channel := range snapshot.Channels {
		channelNames[channel.Name] = true
		if channel.InspectedCount < 0 || channel.InspectedCount > 20000+maxDiagnosticReportFiles {
			t.Fatalf("channel inspected count outside hard bound: %#v", channel)
		}
	}
	if !channelNames[ChannelUnifiedLog] || !channelNames[ChannelDiagnosticReports] {
		t.Fatalf("combined channel coverage is incomplete: %#v", snapshot.Channels)
	}
	if len(snapshot.Events) > 10 {
		t.Fatalf("returned %d events, want at most 10 total", len(snapshot.Events))
	}
	for _, event := range snapshot.Events {
		if event.TimeCreated == nil || event.TimeCreated.IsZero() {
			t.Fatalf("invalid native event timestamp: %#v", event)
		}
		if event.EventID != 0 || event.RecordID != 0 {
			t.Fatalf("adapter invented a numeric event/record ID: %#v", event)
		}
		switch event.Channel {
		case ChannelUnifiedLog:
			if event.Severity != "error" && event.Severity != "critical" {
				t.Fatalf("unexpected Unified Logging severity: %#v", event)
			}
		case ChannelDiagnosticReports:
			normalized, ok := normalizeEvent(event)
			if !ok || normalized.Category != CategoryApplicationCrash || normalized.Severity != "error" {
				t.Fatalf("unexpected Diagnostic Reports event: raw=%#v normalized=%#v ok=%v", event, normalized, ok)
			}
		default:
			t.Fatalf("unexpected channel in native macOS snapshot: %#v", event)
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
