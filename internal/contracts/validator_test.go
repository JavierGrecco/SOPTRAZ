package contracts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/securityposture"
)

func readExample(t *testing.T, name string) []byte {
	t.Helper()
	path := filepath.Join("..", "..", "examples", "contracts", name)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read example %s: %v", name, err)
	}
	return raw
}

func TestExampleContractsValidate(t *testing.T) {
	cases := []struct {
		kind string
		name string
	}{
		{"manifest", "module-manifest.example.json"},
		{"action", "action-definition.example.json"},
		{"intervention", "intervention.example.json"},
		{"event", "intervention-event.example.json"},
		{"checkpoint", "audit-checkpoint.example.json"},
		{"artifact", "artifact-descriptor.example.json"},
		{"process-profile", "process-profile.example.json"},
		{"tool-pack", "tool-pack-manifest.example.json"},
		{"rescue-media", "rescue-media-manifest.example.json"},
		{"rescue-media-target-binding", "rescue-media-target-binding.example.json"},
		{"disk-inventory-report", "disk-inventory-report.example.json"},
		{"efi-filesystem-inspection", "efi-filesystem-inspection.example.json"},
		{"bcd-boot-partition-map", "bcd-boot-partition-map.example.json"},
		{"ntfs-partition-inspection", "ntfs-partition-inspection.example.json"},
		{"ntfs-stream-copy", "ntfs-stream-copy.example.json"},
		{"ntfs-evidence-report", "ntfs-evidence-report.example.json"},
		{"partition-plan", "partition-plan.example.json"},
		{"organization-security-profile", "organization-security-profile.example.json"},
		{"risk-override-authorization", "risk-override-authorization.example.json"},
	}
	for _, tc := range cases {
		t.Run(tc.kind, func(t *testing.T) {
			if err := ValidateDocument(tc.kind, readExample(t, tc.name)); err != nil {
				t.Fatalf("example should validate: %v", err)
			}
		})
	}
}


func TestRiskOverrideAuthorizationRejectsInvalidActionVersion(t *testing.T) {
	raw := string(readExample(t, "risk-override-authorization.example.json"))
	invalidVersion := strings.Replace(raw, "\x22actionVersion\x22: \x221.0.0\x22", "\x22actionVersion\x22: \x2201.0.0\x22", 1)
	if invalidVersion == raw {
		t.Fatal("fixture did not contain actionVersion")
	}
	if err := ValidateDocument("risk-override-authorization", []byte(invalidVersion)); err == nil {
		t.Fatal("risk override must reject a malformed SemVer actionVersion")
	}
}

func TestArtifactDescriptorRejectsMalformedSemanticVersion(t *testing.T) {
	raw := string(readExample(t, "artifact-descriptor.example.json"))
	invalid := strings.Replace(raw, `"version": "5.24.1"`, `"version": "5.24."`, 1)
	if err := ValidateDocument("artifact", []byte(invalid)); err == nil {
		t.Fatal("artifact descriptor must reject malformed SemVer")
	}
}
func TestArtifactDescriptorRejectsInvalidSizeAndPlatform(t *testing.T) {
	raw := string(readExample(t, "artifact-descriptor.example.json"))
	invalid := strings.Replace(raw, `"sizeBytes": 1048576`, `"sizeBytes": 0`, 1)
	if err := ValidateDocument("artifact", []byte(invalid)); err == nil {
		t.Fatal("artifact descriptor must reject sizeBytes = 0")
	}
	invalid = strings.Replace(raw, `"os": "linux"`, `"os": "darwin"`, 1)
	invalid = strings.Replace(invalid, `"architecture": "amd64"`, `"architecture": "386"`, 1)
	if err := ValidateDocument("artifact", []byte(invalid)); err == nil {
		t.Fatal("artifact descriptor must reject unsupported OS/architecture combinations")
	}
}
func TestCheckpointSchemaAcceptsEd25519AndECDSAP256(t *testing.T) {
	raw := string(readExample(t, "audit-checkpoint.example.json"))
	for _, algorithm := range []string{"ed25519", "ecdsa-p256-sha256"} {
		t.Run(algorithm, func(t *testing.T) {
			candidate := strings.Replace(raw, `"signatureAlgorithm": "ed25519"`, `"signatureAlgorithm": "`+algorithm+`"`, 1)
			if candidate == raw && algorithm != "ed25519" {
				t.Fatal("test fixture did not replace signatureAlgorithm")
			}
			if err := ValidateDocument("checkpoint", []byte(candidate)); err != nil {
				t.Fatalf("checkpoint schema rejected %s: %v", algorithm, err)
			}
		})
	}
}

