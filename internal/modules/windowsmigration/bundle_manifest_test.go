package windowsmigration

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func bundleArtifact(category, sourceKind, artifactPath, signatureStatus, licenseStatus string, size uint64) MigrationBundleArtifact {
	hash := sha256.Sum256([]byte("fixture-content"))
	artifact := MigrationBundleArtifact{
		Category:        category,
		SourceKind:      sourceKind,
		Path:            artifactPath,
		SizeBytes:       size,
		SHA256:          hex.EncodeToString(hash[:]),
		SignatureStatus: signatureStatus,
		LicenseStatus:   licenseStatus,
	}
	artifact.ArtifactID = MigrationBundleArtifactID(artifact)
	return artifact
}

func validMigrationBundleManifest() MigrationBundleManifest {
	return MigrationBundleManifest{
		SchemaVersion:                       BundleManifestSchemaVersion,
		Status:                              BundleStatusSealed,
		CreatedAt:                           time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC),
		SourcePhysicalDiskFingerprint:       "sha256:" + strings.Repeat("a", 64),
		DestinationScope:                    BundleDestinationScopeOtherDisk,
		DestinationPhysicalDiskFingerprints: []string{"sha256:" + strings.Repeat("b", 64)},
		DestinationVerifiedDifferentDisk:    true,
		DestinationWritesPerformed:          true,
		Artifacts: []MigrationBundleArtifact{
			bundleArtifact(
				BundleCategoryDriverFile,
				BundleSourceDriverBackup,
				"drivers/inf/display/driver.inf",
				BundleSignatureNotChecked,
				BundleLicenseNotReviewed,
				128,
			),
			bundleArtifact(
				BundleCategoryDriverManifest,
				BundleSourceDriverBackupManifest,
				"drivers/soptraz-driver-backup.json",
				BundleSignatureNotApplicable,
				BundleLicenseNotApplicable,
				80,
			),
			bundleArtifact(
				BundleCategoryOEMInstaller,
				BundleSourceSelectedInstaller,
				"installers/oem/vendor-driver.msi",
				BundleSignatureTrusted,
				BundleLicenseNotReviewed,
				256,
			),
			bundleArtifact(
				BundleCategoryUserSelectedData,
				BundleSourceSelectedData,
				"user-data/documents/notes.txt",
				BundleSignatureNotApplicable,
				BundleLicenseNotApplicable,
				64,
			),
			bundleArtifact(
				BundleCategoryInventoryReport,
				BundleSourceInventory,
				"reports/application-inventory.json",
				BundleSignatureNotApplicable,
				BundleLicenseNotApplicable,
				96,
			),
		},
		Warnings: []Warning{
			{Code: "license_review_pending", Message: "El instalador requiere revisión de licencia antes de su reinstalación."},
		},
		RestoreReadiness:                     BundleRestoreReadinessInventoryOnly,
		FinalBundleCreated:                   true,
		FilesCopied:                          true,
		ExecutionEnabled:                     false,
		AutomaticRestoreEnabled:              false,
		MutationsApplied:                     false,
		SecretsIncluded:                      false,
		PotentiallySensitiveUserDataIncluded: true,
	}
}

func TestValidateMigrationBundleManifestAcceptsBoundedSealedBundle(t *testing.T) {
	manifest := validMigrationBundleManifest()
	if err := ValidateMigrationBundleManifest(manifest); err != nil {
		t.Fatalf("ValidateMigrationBundleManifest() error = %v", err)
	}
}

func TestMigrationBundleArtifactIDIsDeterministicAndContentBound(t *testing.T) {
	artifact := bundleArtifact(
		BundleCategoryOEMInstaller,
		BundleSourceSelectedInstaller,
		"installers/app.msi",
		BundleSignatureTrusted,
		BundleLicenseNotReviewed,
		12,
	)
	first := MigrationBundleArtifactID(artifact)
	if first != MigrationBundleArtifactID(artifact) {
		t.Fatal("artifact identifier is not deterministic")
	}
	artifact.SHA256 = strings.Repeat("b", 64)
	if first == MigrationBundleArtifactID(artifact) {
		t.Fatal("artifact identifier did not change with the content hash")
	}
}

