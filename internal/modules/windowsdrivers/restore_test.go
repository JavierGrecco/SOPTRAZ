package windowsdrivers

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

type fakePackageInstaller struct {
	calls int
	path  string
	exit  int
	err   error
}

func (fake *fakePackageInstaller) Install(_ context.Context, path string) (int, error) {
	fake.calls++
	fake.path = path
	return fake.exit, fake.err
}

func buildVerifiedDriverBundle(t *testing.T) string {
	t.Helper()
	selection := testSelectionReport()
	exporter := &fakeExporter{files: map[string][]byte{
		"Display/driver.inf":  []byte("[Version]\r\nProvider = OEM Example\r\nClass = Display\r\nDriverVer = 12/01/2026,1.2.3.4\r\nCatalogFile.NTamd64 = display.cat\r\n"),
		"Display/display.cat": []byte("signed catalog fixture"),
		"Display/display.sys": []byte("driver binary fixture"),
	}}
	root := t.TempDir()
	report, err := CaptureDriverBackup(context.Background(), selection, root, validDependencies(selection, exporter))
	if err != nil {
		t.Fatal(err)
	}
	return report.DestinationPath
}

func TestRestoreINFPackageRequiresExplicitApproval(t *testing.T) {
	bundle := buildVerifiedDriverBundle(t)
	installer := &fakePackageInstaller{}
	_, err := RestoreINFPackage(context.Background(), bundle, "Display/driver.inf", false, installer)
	if !errors.Is(err, ErrRestoreApprovalRequired) || installer.calls != 0 {
		t.Fatalf("unapproved restore reached PnPUtil: err=%v calls=%d", err, installer.calls)
	}
}

func TestRestoreINFPackageVerifiesBundleThenRequestsOneINF(t *testing.T) {
	bundle := buildVerifiedDriverBundle(t)
	installer := &fakePackageInstaller{}
	report, err := RestoreINFPackage(context.Background(), bundle, "Display/driver.inf", true, installer)
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != RestoreStatusPnPCompleted || !report.DriverStoreRequestCompleted ||
		report.DeviceInstallationConfirmed || report.DeviceState != RestoreDeviceStateNotConfirmed ||
		report.MutationState != "completed" ||
		report.IndependentSignatureCheck || report.SignatureDecision != RestoreSignatureDelegatedToWindows ||
		report.AutomaticRebootEnabled || !report.MutationsApplied ||
		report.BundleFilesVerified != 3 || report.BundleBytesVerified == 0 ||
		installer.calls != 1 || installer.path != filepath.Join(bundle, "Display", "driver.inf") {
		t.Fatalf("unexpected restore report: %#v calls=%d path=%q", report, installer.calls, installer.path)
	}
}

