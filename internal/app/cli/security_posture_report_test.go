package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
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

func TestSecurityPostureReportLoadsDeclaredOrganizationProfile(t *testing.T) {
	fixture, err := os.ReadFile(filepath.Join("..", "..", "..", "examples", "contracts", "organization-security-profile.example.json"))
	if err != nil {
		t.Fatalf("read organization profile fixture: %v", err)
	}
	path := filepath.Join(t.TempDir(), "organization-profile.json")
	if err := os.WriteFile(path, fixture, 0o600); err != nil {
		t.Fatalf("write organization profile fixture: %v", err)
	}

	var stdout, stderr bytes.Buffer
	code := runSecurityPostureReportWithProvider(
		[]string{"security-posture-report", "--organization-profile", path, "--json"},
		&stdout, &stderr,
		fakeSecurityPostureProvider{},
	)
	if code != 0 {
		t.Fatalf("code = %d, stderr=%q", code, stderr.String())
	}
	var report securityposture.Report
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if report.OrganizationProfile == nil || report.OrganizationProfile.VerificationStatus != securityposture.OrganizationProfileDeclaredOnly {
		t.Fatalf("organization profile status = %#v", report.OrganizationProfile)
	}
	if report.ExecutionEnabled || report.MutationsApplied {
		t.Fatalf("organization profile report must remain read-only: %#v", report)
	}
	var fileSystem, processCreation *securityposture.Control
	for index := range report.Controls {
		switch report.Controls[index].ID {
		case "file-system":
			fileSystem = &report.Controls[index]
		case "process-creation":
			processCreation = &report.Controls[index]
		}
	}
	if fileSystem == nil || fileSystem.OrganizationIntent != securityposture.OrganizationIntentRequired ||
		fileSystem.OrganizationAlignment != securityposture.OrganizationAlignmentReviewRequired ||
		fileSystem.OrganizationScopeReference != "critical-business-folders" ||
		fileSystem.SuggestedSuccessAudit != nil || fileSystem.SuggestedFailureAudit != nil {
		t.Fatalf("file-system organization assessment = %#v", fileSystem)
	}
	if processCreation == nil || processCreation.OrganizationAlignment != securityposture.OrganizationAlignmentConflict {
		t.Fatalf("process-creation organization assessment = %#v", processCreation)
	}
	if !strings.Contains(strings.Join(report.Warnings, "\n"), "conflicto") {
		t.Fatalf("report warnings should explain policy conflict: %#v", report.Warnings)
	}
}

func TestSecurityPostureReportTextShowsOrganizationContextRecommendations(t *testing.T) {
	fixture, err := os.ReadFile(filepath.Join("..", "..", "..", "examples", "contracts", "organization-security-profile.example.json"))
	if err != nil {
		t.Fatalf("read organization profile fixture: %v", err)
	}
	path := filepath.Join(t.TempDir(), "organization-profile.json")
	if err := os.WriteFile(path, fixture, 0o600); err != nil {
		t.Fatalf("write organization profile fixture: %v", err)
	}
	var stdout, stderr bytes.Buffer
	code := runSecurityPostureReportWithProvider([]string{"security-posture-report", "--organization-profile", path}, &stdout, &stderr, fakeSecurityPostureProvider{})
	if code != 0 {
		t.Fatalf("code=%d stderr=%q", code, stderr.String())
	}
	output := stdout.String()
	for _, expected := range []string{"RECOMENDACIONES CONTEXTUALES PARA LA EMPRESA", "Delimitar la auditoría de datos críticos", "Verificar la retención central declarada", "Separar el bloqueo USB de la auditoría de uso", "Son revisiones basadas en el contexto declarado"} {
		if !strings.Contains(output, expected) {
			t.Errorf("human report missing %q: %s", expected, output)
		}
	}
	if !strings.Contains(output, "Cambios aplicados: no | ejecución habilitada: no") {
		t.Fatalf("human report must explicitly remain read-only: %s", output)
	}
}
func TestSecurityPostureReportRejectsMixingRoleAndOrganizationProfiles(t *testing.T) {
	for _, args := range [][]string{
		{"security-posture-report", "--profile", securityposture.ProfileServer, "--organization-profile", "unused.json"},
		{"security-posture-report", "--organization-profile", "unused.json", "--profile", securityposture.ProfileServer},
	} {
		var stdout, stderr bytes.Buffer
		code := runSecurityPostureReportWithProvider(args, &stdout, &stderr, fakeSecurityPostureProvider{})
		if code != 2 || !strings.Contains(stderr.String(), "combinar") && !strings.Contains(stderr.String(), "combinarlo") {
			t.Errorf("args=%v code=%d stderr=%q", args, code, stderr.String())
		}
	}
}
