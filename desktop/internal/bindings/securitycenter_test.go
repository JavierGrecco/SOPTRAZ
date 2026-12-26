package bindings

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	coredesktop "github.com/JavierGrecco/SOPTRAZ/internal/app/desktop"
	securityposture "github.com/JavierGrecco/SOPTRAZ/internal/modules/securityposture"
	"github.com/wailsapp/wails/v3/pkg/application"
)

type securityCenterRunnerFunc func(context.Context, coredesktop.SecurityCenterRequest) coredesktop.SecurityCenterReport

func (runner securityCenterRunnerFunc) Collect(
	ctx context.Context,
	request coredesktop.SecurityCenterRequest,
) coredesktop.SecurityCenterReport {
	return runner(ctx, request)
}

func TestSecurityCenterBindingRequiresStartup(t *testing.T) {
	binding := NewSecurityCenterBindingWithRunner(nil)
	if err := binding.ServiceStartup(context.Background(), application.ServiceOptions{}); !errors.Is(err, coredesktop.ErrSecurityCenterRunnerRequired) {
		t.Fatalf("ServiceStartup error = %v, want ErrSecurityCenterRunnerRequired", err)
	}
	if _, err := binding.StartSecurityCenter(coredesktop.SecurityCenterRequest{}); !errors.Is(err, ErrBindingNotStarted) {
		t.Fatalf("StartSecurityCenter before startup error = %v, want ErrBindingNotStarted", err)
	}
}

func TestSecurityCenterBindingExposesStartGetAndCancel(t *testing.T) {
	binding := NewSecurityCenterBindingWithRunner(securityCenterRunnerFunc(func(
		context.Context,
		coredesktop.SecurityCenterRequest,
	) coredesktop.SecurityCenterReport {
		return coredesktop.SecurityCenterReport{}
	}))
	if err := binding.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatalf("ServiceStartup: %v", err)
	}
	if err := binding.ServiceStartup(context.Background(), application.ServiceOptions{}); !errors.Is(err, ErrBindingStarted) {
		t.Fatalf("second ServiceStartup error = %v, want ErrBindingStarted", err)
	}

	started, err := binding.StartSecurityCenter(coredesktop.SecurityCenterRequest{})
	if err != nil {
		t.Fatalf("StartSecurityCenter: %v", err)
	}
	if started.ID == "" || started.Status != coredesktop.SecurityCenterJobRunning {
		t.Fatalf("started job = %#v, want running job with ID", started)
	}
	completed := waitForSecurityCenterBindingStatus(t, binding, started.ID, coredesktop.SecurityCenterJobCompleted)
	if completed.Report == nil {
		t.Fatal("completed report is nil")
	}
	if err := binding.CancelSecurityCenter(started.ID); !errors.Is(err, coredesktop.ErrSecurityCenterJobNotRunning) {
		t.Fatalf("CancelSecurityCenter completed job error = %v", err)
	}
	if err := binding.ServiceShutdown(); err != nil {
		t.Fatalf("ServiceShutdown: %v", err)
	}
	if _, err := binding.StartSecurityCenter(coredesktop.SecurityCenterRequest{}); !errors.Is(err, ErrBindingNotStarted) {
		t.Fatalf("StartSecurityCenter after shutdown error = %v", err)
	}
}

func TestSecurityCenterBindingShutdownCancelsActiveCollection(t *testing.T) {
	entered := make(chan struct{})
	binding := NewSecurityCenterBindingWithRunner(securityCenterRunnerFunc(func(
		ctx context.Context,
		_ coredesktop.SecurityCenterRequest,
	) coredesktop.SecurityCenterReport {
		close(entered)
		<-ctx.Done()
		return coredesktop.SecurityCenterReport{}
	}))
	if err := binding.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatalf("ServiceStartup: %v", err)
	}
	started, err := binding.StartSecurityCenter(coredesktop.SecurityCenterRequest{})
	if err != nil {
		t.Fatalf("StartSecurityCenter: %v", err)
	}
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("security center collection did not start")
	}
	if err := binding.ServiceShutdown(); err != nil {
		t.Fatalf("ServiceShutdown: %v", err)
	}
	if _, err := binding.GetSecurityCenterJob(started.ID); !errors.Is(err, ErrBindingNotStarted) {
		t.Fatalf("GetSecurityCenterJob after shutdown error = %v", err)
	}
}