func TestRestoreINFPackageRejectsBundleFileTamperingBeforeInstaller(t *testing.T) {
	bundle := buildVerifiedDriverBundle(t)
	path := filepath.Join(bundle, "Display", "driver.inf")
	if err := os.WriteFile(path, []byte("[Version]\nProvider = Changed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	installer := &fakePackageInstaller{}
	_, err := RestoreINFPackage(context.Background(), bundle, "Display/driver.inf", true, installer)
	if !errors.Is(err, ErrRestoreBundleInvalid) || installer.calls != 0 {
		t.Fatalf("tampered INF reached PnPUtil: err=%v calls=%d", err, installer.calls)
	}
}

func TestRestoreINFPackageRejectsUnlistedFilesAndUnsafePackagePaths(t *testing.T) {
	bundle := buildVerifiedDriverBundle(t)
	if err := os.WriteFile(filepath.Join(bundle, "unlisted.exe"), []byte("not in manifest"), 0o600); err != nil {
		t.Fatal(err)
	}
	installer := &fakePackageInstaller{}
	_, err := RestoreINFPackage(context.Background(), bundle, "Display/driver.inf", true, installer)
	if !errors.Is(err, ErrRestoreBundleInvalid) || installer.calls != 0 {
		t.Fatalf("bundle with an unlisted installer file was accepted: err=%v calls=%d", err, installer.calls)
	}
	for _, path := range []string{"../driver.inf", "Display\\driver.inf", "C:/driver.inf", "Display/driver.exe"} {
		_, err := RestoreINFPackage(context.Background(), bundle, path, true, installer)
		if !errors.Is(err, ErrRestoreBundleInvalid) && !errors.Is(err, ErrRestorePackageNotFound) {
			t.Fatalf("unsafe package path %q error=%v", path, err)
		}
	}
	if installer.calls != 0 {
		t.Fatalf("unsafe package path reached PnPUtil: calls=%d", installer.calls)
	}
}

func TestRestoreINFPackageRejectsMissingCatalog(t *testing.T) {
	bundle := buildVerifiedDriverBundle(t)
	manifestPath := filepath.Join(bundle, ManifestFileName)
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	manifest.Packages[0].CatalogStatus = "not_found_in_backup"
	updated, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifestPath, updated, 0o600); err != nil {
		t.Fatal(err)
	}
	installer := &fakePackageInstaller{}
	_, err = RestoreINFPackage(context.Background(), bundle, "Display/driver.inf", true, installer)
	if !errors.Is(err, ErrRestorePackageNotInstallable) || installer.calls != 0 {
		t.Fatalf("package without its declared catalog reached PnPUtil: err=%v calls=%d", err, installer.calls)
	}
}

func TestRestoreINFPackagePropagatesInstallerFailureAndNoAutoReboot(t *testing.T) {
	bundle := buildVerifiedDriverBundle(t)
	installer := &fakePackageInstaller{exit: 5}
	report, err := RestoreINFPackage(context.Background(), bundle, "Display/driver.inf", true, installer)
	if !errors.Is(err, ErrRestoreFailed) || report.Status != RestoreStatusFailed ||
		report.MutationState != "may_have_occurred" || report.AutomaticRebootEnabled || installer.calls != 1 {
		t.Fatalf("installer failure was misreported: report=%#v err=%v", report, err)
	}
}

func TestRestoreINFPackageRejectsStrictJSONAndManifestTampering(t *testing.T) {
	bundle := buildVerifiedDriverBundle(t)
	manifestPath := filepath.Join(bundle, ManifestFileName)
	if err := os.WriteFile(manifestPath, []byte("{\"schema_version\":\"1.0.0\",\"schema_version\":\"1.0.0\"}"), 0o600); err != nil {
		t.Fatal(err)
	}
	installer := &fakePackageInstaller{}
	_, err := RestoreINFPackage(context.Background(), bundle, "Display/driver.inf", true, installer)
	if !errors.Is(err, ErrRestoreBundleInvalid) || installer.calls != 0 {
		t.Fatalf("duplicate JSON key was accepted: err=%v calls=%d", err, installer.calls)
	}
}

func TestRestoreINFPackageHonorsCancellation(t *testing.T) {
	bundle := buildVerifiedDriverBundle(t)
	installer := &fakePackageInstaller{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := RestoreINFPackage(ctx, bundle, "Display/driver.inf", true, installer)
	if !errors.Is(err, context.Canceled) || installer.calls != 0 {
		t.Fatalf("cancelled restore reached installer: err=%v calls=%d", err, installer.calls)
	}
}

func TestVerifyBackupBundleRejectsManifestThatLiesAboutCatalogPath(t *testing.T) {
	bundle := buildVerifiedDriverBundle(t)
	manifestPath := filepath.Join(bundle, ManifestFileName)
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	manifest.Packages[0].CatalogFileDeclared = "../outside.cat"
	updated, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifestPath, updated, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyBackupBundle(context.Background(), bundle); !errors.Is(err, ErrRestoreBundleInvalid) {
		t.Fatalf("manifest catalog traversal was accepted: %v", err)
	}
}


func TestVerifyBackupBundleRejectsUnknownManifestField(t *testing.T) {
	bundle := buildVerifiedDriverBundle(t)
	manifestPath := filepath.Join(bundle, ManifestFileName)
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var manifest map[string]any
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	manifest["unreviewed_execution_command"] = "cmd.exe /c format"
	updated, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifestPath, updated, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyBackupBundle(context.Background(), bundle); !errors.Is(err, ErrRestoreBundleInvalid) {
		t.Fatalf("unknown manifest field was accepted: %v", err)
	}
}


func TestValidateManifestRejectsCaseInsensitiveDuplicateFilePaths(t *testing.T) {
	selection := testSelectionReport()
	exporter := &fakeExporter{files: map[string][]byte{
		"Display/driver.inf": []byte("[Version]\n"),
		"Display/display.cat": []byte("catalog"),
		"Display/display.sys": []byte("binary"),
	}}
	report, err := CaptureDriverBackup(
		context.Background(), selection, t.TempDir(), validDependencies(selection, exporter),
	)
	if err != nil {
		t.Fatal(err)
	}
	manifest := report.Manifest
	manifest.Files[0].Path = "DISPLAY/DISPLAY.CAT"
	manifest.Files[1].Path = "Display/display.cat"
	if err := ValidateManifest(manifest); err == nil {
		t.Fatal("case-insensitive duplicate file paths were accepted")
	}
}

func TestValidateManifestRejectsCaseInsensitiveDuplicatePackageINFPaths(t *testing.T) {
	selection := testSelectionReport()
	exporter := &fakeExporter{files: map[string][]byte{
		"Display/driver.inf": []byte("[Version]\nCatalogFile = driver.cat\n"),
		"Display/driver.cat": []byte("driver catalog"),
		"Display/other.inf":  []byte("[Version]\nCatalogFile = other.cat\n"),
		"Display/other.cat":  []byte("other catalog"),
	}}
	report, err := CaptureDriverBackup(
		context.Background(), selection, t.TempDir(), validDependencies(selection, exporter),
	)
	if err != nil {
		t.Fatal(err)
	}
	manifest := report.Manifest
	if len(manifest.Packages) != 2 {
		t.Fatalf("expected two INF packages, got %d", len(manifest.Packages))
	}
	manifest.Packages[0].INFPath = "DISPLAY/DRIVER.INF"
	manifest.Packages[1].INFPath = "Display/driver.inf"
	if err := ValidateManifest(manifest); err == nil {
		t.Fatal("case-insensitive duplicate package paths were accepted")
	}
}
