package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/securityevidence"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/securityposture"
)

type fakeSecurityEvidenceProvider struct {
	snapshot         securityevidence.Snapshot
	err              error
	hours            int
	limit            int
	includeProcesses bool
}

func (provider *fakeSecurityEvidenceProvider) Snapshot(_ context.Context, hours, limit int, includeProcesses bool) (securityevidence.Snapshot, error) {
	provider.hours, provider.limit, provider.includeProcesses = hours, limit, includeProcesses
	return provider.snapshot, provider.err
}

func TestSecurityEvidenceReportJSONIsBoundedAndReadOnly(t *testing.T) {
	created := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	logonType := uint32(10)
	provider := &fakeSecurityEvidenceProvider{snapshot: securityevidence.Snapshot{
		Source:           "fixture",
		CollectionStatus: securityevidence.CollectionOK,
		InspectedCount:   2,
		Events: []securityevidence.Event{
			{EventID: 4624, RecordID: 2, TimeCreated: created, Category: "authentication_success", Severity: "info", Summary: "Inicio correcto", Target: &securityevidence.Identity{Name: "tecnico", Domain: "EMPRESA"}, TargetLogonID: "0x1234", LogonType: &logonType},
			{EventID: 4625, RecordID: 1, TimeCreated: created.Add(-time.Minute), Category: "authentication_failure", Severity: "warning", Summary: "Intento fallido"},
		},
	}}
	var stdout, stderr bytes.Buffer
	code := runSecurityEvidenceReportWithProvider([]string{"security-evidence-report", "--hours", "48", "--limit", "100", "--profile", securityposture.ProfileWorkstationShared, "--include-processes", "--json"}, &stdout, &stderr, provider)
	if code != 0 {
		t.Fatalf("code=%d stderr=%q", code, stderr.String())
	}
	if provider.hours != 48 || provider.limit != 100 || !provider.includeProcesses {
		t.Fatalf("provider options not forwarded: %#v", provider)
	}
	var report securityevidence.Report
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if report.CollectionStatus != securityevidence.CollectionOK || report.Profile != securityposture.ProfileWorkstationShared || report.ReturnedCount != 2 {
		t.Fatalf("unexpected report: %#v", report)
	}
	if report.MutationsApplied || report.ExecutionEnabled {
		t.Fatalf("report must remain read-only: %#v", report)
	}
	if report.Events[0].EventID != 4625 || report.Events[1].EventID != 4624 {
		t.Fatalf("events not chronological: %#v", report.Events)
	}
}

func TestSecurityEvidenceReportKeepsPermissionDeniedExplicit(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := runSecurityEvidenceReportWithProvider([]string{"security-evidence-report", "--json"}, &stdout, &stderr, &fakeSecurityEvidenceProvider{err: securityevidence.ErrPermissionDenied})
	if code != 0 {
		t.Fatalf("code=%d stderr=%q", code, stderr.String())
	}
	var report securityevidence.Report
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if report.CollectionStatus != securityevidence.CollectionPermissionDenied {
		t.Fatalf("status=%q", report.CollectionStatus)
	}
	if len(report.Warnings) == 0 || !strings.Contains(report.Warnings[0].Message, "no elevó") {
		t.Fatalf("permission message is unclear: %#v", report.Warnings)
	}
}

func TestSecurityEvidenceReportRejectsInvalidArguments(t *testing.T) {
	cases := [][]string{
		{"security-evidence-report", "--hours", "0"},
		{"security-evidence-report", "--hours", "169"},
		{"security-evidence-report", "--limit", "501"},
		{"security-evidence-report", "--profile", "unknown"},
		{"security-evidence-report", "--include-processes", "--include-processes"},
		{"security-evidence-report", "--json", "--json"},
		{"security-evidence-report", "--hours"},
		{"security-evidence-report", "--unknown"},
	}
	for _, args := range cases {
		var stdout, stderr bytes.Buffer
		if code := runSecurityEvidenceReportWithProvider(args, &stdout, &stderr, &fakeSecurityEvidenceProvider{}); code != 2 {
			t.Errorf("args=%v code=%d, want 2", args, code)
		}
	}
}

func TestSecurityEvidenceReportMapsUnsupportedProvider(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := runSecurityEvidenceReportWithProvider([]string{"security-evidence-report", "--json"}, &stdout, &stderr, &fakeSecurityEvidenceProvider{err: securityevidence.ErrUnsupported})
	if code != 0 {
		t.Fatalf("code=%d stderr=%q", code, stderr.String())
	}
	var report securityevidence.Report
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if report.CollectionStatus != securityevidence.CollectionUnsupported {
		t.Fatalf("status=%q", report.CollectionStatus)
	}
}

func TestSecurityEvidenceReportTextShowsLogonTypeAndReadOnlyState(t *testing.T) {
	logonType := uint32(10)
	provider := &fakeSecurityEvidenceProvider{snapshot: securityevidence.Snapshot{Source: "fixture", CollectionStatus: securityevidence.CollectionOK, Events: []securityevidence.Event{{EventID: 4624, TimeCreated: time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC), Category: "authentication_success", Severity: "info", Summary: "Inicio", Target: &securityevidence.Identity{Name: "tecnico"}, LogonType: &logonType, LogonTypeLabel: "Interactivo remoto (RDP)"}}}}
	var stdout, stderr bytes.Buffer
	code := runSecurityEvidenceReportWithProvider([]string{"security-evidence-report"}, &stdout, &stderr, provider)
	if code != 0 {
		t.Fatalf("code=%d stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Interactivo remoto (RDP)") || !strings.Contains(stdout.String(), "Cambios aplicados: no") {
		t.Fatalf("unexpected text report: %q", stdout.String())
	}
}

func TestSecurityEvidenceReportTextShowsClockAdjustment(t *testing.T) {
	previous := time.Date(2026, 12, 11, 9, 30, 0, 0, time.UTC)
	next := previous.Add(1250 * time.Millisecond)
	provider := &fakeSecurityEvidenceProvider{snapshot: securityevidence.Snapshot{
		Source:           "fixture",
		CollectionStatus: securityevidence.CollectionOK,
		Events: []securityevidence.Event{{
			EventID: 4616, TimeCreated: next, Category: "system_time_changed", Severity: "review",
			Summary: "Cambió la hora del sistema.", PreviousTime: &previous, NewTime: &next,
		}},
	}}
	var stdout, stderr bytes.Buffer
	code := runSecurityEvidenceReportWithProvider([]string{"security-evidence-report"}, &stdout, &stderr, provider)
	if code != 0 {
		t.Fatalf("code=%d stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Hora del sistema (UTC, anterior/nueva)") ||
		!strings.Contains(stdout.String(), previous.Format(time.RFC3339Nano)) ||
		!strings.Contains(stdout.String(), next.Format(time.RFC3339Nano)) {
		t.Fatalf("clock adjustment was not displayed: %q", stdout.String())
	}
}
func TestSecurityEvidenceReportDoesNotHideUnexpectedProviderErrors(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := runSecurityEvidenceReportWithProvider([]string{"security-evidence-report"}, &stdout, &stderr, &fakeSecurityEvidenceProvider{err: errors.New("native failure")})
	if code != 0 || !strings.Contains(stdout.String(), "unavailable") {
		t.Fatalf("code=%d out=%q err=%q", code, stdout.String(), stderr.String())
	}
}
