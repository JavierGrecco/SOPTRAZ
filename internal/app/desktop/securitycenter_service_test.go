package desktop

import (
	"context"
	"errors"
	"testing"
	"time"

	securityevidence "github.com/JavierGrecco/SOPTRAZ/internal/modules/securityevidence"
	securityposture "github.com/JavierGrecco/SOPTRAZ/internal/modules/securityposture"
)

type securityCenterRunnerFunc func(context.Context, SecurityCenterRequest) SecurityCenterReport

func desktopOrganizationProfile() securityposture.OrganizationProfile {
	return securityposture.OrganizationProfile{
		SchemaVersion: securityposture.OrganizationProfileSchemaVersion,
		ID:            "desktop-workstation-profile",
		Name:          "Perfil de estación empresarial",
		Version:       "1.0.0",
		BaseProfile:   securityposture.ProfileWorkstationStandard,
		Context: securityposture.OrganizationBusinessContext{
			DataSensitivity:            securityposture.DataSensitivityConfidential,
			RemovableMediaPolicy:       securityposture.RemovableMediaRestricted,
			SharedResourceRole:         securityposture.SharedResourcesClient,
			CentralLogStrategy:         securityposture.CentralLogCentralized,
			TargetCentralRetentionDays: 90,
		},
		Controls: []securityposture.OrganizationControlIntent{{
			ID: "logon", Intent: securityposture.OrganizationIntentRequired,
			Rationale: "La empresa requiere trazabilidad de autenticación.",
		}},
	}
}

func (runner securityCenterRunnerFunc) Collect(ctx context.Context, request SecurityCenterRequest) SecurityCenterReport {
	return runner(ctx, request)
}

func TestNormalizeSecurityCenterRequestUsesConservativeDefaults(t *testing.T) {
	request, err := NormalizeSecurityCenterRequest(SecurityCenterRequest{})
	if err != nil {
		t.Fatalf("NormalizeSecurityCenterRequest: %v", err)
	}
	if request.Profile != securityposture.ProfileWorkstationStandard ||
		request.WindowHours != securityevidence.DefaultWindowHours ||
		request.Limit != securityevidence.DefaultLimit ||
		request.IncludeProcesses ||
		request.ProcessCollectionAcknowledged {
		t.Fatalf("normalized request = %#v, want standard defaults and processes disabled", request)
	}
}

func TestNormalizeSecurityCenterRequestRequiresExplicitProcessAcknowledgement(t *testing.T) {
	request := SecurityCenterRequest{IncludeProcesses: true}
	if _, err := NormalizeSecurityCenterRequest(request); !errors.Is(err, ErrSecurityCenterProcessConsentRequired) {
		t.Fatalf("request without acknowledgement error = %v", err)
	}
	request.ProcessCollectionAcknowledged = true
	normalized, err := NormalizeSecurityCenterRequest(request)
	if err != nil || !normalized.IncludeProcesses || !normalized.ProcessCollectionAcknowledged {
		t.Fatalf("acknowledged request = %#v, error = %v", normalized, err)
	}
}

func TestNormalizeSecurityCenterRequestRejectsOutOfRangeOptions(t *testing.T) {
	if _, err := NormalizeSecurityCenterRequest(SecurityCenterRequest{Profile: "unknown"}); !errors.Is(err, ErrSecurityCenterInvalidProfile) {
		t.Fatalf("invalid profile error = %v", err)
	}
	if _, err := NormalizeSecurityCenterRequest(SecurityCenterRequest{WindowHours: securityevidence.MaxWindowHours + 1}); !errors.Is(err, ErrSecurityCenterInvalidWindow) {
		t.Fatalf("invalid window error = %v", err)
	}
	if _, err := NormalizeSecurityCenterRequest(SecurityCenterRequest{Limit: securityevidence.MaxLimit + 1}); !errors.Is(err, ErrSecurityCenterInvalidLimit) {
		t.Fatalf("invalid limit error = %v", err)
	}
}

func TestSecurityCenterServiceCollectsSeparateReadOnlyReports(t *testing.T) {
	received := make(chan SecurityCenterRequest, 1)
	service, err := NewSecurityCenterService(securityCenterRunnerFunc(func(_ context.Context, request SecurityCenterRequest) SecurityCenterReport {
		received <- request
		return SecurityCenterReport{
			CurrentPosture: securityposture.Report{CollectionStatus: securityposture.StatusUnsupported},
			HistoricalEvidence: securityevidence.Report{
				CollectionStatus: securityevidence.CollectionUnsupported,
				Events:           []securityevidence.Event{},
			},
		}
	}))
	if err != nil {
		t.Fatalf("NewSecurityCenterService: %v", err)
	}
	defer service.Close()

	started, err := service.StartSecurityCenter(SecurityCenterRequest{})
	if err != nil {
		t.Fatalf("StartSecurityCenter: %v", err)
	}
	if started.ID == "" || started.Status != SecurityCenterJobRunning {
		t.Fatalf("started job = %#v, want running job with ID", started)
	}
	request := <-received
	if request.Profile != securityposture.ProfileWorkstationStandard ||
		request.WindowHours != securityevidence.DefaultWindowHours ||
		request.IncludeProcesses {
		t.Fatalf("runner request = %#v, want normalized defaults and processes disabled", request)
	}

	completed := waitForSecurityCenterStatus(t, service, started.ID, SecurityCenterJobCompleted)
	if completed.Report == nil {
		t.Fatal("completed report is nil")
	}
	if completed.Report.CurrentPosture.CollectionStatus != securityposture.StatusUnsupported ||
		completed.Report.HistoricalEvidence.CollectionStatus != securityevidence.CollectionUnsupported {
		t.Fatalf("the two source statuses were not preserved separately: %#v", completed.Report)
	}
}

