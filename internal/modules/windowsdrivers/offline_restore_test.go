package windowsdrivers

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsoffline"
)

type fakeOfflinePackageInstaller struct {
	calls    int
	image    string
	infPath  string
	exitCode int
	err      error
}

func (fake *fakeOfflinePackageInstaller) AddDriver(_ context.Context, imageRoot, infPath string) (int, error) {
	fake.calls++
	fake.image = imageRoot
	fake.infPath = infPath
	return fake.exitCode, fake.err
}

func validOfflineRestoreDependencies(
	selection windowsoffline.SelectionReport,
	installer OfflinePackageInstaller,
) OfflineRestoreDependencies {
	return OfflineRestoreDependencies{
		Installer: installer,
		ResolveSelection: func(context.Context, string) (windowsoffline.SelectionReport, error) {
			return selection, nil
		},
		VerifyBundleSource: func(context.Context, string, string, string, string) error {
			return nil
		},
		VerifyOfflineTarget: func(context.Context, string) error {
			return nil
		},
		BundleScope: DestinationScopeOtherDisk,
	}
}

func TestRestoreINFPackageOfflineRequiresExplicitApproval(t *testing.T) {
	selection := testSelectionReport()
	installer := &fakeOfflinePackageInstaller{}
	_, err := RestoreINFPackageOffline(
		context.Background(), selection, buildVerifiedDriverBundle(t),
		"Display/driver.inf", false,
		validOfflineRestoreDependencies(selection, installer),
	)
	if !errors.Is(err, ErrRestoreApprovalRequired) || installer.calls != 0 {
		t.Fatalf("unapproved offline restore reached DISM: err=%v calls=%d", err, installer.calls)
	}
}

func TestRestoreINFPackageOfflineAddsOneVerifiedINFToSelectedImage(t *testing.T) {
	selection := testSelectionReport()
	installer := &fakeOfflinePackageInstaller{}
	bundle := buildVerifiedDriverBundle(t)
	report, err := RestoreINFPackageOffline(
		context.Background(), selection, bundle,
		"Display/driver.inf", true,
		validOfflineRestoreDependencies(selection, installer),
	)
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != RestoreStatusDISMCompleted ||
		!report.DriverStoreServicingCompleted ||
		report.DeviceActivationConfirmed || report.OperatingSystemBootVerified ||
		report.AutomaticRebootEnabled || !report.MutationsApplied ||
		report.MutationState != "completed" ||
		report.BundleFilesVerified != 3 || report.BundleBytesVerified == 0 ||
		installer.calls != 1 || installer.image != selection.Volume.Ref ||
		installer.infPath != filepath.Join(bundle, "Display", "driver.inf") {
		t.Fatalf("unexpected offline restore report: %#v installer=%#v", report, installer)
	}
}

func TestRestoreINFPackageOfflineRejectsBundleOnUnverifiedSource(t *testing.T) {
	selection := testSelectionReport()
	installer := &fakeOfflinePackageInstaller{}
	deps := validOfflineRestoreDependencies(selection, installer)
	deps.VerifyBundleSource = func(context.Context, string, string, string, string) error {
		return errors.New("bundle is on the Windows target disk's same partition")
	}
	_, err := RestoreINFPackageOffline(
		context.Background(), selection, buildVerifiedDriverBundle(t),
		"Display/driver.inf", true, deps,
	)
	if !errors.Is(err, ErrRestoreBundleSourceInvalid) || installer.calls != 0 {
		t.Fatalf("unverified bundle source reached DISM: err=%v calls=%d", err, installer.calls)
	}
}

func TestRestoreINFPackageOfflineRejectsRunningWindowsImage(t *testing.T) {
	selection := testSelectionReport()
	installer := &fakeOfflinePackageInstaller{}
	deps := validOfflineRestoreDependencies(selection, installer)
	deps.VerifyOfflineTarget = func(context.Context, string) error {
		return ErrRestoreTargetIsRunning
	}
	_, err := RestoreINFPackageOffline(
		context.Background(), selection, buildVerifiedDriverBundle(t),
		"Display/driver.inf", true, deps,
	)
	if !errors.Is(err, ErrRestoreTargetUnverified) || installer.calls != 0 {
		t.Fatalf("running Windows image reached DISM: err=%v calls=%d", err, installer.calls)
	}
}

func TestRestoreINFPackageOfflineRevalidatesTargetImmediatelyBeforeDISM(t *testing.T) {
	selection := testSelectionReport()
	installer := &fakeOfflinePackageInstaller{}
	deps := validOfflineRestoreDependencies(selection, installer)
	verifyCalls := 0
	deps.VerifyOfflineTarget = func(context.Context, string) error {
		verifyCalls++
		if verifyCalls == 2 {
			return ErrRestoreTargetIsRunning
		}
		return nil
	}
	_, err := RestoreINFPackageOffline(
		context.Background(), selection, buildVerifiedDriverBundle(t),
		"Display/driver.inf", true, deps,
	)
	if !errors.Is(err, ErrRestoreTargetUnverified) || verifyCalls != 2 || installer.calls != 0 {
		t.Fatalf("changed running-volume identity reached DISM: err=%v verifyCalls=%d installs=%d",
			err, verifyCalls, installer.calls)
	}
}

func TestRestoreINFPackageOfflineRevalidatesBundleSourceImmediatelyBeforeDISM(t *testing.T) {
	selection := testSelectionReport()
	installer := &fakeOfflinePackageInstaller{}
	deps := validOfflineRestoreDependencies(selection, installer)
	verifyCalls := 0
	deps.VerifyBundleSource = func(context.Context, string, string, string, string) error {
		verifyCalls++
		if verifyCalls == 3 {
			return errors.New("bundle volume changed after final hash verification")
		}
		return nil
	}
	_, err := RestoreINFPackageOffline(
		context.Background(), selection, buildVerifiedDriverBundle(t),
		"Display/driver.inf", true, deps,
	)
	if !errors.Is(err, ErrRestoreBundleSourceInvalid) || verifyCalls != 3 || installer.calls != 0 {
		t.Fatalf("changed bundle source reached DISM: err=%v verifyCalls=%d installs=%d",
			err, verifyCalls, installer.calls)
	}
}

func TestRestoreINFPackageOfflineRejectsTamperedBundle(t *testing.T) {
	selection := testSelectionReport()
	installer := &fakeOfflinePackageInstaller{}
	bundle := buildVerifiedDriverBundle(t)
	if err := os.WriteFile(filepath.Join(bundle, "Display", "driver.inf"), []byte("tampered"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := RestoreINFPackageOffline(
		context.Background(), selection, bundle,
		"Display/driver.inf", true,
		validOfflineRestoreDependencies(selection, installer),
	)
	if !errors.Is(err, ErrRestoreBundleInvalid) || installer.calls != 0 {
		t.Fatalf("tampered package reached DISM: err=%v calls=%d", err, installer.calls)
	}
}

func TestRestoreINFPackageOfflineReportsMutationUncertainty(t *testing.T) {
	selection := testSelectionReport()
	installer := &fakeOfflinePackageInstaller{exitCode: 5}
	report, err := RestoreINFPackageOffline(
		context.Background(), selection, buildVerifiedDriverBundle(t),
		"Display/driver.inf", true,
		validOfflineRestoreDependencies(selection, installer),
	)
	if !errors.Is(err, ErrRestoreFailed) || report.Status != RestoreStatusFailed ||
		report.MutationState != "may_have_occurred" || report.AutomaticRebootEnabled ||
		installer.calls != 1 {
		t.Fatalf("DISM failure was misreported: report=%#v err=%v", report, err)
	}
}