func TestValidateMigrationBundleManifestRejectsUnsafePaths(t *testing.T) {
	unsafe := []string{
		"",
		"/absolute/file.exe",
		"../outside.exe",
		"drivers/../../outside.inf",
		"drivers\\escape.inf",
		"C:/Windows/driver.inf",
		"\\\\server\\share\\file.exe",
		"drivers/file.inf:stream",
		"drivers//file.inf",
		"drivers/./file.inf",
		"drivers/CON.txt",
		"drivers/CON .txt",
		"drivers/LPT1/catalog.cat",
		"drivers/trailing./file.inf",
		"drivers/trailing /file.inf",
		"soptraz-migration.json",
	}
	for _, value := range unsafe {
		t.Run(value, func(t *testing.T) {
			manifest := validMigrationBundleManifest()
			manifest.Artifacts[0].Path = value
			manifest.Artifacts[0].ArtifactID = MigrationBundleArtifactID(manifest.Artifacts[0])
			if err := ValidateMigrationBundleManifest(manifest); err == nil {
				t.Fatalf("unsafe path %q was accepted", value)
			}
		})
	}
}

func TestValidateMigrationBundleManifestRejectsCaseAndParentCollisions(t *testing.T) {
	t.Run("case insensitive duplicate", func(t *testing.T) {
		manifest := validMigrationBundleManifest()
		second := manifest.Artifacts[0]
		second.Path = "DRIVERS/INF/DISPLAY/DRIVER.INF"
		second.ArtifactID = MigrationBundleArtifactID(second)
		manifest.Artifacts = append(manifest.Artifacts, second)
		if err := ValidateMigrationBundleManifest(manifest); err == nil {
			t.Fatal("case-insensitive duplicate path was accepted")
		}
	})
	t.Run("file parent collision", func(t *testing.T) {
		manifest := validMigrationBundleManifest()
		second := bundleArtifact(
			BundleCategoryInventoryReport,
			BundleSourceInventory,
			"drivers/inf",
			BundleSignatureNotApplicable,
			BundleLicenseNotApplicable,
			32,
		)
		manifest.Artifacts = append(manifest.Artifacts, second)
		if err := ValidateMigrationBundleManifest(manifest); err == nil {
			t.Fatal("file path also used as an artifact parent was accepted")
		}
	})
}

func TestValidateMigrationBundleManifestRejectsTamperedIdentityAndLimits(t *testing.T) {
	t.Run("artifact id mismatch", func(t *testing.T) {
		manifest := validMigrationBundleManifest()
		manifest.Artifacts[0].ArtifactID = "artifact-" + strings.Repeat("0", 64)
		if err := ValidateMigrationBundleManifest(manifest); err == nil {
			t.Fatal("tampered artifact identifier was accepted")
		}
	})
	t.Run("non canonical hash", func(t *testing.T) {
		manifest := validMigrationBundleManifest()
		manifest.Artifacts[0].SHA256 = strings.ToUpper(manifest.Artifacts[0].SHA256)
		manifest.Artifacts[0].ArtifactID = MigrationBundleArtifactID(manifest.Artifacts[0])
		if err := ValidateMigrationBundleManifest(manifest); err == nil {
			t.Fatal("non-canonical SHA-256 was accepted")
		}
	})
	t.Run("total byte limit", func(t *testing.T) {
		manifest := validMigrationBundleManifest()
		manifest.Artifacts = nil
		for index := 0; index < 3; index++ {
			manifest.Artifacts = append(manifest.Artifacts, bundleArtifact(
				BundleCategoryOEMInstaller,
				BundleSourceSelectedInstaller,
				"installers/package-"+string(rune('a'+index))+".msi",
				BundleSignatureTrusted,
				BundleLicenseNotReviewed,
				MaxBundleArtifactBytes,
			))
		}
		if err := ValidateMigrationBundleManifest(manifest); err == nil {
			t.Fatal("bundle above the aggregate byte limit was accepted")
		}
	})
	t.Run("automatic execution", func(t *testing.T) {
		manifest := validMigrationBundleManifest()
		manifest.ExecutionEnabled = true
		if err := ValidateMigrationBundleManifest(manifest); err == nil {
			t.Fatal("execution-enabled manifest was accepted")
		}
	})
	t.Run("secrets included", func(t *testing.T) {
		manifest := validMigrationBundleManifest()
		manifest.SecretsIncluded = true
		if err := ValidateMigrationBundleManifest(manifest); err == nil {
			t.Fatal("manifest containing secrets was accepted")
		}
	})
}