func TestCheckpointSchemaRejectsUnsupportedSignatureAlgorithm(t *testing.T) {
	raw := string(readExample(t, "audit-checkpoint.example.json"))
	unsupported := strings.Replace(raw, `"signatureAlgorithm": "ed25519"`, `"signatureAlgorithm": "rsa-pss"`, 1)
	if unsupported == raw {
		t.Fatal("test fixture did not replace signatureAlgorithm")
	}
	if err := ValidateDocument("checkpoint", []byte(unsupported)); err == nil {
		t.Fatal("unsupported checkpoint signature algorithm must be rejected")
	}
}

func TestStableManifestAcceptsSupportedSignatureAlgorithms(t *testing.T) {
	base := string(readExample(t, "module-manifest.example.json"))
	base = strings.Replace(base, `"supportStatus": "experimental"`, `"supportStatus": "stable"`, 1)
	base = strings.Replace(base, `"integrity": {`, `"integrity": {
    "signature": {
      "algorithm": "ed25519",
      "keyId": "`+strings.Repeat("b", 64)+`",
      "value": "`+strings.Repeat("A", 86)+`=="
    },`, 1)
	for _, algorithm := range []string{"ed25519", "ecdsa-p256-sha256"} {
		t.Run(algorithm, func(t *testing.T) {
			candidate := strings.Replace(base, `"algorithm": "ed25519"`, `"algorithm": "`+algorithm+`"`, 1)
			if err := ValidateDocument("manifest", []byte(candidate)); err != nil {
				t.Fatalf("stable manifest should accept %s: %v", algorithm, err)
			}
		})
	}
}

func TestStableManifestRejectsUnsupportedSignatureAlgorithm(t *testing.T) {
	base := string(readExample(t, "module-manifest.example.json"))
	base = strings.Replace(base, `"supportStatus": "experimental"`, `"supportStatus": "stable"`, 1)
	base = strings.Replace(base, `"integrity": {`, `"integrity": {
    "signature": {
      "algorithm": "ed25519",
      "keyId": "`+strings.Repeat("b", 64)+`",
      "value": "`+strings.Repeat("A", 86)+`=="
    },`, 1)
	candidate := strings.Replace(base, `"algorithm": "ed25519"`, `"algorithm": "rsa-pss"`, 1)
	if err := ValidateDocument("manifest", []byte(candidate)); err == nil {
		t.Fatal("stable manifest must reject unsupported signature algorithms")
	}
}

func TestManifestRejectsUnknownFieldsAndUnsignedStableModules(t *testing.T) {
	raw := string(readExample(t, "module-manifest.example.json"))
	unknown := strings.Replace(raw, "\"description\":", "\"unexpected\": true, \"description\":", 1)
	if err := ValidateDocument("manifest", []byte(unknown)); err == nil {
		t.Fatal("manifest with unknown property should be rejected")
	}

	unsignedStable := strings.Replace(raw, "\"supportStatus\": \"experimental\"", "\"supportStatus\": \"stable\"", 1)
	if err := ValidateDocument("manifest", []byte(unsignedStable)); err == nil {
		t.Fatal("stable module without signature should be rejected")
	}
}