func TestSecurityCenterServiceRejectsParallelCollectionAndCancels(t *testing.T) {
	entered := make(chan struct{})
	service, err := NewSecurityCenterService(securityCenterRunnerFunc(func(ctx context.Context, _ SecurityCenterRequest) SecurityCenterReport {
		close(entered)
		<-ctx.Done()
		return SecurityCenterReport{}
	}))
	if err != nil {
		t.Fatalf("NewSecurityCenterService: %v", err)
	}
	defer service.Close()

	started, err := service.StartSecurityCenter(SecurityCenterRequest{})
	if err != nil {
		t.Fatalf("StartSecurityCenter: %v", err)
	}
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("security center runner did not start")
	}
	if _, err := service.StartSecurityCenter(SecurityCenterRequest{}); !errors.Is(err, ErrSecurityCenterAlreadyRunning) {
		t.Fatalf("second StartSecurityCenter error = %v", err)
	}
	if err := service.CancelSecurityCenter(started.ID); err != nil {
		t.Fatalf("CancelSecurityCenter: %v", err)
	}
	cancelled := waitForSecurityCenterStatus(t, service, started.ID, SecurityCenterJobCancelled)
	if cancelled.Report == nil {
		t.Fatal("cancelled job should preserve its partial report")
	}
	if err := service.CancelSecurityCenter(started.ID); !errors.Is(err, ErrSecurityCenterJobNotRunning) {
		t.Fatalf("second cancellation error = %v", err)
	}
}

func TestSecurityCenterServiceReturnsDeepCopiesOfSensitiveEvidence(t *testing.T) {
	eventAt := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	actor := &securityevidence.Identity{Name: "technician"}
	success := true
	profile := desktopOrganizationProfile()
	service, err := NewSecurityCenterService(securityCenterRunnerFunc(func(context.Context, SecurityCenterRequest) SecurityCenterReport {
		return SecurityCenterReport{
			Request: SecurityCenterRequest{OrganizationProfile: &profile},
			CurrentPosture: securityposture.Report{
				Controls: []securityposture.Control{{ID: "logon", SuccessAudited: &success}},
				OrganizationContextConsiderations: []securityposture.OrganizationContextConsideration{{
					ID:              "central-retention-verification",
					ValidationSteps: []string{"Comprobar retención efectiva."},
					RelatedControls: []string{"logon", "audit-policy-change"},
				}},
				OrganizationProfile: &securityposture.OrganizationProfileSummary{
					ID: "profile", Name: "Profile", Version: "1.0.0",
					VerificationStatus: securityposture.OrganizationProfileDeclaredOnly,
				},
			},
			HistoricalEvidence: securityevidence.Report{
				EventIDsQueried: []uint32{4624},
				Events: []securityevidence.Event{{
					EventID: 4624, Actor: actor, TimeCreated: eventAt,
				}},
			},
		}
	}))
	if err != nil {
		t.Fatalf("NewSecurityCenterService: %v", err)
	}
	defer service.Close()

	started, err := service.StartSecurityCenter(SecurityCenterRequest{})
	if err != nil {
		t.Fatalf("StartSecurityCenter: %v", err)
	}
	waitForSecurityCenterStatus(t, service, started.ID, SecurityCenterJobCompleted)

	first, err := service.GetSecurityCenterJob(started.ID)
	if err != nil {
		t.Fatalf("GetSecurityCenterJob: %v", err)
	}
	first.Report.CurrentPosture.Controls[0].SuccessAudited = nil
	first.Report.HistoricalEvidence.Events[0].Actor.Name = "modified"
	first.Report.HistoricalEvidence.Events[0].TimeCreated = time.Time{}
	first.Report.HistoricalEvidence.EventIDsQueried[0] = 9999
	first.Report.CurrentPosture.OrganizationProfile.Name = "modified"
	first.Report.CurrentPosture.OrganizationContextConsiderations[0].ValidationSteps[0] = "modified"
	first.Report.CurrentPosture.OrganizationContextConsiderations[0].RelatedControls[0] = "modified"
	first.Report.Request.OrganizationProfile.Name = "modified"
	first.Report.Request.OrganizationProfile.Controls[0].Rationale = "modified"

	second, err := service.GetSecurityCenterJob(started.ID)
	if err != nil {
		t.Fatalf("second GetSecurityCenterJob: %v", err)
	}
	event := second.Report.HistoricalEvidence.Events[0]
	if second.Report.CurrentPosture.Controls[0].SuccessAudited == nil ||
		!(*second.Report.CurrentPosture.Controls[0].SuccessAudited) ||
		event.Actor == nil || event.Actor.Name != "technician" ||
		!event.TimeCreated.Equal(eventAt) ||
		second.Report.HistoricalEvidence.EventIDsQueried[0] != 4624 ||
		second.Report.CurrentPosture.OrganizationProfile == nil ||
		second.Report.CurrentPosture.OrganizationProfile.Name != "Profile" ||
		second.Report.CurrentPosture.OrganizationContextConsiderations[0].ValidationSteps[0] != "Comprobar retención efectiva." ||
		second.Report.CurrentPosture.OrganizationContextConsiderations[0].RelatedControls[0] != "logon" ||
		second.Report.Request.OrganizationProfile == nil ||
		second.Report.Request.OrganizationProfile.Name != "Perfil de estación empresarial" ||
		len(second.Report.Request.OrganizationProfile.Controls) != 1 ||
		second.Report.Request.OrganizationProfile.Controls[0].Rationale != "La empresa requiere trazabilidad de autenticación." {
		t.Fatalf("caller mutation leaked into in-memory history: %#v", second.Report)
	}
}

