package windowsmigration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsdrivers"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowssoftware"
)

type testMigrationBundleFileSystem struct {
	availableBytes uint64
	failRemove     bool
}

func (fsys testMigrationBundleFileSystem) ValidateDirectory(path string) error {
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("not a regular directory")
	}
	return nil
}

func (fsys testMigrationBundleFileSystem) ValidatePath(root, relativePath string, finalIsDirectory bool) error {
	if !validBundlePath(relativePath) {
		return errors.New("unsafe relative path")
	}
	if err := fsys.ValidateDirectory(root); err != nil {
		return err
	}
	current := root
	parts := stringsSplitBundlePath(relativePath)
	for index, part := range parts {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("missing or linked path component")
		}
		isDirectory := info.IsDir()
		last := index == len(parts)-1
		if !last && !isDirectory {
			return errors.New("non-directory path component")
		}
		if last && isDirectory != finalIsDirectory {
			return errors.New("unexpected path type")
		}
	}
	return nil
}

func (fsys testMigrationBundleFileSystem) MkdirTemp(root, prefix string) (string, error) {
	return os.MkdirTemp(root, prefix)
}

func (fsys testMigrationBundleFileSystem) Mkdir(path string) error {
	return os.Mkdir(path, 0o700)
}

func (fsys testMigrationBundleFileSystem) Lstat(path string) (os.FileInfo, error) {
	return os.Lstat(path)
}

func (fsys testMigrationBundleFileSystem) OpenSource(path string) (io.ReadCloser, error) {
	return openTestMigrationBundleFile(path)
}

func (fsys testMigrationBundleFileSystem) CreateExclusive(path string) (BundleSyncWriteCloser, error) {
	return os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
}

func (fsys testMigrationBundleFileSystem) OpenDestination(path string) (io.ReadCloser, error) {
	return openTestMigrationBundleFile(path)
}

func (fsys testMigrationBundleFileSystem) AvailableBytes(string) (uint64, error) {
	if fsys.availableBytes != 0 {
		return fsys.availableBytes, nil
	}
	return MaxBundleTotalBytes * 2, nil
}

func (fsys testMigrationBundleFileSystem) Rename(oldPath, newPath string) error {
	return os.Rename(oldPath, newPath)
}

func (fsys testMigrationBundleFileSystem) RemoveAll(path string) error {
	if fsys.failRemove {
		return errors.New("synthetic remove failure")
	}
	return os.RemoveAll(path)
}

func openTestMigrationBundleFile(path string) (*os.File, error) {
	before, err := os.Lstat(path)
	if err != nil || !before.Mode().IsRegular() || before.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("source is not a regular file")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	after, err := file.Stat()
	if err != nil || !os.SameFile(before, after) || !after.Mode().IsRegular() {
		_ = file.Close()
		return nil, errors.New("file identity changed")
	}
	return file, nil
}

func stringsSplitBundlePath(value string) []string {
	parts := make([]string, 0)
	start := 0
	for index := 0; index < len(value); index++ {
		if value[index] == '/' {
			parts = append(parts, value[start:index])
			start = index + 1
		}
	}
	return append(parts, value[start:])
}

func captureTestDependencies(inspector BundleDestinationInspector) BundleCaptureDependencies {
	return BundleCaptureDependencies{
		Files:              testMigrationBundleFileSystem{},
		InspectDestination: inspector,
		InspectSourceData: func(_ context.Context, sourceDiskID, _ string) ([]string, error) {
			return []string{sourceDiskID}, nil
		},
		Now: func() time.Time {
			return time.Date(2026, 12, 29, 15, 0, 0, 0, time.UTC)
		},
	}
}

func testDestinationInspector() BundleDestinationInspector {
	return func(context.Context, string, string) ([]string, error) {
		return []string{"sha256:" + strings.Repeat("c", 64)}, nil
	}
}

