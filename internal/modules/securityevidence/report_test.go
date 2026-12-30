package securityevidence

import (
	"context"
	"strings"
	"testing"
	"time"
)

type fixedProvider struct {
	snapshot Snapshot
	err      error
}

func (provider fixedProvider) Snapshot(context.Context, int, int, bool) (Snapshot, error) {
	return provider.snapshot, provider.err
}

func TestCollectSortsEventsAndScopesLogonIDsByBoot(t *testing.T) {
	firstBoot := time.Date(2026, 12, 11, 7, 0, 0, 0, time.UTC)
	events := []Event{
		{EventID: 4624, RecordID: 3, TimeCreated: firstBoot.Add(time.Minute), TargetLogonID: "0x1"},
		{EventID: 4608, RecordID: 2, TimeCreated: firstBoot},
		{EventID: 4608, RecordID: 4, TimeCreated: firstBoot.Add(2 * time.Hour)},
		{EventID: 4625, RecordID: 5, TimeCreated: firstBoot.Add(2*time.Hour + time.Minute)},
	}
	report := Collect(context.Background(), fixedProvider{snapshot: Snapshot{CollectionStatus: CollectionOK, Events: events}}, 24, 200, "workstation-standard", false)
	if report.CollectionStatus != CollectionOK || report.ReturnedCount != 4 {
		t.Fatalf("unexpected report: %#v", report)
	}
	if report.Events[0].EventID != 4608 || report.Events[1].EventID != 4624 || report.Events[2].EventID != 4608 {
		t.Fatalf("events not sorted chronologically: %#v", report.Events)
	}
	if report.Events[1].BootStartedAt == nil || !report.Events[1].BootStartedAt.Equal(firstBoot) {
		t.Fatalf("first session missing boot boundary: %#v", report.Events[1])
	}
	if report.Events[3].BootStartedAt == nil || !report.Events[3].BootStartedAt.Equal(firstBoot.Add(2*time.Hour)) {
		t.Fatalf("post-restart event has wrong boot boundary: %#v", report.Events[3])
	}
}

func TestCollectLeavesBootBoundaryUnknownWhenStartupEventIsMissing(t *testing.T) {
	event := Event{EventID: 4624, TimeCreated: time.Date(2026, 12, 11, 7, 0, 0, 0, time.UTC), TargetLogonID: "0x1"}
	report := Collect(context.Background(), fixedProvider{snapshot: Snapshot{CollectionStatus: CollectionOK, Events: []Event{event}}}, 24, 200, "workstation-standard", false)
	if len(report.Events) != 1 || report.Events[0].BootStartedAt != nil {
		t.Fatalf("boot boundary should remain unknown: %#v", report.Events)
	}
}

func TestEmptyHistoryDoesNotMeanNoActivity(t *testing.T) {
	report := Collect(context.Background(), fixedProvider{snapshot: Snapshot{CollectionStatus: CollectionOK}}, 24, 200, "workstation-standard", false)
	if report.CollectionStatus != CollectionOK || len(report.Events) != 0 {
		t.Fatalf("unexpected empty report: %#v", report)
	}
	if len(report.Warnings) == 0 || report.Warnings[0].Code != "no_matching_events" {
		t.Fatalf("missing no-events caveat: %#v", report.Warnings)
	}
}

func TestCollectKeepsTruncationVisible(t *testing.T) {
	report := Collect(context.Background(), fixedProvider{snapshot: Snapshot{CollectionStatus: CollectionOK, Truncated: true}}, 24, 200, "workstation-standard", false)
	if report.CollectionStatus != CollectionPartial || !report.Truncated {
		t.Fatalf("truncation was hidden: %#v", report)
	}
}

func TestLogonTypeNamesAreLocalizedAndExplicit(t *testing.T) {
	tests := map[uint32]string{
		0: "Sistema", 2: "Interactivo", 3: "Red", 4: "Lote", 5: "Servicio",
		7: "Desbloqueo", 8: "Red con credenciales en claro", 9: "Nuevas credenciales",
		10: "Interactivo remoto (RDP)", 11: "Interactivo en caché",
		12: "Interactivo remoto en caché", 13: "Desbloqueo en caché",
	}
	for value, want := range tests {
		if got := LogonTypeName(value); got != want {
			t.Errorf("LogonTypeName(%d) = %q, want %q", value, got, want)
		}
	}
	if got := LogonTypeName(999); got != "Desconocido" {
		t.Fatalf("unknown logon type = %q", got)
	}
}

func TestOnlyAllowlistedEventIDsAreQueried(t *testing.T) {
	for _, id := range []uint32{4608, 4612, 4616, 1100, 1102, 4624, 4625, 4634, 4647, 4648, 4672, 4720, 4722, 4725, 4726, 4732, 4733} {
		if !IsSupportedEventID(id, false) {
			t.Errorf("base event %d missing", id)
		}
	}
	if IsSupportedEventID(4688, false) {
		t.Fatal("process creation must require explicit opt-in")
	}
	if !IsSupportedEventID(4688, true) {
		t.Fatal("process creation opt-in missing")
	}
	for _, id := range []uint32{4663, 6416, 5156, 9999} {
		if IsSupportedEventID(id, true) {
			t.Errorf("event %d should not be queried in the first cut", id)
		}
	}
}
func TestAuditIntegrityAndClockEventsHaveExplicitMeaning(t *testing.T) {
	category, severity, summary, recommendation := EventDefinition(4612)
	if category != "audit_events_lost" || severity != "critical" || !strings.Contains(summary, "descartó") || !strings.Contains(recommendation, "huecos") {
		t.Fatalf("audit-loss event definition is unclear: %q %q %q %q", category, severity, summary, recommendation)
	}
	category, severity, summary, recommendation = EventDefinition(4616)
	if category != "system_time_changed" || severity != "review" || !strings.Contains(summary, "hora") || !strings.Contains(recommendation, "Windows Time") {
		t.Fatalf("clock-change event definition is unclear: %q %q %q %q", category, severity, summary, recommendation)
	}
}
func TestTokenElevationLabelsAreConservative(t *testing.T) {
	tests := map[string]string{"%%1936": "Completo", "%%1937": "Elevado", "%%1938": "Limitado", "unexpected": "Desconocido"}
	for value, want := range tests {
		if got := TokenElevationName(value); got != want {
			t.Errorf("TokenElevationName(%q) = %q, want %q", value, got, want)
		}
	}
}
