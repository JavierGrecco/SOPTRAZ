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