func TestActionRequiresApprovalForHighRiskOperations(t *testing.T) {
	raw := string(readExample(t, "action-definition.example.json"))
	highRisk := strings.Replace(raw, "\"risk\": \"read_only\"", "\"risk\": \"high\"", 1)
	if err := ValidateDocument("action", []byte(highRisk)); err == nil {
		t.Fatal("high-risk action without approval must be rejected")
	}

	destructive := strings.Replace(raw, "\"effects\": [\"host.read\"]", "\"effects\": [\"data.delete\"]", 1)
	if err := ValidateDocument("action", []byte(destructive)); err == nil {
		t.Fatal("destructive effect must require critical risk, admin and approval")
	}
}

func TestActionRequiresAdminAndApprovalForCriticalRisk(t *testing.T) {
	raw := string(readExample(t, "action-definition.example.json"))
	unsafe := strings.Replace(raw, "\"risk\": \"read_only\"", "\"risk\": \"critical\"", 1)
	if err := ValidateDocument("action", []byte(unsafe)); err == nil {
		t.Fatal("critical action without admin and approval must be rejected")
	}
}

func TestActionCompilesNestedSchemasAndBlocksRemoteReferences(t *testing.T) {
	raw := string(readExample(t, "action-definition.example.json"))

	invalidNested := strings.Replace(raw,
		"\"properties\": {},",
		"\"properties\": {\"device\": {\"type\": \"not-a-json-schema-type\"}},",
		1,
	)
	if err := ValidateDocument("action", []byte(invalidNested)); err == nil {
		t.Fatal("invalid nested parameter schema must be rejected")
	}

	remoteReference := strings.Replace(raw,
		"\"inputSchema\": {",
		"\"inputSchema\": {\"$ref\": \"https://example.invalid/external.json\",",
		1,
	)
	if err := ValidateDocument("action", []byte(remoteReference)); err == nil {
		t.Fatal("external parameter-schema references must be rejected")
	}
}

func TestUnknownKindMalformedJSONTrailingJSONAndSizeLimitAreRejected(t *testing.T) {
	if err := ValidateDocument("unknown", []byte("{}")); err == nil {
		t.Fatal("unknown contract kind must be rejected")
	}
	if err := ValidateDocument("manifest", []byte("{")); err == nil {
		t.Fatal("malformed JSON must be rejected")
	}
	if err := ValidateDocument("manifest", []byte("{} {}")); err == nil {
		t.Fatal("multiple JSON documents must be rejected")
	}
	if err := ValidateDocument("manifest", make([]byte, MaxDocumentBytes+1)); err == nil {
		t.Fatal("oversized document must be rejected")
	}
}

func TestValidateDocumentRejectsDuplicateKeysIncludingEscapedNames(t *testing.T) {
	raw := []byte(`{"schemaVersion":"1.0.0","metadata":{"owner":"one","o\u0077ner":"two"}}`)
	err := ValidateDocument("manifest", raw)
	if err == nil || !strings.Contains(err.Error(), "clave JSON duplicada") {
		t.Fatalf("ValidateDocument() error = %v, want duplicate-key rejection", err)
	}
}

func TestValidateDocumentRejectsInvalidUTF8(t *testing.T) {
	raw := append([]byte(`{"schemaVersion":"1.0.0","description":"`), 0xff)
	raw = append(raw, []byte(`"}`)...)
	err := ValidateDocument("manifest", raw)
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "utf-8") {
		t.Fatalf("ValidateDocument() error = %v, want invalid UTF-8 rejection", err)
	}
}

func TestProcessProfileRejectsShellAndUnknownExecutionFields(t *testing.T) {
	raw := string(readExample(t, "process-profile.example.json"))
	for _, candidate := range []string{
		strings.Replace(raw, `"executionMode": "direct_argv"`, `"executionMode": "shell"`, 1),
		strings.Replace(raw, `"networkAccess": "none"`, `"networkAccess": "read"`, 1),
		strings.Replace(raw, `"artifactId": "soptraz.osquery"`, `"artifactId": "../osquery"`, 1),
		strings.Replace(raw, `"fixedArguments": [`, `"command": "sh -c", "fixedArguments": [`, 1),
	} {
		if err := ValidateDocument("process-profile", []byte(candidate)); err == nil {
			t.Errorf("unsafe process profile was accepted: %s", candidate)
		}
	}
}