func TestValidateMigrationBundleManifestRejectsSourceOrChangedDestinationIdentity(t *testing.T) {
	t.Run("destination includes source disk", func(t *testing.T) {
		manifest := validMigrationBundleManifest()
		manifest.DestinationPhysicalDiskFingerprints = []string{manifest.SourcePhysicalDiskFingerprint}
		if err := ValidateMigrationBundleManifest(manifest); err == nil {
			t.Fatal("destination on the source physical disk was accepted")
		}
	})
	t.Run("destination identity is duplicated", func(t *testing.T) {
		manifest := validMigrationBundleManifest()
		manifest.DestinationPhysicalDiskFingerprints = []string{
			"sha256:" + strings.Repeat("b", 64),
			"sha256:" + strings.Repeat("b", 64),
		}
		if err := ValidateMigrationBundleManifest(manifest); err == nil {
			t.Fatal("duplicate destination physical-media identity was accepted")
		}
	})
	t.Run("destination is not verified", func(t *testing.T) {
		manifest := validMigrationBundleManifest()
		manifest.DestinationVerifiedDifferentDisk = false
		if err := ValidateMigrationBundleManifest(manifest); err == nil {
			t.Fatal("unverified destination was accepted")
		}
	})
}

func TestValidateMigrationBundleManifestChecksCategoryAndProvenancePairs(t *testing.T) {
	manifest := validMigrationBundleManifest()
	manifest.Artifacts[0].SourceKind = BundleSourceSelectedInstaller
	manifest.Artifacts[0].ArtifactID = MigrationBundleArtifactID(manifest.Artifacts[0])
	if err := ValidateMigrationBundleManifest(manifest); err == nil {
		t.Fatal("driver file with installer provenance was accepted")
	}
}

func TestDecodeMigrationBundleManifestUsesStrictJSONAndSchema(t *testing.T) {
	manifest := validMigrationBundleManifest()
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeMigrationBundleManifest(raw)
	if err != nil {
		t.Fatalf("DecodeMigrationBundleManifest() error = %v", err)
	}
	if len(decoded.Artifacts) != len(manifest.Artifacts) || decoded.Artifacts[0].ArtifactID != manifest.Artifacts[0].ArtifactID {
		t.Fatalf("decoded manifest differs: %#v", decoded)
	}

	duplicate := strings.Replace(string(raw), `"status":"sealed"`, `"status":"sealed","status":"sealed"`, 1)
	if _, err := DecodeMigrationBundleManifest([]byte(duplicate)); err == nil {
		t.Fatal("duplicate JSON member was accepted")
	}

	unknown := strings.TrimSuffix(string(raw), "}")
	unknown += `, "unexpected_execution_command":"format c:"}`
	if _, err := DecodeMigrationBundleManifest([]byte(unknown)); err == nil {
		t.Fatal("unknown manifest field was accepted")
	}

	if _, err := DecodeMigrationBundleManifest([]byte(`{"schema_version":"1.1.0","value":"\uD800"}`)); err == nil {
		t.Fatal("unpaired UTF-16 surrogate was accepted")
	}
}

func TestDecodeMigrationBundleManifestAcceptsPreviousSchemaWithoutUserData(t *testing.T) {
	manifest := validMigrationBundleManifest()
	manifest.SchemaVersion = BundleManifestPreviousSchemaVersion
	manifest.Artifacts = manifest.Artifacts[:3]
	manifest.PotentiallySensitiveUserDataIncluded = false
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeMigrationBundleManifest(raw); err != nil {
		t.Fatalf("previous schema with no user data should remain readable: %v", err)
	}
}

func TestDecodeMigrationBundleManifestRejectsUserDataInPreviousSchema(t *testing.T) {
	manifest := validMigrationBundleManifest()
	manifest.SchemaVersion = BundleManifestPreviousSchemaVersion
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeMigrationBundleManifest(raw); err == nil {
		t.Fatal("previous schema with user data declaration was accepted")
	}
}

func TestDecodeMigrationBundleManifestRejectsOversizedAndTrailingContent(t *testing.T) {
	if _, err := DecodeMigrationBundleManifest(nil); err == nil {
		t.Fatal("empty manifest was accepted")
	}
	if _, err := DecodeMigrationBundleManifest([]byte(strings.Repeat(" ", int(MaxBundleManifestBytes+1)))); err == nil {
		t.Fatal("oversized manifest was accepted")
	}
	raw, err := json.Marshal(validMigrationBundleManifest())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeMigrationBundleManifest(append(raw, []byte(" {}")...)); err == nil {
		t.Fatal("trailing JSON value was accepted")
	}
}