func TestCaptureMigrationBundleCopiesAndReverifiesDriverBackup(t *testing.T) {
	source := validDriverBundle(t)
	destination := t.TempDir()
	report, err := CaptureMigrationBundle(context.Background(), MigrationBundleCaptureRequest{
		DriverBundleDirectory: source,
		DestinationDirectory:  destination,
	}, captureTestDependencies(testDestinationInspector()))
	if err != nil {
		t.Fatalf("CaptureMigrationBundle() error = %v", err)
	}
	if report.Status != BundleStatusSealed || report.FilesCopied != 4 ||
		report.Manifest.RestoreReadiness != BundleRestoreReadinessInventoryOnly ||
		report.Manifest.ExecutionEnabled || report.Manifest.AutomaticRestoreEnabled ||
		report.Manifest.MutationsApplied || report.Manifest.SecretsIncluded {
		t.Fatalf("unexpected migration capture report: %#v", report)
	}
	manifest, err := VerifyMigrationBundleDirectory(context.Background(), report.DestinationDirectory, testMigrationBundleFileSystem{})
	if err != nil {
		t.Fatalf("VerifyMigrationBundleDirectory() error = %v", err)
	}
	if len(manifest.Artifacts) != 3 || manifest.DestinationScope != BundleDestinationScopeOtherDisk ||
		!manifest.DestinationVerifiedDifferentDisk || !manifest.DestinationWritesPerformed {
		t.Fatalf("unexpected verified manifest: %#v", manifest)
	}
	drivers, err := windowsdrivers.VerifyBackupBundle(context.Background(), filepath.Join(report.DestinationDirectory, "drivers"))
	if err != nil {
		t.Fatalf("nested INF driver bundle did not verify: %v", err)
	}
	if drivers.Files != 2 || drivers.Manifest.SourcePhysicalDiskFingerprint != "sha256:"+strings.Repeat("a", 64) {
		t.Fatalf("nested driver bundle differs: %#v", drivers)
	}
}