func TestProcessProfileRejectsControlCharactersAndExitCodeWithoutSuccess(t *testing.T) {
	raw := string(readExample(t, "process-profile.example.json"))
	control := strings.Replace(raw, `"SELECT name, version, build FROM os_version;"`, "SELECT name,\n version FROM os_version;", 1)
	if err := ValidateDocument("process-profile", []byte(control)); err == nil {
		t.Fatal("process profile must reject control characters in fixed arguments")
	}
	noSuccess := strings.Replace(raw, `"acceptedExitCodes": [0]`, `"acceptedExitCodes": [1]`, 1)
	if err := ValidateDocument("process-profile", []byte(noSuccess)); err == nil {
		t.Fatal("process profile must include exit code zero")
	}
}

func TestToolPackManifestExampleValidates(t *testing.T) {
	if err := ValidateDocument("tool-pack", readExample(t, "tool-pack-manifest.example.json")); err != nil {
		t.Fatalf("Tool Pack example should validate: %v", err)
	}
}

func TestToolPackRejectsMissingGPLSourceAndDanglingProfile(t *testing.T) {
	raw := string(readExample(t, "tool-pack-manifest.example.json"))

	withoutSource := strings.Replace(raw, `"kind": "source"`, `"kind": "documentation"`, 1)
	if err := ValidateDocument("tool-pack", []byte(withoutSource)); err == nil || !strings.Contains(err.Error(), "no incluye fuente correspondiente") {
		t.Fatalf("GPL tool without source: error = %v", err)
	}

	danglingProfile := strings.Replace(raw,
		`"targetPath": "profiles/smartmontools/read-health.json"`,
		`"targetPath": "profiles/smartmontools/missing.json"`,
		1,
	)
	if err := ValidateDocument("tool-pack", []byte(danglingProfile)); err == nil || !strings.Contains(err.Error(), "no referencia un asset process-profile") {
		t.Fatalf("dangling process profile: error = %v", err)
	}
}

func TestToolPackRejectsUnsafePathsAndDuplicateTools(t *testing.T) {
	raw := string(readExample(t, "tool-pack-manifest.example.json"))

	unsafePath := strings.Replace(raw,
		`"targetPath": "tools/osquery/5.24.1/linux-amd64/osqueryi"`,
		`"targetPath": "../outside/osqueryi"`,
		1,
	)
	if err := ValidateDocument("tool-pack", []byte(unsafePath)); err == nil {
		t.Fatal("Tool Pack must reject target path traversal")
	}

	duplicateTool := strings.Replace(raw,
		`"toolId": "soptraz.smartmontools"`,
		`"toolId": "soptraz.osquery"`,
		1,
	)
	if err := ValidateDocument("tool-pack", []byte(duplicateTool)); err == nil || !strings.Contains(err.Error(), "toolId duplicado") {
		t.Fatalf("duplicate tool ID: error = %v", err)
	}
}

func TestToolPackRequiresBinaryLicenseAndSBOM(t *testing.T) {
	raw := string(readExample(t, "tool-pack-manifest.example.json"))

	withoutBinary := strings.Replace(raw, `"kind": "binary"`, `"kind": "dependency"`, 1)
	if err := ValidateDocument("tool-pack", []byte(withoutBinary)); err == nil || !strings.Contains(err.Error(), "no declara ningún binario") {
		t.Fatalf("tool without binary: error = %v", err)
	}

	withoutSBOM := strings.Replace(raw, `"kind": "sbom"`, `"kind": "notice"`, 1)
	if err := ValidateDocument("tool-pack", []byte(withoutSBOM)); err == nil || !strings.Contains(err.Error(), "no incluye SBOM") {
		t.Fatalf("tool without SBOM: error = %v", err)
	}
}

