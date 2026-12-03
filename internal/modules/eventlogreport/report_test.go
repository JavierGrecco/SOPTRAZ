package eventlogreport

import (
	"context"
	"encoding/json"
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

func TestNormalizeUnifiedLogUsesStructuredMetadataAndNativeSeverity(t *testing.T) {
	created := time.Date(2026, 12, 3, 19, 0, 0, 0, time.UTC)
	event, ok := normalizeEvent(RawEvent{
		Channel:        ChannelUnifiedLog,
		Provider:       "com.apple.iokit.storage",
		NativeCategory: "disk",
		Level:          4,
		Severity:       "error",
		TimeCreated:    &created,
	})
	if !ok {
		t.Fatal("Unified Logging event was rejected")
	}
	if event.Category != CategoryStorageIO || event.Severity != "error" {
		t.Fatalf("unexpected Unified Logging classification: %#v", event)
	}
	if event.EventID != 0 || event.NativeCategory != "disk" {
		t.Fatalf("native metadata was not preserved accurately: %#v", event)
	}
	encoded, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "event_id") || strings.Contains(string(encoded), "composedMessage") {
		t.Fatalf("unavailable ID or raw message marker was exported: %s", encoded)
	}
}

func TestClassifyUnifiedLogDoesNotInventSpecificCauses(t *testing.T) {
	category, _, _ := classifyUnifiedLog("com.example.application", "general", "error")
	if category != CategorySystem {
		t.Fatalf("generic application subsystem classified as %q, want system", category)
	}
	category, _, _ = classifyUnifiedLog("com.apple.iokit", "driver", "critical")
	if category != CategoryDeviceDriver {
		t.Fatalf("IOKit driver category = %q, want device_driver", category)
	}
}

func TestNormalizeRejectsUnrecognizedChannels(t *testing.T) {
	for _, channel := range []string{"Security", "CrashReports", "Other"} {
		if _, ok := normalizeEvent(RawEvent{Channel: channel, Provider: "provider"}); ok {
			t.Errorf("unexpected channel %q was accepted", channel)
		}
	}
}

func TestNormalizeLinuxJournalUsesOnlyStructuredMetadata(t *testing.T) {
	created := time.Date(2026, 12, 3, 19, 30, 0, 0, time.UTC)
	event, ok := normalizeEvent(RawEvent{
		Channel:        ChannelJournal,
		Provider:       "kernel",
		NativeCategory: "kernel",
		Level:          3,
		Severity:       "error",
		TimeCreated:    &created,
	})
	if !ok {
		t.Fatal("Linux journal event was rejected")
	}
	if event.Category != CategorySystem || event.Severity != "error" || event.NativeCategory != "kernel" {
		t.Fatalf("unexpected Linux journal normalization: %#v", event)
	}
	encoded, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "event_id") || strings.Contains(string(encoded), "record_id") ||
		strings.Contains(string(encoded), "MESSAGE") || strings.Contains(string(encoded), "composedMessage") {
		t.Fatalf("Linux event invented identifiers or exported a message: %s", encoded)
	}
}

// FuzzParseDarwinCrashReportIPS must never panic or retain unbounded output.
func FuzzParseDarwinCrashReportIPS(f *testing.F) {
	f.Add([]byte("{\"bug_type\":\"309\",\"platform\":1,\"name\":\"ExampleApp\",\"timestamp\":\"2026-12-03T19:30:00Z\"}\n{\"procName\":\"ExampleApp\",\"captureTime\":\"2026-12-03T19:30:00Z\",\"exception\":{\"type\":\"EXC_CRASH\",\"signal\":\"SIGABRT\"}}"))
	f.Add([]byte("{\"bug_type\":\"288\",\"platform\":1}\n{}"))
	f.Add([]byte("invalid"))
	f.Fuzz(func(t *testing.T, data []byte) {
		event, recognized, err := parseDarwinCrashReportIPS(data)
		if err != nil || !recognized {
			return
		}
		if event.Channel != ChannelDiagnosticReports || len(event.Provider) > 128 || len(event.NativeCategory) > 131 {
			t.Fatalf("parser returned invalid or unbounded event: %#v", event)
		}
		if event.EventID != 0 || event.RecordID != 0 || event.TimeCreated == nil {
			t.Fatalf("parser returned fabricated or incomplete metadata: %#v", event)
		}
	})
}
