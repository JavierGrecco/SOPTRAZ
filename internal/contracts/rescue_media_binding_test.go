package contracts

import (
	"os"
	"strings"
	"testing"
)

func rescueMediaBindingExample(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("../../examples/contracts/rescue-media-target-binding.example.json")
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestRescueMediaTargetBindingRejectsManifestPathIdentityMismatch(t *testing.T) {
	raw := strings.Replace(rescueMediaBindingExample(t),
		"soptraz.field.media.example-rescue/1.0.0.json",
		"soptraz.field.media.other-rescue/1.0.0.json", 1)
	if raw == rescueMediaBindingExample(t) {
		t.Fatal("fixture did not replace manifest identity")
	}
	if err := ValidateDocument("rescue-media-target-binding", []byte(raw)); err == nil {
		t.Fatal("binding must reject a manifest path for a different mediaId")
	}
}

func TestRescueMediaTargetBindingRejectsVersionMismatch(t *testing.T) {
	raw := strings.Replace(rescueMediaBindingExample(t),
		"\"version\": \"1.0.0\"",
		"\"version\": \"2.0.0\"", 1)
	if err := ValidateDocument("rescue-media-target-binding", []byte(raw)); err == nil {
		t.Fatal("binding must reject a manifest path for a different version")
	}
}

func TestRescueMediaTargetBindingRejectsNonCanonicalPath(t *testing.T) {
	raw := strings.Replace(rescueMediaBindingExample(t),
		"rescue/media/manifests/soptraz.field.media.example-rescue/1.0.0.json",
		"rescue/media/manifests/../../outside.json", 1)
	if err := ValidateDocument("rescue-media-target-binding", []byte(raw)); err == nil {
		t.Fatal("binding must reject traversal")
	}
}

func TestRescueMediaTargetBindingRejectsUnknownField(t *testing.T) {
	raw := strings.Replace(rescueMediaBindingExample(t),
		"\"mediaId\":",
		"\"unexpected\": true, \"mediaId\":", 1)
	if err := ValidateDocument("rescue-media-target-binding", []byte(raw)); err == nil {
		t.Fatal("binding must reject unknown fields")
	}
}

func TestRescueMediaTargetBindingRejectsDuplicateJSONKeys(t *testing.T) {
	raw := strings.Replace(rescueMediaBindingExample(t),
		"\"schemaVersion\": \"1.0.0\"",
		"\"schemaVersion\": \"1.0.0\", \"schemaVersion\": \"1.0.0\"", 1)
	if err := ValidateDocument("rescue-media-target-binding", []byte(raw)); err == nil {
		t.Fatal("binding must reject duplicate JSON keys")
	}
}

func TestRescueMediaTargetBindingRejectsInvalidSemVer(t *testing.T) {
	raw := strings.Replace(rescueMediaBindingExample(t),
		"\"version\": \"1.0.0\"",
		"\"version\": \"1.0.\"", 1)
	if err := ValidateDocument("rescue-media-target-binding", []byte(raw)); err == nil {
		t.Fatal("binding must reject invalid SemVer")
	}
}

func rescueMediaBindingWithVersion(t *testing.T, version string) string {
	t.Helper()
	raw := rescueMediaBindingExample(t)
	versionField := "\"version\": \"1.0.0\""
	pathSuffix := "/1.0.0.json"
	if strings.Count(raw, versionField) != 1 || strings.Count(raw, pathSuffix) != 1 {
		t.Fatal("fixture drift while preparing SemVer case")
	}
	raw = strings.Replace(raw, versionField, "\"version\": \""+version+"\"", 1)
	raw = strings.Replace(raw, pathSuffix, "/"+version+".json", 1)
	return raw
}

func TestRescueMediaTargetBindingRejectsMalformedSemVerIdentifiers(t *testing.T) {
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
			raw := rescueMediaBindingWithVersion(t, test.version)
			if err := ValidateDocument("rescue-media-target-binding", []byte(raw)); err == nil {
				t.Fatalf("binding accepted malformed SemVer %q", test.version)
			}
		})
	}
}

func TestRescueMediaTargetBindingAcceptsSemVerPrereleaseAndBuildMetadata(t *testing.T) {
	const version = "1.2.3-rc.1+build.007"
	raw := rescueMediaBindingWithVersion(t, version)
	if err := ValidateDocument("rescue-media-target-binding", []byte(raw)); err != nil {
		t.Fatalf("binding rejected valid SemVer %q: %v", version, err)
	}
}
