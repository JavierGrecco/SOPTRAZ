package contracts

import (
	"os"
	"strings"
	"testing"
)

func rescueMediaExample(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("../../examples/contracts/rescue-media-manifest.example.json")
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func replaceRescueMediaFixture(t *testing.T, old, replacement string) string {
	t.Helper()
	raw := rescueMediaExample(t)
	if count := strings.Count(raw, old); count != 1 {
		t.Fatalf("fixture drift: expected one occurrence of %q, found %d", old, count)
	}
	return strings.Replace(raw, old, replacement, 1)
}

func TestRescueMediaManifestRejectsNonCanonicalOrEscapingTargetPath(t *testing.T) {
	raw := replaceRescueMediaFixture(t,
		"\"targetPath\": \"rescue/media/images/example-rescue/example-rescue-1.0.0.iso\"",
		"\"targetPath\": \"rescue/media/../../outside.iso\"",
	)
	if err := ValidateDocument("rescue-media", []byte(raw)); err == nil {
		t.Fatal("path traversal in rescue media target must be rejected")
	}
}

func TestRescueMediaManifestRejectsManifestTargetAsImagePath(t *testing.T) {
	raw := replaceRescueMediaFixture(t,
		"\"targetPath\": \"rescue/media/images/example-rescue/example-rescue-1.0.0.iso\"",
		"\"targetPath\": \"rescue/media/manifests/example-rescue/1.0.0.json\"",
	)
	if err := ValidateDocument("rescue-media", []byte(raw)); err == nil {
		t.Fatal("an image manifest must not point to a manifest target")
	}
}

func TestRescueMediaManifestRejectsImagePathWithoutAssetName(t *testing.T) {
	raw := replaceRescueMediaFixture(t,
		"\"targetPath\": \"rescue/media/images/example-rescue/example-rescue-1.0.0.iso\"",
		"\"targetPath\": \"rescue/media/images/example-rescue/\"",
	)
	if err := ValidateDocument("rescue-media", []byte(raw)); err == nil {
		t.Fatal("image target must include both source and asset name")
	}
}

func TestRescueMediaManifestRejectsNonCanonicalImageSource(t *testing.T) {
	raw := replaceRescueMediaFixture(t,
		"\"targetPath\": \"rescue/media/images/example-rescue/example-rescue-1.0.0.iso\"",
		"\"targetPath\": \"rescue/media/images/../example-rescue.iso\"",
	)
	if err := ValidateDocument("rescue-media", []byte(raw)); err == nil {
		t.Fatal("image source identifier must be canonical")
	}
}

func TestRescueMediaManifestRejectsCredentialBearingURLs(t *testing.T) {
	raw := replaceRescueMediaFixture(t,
		"https://example.invalid/project/releases/download/1.0.0/example-rescue-1.0.0.iso",
		"https://user:secret@example.invalid/rescue.iso",
	)
	if err := ValidateDocument("rescue-media", []byte(raw)); err == nil {
		t.Fatal("upstream asset URL with embedded credentials must be rejected")
	}
}

func TestRescueMediaManifestRequiresEvidenceForRedistribution(t *testing.T) {
	raw := replaceRescueMediaFixture(t,
		"\"distribution\": \"review_required\"",
		"\"distribution\": \"redistribution_allowed\"",
	)
	if err := ValidateDocument("rescue-media", []byte(raw)); err == nil {
		t.Fatal("redistribution approval without review evidence must be rejected")
	}
}

func TestRescueMediaManifestRejectsInvalidUpstreamChecksum(t *testing.T) {
	raw := replaceRescueMediaFixture(t,
		"\"upstreamChecksum\": null",
		"\"upstreamChecksum\": {\"algorithm\": \"sha256\", \"digest\": \"deadbeef\", \"sourceUrl\": \"https://example.invalid/checksums\"}",
	)
	if err := ValidateDocument("rescue-media", []byte(raw)); err == nil {
		t.Fatal("truncated upstream checksum must be rejected")
	}
}

func TestRescueMediaManifestRejectsIncorrectSHA512Length(t *testing.T) {
	raw := replaceRescueMediaFixture(t,
		"\"upstreamChecksum\": null",
		"\"upstreamChecksum\": {\"algorithm\": \"sha512\", \"digest\": \""+strings.Repeat("a", 127)+"\", \"sourceUrl\": \"https://example.invalid/checksums\"}",
	)
	if err := ValidateDocument("rescue-media", []byte(raw)); err == nil {
		t.Fatal("SHA-512 checksum with 127 characters must be rejected")
	}
}

func TestRescueMediaManifestRequiresRFC3339LicenseReviewDate(t *testing.T) {
	raw := replaceRescueMediaFixture(t,
		"\"distribution\": \"review_required\"",
		"\"distribution\": \"redistribution_allowed\",\n    \"reviewedAt\": \"not-a-date\",\n    \"reviewEvidenceUrl\": \"https://example.invalid/license-review\"",
	)
	if err := ValidateDocument("rescue-media", []byte(raw)); err == nil {
		t.Fatal("redistribution approval with an invalid review date must be rejected")
	}
}

func TestRescueMediaManifestKeepsProhibitedDistributionBlocked(t *testing.T) {
	raw := replaceRescueMediaFixture(t,
		"\"distribution\": \"review_required\"",
		"\"distribution\": \"prohibited\"",
	)
	if err := ValidateDocument("rescue-media", []byte(raw)); err == nil {
		t.Fatal("a prohibited media license must not enter the candidate catalog")
	}
}

func TestRescueMediaManifestRequiresBlockingReason(t *testing.T) {
	raw := replaceRescueMediaFixture(t,
		"\"catalogState\": \"candidate\"",
		"\"catalogState\": \"blocked\"",
	)
	if err := ValidateDocument("rescue-media", []byte(raw)); err == nil {
		t.Fatal("blocked media without a reason must be rejected")
	}
}

func TestRescueMediaManifestRejectsDuplicateCompatibilityValues(t *testing.T) {
	raw := replaceRescueMediaFixture(t,
		"\"bootArchitectures\": [\"x64\"]",
		"\"bootArchitectures\": [\"x64\", \"x64\"]",
	)
	if err := ValidateDocument("rescue-media", []byte(raw)); err == nil {
		t.Fatal("duplicate boot architectures must be rejected")
	}
}

func TestRescueMediaManifestRejectsUnknownMixedWithSpecificCompatibility(t *testing.T) {
	raw := replaceRescueMediaFixture(t,
		"\"bootArchitectures\": [\"x64\"]",
		"\"bootArchitectures\": [\"x64\", \"unknown\"]",
	)
	if err := ValidateDocument("rescue-media", []byte(raw)); err == nil {
		t.Fatal("unknown architecture must not be mixed with specific supported architectures")
	}
}

func TestRescueMediaManifestRejectsUnknownMixedWithSpecificOperatingSystems(t *testing.T) {
	raw := replaceRescueMediaFixture(t,
		"\"targetOperatingSystems\": [\"windows\", \"linux\"]",
		"\"targetOperatingSystems\": [\"windows\", \"unknown\"]",
	)
	if err := ValidateDocument("rescue-media", []byte(raw)); err == nil {
		t.Fatal("unknown operating system must not be mixed with specific supported operating systems")
	}
}

func TestRescueMediaManifestRejectsUnknownMixedWithSpecificFirmwareModes(t *testing.T) {
	raw := replaceRescueMediaFixture(t,
		"\"firmwareModes\": [\"uefi\"]",
		"\"firmwareModes\": [\"uefi\", \"unknown\"]",
	)
	if err := ValidateDocument("rescue-media", []byte(raw)); err == nil {
		t.Fatal("unknown firmware mode must not be mixed with specific supported firmware modes")
	}
}

func TestRescueMediaManifestRejectsMalformedSemVerManifestVersion(t *testing.T) {
	tests := []struct {
		name    string
		version string
	}{
		{name: "empty prerelease", version: "1.0.0-"},
		{name: "empty prerelease identifier", version: "1.0.0-alpha..1"},
		{name: "numeric prerelease with leading zero", version: "1.0.0-01"},
		{name: "empty build metadata", version: "1.0.0+"},
		{name: "empty build identifier", version: "1.0.0+build..1"},
		{name: "core component with leading zero", version: "01.0.0"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			raw := replaceRescueMediaFixture(t,
				"\"manifestVersion\": \"0.1.0\"",
				"\"manifestVersion\": \""+test.version+"\"",
			)
			if err := ValidateDocument("rescue-media", []byte(raw)); err == nil {
				t.Fatalf("manifest accepted malformed SemVer %q", test.version)
			}
		})
	}
}

func TestRescueMediaManifestAcceptsSemVerPrereleaseAndBuildMetadata(t *testing.T) {
	const version = "1.2.3-rc.1+build.007"
	raw := replaceRescueMediaFixture(t,
		"\"manifestVersion\": \"0.1.0\"",
		"\"manifestVersion\": \""+version+"\"",
	)
	if err := ValidateDocument("rescue-media", []byte(raw)); err != nil {
		t.Fatalf("manifest rejected valid SemVer %q: %v", version, err)
	}
}