func TestDiskInventoryReportRejectsExecutionAndMalformedIdentity(t *testing.T) {
	raw := string(readExample(t, "disk-inventory-report.example.json"))
	tests := map[string]string{
		"execution enabled":           strings.Replace(raw, "\"execution_enabled\": false", "\"execution_enabled\": true", 1),
		"malformed stable id":         strings.Replace(raw, "\"stable_id\": \"sha256:"+strings.Repeat("1", 64)+"\"", "\"stable_id\": \"sha256:short\"", 1),
		"wrong schema version":        strings.Replace(raw, "\"schema_version\": \"1.1.0\"", "\"schema_version\": \"1.0.0\"", 1),
		"placeholder identity source": strings.Replace(raw, "\"identity_source\": \"wwid\"", "\"identity_source\": \"unknown\"", 1),
	}
	for name, candidate := range tests {
		t.Run(name, func(t *testing.T) {
			if candidate == raw {
				t.Fatal("test fixture replacement did not change the input")
			}
			if err := ValidateDocument("disk-inventory-report", []byte(candidate)); err == nil {
				t.Fatal("invalid disk inventory report was accepted")
			}
		})
	}
}

func TestDiskInventoryReportReviewRequiredNeedsCompleteIndependentEvidence(t *testing.T) {
	raw := string(readExample(t, "disk-inventory-report.example.json"))
	raw = strings.Replace(raw, "\"assessment\": \"blocked\"", "\"assessment\": \"review_required\"", 1)
	raw = strings.Replace(raw, "\"media_independence_confirmed\": false", "\"media_independence_confirmed\": true", 1)
	raw = strings.Replace(raw, "\"physical_media_overlap\": true", "\"physical_media_overlap\": false", 1)
	raw = strings.Replace(raw, "\"stable_id\": \"sha256:"+strings.Repeat("1", 64)+"\"", "\"stable_id\": \"sha256:"+strings.Repeat("2", 64)+"\"", 1)
	destinationStart := strings.Index(raw, "\"destination\": {")
	if destinationStart < 0 {
		t.Fatal("destination object not found in fixture")
	}
	prefix, destination := raw[:destinationStart], raw[destinationStart:]
	destination = strings.Replace(destination, "\"device_instance_id\": \"linux:8:0\"", "\"device_instance_id\": \"linux:8:16\"", 1)
	destination = strings.Replace(destination, "\"major_minor\": \"8:0\"", "\"major_minor\": \"8:16\"", 1)
	raw = prefix + destination
	if err := ValidateDocument("disk-inventory-report", []byte(raw)); err != nil {
		t.Fatalf("complete independent review report should validate: %v", err)
	}

	incomplete := strings.Replace(raw, "\"topology_complete\": true", "\"topology_complete\": false", 1)
	if err := ValidateDocument("disk-inventory-report", []byte(incomplete)); err == nil {
		t.Fatal("review_required report with incomplete topology was accepted")
	}

	unknownReadOnly := strings.Replace(raw, "\"read_only_known\": true", "\"read_only_known\": false", 1)
	if err := ValidateDocument("disk-inventory-report", []byte(unknownReadOnly)); err == nil {
		t.Fatal("review_required report with unknown destination mount mode was accepted")
	}
}

func TestDiskInventorySchemaRejectsReviewRequiredWithSharedPhysicalMedia(t *testing.T) {
	raw := string(readExample(t, "disk-inventory-report.example.json"))
	raw = strings.Replace(raw, "\"assessment\": \"blocked\"", "\"assessment\": \"review_required\"", 1)
	raw = strings.Replace(raw, "\"media_independence_confirmed\": false", "\"media_independence_confirmed\": true", 1)
	if err := ValidateDocument("disk-inventory-report", []byte(raw)); err == nil {
		t.Fatal("review_required report with shared physical media was accepted")
	}
}

