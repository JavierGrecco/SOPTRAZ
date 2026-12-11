package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/securityposture"
)

type fakeSecurityPostureProvider struct {
	snapshot securityposture.Snapshot
	err      error
}

func (provider fakeSecurityPostureProvider) Snapshot(context.Context) (securityposture.Snapshot, error) {
	return provider.snapshot, provider.err
}

func boolPointer(value bool) *bool { return &value }

func TestSecurityPostureReportJSONIncludesRecommendationsAndNoMutations(t *testing.T) {
	provider := fakeSecurityPostureProvider{snapshot: securityposture.Snapshot{
		Source:           "fixture",
		PolicyScope:      "system",
		CollectionStatus: securityposture.StatusOK,
		Policies: []securityposture.PolicyObservation{
			{ID: "logon", SuccessAudited: boolPointer(true), FailureAudited: boolPointer(false), Status: securityposture.ObservationKnown},
		},
	}}
	var stdout, stderr bytes.Buffer
	code := runSecurityPostureReportWithProvider([]string{"security-posture-report", "--profile", securityposture.ProfileWorkstationShared, "--json"}, &stdout, &stderr, provider)
	if code != 0 {
		t.Fatalf("code = %d, stderr=%q", code, stderr.String())
	}
	var report securityposture.Report
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if report.Profile != securityposture.ProfileWorkstationShared || report.CollectionStatus != securityposture.StatusPartial {
		t.Fatalf("unexpected report metadata: %#v", report)
	}
	if report.ExecutionEnabled || report.MutationsApplied {
		t.Fatalf("report must remain read-only: %#v", report)
	}
	var logon *securityposture.Control
	for index := range report.Controls {
		if report.Controls[index].ID == "logon" {
			logon = &report.Controls[index]
			break
		}
	}
	if logon == nil || logon.CurrentState != securityposture.StateConfigured || logon.Recommendation != securityposture.DecisionRecommended {
		t.Fatalf("logon control = %#v", logon)
	}
	if logon.Priority != securityposture.PriorityBaseline {
		t.Fatalf("logon priority = %q, want baseline", logon.Priority)
	}
	if logon.RecommendationCoverage != securityposture.CoveragePartial {
		t.Fatalf("logon recommendation coverage = %q, want partial", logon.RecommendationCoverage)
	}
	if !strings.Contains(stdout.String(), `"suggested_success_audit": true`) || !strings.Contains(stdout.String(), `"suggested_failure_audit": true`) {
		t.Fatal("report must expose suggested success/failure settings")
	}
}

func TestSecurityPostureReportKeepsPermissionDeniedExplicit(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := runSecurityPostureReportWithProvider(
		[]string{"security-posture-report", "--json"},
		&stdout, &stderr,
		fakeSecurityPostureProvider{err: securityposture.ErrPermissionDenied},
	)
	if code != 0 {
		t.Fatalf("code = %d, stderr=%q", code, stderr.String())
	}
	var report securityposture.Report
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if report.CollectionStatus != securityposture.StatusPermissionDenied {
		t.Fatalf("status = %q", report.CollectionStatus)
	}
	for _, control := range report.Controls {
		if control.CurrentState != securityposture.StateUnknown || control.SuccessAudited != nil || control.FailureAudited != nil {
			t.Fatalf("permission denial was not preserved as unknown: %#v", control)
		}
	}
}

func TestSecurityPostureReportRejectsUnknownProfileAndOptions(t *testing.T) {
	for _, args := range [][]string{
		{"security-posture-report", "--profile", "unknown"},
		{"security-posture-report", "--profile"},
		{"security-posture-report", "--profile", securityposture.ProfileServer, "--profile", securityposture.ProfileServer},
		{"security-posture-report", "--json", "--json"},
		{"security-posture-report", "--unknown"},
	} {
		var stdout, stderr bytes.Buffer
		code := runSecurityPostureReportWithProvider(args, &stdout, &stderr, fakeSecurityPostureProvider{})
		if code != 2 {
			t.Errorf("args=%v code=%d, want 2", args, code)
		}
	}
}

func TestSecurityPostureReportMapsUnsupportedPlatform(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := runSecurityPostureReportWithProvider(
		[]string{"security-posture-report", "--json"},
		&stdout, &stderr,
		fakeSecurityPostureProvider{err: securityposture.ErrUnsupported},
	)
	if code != 0 {
		t.Fatalf("code = %d, stderr=%q", code, stderr.String())
	}
	var report securityposture.Report
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if report.CollectionStatus != securityposture.StatusUnsupported {
		t.Fatalf("status = %q", report.CollectionStatus)
	}
}

func TestSecurityPostureReportDoesNotHideProviderErrors(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := runSecurityPostureReportWithProvider(
		[]string{"security-posture-report"},
		&stdout, &stderr,
		fakeSecurityPostureProvider{err: errors.New("native failure")},
	)
	if code != 0 || !strings.Contains(stdout.String(), "Estado de consulta: unavailable") {
		t.Fatalf("code=%d output=%q stderr=%q", code, stdout.String(), stderr.String())
	}
}

func TestSecurityPostureReportTextShowsSuggestedSettings(t *testing.T) {
	provider := fakeSecurityPostureProvider{snapshot: securityposture.Snapshot{
		Source: "fixture", PolicyScope: "system", CollectionStatus: securityposture.StatusOK,
		Policies: []securityposture.PolicyObservation{
			{ID: "logon", SuccessAudited: boolPointer(false), FailureAudited: boolPointer(false), Status: securityposture.ObservationKnown},
		},
	}}
	var stdout, stderr bytes.Buffer
	code := runSecurityPostureReportWithProvider([]string{"security-posture-report", "--profile", securityposture.ProfileWorkstationShared}, &stdout, &stderr, provider)
	if code != 0 {
		t.Fatalf("code=%d stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Prioridad de atención: base para este perfil") {
		t.Fatalf("missing attention priority: %q", stdout.String())
	}
	if !strings.Contains(stdout.String(), "Cobertura del objetivo: brecha: no cubre el objetivo sugerido") {
		t.Fatalf("missing recommendation coverage: %q", stdout.String())
	}
	if !strings.Contains(stdout.String(), "Configuración orientativa (no aplicada): éxitos sí | fallos sí") {
		t.Fatalf("suggested settings missing: %q", stdout.String())
	}
}
