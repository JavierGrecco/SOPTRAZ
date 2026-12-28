package windowsdrivers

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsoffline"
)

const testVolumeRef = `\\?\Volume{01234567-89ab-cdef-0123-456789abcdef}\`
const testSourceFingerprint = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

func testSelectionReport() windowsoffline.SelectionReport {
	backing := diskinventory.WindowsVolumeBackingReport{
		SchemaVersion:     diskinventory.WindowsVolumeBackingSchemaVersion,
		VolumeRef:         testVolumeRef,
		Status:            diskinventory.WindowsVolumeBackingCorrelated,
		EnumerationStatus: diskinventory.CollectionOK,
		DisksInspected:    1,
		Extents: []diskinventory.WindowsVolumeBackingExtent{{
			Index: 0, DiskNumber: 2, StartingOffset: 1 << 20, ExtentLength: 1 << 20,
			Status:          diskinventory.WindowsVolumeExtentMatchedUnique,
			DiskFingerprint: testSourceFingerprint, PartitionScheme: diskinventory.PartitionSchemeGPT,
			LogicalSectorSizeBytes: 512, PartitionNumber: 3, PartitionFirstLBA: 2048, PartitionLastLBA: 4095,
		}},
		CoverageComplete: true,
		MutationsApplied: false, DiskWritesEnabled: false, PhysicalReadOnlyProven: false,
		ExclusiveAccessProven: false, ToolsInvoked: false,
	}
	raw, _ := json.Marshal(backing)
	id := "win-" + strings.Repeat("b", 64)
	return windowsoffline.SelectionReport{
		SchemaVersion: windowsoffline.SchemaVersion, Status: windowsoffline.StatusAvailable,
		Selected: true, SelectionID: id,
		Installation: windowsoffline.Installation{
			ID: id, VolumeRef: testVolumeRef, WindowsDirectory: "Windows", Status: windowsoffline.InstallProbable,
			SystemHivePresent: true, SoftwareHivePresent: true, KernelImagePresent: true, CoreLibraryPresent: true,
		},
		Volume: windowsoffline.Volume{
			Ref: testVolumeRef, FileSystem: "NTFS", DriveLetters: []string{"E:"},
			InspectionStatus: windowsoffline.VolumeAvailable, PhysicalBacking: raw,
		},
		Warnings:         []windowsoffline.Warning{},
		MutationsApplied: false, DiskWritesEnabled: false, ToolsInvoked: false,
	}
}

type fakeExporter struct {
	calls int
	fail  bool
	files map[string][]byte
}

func (fake *fakeExporter) Export(_ context.Context, imageRoot, destination string) error {
	fake.calls++
	if imageRoot != testVolumeRef {
		return errors.New("unexpected image root")
	}
	for name, data := range fake.files {
		path := filepath.Join(destination, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			return err
		}
	}
	if fake.fail {
		return errors.New("DISM failed after writing a partial package set")
	}
	return nil
}

func validDependencies(selection windowsoffline.SelectionReport, exporter Exporter) Dependencies {
	return Dependencies{
		Exporter: exporter,
		ResolveSelection: func(context.Context, string) (windowsoffline.SelectionReport, error) {
			return selection, nil
		},
		VerifyDestination: func(context.Context, string, string, string, string) error {
			return nil
		},
		Now: func() time.Time { return time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC) },
	}
}

func TestCaptureDriverBackupCreatesVerifiedManifestWithoutInstalling(t *testing.T) {
	selection := testSelectionReport()
	exporter := &fakeExporter{files: map[string][]byte{
		"Display/driver.inf":  []byte("[Version]\r\nProvider = %Provider%\r\nClass = Display\r\nClassGuid = {4d36e968-e325-11ce-bfc1-08002be10318}\r\nDriverVer = 12/01/2026,1.2.3.4\r\nCatalogFile.NTamd64 = display.cat\r\n"),
		"Display/display.cat": []byte("catalog fixture"),
		"Display/display.sys": []byte("binary fixture"),
	}}
	root := t.TempDir()
	verifyCalls := 0
	deps := validDependencies(selection, exporter)
	deps.VerifyDestination = func(_ context.Context, scope, sourceID, sourceVolume, directory string) error {
		verifyCalls++
		canonicalRoot, resolveErr := filepath.EvalSymlinks(root)
		if resolveErr != nil {
			t.Fatalf("resolve test destination root: %v", resolveErr)
		}
		if scope != DestinationScopeOtherDisk || sourceID != testSourceFingerprint ||
			sourceVolume != testVolumeRef || directory != canonicalRoot {
			t.Fatalf("unexpected destination verification: scope=%q source=%q sourceVolume=%q directory=%q want=%q",
				scope, sourceID, sourceVolume, directory, canonicalRoot)
		}
		return nil
	}
	report, err := CaptureDriverBackup(context.Background(), selection, root, deps)
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != "captured" || report.DestinationPath == "" ||
		report.Manifest.PackagesCount != 1 || report.Manifest.FilesCount != 3 ||
		report.Manifest.DriverSignatureStatus != SignatureNotVerified ||
		report.Manifest.HardwareCompatibilityStatus != CompatibilityNotAssessed ||
		report.Manifest.AutomaticRestoreEnabled || report.Manifest.DriverInstallationEnabled ||
		report.Manifest.SourceMutationsApplied || report.Manifest.SourceDiskWritesEnabled ||
		!report.Manifest.DestinationWritesPerformed || !report.Manifest.DestinationVerifiedDifferentDisk ||
		report.AutomaticRestoreEnabled || report.DriverInstallationEnabled ||
		verifyCalls != 3 || exporter.calls != 1 {
		t.Fatalf("unexpected backup report: %#v verify calls=%d exporter calls=%d", report, verifyCalls, exporter.calls)
	}
	pkg := report.Manifest.Packages[0]
	if pkg.Provider != "%Provider%" || pkg.Class != "Display" ||
		pkg.DriverVersion != "12/01/2026,1.2.3.4" || pkg.CatalogStatus != "present_in_backup" {
		t.Fatalf("INF metadata was not extracted correctly: %#v", pkg)
	}
	manifestBytes, err := os.ReadFile(filepath.Join(report.DestinationPath, ManifestFileName))
	if err != nil {
		t.Fatal(err)
	}
	var manifest Manifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		t.Fatal(err)
	}
	if err := ValidateManifest(manifest); err != nil {
		t.Fatalf("persisted driver backup manifest rejected: %v", err)
	}
}

func TestCaptureDriverBackupRejectsUnsafeOrIncompleteSelection(t *testing.T) {
	cases := []struct {
		name string
		edit func(*windowsoffline.SelectionReport)
	}{
		{"not selected", func(v *windowsoffline.SelectionReport) { v.Selected = false }},
		{"selection reports mutations", func(v *windowsoffline.SelectionReport) { v.MutationsApplied = true }},
		{"non probable", func(v *windowsoffline.SelectionReport) { v.Installation.Status = windowsoffline.InstallCandidate }},
		{"missing hive", func(v *windowsoffline.SelectionReport) { v.Installation.SoftwareHivePresent = false }},
		{"custom Windows directory", func(v *windowsoffline.SelectionReport) { v.Installation.WindowsDirectory = "../Windows" }},
		{"non NTFS", func(v *windowsoffline.SelectionReport) { v.Volume.FileSystem = "FAT32" }},
		{"volume topology missing", func(v *windowsoffline.SelectionReport) { v.Volume.PhysicalBacking = nil }},
		{"invalid Volume GUID", func(v *windowsoffline.SelectionReport) { v.Volume.Ref = "E:\\" }},
		{"multi disk topology", func(v *windowsoffline.SelectionReport) {
			var backing diskinventory.WindowsVolumeBackingReport
			_ = json.Unmarshal(v.Volume.PhysicalBacking, &backing)
			backing.Extents = append(backing.Extents, diskinventory.WindowsVolumeBackingExtent{
				Index: 1, DiskNumber: 7, StartingOffset: 1 << 20, ExtentLength: 1 << 20,
				Status:          diskinventory.WindowsVolumeExtentMatchedUnique,
				DiskFingerprint: "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
				PartitionScheme: diskinventory.PartitionSchemeGPT, LogicalSectorSizeBytes: 512,
				PartitionNumber: 3, PartitionFirstLBA: 2048, PartitionLastLBA: 4095,
			})
			backing.DisksInspected = 2
			encoded, _ := json.Marshal(backing)
			v.Volume.PhysicalBacking = encoded
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			selection := testSelectionReport()
			tc.edit(&selection)
			exporter := &fakeExporter{files: map[string][]byte{"driver.inf": []byte("[Version]\n")}}
			deps := validDependencies(selection, exporter)
			report, err := CaptureDriverBackup(context.Background(), selection, t.TempDir(), deps)
			if err == nil || report.Status != "rejected" || exporter.calls != 0 {
				t.Fatalf("unsafe selection reached exporter: report=%#v err=%v calls=%d", report, err, exporter.calls)
			}
		})
	}
}

func TestCaptureDriverBackupRevalidatesTopologyAndDeletesPartialOutput(t *testing.T) {
	selection := testSelectionReport()
	root := t.TempDir()
	exporter := &fakeExporter{files: map[string][]byte{"driver.inf": []byte("[Version]\n")}}
	calls := 0
	deps := validDependencies(selection, exporter)
	deps.ResolveSelection = func(context.Context, string) (windowsoffline.SelectionReport, error) {
		calls++
		fresh := testSelectionReport()
		if calls == 2 {
			var backing diskinventory.WindowsVolumeBackingReport
			_ = json.Unmarshal(fresh.Volume.PhysicalBacking, &backing)
			backing.Extents[0].DiskFingerprint = "sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
			encoded, _ := json.Marshal(backing)
			fresh.Volume.PhysicalBacking = encoded
		}
		return fresh, nil
	}
	report, err := CaptureDriverBackup(context.Background(), selection, root, deps)
	if !errors.Is(err, ErrSourceTopologyChanged) || report.Status != "rejected" {
		t.Fatalf("changed source topology was not rejected: report=%#v err=%v", report, err)
	}
	entries, readErr := os.ReadDir(root)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if len(entries) != 0 {
		t.Fatalf("partial output was not removed: %v", entries)
	}
}

func TestCaptureDriverBackupCleansPartialOutputWhenExporterFails(t *testing.T) {
	root := t.TempDir()
	selection := testSelectionReport()
	exporter := &fakeExporter{fail: true, files: map[string][]byte{"partial/driver.inf": []byte("[Version]\n")}}
	deps := validDependencies(selection, exporter)
	if _, err := CaptureDriverBackup(context.Background(), selection, root, deps); !errors.Is(err, ErrExportFailed) {
		t.Fatalf("failed exporter error = %v", err)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("partial output directory remains: %v", entries)
	}
}

func TestValidateManifestRejectsTamperedOrEnabledRestoreFlags(t *testing.T) {
	selection := testSelectionReport()
	exporter := &fakeExporter{files: map[string][]byte{"driver.inf": []byte("[Version]\n")}}
	root := t.TempDir()
	report, err := CaptureDriverBackup(context.Background(), selection, root, validDependencies(selection, exporter))
	if err != nil {
		t.Fatal(err)
	}
	tampered := report.Manifest
	tampered.DriverInstallationEnabled = true
	if err := ValidateManifest(tampered); err == nil {
		t.Fatal("manifest with driver installation enabled was accepted")
	}
	tampered = report.Manifest
	tampered.Files[0].SHA256 = strings.Repeat("0", 64)
	// A syntactically valid hash is checked against file readback by a consumer;
	// the manifest validator enforces the data shape and order here.
	if err := ValidateManifest(tampered); err != nil {
		t.Fatalf("valid-shaped SHA-256 was rejected: %v", err)
	}
}

func TestCaptureDriverBackupRejectsSameDiskDestinationBeforeExport(t *testing.T) {
	selection := testSelectionReport()
	root := t.TempDir()
	exporter := &fakeExporter{files: map[string][]byte{"driver.inf": []byte("[Version]\n")}}
	deps := validDependencies(selection, exporter)
	deps.VerifyDestination = func(context.Context, string, string, string, string) error {
		return diskinventory.ErrExportDestinationSameDisk
	}
	if _, err := CaptureDriverBackup(context.Background(), selection, root, deps); !errors.Is(err, ErrDestinationRejected) {
		t.Fatalf("same physical disk destination error = %v", err)
	}
	if exporter.calls != 0 {
		t.Fatalf("exporter ran against the source disk: calls=%d", exporter.calls)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("same-disk rejection created output: %v", entries)
	}
}

func TestCaptureDriverBackupHonorsCancellationBeforeSelectionRefresh(t *testing.T) {
	selection := testSelectionReport()
	exporter := &fakeExporter{files: map[string][]byte{"driver.inf": []byte("[Version]\n")}}
	deps := validDependencies(selection, exporter)
	selectCalls := 0
	deps.ResolveSelection = func(context.Context, string) (windowsoffline.SelectionReport, error) {
		selectCalls++
		return selection, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := CaptureDriverBackup(ctx, selection, t.TempDir(), deps)
	if !errors.Is(err, context.Canceled) || selectCalls != 0 || exporter.calls != 0 {
		t.Fatalf("cancelled capture continued: err=%v selection calls=%d exporter calls=%d", err, selectCalls, exporter.calls)
	}
}

func TestCaptureDriverBackupSupportsExplicitSameDiskOtherPartitionStaging(t *testing.T) {
	selection := testSelectionReport()
	root := t.TempDir()
	exporter := &fakeExporter{files: map[string][]byte{
		"Network/net.inf": []byte("[Version]\nClass = Net\n"),
	}}
	deps := validDependencies(selection, exporter)
	deps.DestinationScope = DestinationScopeOtherPartition
	verifyCalls := 0
	deps.VerifyDestination = func(_ context.Context, scope, sourceID, sourceVolume, directory string) error {
		verifyCalls++
		canonicalRoot, resolveErr := filepath.EvalSymlinks(root)
		if resolveErr != nil {
			t.Fatalf("resolve same-disk test destination: %v", resolveErr)
		}
		if scope != DestinationScopeOtherPartition || sourceID != testSourceFingerprint ||
			sourceVolume != testVolumeRef || directory != canonicalRoot {
			t.Fatalf("unexpected same-disk destination verification: scope=%q source=%q volume=%q directory=%q want=%q",
				scope, sourceID, sourceVolume, directory, canonicalRoot)
		}
		return nil
	}
	report, err := CaptureDriverBackup(context.Background(), selection, root, deps)
	if err != nil {
		t.Fatal(err)
	}
	manifest := report.Manifest
	if report.DestinationScope != DestinationScopeOtherPartition ||
		report.DestinationVerifiedDifferentDisk ||
		!report.DestinationVerifiedDifferentPartition ||
		manifest.DestinationScope != DestinationScopeOtherPartition ||
		manifest.DestinationVerifiedDifferentDisk ||
		!manifest.DestinationVerifiedDifferentPartition ||
		!manifest.DestinationSharesSourcePhysicalDisk ||
		!manifest.SourceDiskWritesEnabled || manifest.SourceVolumeWritesEnabled ||
		!strings.Contains(manifest.ScopeNote, "NO es un respaldo independiente") ||
		verifyCalls != 3 {
		t.Fatalf("same-disk staging assurance was not represented correctly: %#v calls=%d", report, verifyCalls)
	}
	if err := ValidateManifest(manifest); err != nil {
		t.Fatalf("same-disk staging manifest rejected: %v", err)
	}
}

func TestValidateManifestRejectsMislabelledSameDiskStaging(t *testing.T) {
	selection := testSelectionReport()
	exporter := &fakeExporter{files: map[string][]byte{"driver.inf": []byte("[Version]\n")}}
	deps := validDependencies(selection, exporter)
	deps.DestinationScope = DestinationScopeOtherPartition
	report, err := CaptureDriverBackup(context.Background(), selection, t.TempDir(), deps)
	if err != nil {
		t.Fatal(err)
	}
	tampered := report.Manifest
	tampered.DestinationVerifiedDifferentDisk = true
	if err := ValidateManifest(tampered); err == nil {
		t.Fatal("same-disk staging was accepted after being labelled as another disk")
	}
	tampered = report.Manifest
	tampered.SourceDiskWritesEnabled = false
	if err := ValidateManifest(tampered); err == nil {
		t.Fatal("same-disk writes were hidden in the manifest")
	}
}
