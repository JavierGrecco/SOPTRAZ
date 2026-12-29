package windowsmigration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsdrivers"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowssoftware"
)

func validDriverBundle(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	catBytes, infBytes := []byte("catalog"), []byte("driver inf")
	catHash, infHash := sha256.Sum256(catBytes), sha256.Sum256(infBytes)
	for name, data := range map[string][]byte{
		"Display/display.cat": catBytes,
		"Display/driver.inf":  infBytes,
	} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	manifest := windowsdrivers.Manifest{
		SchemaVersion:                    windowsdrivers.SchemaVersion,
		GeneratedAt:                      time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC),
		Status:                           "captured",
		SourceInstallationID:             "win-" + strings.Repeat("b", 64),
		SourceWindowsDirectory:           "Windows",
		SourceFileSystem:                 "NTFS",
		SourcePhysicalDiskFingerprint:    "sha256:" + strings.Repeat("a", 64),
		SourceVolumeExtentCount:          1,
		ExportTool:                       windowsdrivers.ExportToolDISM,
		DestinationScope:                 windowsdrivers.DestinationScopeOtherDisk,
		FilesCount:                       2,
		PackagesCount:                    1,
		TotalBytes:                       uint64(len(catBytes) + len(infBytes)),
		Files:                            []windowsdrivers.FileRecord{
			{Path: "Display/display.cat", Size: uint64(len(catBytes)), SHA256: hex.EncodeToString(catHash[:])},
			{Path: "Display/driver.inf", Size: uint64(len(infBytes)), SHA256: hex.EncodeToString(infHash[:])},
		},
		Packages:                         []windowsdrivers.DriverPackage{{
			INFPath:             "Display/driver.inf",
			Provider:            "Example Vendor",
			Class:               "Display",
			DriverVersion:       "12/01/2026,1.2.3.4",
			CatalogFileDeclared: "display.cat",
			CatalogStatus:       "present_in_backup",
			MetadataStatus:      "parsed",
		}},
		DriverSignatureStatus:            windowsdrivers.SignatureNotVerified,
		HardwareCompatibilityStatus:      windowsdrivers.CompatibilityNotAssessed,
		DestinationWritesPerformed:       true,
		DestinationVerifiedDifferentDisk: true,
		ToolsInvoked:                     true,
		Findings:                         []string{},
		PrivacyNotice:                    "Review driver metadata before sharing.",
		ScopeNote:                        "Verified INF backup fixture.",
	}
	if err := windowsdrivers.ValidateManifest(manifest); err != nil {
		t.Fatalf("fixture manifest invalid: %v", err)
	}
	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, windowsdrivers.ManifestFileName), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return root
}

func availableApplications() windowssoftware.Report {
	return windowssoftware.Report{
		Status:                "available",
		InspectedKeys:         4,
		InspectedApplications: 1,
		EntryCount:            1,
		Entries:               []windowssoftware.Entry{{
			DisplayName:      "Example CAD",
			DisplayVersion:   "7.2",
			Publisher:        "Example Vendor",
			InstallScope:     windowssoftware.ScopeMachine,
			RegistryView:     windowssoftware.RegistryView64,
			InstallerType:    windowssoftware.InstallerMSI,
			RestoreReadiness: "ready",
		}},
		Warnings:              []windowssoftware.Warning{},
	}
}

func availableInstallers() *windowssoftware.InstallerCandidateReport {
	return &windowssoftware.InstallerCandidateReport{
		Status:                "available",
		CandidatesHashed:      1,
		BytesHashed:           512,
		SignatureVerification: "wintrust_authenticode_v2_cache_only",
		LicenseReview:         windowssoftware.LicenseNotReviewed,
		RestoreReadiness:      windowssoftware.RestoreReadinessInventoryOnly,
		Candidates:            []windowssoftware.InstallerCandidate{{
			FileName:            "ExampleCAD.msi",
			Extension:           ".msi",
			PackageKind:         windowssoftware.InstallerKindMSI,
			SizeBytes:           512,
			SHA256:              strings.Repeat("a", 64),
			SignatureStatus:     windowssoftware.SignatureTrusted,
			SignatureStatusCode: "0x00000000",
			LicenseStatus:       windowssoftware.LicenseNotReviewed,
			RestoreReadiness:    windowssoftware.RestoreReadinessInventoryOnly,
		}},
		Warnings:              []windowssoftware.Warning{},
	}
}

