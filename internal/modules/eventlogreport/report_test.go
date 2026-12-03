package eventlogreport

import (
	"context"
	"strings"
	"testing"
	"time"
)

type fakeSource struct {
	snapshot Snapshot
	err      error
}

func (source fakeSource) Snapshot(context.Context, int, int) (Snapshot, error) {
	return source.snapshot, source.err
}

func TestParseEventXMLKeepsOnlySystemEnvelope(t *testing.T) {
	raw := "<Event><System><Provider Name=\"Microsoft-Windows-Kernel-Power\"/><EventID>41</EventID><Level>1</Level><EventRecordID>1234</EventRecordID><Channel>System</Channel><TimeCreated SystemTime=\"2026-12-03T12:30:00.000Z\"/></System><EventData><Data Name=\"User\">private-user</Data></EventData></Event>"
	event, err := parseEventXML(raw)
	if err != nil {
		t.Fatal(err)
	}
	if event.Channel != "System" || event.Provider != "Microsoft-Windows-Kernel-Power" || event.EventID != 41 || event.RecordID != 1234 {
		t.Fatalf("unexpected parsed event: %#v", event)
	}
	if event.TimeCreated == nil || !event.TimeCreated.Equal(time.Date(2026, 12, 3, 12, 30, 0, 0, time.UTC)) {
		t.Fatalf("unexpected event timestamp: %#v", event.TimeCreated)
	}
	if strings.Contains(event.Provider, "private-user") {
		t.Fatal("event payload was retained")
	}
}

func TestParseEventXMLRejectsOversizedAndUnexpectedChannel(t *testing.T) {
	if _, err := parseEventXML(strings.Repeat("x", maxEventXMLBytes+1)); err == nil {
		t.Fatal("oversized XML was accepted")
	}
	raw := "<Event><System><Provider Name=\"provider\"/><EventID>7</EventID><Level>2</Level><Channel>Security</Channel><TimeCreated SystemTime=\"2026-12-03T12:30:00Z\"/></System></Event>"
	if _, err := parseEventXML(raw); err == nil {
		t.Fatal("channel outside the allowlist was accepted")
	}
}

func TestNormalizeUsesProviderAndEventIDTogether(t *testing.T) {
	kernelPower, ok := normalizeEvent(RawEvent{Channel: "System", Provider: "Microsoft-Windows-Kernel-Power", EventID: 41, Level: 1})
	if !ok || kernelPower.Category != CategoryUnexpectedShutdown {
		t.Fatalf("Kernel-Power/41 classification = %#v, ok=%v", kernelPower, ok)
	}
	unrelated, ok := normalizeEvent(RawEvent{Channel: "Application", Provider: "Unrelated-Provider", EventID: 41, Level: 2})
	if !ok || unrelated.Category == CategoryUnexpectedShutdown {
		t.Fatalf("provider-independent classification occurred: %#v", unrelated)
	}
}

func TestCollectBoundsEventsAndPreservesReadOnlySemantics(t *testing.T) {
	now := time.Now().UTC()
	source := fakeSource{snapshot: Snapshot{
		Source: "fixture", CollectionStatus: CollectionOK, InspectedCount: 2,
		Events: []RawEvent{
			{Channel: "System", Provider: "Microsoft-Windows-Kernel-Power", EventID: 41, Level: 1, TimeCreated: &now},
			{Channel: "System", Provider: "Service Control Manager", EventID: 7031, Level: 2, TimeCreated: &now},
		},
	}}
	report := Collect(context.Background(), source, 24, 1)
	if report.ReturnedCount != 1 || report.Limit != 1 || !report.Truncated {
		t.Fatalf("event limit not enforced: %#v", report)
	}
	if report.MutationsApplied || report.Events[0].Category != CategoryUnexpectedShutdown {
		t.Fatalf("read-only semantics or event classification changed: %#v", report)
	}
}

func TestCollectKeepsUnsupportedCoverageExplicit(t *testing.T) {
	report := Collect(context.Background(), fakeSource{err: ErrSourceUnsupported}, 24, 100)
	if report.CollectionStatus != CollectionUnsupported {
		t.Fatalf("status = %q, want unsupported", report.CollectionStatus)
	}
	if report.MutationsApplied || len(report.Events) != 0 {
		t.Fatalf("unexpected event data or mutation marker: %#v", report)
	}
}