func TestCaptureMigrationBundleCopiesOnlySelectedInstallers(t *testing.T) {
	source := validDriverBundle(t)
	destination := t.TempDir()
	installerDirectory := t.TempDir()
	selectedBytes := []byte("selected OEM setup")
	unselectedBytes := []byte("do not copy")
	if err := os.WriteFile(filepath.Join(installerDirectory, "OEMSetup.msi"), selectedBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(installerDirectory, "OtherTool.exe"), unselectedBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(selectedBytes)
	dependencies := captureTestDependencies(testDestinationInspector())
	dependencies.ValidateInstallerDirectory = func(string) error { return nil }
	dependencies.ScanInstallers = func(context.Context, string) (windowssoftware.InstallerCandidateReport, error) {
		return windowssoftware.InstallerCandidateReport{
			Status: "available",
			Candidates: []windowssoftware.InstallerCandidate{
				{
					FileName:         "OEMSetup.msi",
					Extension:        ".msi",
					PackageKind:      windowssoftware.InstallerKindMSI,
					SizeBytes:        uint64(len(selectedBytes)),
					SHA256:           hex.EncodeToString(hash[:]),
					SignatureStatus:  windowssoftware.SignatureTrusted,
					LicenseStatus:    windowssoftware.LicenseNotReviewed,
					RestoreReadiness: windowssoftware.RestoreReadinessInventoryOnly,
				},
			},
			Warnings: []windowssoftware.Warning{},
		}, nil
	}
	report, err := CaptureMigrationBundle(context.Background(), MigrationBundleCaptureRequest{
		DriverBundleDirectory: source,
		InstallerDirectory:    installerDirectory,
		DestinationDirectory:  destination,
		SelectedInstallers: []SelectedMigrationInstaller{{
			FileName: "OEMSetup.msi",
			Category: BundleCategoryOEMInstaller,
		}},
	}, dependencies)
	if err != nil {
		t.Fatalf("CaptureMigrationBundle() error = %v", err)
	}
	target := filepath.Join(report.DestinationDirectory, "installers", "oem", "OEMSetup.msi")
	copied, err := os.ReadFile(target)
	if err != nil || string(copied) != string(selectedBytes) {
		t.Fatalf("selected installer copy differs: bytes=%q err=%v", copied, err)
	}
	if _, err := os.Stat(filepath.Join(report.DestinationDirectory, "installers", "applications", "OtherTool.exe")); !os.IsNotExist(err) {
		t.Fatalf("unselected installer was copied or stat failed unexpectedly: %v", err)
	}
	if _, err := VerifyMigrationBundleDirectory(context.Background(), report.DestinationDirectory, testMigrationBundleFileSystem{}); err != nil {
		t.Fatalf("captured bundle verification failed: %v", err)
	}
}

func TestCaptureMigrationBundleCopiesOnlySelectedUserData(t *testing.T) {
	source := validDriverBundle(t)
	destination := t.TempDir()
	dataDirectory := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dataDirectory, "Documents"), 0o700); err != nil {
		t.Fatal(err)
	}
	selectedBytes := []byte("document chosen by the technician")
	if err := os.WriteFile(filepath.Join(dataDirectory, "Documents", "important.txt"), selectedBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDirectory, "Documents", "empty.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDirectory, "Documents", "not-selected.txt"), []byte("leave outside the bundle"), 0o600); err != nil {
		t.Fatal(err)
	}
	report, err := CaptureMigrationBundle(context.Background(), MigrationBundleCaptureRequest{
		DriverBundleDirectory: source,
		DataDirectory:         dataDirectory,
		SelectedDataFiles:     []string{"Documents/important.txt", "Documents/empty.txt"},
		DestinationDirectory:  destination,
	}, captureTestDependencies(testDestinationInspector()))
	if err != nil {
		t.Fatalf("CaptureMigrationBundle() error = %v", err)
	}
	if report.UserDataFiles != 2 || !report.Manifest.PotentiallySensitiveUserDataIncluded ||
		report.Manifest.SecretsIncluded || report.Manifest.AutomaticRestoreEnabled || report.Manifest.MutationsApplied {
		t.Fatalf("selected-data capture flags are incorrect: report=%+v", report)
	}
	copied, err := os.ReadFile(filepath.Join(report.DestinationDirectory, "data", "Documents", "important.txt"))
	if err != nil || string(copied) != string(selectedBytes) {
		t.Fatalf("selected file copy differs: bytes=%q err=%v", copied, err)
	}
	if info, err := os.Stat(filepath.Join(report.DestinationDirectory, "data", "Documents", "empty.txt")); err != nil || info.Size() != 0 {
		t.Fatalf("zero-byte selected file was not preserved: info=%v err=%v", info, err)
	}
	if _, err := os.Stat(filepath.Join(report.DestinationDirectory, "data", "Documents", "not-selected.txt")); !os.IsNotExist(err) {
		t.Fatalf("unselected data file was copied or stat failed: %v", err)
	}
	plan, err := BuildMigrationRestorePlan(context.Background(), report.DestinationDirectory, testMigrationBundleFileSystem{})
	if err != nil {
		t.Fatalf("BuildMigrationRestorePlan() error = %v", err)
	}
	if plan.UserDataFiles != 2 {
		t.Fatalf("restore plan user data count = %d, want 2", plan.UserDataFiles)
	}
	foundUserData := 0
	for _, item := range plan.Items {
		if item.Category == BundleCategoryUserSelectedData {
			foundUserData++
			if item.Disposition != MigrationRestoreDispositionDataReview || len(item.Blockers) < 3 {
				t.Fatalf("selected data was not held for technician review: %+v", item)
			}
		}
	}
	if foundUserData != 2 {
		t.Fatalf("restore plan contained %d user data artifacts, want 2", foundUserData)
	}
}

func TestCaptureMigrationBundleRejectsDataOutsideVerifiedSourceDisk(t *testing.T) {
	source := validDriverBundle(t)
	dependencies := captureTestDependencies(testDestinationInspector())
	dependencies.InspectSourceData = func(context.Context, string, string) ([]string, error) {
		return []string{"sha256:" + strings.Repeat("d", 64)}, nil
	}
	_, err := CaptureMigrationBundle(context.Background(), MigrationBundleCaptureRequest{
		DriverBundleDirectory: source,
		DataDirectory:         t.TempDir(),
		SelectedDataFiles:     []string{"file.txt"},
		DestinationDirectory:  t.TempDir(),
	}, dependencies)
	if !errors.Is(err, ErrBundleCaptureDataSourceMismatch) {
		t.Fatalf("capture error = %v, want verified source disk mismatch", err)
	}
}

