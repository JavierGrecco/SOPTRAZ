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
)

func writePlanFixtureBundle(t *testing.T, root string, categories ...string) {
	t.Helper()
	manifest := MigrationBundleManifest{
		SchemaVersion:                       BundleManifestSchemaVersion,
		Status:                              BundleStatusSealed,
		CreatedAt:                           time.Date(2026, 12, 29, 18, 0, 0, 0, time.UTC),
		SourcePhysicalDiskFingerprint:       "sha256:" + strings.Repeat("a", 64),
		DestinationScope:                    BundleDestinationScopeOtherDisk,
		DestinationPhysicalDiskFingerprints: []string{"sha256:" + strings.Repeat("b", 64)},
		DestinationVerifiedDifferentDisk:    true,
		DestinationWritesPerformed:          true,
		Warnings:                            []Warning{},
		RestoreReadiness:                    BundleRestoreReadinessInventoryOnly,
		FinalBundleCreated:                  true,
		FilesCopied:                         true,
		ExecutionEnabled:                    false,
		AutomaticRestoreEnabled:             false,
		MutationsApplied:                    false,
		SecretsIncluded:                     false,
	}
	for index, category := range categories {
		if category == BundleCategoryUserSelectedData {
			manifest.PotentiallySensitiveUserDataIncluded = true
		}
		path := "artifacts/" + strings.ReplaceAll(category, "_", "-") + "-" + string(rune('a'+index)) + ".bin"
		payload := []byte("fixture-" + category)
		hash := sha256.Sum256(payload)
		signature := BundleSignatureNotApplicable
		license := BundleLicenseNotApplicable
		source := BundleSourceInventory
		switch category {
		case BundleCategoryDriverFile:
			signature = BundleSignatureNotChecked
			license = BundleLicenseNotReviewed
			source = BundleSourceDriverBackup
		case BundleCategoryDriverManifest:
			source = BundleSourceDriverBackupManifest
		case BundleCategoryOEMInstaller, BundleCategoryApplicationInstaller:
			signature = BundleSignatureIndeterminate
			license = BundleLicenseNotReviewed
			source = BundleSourceSelectedInstaller
		case BundleCategoryUserSelectedData:
			source = BundleSourceSelectedData
		case BundleCategoryInventoryReport:
			source = BundleSourceInventory
		}
		artifact, err := newBundleArtifact(category, source, path, uint64(len(payload)), hex.EncodeToString(hash[:]), signature, license)
		if err != nil {
			t.Fatalf("new artifact: %v", err)
		}
		manifest.Artifacts = append(manifest.Artifacts, artifact)
	}
	if len(manifest.Artifacts) == 0 {
		t.Fatal("fixture requires artifacts")
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	for index, category := range categories {
		path := filepath.Join(root, filepath.FromSlash(manifest.Artifacts[index].Path))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("fixture-"+category), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, BundleManifestFileName), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestBuildMigrationRestorePlanVerifiesAndClassifiesEveryArtifact(t *testing.T) {
	root := filepath.Join(t.TempDir(), "bundle")
	writePlanFixtureBundle(t, root,
		BundleCategoryDriverManifest,
		BundleCategoryDriverFile,
		BundleCategoryOEMInstaller,
		BundleCategoryApplicationInstaller,
		BundleCategoryUserSelectedData,
		BundleCategoryInventoryReport,
	)
	report, err := BuildMigrationRestorePlan(context.Background(), root, testMigrationBundleFileSystem{})
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != MigrationRestorePlanVerifiedReviewRequired ||
		report.ArtifactsVerified != 6 || report.DriverFiles != 1 ||
		report.InstallerFiles != 2 || report.UserDataFiles != 1 ||
		report.InventoryReports != 1 || len(report.Items) != 6 {
		t.Fatalf("unexpected plan summary: %+v", report)
	}
	if report.ExecutionEnabled || report.AutomaticRestoreEnabled || report.MutationsApplied ||
		report.TargetCompatibility != "not_assessed" {
		t.Fatalf("plan enabled a mutation or claims target compatibility: %+v", report)
	}
	expected := map[string]string{
		BundleCategoryDriverManifest:       MigrationRestoreDispositionSupportingManifest,
		BundleCategoryDriverFile:           MigrationRestoreDispositionReviewDriver,
		BundleCategoryOEMInstaller:         MigrationRestoreDispositionBlockedInstaller,
		BundleCategoryApplicationInstaller: MigrationRestoreDispositionBlockedInstaller,
		BundleCategoryUserSelectedData:     MigrationRestoreDispositionDataReview,
		BundleCategoryInventoryReport:      MigrationRestoreDispositionReferenceOnly,
	}
	for _, item := range report.Items {
		if item.Disposition != expected[item.Category] || item.Blockers == nil {
			t.Errorf("unexpected artifact plan: %+v", item)
		}
	}
}

func TestBuildMigrationRestorePlanRejectsTamperedArtifact(t *testing.T) {
	root := filepath.Join(t.TempDir(), "bundle")
	writePlanFixtureBundle(t, root, BundleCategoryDriverFile)
	artifactPath := filepath.Join(root, "artifacts", "driver-package-file-a.bin")
	if err := os.WriteFile(artifactPath, []byte("tampered"), 0o600); err != nil {
		t.Fatal(err)
	}
	report, err := BuildMigrationRestorePlan(context.Background(), root, testMigrationBundleFileSystem{})
	if err == nil || report.Status != "blocked" || report.ExecutionEnabled || report.MutationsApplied {
		t.Fatalf("tampered bundle was not blocked: report=%+v err=%v", report, err)
	}
}

func TestBuildMigrationRestorePlanRejectsUnlistedFiles(t *testing.T) {
	root := filepath.Join(t.TempDir(), "bundle")
	writePlanFixtureBundle(t, root, BundleCategoryInventoryReport)
	if err := os.WriteFile(filepath.Join(root, "extra.bin"), []byte("unlisted"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := BuildMigrationRestorePlan(context.Background(), root, testMigrationBundleFileSystem{}); err == nil {
		t.Fatal("unlisted file was accepted")
	}
}

func TestBuildMigrationRestorePlanCannotInferTrustFromTrustedSignatureOnly(t *testing.T) {
	root := filepath.Join(t.TempDir(), "bundle")
	writePlanFixtureBundle(t, root, BundleCategoryOEMInstaller)
	manifestPath := filepath.Join(root, BundleManifestFileName)
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var manifest MigrationBundleManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	manifest.Artifacts[0].SignatureStatus = BundleSignatureTrusted
	manifest.Artifacts[0].ArtifactID = MigrationBundleArtifactID(manifest.Artifacts[0])
	raw, err = json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifestPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	report, err := BuildMigrationRestorePlan(context.Background(), root, testMigrationBundleFileSystem{})
	if err != nil {
		t.Fatal(err)
	}
	if report.Items[0].Disposition != MigrationRestoreDispositionBlockedInstaller ||
		!strings.Contains(strings.Join(report.Items[0].Blockers, " "), "publicador") {
		t.Fatalf("trusted signature was incorrectly treated as execution authorization: %+v", report.Items[0])
	}
}

func TestBuildMigrationRestorePlanRespectsCancellation(t *testing.T) {
	root := filepath.Join(t.TempDir(), "bundle")
	writePlanFixtureBundle(t, root, BundleCategoryInventoryReport)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := BuildMigrationRestorePlan(ctx, root, testMigrationBundleFileSystem{}); err == nil {
		t.Fatal("cancelled plan verification succeeded")
	}
}