func TestSecurityCenterBindingManagesLocalOrganizationProfileVersions(t *testing.T) {
	store, err := coredesktop.NewOrganizationProfileStoreAt(t.TempDir())
	if err != nil {
		t.Fatalf("NewOrganizationProfileStoreAt: %v", err)
	}
	binding := NewSecurityCenterBindingWithProfileStore(
		securityCenterRunnerFunc(func(
			context.Context,
			coredesktop.SecurityCenterRequest,
		) coredesktop.SecurityCenterReport {
			return coredesktop.SecurityCenterReport{}
		}),
		store,
	)
	if err := binding.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatalf("ServiceStartup: %v", err)
	}
	defer binding.ServiceShutdown()

	empty, err := binding.ListOrganizationProfiles()
	if err != nil || len(empty) != 0 {
		t.Fatalf("initial profile list = %#v, error=%v", empty, err)
	}
	profile := securityposture.OrganizationProfile{
		SchemaVersion: securityposture.OrganizationProfileSchemaVersion,
		ID:            "company-workstation",
		Name:          "Estaciones de la empresa",
		Version:       "1.0.0",
		BaseProfile:   securityposture.ProfileWorkstationStandard,
		Context: securityposture.OrganizationBusinessContext{
			DataSensitivity:            securityposture.DataSensitivityConfidential,
			RemovableMediaPolicy:       securityposture.RemovableMediaRestricted,
			SharedResourceRole:         securityposture.SharedResourcesClient,
			CentralLogStrategy:         securityposture.CentralLogCentralized,
			TargetCentralRetentionDays: 90,
		},
	}
	saved, err := binding.SaveOrganizationProfile(profile)
	if err != nil {
		t.Fatalf("SaveOrganizationProfile: %v", err)
	}
	if saved.Profile.ID != profile.ID || saved.Profile.Version != profile.Version {
		t.Fatalf("saved record = %#v", saved)
	}
	listed, err := binding.ListOrganizationProfiles()
	if err != nil || len(listed) != 1 {
		t.Fatalf("profile list = %#v, error=%v", listed, err)
	}

	exported, err := json.Marshal(profile)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	imported, err := binding.ImportOrganizationProfile(string(exported))
	if err != nil {
		t.Fatalf("ImportOrganizationProfile identical version: %v", err)
	}
	if imported.Profile.ID != profile.ID {
		t.Fatalf("imported record = %#v", imported)
	}
	if err := binding.DeleteOrganizationProfile(profile.ID, profile.Version); err != nil {
		t.Fatalf("DeleteOrganizationProfile: %v", err)
	}
	afterDelete, err := binding.ListOrganizationProfiles()
	if err != nil || len(afterDelete) != 0 {
		t.Fatalf("profile list after deletion = %#v, error=%v", afterDelete, err)
	}
}

func TestSecurityCenterBindingProfileLibraryRequiresStartup(t *testing.T) {
	binding := NewSecurityCenterBindingWithRunner(nil)
	if _, err := binding.ListOrganizationProfiles(); !errors.Is(err, ErrBindingNotStarted) {
		t.Fatalf("ListOrganizationProfiles before startup error = %v", err)
	}
	if _, err := binding.SaveOrganizationProfile(securityposture.OrganizationProfile{}); !errors.Is(err, ErrBindingNotStarted) {
		t.Fatalf("SaveOrganizationProfile before startup error = %v", err)
	}
	if err := binding.DeleteOrganizationProfile("company-workstation", "1.0.0"); !errors.Is(err, ErrBindingNotStarted) {
		t.Fatalf("DeleteOrganizationProfile before startup error = %v", err)
	}
}

func waitForSecurityCenterBindingStatus(
	t *testing.T,
	binding *SecurityCenterBinding,
	id string,
	status coredesktop.SecurityCenterJobStatus,
) coredesktop.SecurityCenterJob {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		job, err := binding.GetSecurityCenterJob(id)
		if err != nil {
			t.Fatalf("GetSecurityCenterJob(%q): %v", id, err)
		}
		if job.Status == status {
			return job
		}
		time.Sleep(time.Millisecond)
	}
	job, err := binding.GetSecurityCenterJob(id)
	if err != nil {
		t.Fatalf("GetSecurityCenterJob(%q) after timeout: %v", id, err)
	}
	t.Fatalf("job status = %q, want %q", job.Status, status)
	return coredesktop.SecurityCenterJob{}
}