func TestBuildInventoryComposesEvidenceWithoutPromotingRestoreReadiness(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	report, err := BuildInventory(context.Background(), Inputs{
		GeneratedAt:   now,
		Applications:  availableApplications(),
		Drivers:       DriverBundleInput{Requested: true, Directory: validDriverBundle(t)},
		InstallerScan: availableInstallers(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != "complete" || report.DriverBackup.Status != "verified" ||
		report.DriverBackup.FilesVerified != 2 || report.DriverBackup.Packages[0].INFPath != "Display/driver.inf" ||
		report.ApplicationInventory.EntryCount != 1 || report.InstallerCandidates.CandidatesHashed != 1 {
		t.Fatalf("unexpected composed inventory: %#v", report)
	}
	if report.ApplicationInventory.Entries[0].RestoreReadiness != RestoreReadinessInventory ||
		report.InstallerCandidates.Candidates[0].RestoreReadiness != RestoreReadinessInventory ||
		report.DriverBackup.RestoreReadiness != RestoreReadinessInventory {
		t.Fatal("a source component was promoted to restorable")
	}
	if report.FinalBundleCreated || report.FilesCopied || report.ExecutionEnabled ||
		report.AutomaticRestoreEnabled || report.MutationsApplied || report.SecretsCollected ||
		report.SourcePathsExposed || len(report.Warnings) == 0 {
		t.Fatalf("inventory report lost a safety boundary or caveat: %#v", report)
	}
	if !report.GeneratedAt.Equal(now) {
		t.Fatalf("generated timestamp = %s, want %s", report.GeneratedAt, now)
	}
}

func TestBuildInventoryRejectsTamperedBundleAndDisclosesMissingSources(t *testing.T) {
	bundle := validDriverBundle(t)
	if err := os.WriteFile(filepath.Join(bundle, "Display", "driver.inf"), []byte("tampered"), 0o600); err != nil {
		t.Fatal(err)
	}
	blocked := &windowssoftware.InstallerCandidateReport{
		Status:           "blocked",
		Candidates:       []windowssoftware.InstallerCandidate{},
		Warnings:         []windowssoftware.Warning{{Code: "installer_directory_rejected", Message: "Directory rejected."}},
		RestoreReadiness: windowssoftware.RestoreReadinessInventoryOnly,
	}
	report, err := BuildInventory(context.Background(), Inputs{
		Applications:  windowssoftware.Report{Status: "partial", Entries: []windowssoftware.Entry{}, Warnings: []windowssoftware.Warning{}},
		Drivers:       DriverBundleInput{Requested: true, Directory: bundle},
		InstallerScan: blocked,
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != "partial" || report.DriverBackup.Status != "invalid" ||
		report.InstallerCandidates.Status != "blocked" || len(report.Warnings) == 0 {
		t.Fatalf("incomplete sources were not disclosed: %#v", report)
	}
}

func TestBuildInventoryRejectsUnsafeInstallerNames(t *testing.T) {
	installers := &windowssoftware.InstallerCandidateReport{
		Status:           "available",
		CandidatesHashed: 1,
		Candidates:       []windowssoftware.InstallerCandidate{{
			FileName:        "../outside.exe",
			Extension:       ".exe",
			PackageKind:     windowssoftware.InstallerKindEXE,
			SizeBytes:       1,
			SHA256:          strings.Repeat("a", 64),
			SignatureStatus: windowssoftware.SignatureTrusted,
		}},
		Warnings:         []windowssoftware.Warning{},
		RestoreReadiness: windowssoftware.RestoreReadinessInventoryOnly,
	}
	report, err := BuildInventory(context.Background(), Inputs{
		Applications:  availableApplications(),
		InstallerScan: installers,
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.InstallerCandidates.CandidatesHashed != 0 || report.InstallerCandidates.Status != "partial" {
		t.Fatalf("unsafe candidate escaped normalization: %#v", report.InstallerCandidates)
	}
}

func TestBuildInventoryHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := BuildInventory(ctx, Inputs{}); err == nil {
		t.Fatal("cancelled inventory build succeeded")
	}
}