func TestSecurityCenterServiceShutdownCancelsAndRejectsNewWork(t *testing.T) {
	entered := make(chan struct{})
	service, err := NewSecurityCenterService(securityCenterRunnerFunc(func(ctx context.Context, _ SecurityCenterRequest) SecurityCenterReport {
		close(entered)
		<-ctx.Done()
		return SecurityCenterReport{}
	}))
	if err != nil {
		t.Fatalf("NewSecurityCenterService: %v", err)
	}
	started, err := service.StartSecurityCenter(SecurityCenterRequest{})
	if err != nil {
		t.Fatalf("StartSecurityCenter: %v", err)
	}
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("security center runner did not start")
	}
	if err := service.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	waitForSecurityCenterStatus(t, service, started.ID, SecurityCenterJobCancelled)
	if _, err := service.StartSecurityCenter(SecurityCenterRequest{}); !errors.Is(err, ErrSecurityCenterServiceClosed) {
		t.Fatalf("StartSecurityCenter after Close error = %v", err)
	}
}

func waitForSecurityCenterStatus(t *testing.T, service *SecurityCenterService, id string, status SecurityCenterJobStatus) SecurityCenterJob {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		job, err := service.GetSecurityCenterJob(id)
		if err != nil {
			t.Fatalf("GetSecurityCenterJob(%q): %v", id, err)
		}
		if job.Status == status {
			return job
		}
		time.Sleep(time.Millisecond)
	}
	job, err := service.GetSecurityCenterJob(id)
	if err != nil {
		t.Fatalf("GetSecurityCenterJob(%q) after timeout: %v", id, err)
	}
	t.Fatalf("job status = %q, want %q", job.Status, status)
	return SecurityCenterJob{}
}

func TestNormalizeSecurityCenterRequestValidatesAndCopiesOrganizationProfile(t *testing.T) {
	profile := desktopOrganizationProfile()
	request, err := NormalizeSecurityCenterRequest(SecurityCenterRequest{OrganizationProfile: &profile})
	if err != nil {
		t.Fatalf("NormalizeSecurityCenterRequest: %v", err)
	}
	if request.Profile != profile.BaseProfile || request.OrganizationProfile == nil {
		t.Fatalf("normalized organization request = %#v", request)
	}
	if request.OrganizationProfile == &profile {
		t.Fatal("normalized request must own an immutable snapshot of the organization profile")
	}
	profile.Controls[0].Rationale = "El llamador modificó el perfil después de normalizarlo."
	if request.OrganizationProfile.Controls[0].Rationale != "La empresa requiere trazabilidad de autenticación." {
		t.Fatal("caller mutation leaked into normalized organization profile")
	}

	mismatched := desktopOrganizationProfile()
	if _, err := NormalizeSecurityCenterRequest(SecurityCenterRequest{
		Profile: securityposture.ProfileServer, OrganizationProfile: &mismatched,
	}); !errors.Is(err, ErrSecurityCenterInvalidOrganizationProfile) {
		t.Fatalf("mismatched profile error = %v", err)
	}
	invalid := desktopOrganizationProfile()
	invalid.Version = "01.0.0"
	if _, err := NormalizeSecurityCenterRequest(SecurityCenterRequest{OrganizationProfile: &invalid}); !errors.Is(err, ErrSecurityCenterInvalidOrganizationProfile) {
		t.Fatalf("invalid organization profile error = %v", err)
	}
}