func TestCaptureMigrationBundleRejectsUnsafeSelectedDataPaths(t *testing.T) {
	source := validDriverBundle(t)
	_, err := CaptureMigrationBundle(context.Background(), MigrationBundleCaptureRequest{
		DriverBundleDirectory: source,
		DataDirectory:         t.TempDir(),
		SelectedDataFiles:     []string{"../outside.txt"},
		DestinationDirectory:  t.TempDir(),
	}, captureTestDependencies(testDestinationInspector()))
	if !errors.Is(err, ErrBundleCaptureInvalid) {
		t.Fatalf("capture error = %v, want unsafe selected data path rejection", err)
	}
}

func TestCaptureMigrationBundleRequiresExplicitDataFileSelections(t *testing.T) {
	source := validDriverBundle(t)
	_, err := CaptureMigrationBundle(context.Background(), MigrationBundleCaptureRequest{
		DriverBundleDirectory: source,
		DataDirectory:         t.TempDir(),
		DestinationDirectory:  t.TempDir(),
	}, captureTestDependencies(testDestinationInspector()))
	if !errors.Is(err, ErrBundleCaptureInvalid) {
		t.Fatalf("capture error = %v, want data-directory-without-selection rejection", err)
	}
}

func TestCaptureMigrationBundleRejectsDestinationIdentityChange(t *testing.T) {
	source := validDriverBundle(t)
	destination := t.TempDir()
	calls := 0
	inspector := func(context.Context, string, string) ([]string, error) {
		calls++
		id := "sha256:" + strings.Repeat("c", 64)
		if calls >= 4 {
			id = "sha256:" + strings.Repeat("d", 64)
		}
		return []string{id}, nil
	}
	_, err := CaptureMigrationBundle(context.Background(), MigrationBundleCaptureRequest{
		DriverBundleDirectory: source,
		DestinationDirectory:  destination,
	}, captureTestDependencies(inspector))
	if !errors.Is(err, ErrBundleCaptureDestinationChanged) {
		t.Fatalf("capture error = %v, want destination identity change", err)
	}
	matches, globErr := filepath.Glob(filepath.Join(destination, "SOPTRAZ-Migration-*"))
	if globErr != nil || len(matches) != 0 {
		t.Fatalf("published bundle was not rolled back: matches=%v err=%v", matches, globErr)
	}
}

func TestCaptureMigrationBundleStopsBeforeWritingWhenSpaceIsInsufficient(t *testing.T) {
	source := validDriverBundle(t)
	destination := t.TempDir()
	dependencies := captureTestDependencies(testDestinationInspector())
	dependencies.Files = testMigrationBundleFileSystem{availableBytes: 1}
	_, err := CaptureMigrationBundle(context.Background(), MigrationBundleCaptureRequest{
		DriverBundleDirectory: source,
		DestinationDirectory:  destination,
	}, dependencies)
	if !errors.Is(err, ErrBundleCaptureInsufficientSpace) {
		t.Fatalf("capture error = %v, want insufficient-space error", err)
	}
	entries, readErr := os.ReadDir(destination)
	if readErr != nil || len(entries) != 0 {
		t.Fatalf("destination was modified before free-space preflight: entries=%v err=%v", entries, readErr)
	}
}

func TestCaptureMigrationBundleReportsFailedStagingCleanup(t *testing.T) {
	source := validDriverBundle(t)
	destination := t.TempDir()
	calls := 0
	inspector := func(context.Context, string, string) ([]string, error) {
		calls++
		if calls > 1 {
			return nil, errors.New("synthetic destination inspection failure")
		}
		return []string{"sha256:" + strings.Repeat("c", 64)}, nil
	}
	dependencies := captureTestDependencies(inspector)
	dependencies.Files = testMigrationBundleFileSystem{failRemove: true}
	report, err := CaptureMigrationBundle(context.Background(), MigrationBundleCaptureRequest{
		DriverBundleDirectory: source,
		DestinationDirectory:  destination,
	}, dependencies)
	if !errors.Is(err, ErrBundleCaptureCleanupRequired) || !report.CleanupRequired || report.Status != "cleanup_required" {
		t.Fatalf("cleanup failure was not disclosed: report=%#v err=%v", report, err)
	}
}