func TestOrganizationSecurityProfileRejectsDuplicateControlsAndMissingScope(t *testing.T) {
	raw := string(readExample(t, "organization-security-profile.example.json"))
	duplicateID := strings.Replace(raw, `"control_id": "removable-storage"`, `"control_id": "file-system"`, 1)
	if err := ValidateDocument("organization-security-profile", []byte(duplicateID)); err == nil || !strings.Contains(err.Error(), "duplicado") {
		t.Fatalf("duplicate control ID error = %v", err)
	}

	missingScope := strings.Replace(
		raw,
		`"rationale": "La empresa necesita revisar accesos a carpetas de datos críticos mediante SACL selectivas.",
      "scope_reference": "critical-business-folders"`,
		`"rationale": "La empresa necesita revisar accesos a carpetas de datos críticos mediante SACL selectivas."`,
		1,
	)
	if missingScope == raw {
		t.Fatal("test fixture did not remove the required logical scope")
	}
	if err := ValidateDocument("organization-security-profile", []byte(missingScope)); err == nil {
		t.Fatal("required file-system intent without logical scope must be rejected")
	}
}

func TestOrganizationSecurityProfileRejectsUnknownFieldsAndOversizedInput(t *testing.T) {
	raw := string(readExample(t, "organization-security-profile.example.json"))
	unknown := strings.Replace(raw, "{\n", "{\n  \"unknown_property\": true,\n", 1)
	if err := ValidateDocument("organization-security-profile", []byte(unknown)); err == nil {
		t.Fatal("organization profile with an unknown property must be rejected")
	}
	if err := ValidateDocument("organization-security-profile", make([]byte, securityposture.MaxOrganizationProfileBytes+1)); err == nil ||
		!strings.Contains(err.Error(), "límite") {
		t.Fatalf("oversized organization profile error = %v", err)
	}
}

func TestEFIFileSystemInspectionContractRejectsForbiddenEffects(t *testing.T) {
	raw := string(readExample(t, "efi-filesystem-inspection.example.json"))
	for _, test := range []struct {
		name string
		from string
		to   string
	}{
		{name: "filesystem mounted", from: `"volume_mounted": false`, to: `"volume_mounted": true`},
		{name: "EFI executed", from: `"files_executed": false`, to: `"files_executed": true`},
		{name: "filesystem mutated", from: `"mutations_applied": false`, to: `"mutations_applied": true`},
		{name: "exclusive access claimed", from: `"exclusive_access_proven": false`, to: `"exclusive_access_proven": true`},
	} {
		t.Run(test.name, func(t *testing.T) {
			candidate := strings.Replace(raw, test.from, test.to, 1)
			if candidate == raw {
				t.Fatal("test fixture did not replace the target field")
			}
			if err := ValidateDocument("efi-filesystem-inspection", []byte(candidate)); err == nil {
				t.Fatal("contract accepted a forbidden effect or false exclusivity claim")
			}
		})
	}
}

func TestBCDBootPartitionMapRejectsRoleElementMismatch(t *testing.T) {
	raw := string(readExample(t, "bcd-boot-partition-map.example.json"))
	invalid := strings.Replace(raw, `"element_id": "11000001"`, `"element_id": "21000001"`, 1)
	if invalid == raw {
		t.Fatal("fixture did not contain Device element identifier")
	}
	if err := ValidateDocument("bcd-boot-partition-map", []byte(invalid)); err == nil {
		t.Fatal("BCD partition map must reject a role and element identifier mismatch")
	}
}

func TestBCDBootPartitionMapRejectsMutatingReports(t *testing.T) {
	raw := string(readExample(t, "bcd-boot-partition-map.example.json"))
	invalid := strings.Replace(raw, `"mutations_applied": false`, `"mutations_applied": true`, 1)
	if err := ValidateDocument("bcd-boot-partition-map", []byte(invalid)); err == nil {
		t.Fatal("BCD partition map must reject a report that claims mutations")
	}
}
