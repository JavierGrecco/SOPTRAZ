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

func TestRescueMediaManifestRejectsNonCanonicalOrEscapingTargetPath(t *testing.T) {
	raw := rescueMediaExample(t)
	invalid := strings.Replace(raw,
		"\"targetPath\": \"rescue/media/example-rescue/1.0.0/example-rescue-1.0.0.iso\"",
		"\"targetPath\": \"rescue/media/../../outside.iso\"",
		1,
	)
	if err := ValidateDocument("rescue-media", []byte(invalid)); err == nil {
		t.Fatal("path traversal in rescue media target must be rejected")
	}
}

func TestRescueMediaManifestRejectsCredentialBearingURLs(t *testing.T) {
	raw := strings.Replace(rescueMediaExample(t),
		"https://example.invalid/project/releases/download/1.0.0/example-rescue-1.0.0.iso",
		"https://user:secret@example.invalid/rescue.iso",
		1,
	)
	if err := ValidateDocument("rescue-media", []byte(raw)); err == nil {
		t.Fatal("upstream asset URL with embedded credentials must be rejected")
	}
}

func TestRescueMediaManifestRequiresEvidenceForRedistribution(t *testing.T) {
	raw := strings.Replace(rescueMediaExample(t),
		"\"distribution\": \"review_required\"",
		"\"distribution\": \"redistribution_allowed\"",
		1,
	)
	if err := ValidateDocument("rescue-media", []byte(raw)); err == nil {
		t.Fatal("redistribution approval without review evidence must be rejected")
	}
}

func TestRescueMediaManifestRejectsInvalidUpstreamChecksum(t *testing.T) {
	raw := strings.Replace(rescueMediaExample(t),
		"\"upstreamChecksum\": null",
		"\"upstreamChecksum\": {\"algorithm\": \"sha256\", \"digest\": \"deadbeef\", \"sourceUrl\": \"https://example.invalid/checksums\"}",
		1,
	)
	if err := ValidateDocument("rescue-media", []byte(raw)); err == nil {
		t.Fatal("truncated upstream checksum must be rejected")
	}
}

func TestRescueMediaManifestRequiresBlockingReason(t *testing.T) {
	raw := strings.Replace(rescueMediaExample(t),
		"\"catalogState\": \"candidate\"",
		"\"catalogState\": \"blocked\"",
		1,
	)
	if err := ValidateDocument("rescue-media", []byte(raw)); err == nil {
		t.Fatal("blocked media without a reason must be rejected")
	}
}

func TestRescueMediaManifestRejectsDuplicateCompatibilityValues(t *testing.T) {
	raw := strings.Replace(rescueMediaExample(t),
		"\"bootArchitectures\": [\"x64\"]",
		"\"bootArchitectures\": [\"x64\", \"x64\"]",
		1,
	)
	if err := ValidateDocument("rescue-media", []byte(raw)); err == nil {
		t.Fatal("duplicate boot architectures must be rejected")
	}
}

func TestRescueMediaManifestRejectsUnknownMixedWithSpecificCompatibility(t *testing.T) {
	raw := strings.Replace(rescueMediaExample(t),
		"\"bootArchitectures\": [\"x64\"]",
		"\"bootArchitectures\": [\"x64\", \"unknown\"]",
		1,
	)
	if err := ValidateDocument("rescue-media", []byte(raw)); err == nil {
		t.Fatal("unknown architecture must not be mixed with specific supported architectures")
	}
}
