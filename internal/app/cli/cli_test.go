package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/diagnostics"
	moduleprofile "github.com/JavierGrecco/SOPTRAZ/internal/modules/deviceprofile"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/networkprobe"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/servicereport"
	platformprofile "github.com/JavierGrecco/SOPTRAZ/internal/platform/deviceprofile"
)

const validManifest = `{
  "schemaVersion":"1.0.0",
  "moduleId":"soptraz.example.readonly",
  "moduleVersion":"0.1.0",
  "displayName":"Example Reader",
  "description":"A sample module used by CLI contract tests.",
  "supportStatus":"experimental",
  "platforms":[{"os":"linux","architectures":["amd64"]}],
  "capabilities":["host.inventory.read"],
  "permissions":["host.read"],
  "dependencies":[],
  "license":"Apache-2.0",
  "integrity":{"sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},
  "createdAt":"2026-11-27T19:00:00Z"
}`

func writeTempJSON(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "contract.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	return path
}

func TestHelpIsReadOnlyAndSuccessful(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run([]string{"help"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("Run() code = %d, want 0; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "process-activity-report") || !strings.Contains(stdout.String(), "system-activity-report") || !strings.Contains(stdout.String(), "windows-migration-inventory") || !strings.Contains(stdout.String(), "windows-migration-capture") || !strings.Contains(stdout.String(), "windows-migration-plan") {
		t.Fatal("help output does not list activity report commands")
	}
	if !strings.Contains(stdout.String(), "No modifica el equipo") || !strings.Contains(stdout.String(), "checkpoint") || !strings.Contains(stdout.String(), "artifact") || !strings.Contains(stdout.String(), "device-profile") || !strings.Contains(stdout.String(), "device-errors-report") || !strings.Contains(stdout.String(), "time-status") || !strings.Contains(stdout.String(), "process-profile") || !strings.Contains(stdout.String(), "tool-pack") || !strings.Contains(stdout.String(), "system-report") || !strings.Contains(stdout.String(), "network-test") || !strings.Contains(stdout.String(), "process-report") || !strings.Contains(stdout.String(), "service-report") || !strings.Contains(stdout.String(), "windows-optimization-report") || !strings.Contains(stdout.String(), "windows-startup-report") || !strings.Contains(stdout.String(), "windows-offline-discovery") || !strings.Contains(stdout.String(), "windows-offline-evtx-probe") || !strings.Contains(stdout.String(), "windows-offline-evtx --select") || !strings.Contains(stdout.String(), "security-evidence-report") || !strings.Contains(stdout.String(), "battery-report") || !strings.Contains(stdout.String(), "thermal-report") || !strings.Contains(stdout.String(), "dns-test") || !strings.Contains(stdout.String(), "pc-check") || !strings.Contains(stdout.String(), "storage-report") || !strings.Contains(stdout.String(), "disk-inventory-report") || !strings.Contains(stdout.String(), "disk-partitions") || !strings.Contains(stdout.String(), "ntfs-scan") || !strings.Contains(stdout.String(), "ntfs-copy") || !strings.Contains(stdout.String(), "ntfs-scan-partition") || !strings.Contains(stdout.String(), "ntfs-copy-partition") || !strings.Contains(stdout.String(), "rescue-console") {
		t.Fatalf("unexpected help output: %q", stdout.String())
	}
}

func TestDiagnosticsPathCommandPrintsLocalReportFolder(t *testing.T) {
	want, err := diagnostics.DefaultDirectory()
	if err != nil {
		t.Fatalf("DefaultDirectory() error = %v", err)
	}
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"diagnostics-path"}, &stdout, &stderr); code != 0 {
		t.Fatalf("Run(diagnostics-path) code = %d; stderr=%q", code, stderr.String())
	}
	wantOutput := "Carpeta de informes técnicos: " + want + "\n"
	if stdout.String() != wantOutput {
		t.Fatalf("diagnostics path output = %q, want exactly %q", stdout.String(), wantOutput)
	}
	if strings.TrimSpace(stderr.String()) != "" {
		t.Fatalf("diagnostics path wrote unexpected stderr: %q", stderr.String())
	}
}

func TestDiagnosticsPathCommandRejectsArguments(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"diagnostics-path", "--json"}, &stdout, &stderr); code != 2 {
		t.Fatalf("Run(diagnostics-path --json) code = %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "uso: soptraz diagnostics-path") {
		t.Fatalf("unexpected diagnostics path usage: %q", stderr.String())
	}
}

func TestVersionJSON(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run([]string{"version", "--json"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("Run() code = %d; stderr=%q", code, stderr.String())
	}
	var got map[string]string
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if got["name"] != "SOPTRAZ" || got["version"] == "" {
		t.Fatalf("unexpected version response: %#v", got)
	}
}

func TestHostInfoJSON(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run([]string{"host-info", "--json"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("Run() code = %d; stderr=%q", code, stderr.String())
	}
	var got map[string]string
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	for _, key := range []string{"os", "architecture", "go_version"} {
		if got[key] == "" {
			t.Errorf("field %q is empty", key)
		}
	}
}

func TestValidateAcceptsValidManifest(t *testing.T) {
	path := writeTempJSON(t, validManifest)
	var stdout, stderr bytes.Buffer
	code := Run([]string{"validate", "manifest", path}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("Run() code = %d; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Contrato manifest válido") {
		t.Fatalf("unexpected output: %q", stdout.String())
	}
}

func TestValidateAcceptsCheckpointExample(t *testing.T) {
	examplePath := filepath.Join("..", "..", "..", "examples", "contracts", "audit-checkpoint.example.json")
	raw, err := os.ReadFile(examplePath)
	if err != nil {
		t.Fatalf("read checkpoint example: %v", err)
	}
	path := writeTempJSON(t, string(raw))
	var stdout, stderr bytes.Buffer
	code := Run([]string{"validate", "checkpoint", path}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("Run() code = %d; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Contrato checkpoint válido") {
		t.Fatalf("unexpected output: %q", stdout.String())
	}
}

func TestValidateAcceptsToolPackManifestExample(t *testing.T) {
	examplePath := filepath.Join("..", "..", "..", "examples", "contracts", "tool-pack-manifest.example.json")
	raw, err := os.ReadFile(examplePath)
	if err != nil {
		t.Fatalf("read Tool Pack example: %v", err)
	}
	path := writeTempJSON(t, string(raw))
	var stdout, stderr bytes.Buffer
	code := Run([]string{"validate", "tool-pack", path}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("Run() code = %d; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Contrato tool-pack válido") {
		t.Fatalf("unexpected output: %q", stdout.String())
	}
}

func TestValidateAcceptsDiskInventoryReportExample(t *testing.T) {
	examplePath := filepath.Join("..", "..", "..", "examples", "contracts", "disk-inventory-report.example.json")
	raw, err := os.ReadFile(examplePath)
	if err != nil {
		t.Fatalf("read disk inventory report example: %v", err)
	}
	path := writeTempJSON(t, string(raw))
	var stdout, stderr bytes.Buffer
	code := Run([]string{"validate", "disk-inventory-report", path}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("Run(validate disk-inventory-report) code = %d; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Contrato disk-inventory-report válido") {
		t.Fatalf("unexpected output: %q", stdout.String())
	}
}

func TestValidateAcceptsArtifactDescriptorExample(t *testing.T) {
	examplePath := filepath.Join("..", "..", "..", "examples", "contracts", "artifact-descriptor.example.json")
	raw, err := os.ReadFile(examplePath)
	if err != nil {
		t.Fatalf("read artifact descriptor example: %v", err)
	}
	path := writeTempJSON(t, string(raw))
	var stdout, stderr bytes.Buffer
	code := Run([]string{"validate", "artifact", path}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("Run() code = %d; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Contrato artifact válido") {
		t.Fatalf("unexpected output: %q", stdout.String())
	}
}
func TestValidateArtifactRejectsUnsafePathAndCredentials(t *testing.T) {
	examplePath := filepath.Join("..", "..", "..", "examples", "contracts", "artifact-descriptor.example.json")
	raw, err := os.ReadFile(examplePath)
	if err != nil {
		t.Fatalf("read artifact descriptor example: %v", err)
	}
	cases := []struct {
		name    string
		invalid string
	}{
		{name: "path traversal", invalid: strings.Replace(string(raw), `"relativePath": "osquery/5.24.1/linux-amd64/osqueryi"`, `"relativePath": "../escape.exe"`, 1)},
		{name: "URI credentials", invalid: strings.Replace(string(raw), `"sourceUri": "https://github.com/osquery/osquery/releases/tag/5.24.1"`, `"sourceUri": "https://user:secret@example.com/osqueryi"`, 1)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := writeTempJSON(t, tc.invalid)
			var stdout, stderr bytes.Buffer
			code := Run([]string{"validate", "artifact", path}, &stdout, &stderr)
			if code != 1 {
				t.Fatalf("Run() code = %d, want 1; stdout=%q stderr=%q", code, stdout.String(), stderr.String())
			}
			if !strings.Contains(stderr.String(), "descriptor de artefacto inválido") {
				t.Fatalf("unexpected error: %q", stderr.String())
			}
		})
	}
}
func TestValidateRejectsUnknownKindAndInvalidDocument(t *testing.T) {
	path := writeTempJSON(t, validManifest)
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"validate", "shell", path}, &stdout, &stderr); code != 1 {
		t.Fatalf("unknown kind code = %d, want 1", code)
	}

	stderr.Reset()
	invalid := writeTempJSON(t, `{"schemaVersion":"1.0.0","unexpected":true}`)
	if code := Run([]string{"validate", "manifest", invalid}, &stdout, &stderr); code != 1 {
		t.Fatalf("invalid document code = %d, want 1", code)
	}
}

func TestValidateRejectsMissingFileAndBadArguments(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"validate", "manifest"}, &stdout, &stderr); code != 2 {
		t.Fatalf("bad arguments code = %d, want 2", code)
	}
	stderr.Reset()
	if code := Run([]string{"validate", "manifest", filepath.Join(t.TempDir(), "missing.json")}, &stdout, &stderr); code != 1 {
		t.Fatalf("missing file code = %d, want 1", code)
	}
}

func TestUnknownCommandReturnsUsageError(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run([]string{"repair-everything"}, &stdout, &stderr)
	if code != 2 || !strings.Contains(stderr.String(), "comando desconocido") {
		t.Fatalf("unexpected result: code=%d stderr=%q", code, stderr.String())
	}
}

func TestDeviceProfileReportSerializesUnknownCapabilitiesExplicitly(t *testing.T) {
	report := buildDeviceProfileReport(platformprofile.Result{})
	var stdout bytes.Buffer
	if code := writeJSON(&stdout, report); code != 0 {
		t.Fatalf("writeJSON() code = %d", code)
	}

	var decoded map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &decoded); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	profile, ok := decoded["profile"].(map[string]any)
	if !ok {
		t.Fatalf("profile has unexpected type: %T", decoded["profile"])
	}
	capabilities, ok := profile["capabilities"].(map[string]any)
	if !ok {
		t.Fatalf("capabilities have unexpected type: %T", profile["capabilities"])
	}
	for _, key := range []string{"battery_present", "touch", "pen", "physical_keyboard", "dedicated_gpu", "thermal_sensors"} {
		if got := capabilities[key]; got != "unknown" {
			t.Errorf("capability %q = %#v, want unknown", key, got)
		}
	}
	if decoded["mutations_applied"] != false {
		t.Fatalf("mutations_applied = %#v, want false", decoded["mutations_applied"])
	}
	if decoded["collection_status"] != "collected" {
		t.Fatalf("collection_status = %#v, want collected", decoded["collection_status"])
	}
}

func TestDeviceCollectionStatusDistinguishesPartialAndUnavailable(t *testing.T) {
	errorValue := platformprofile.SourceError{Source: "windows.smbios", Message: "firmware API unavailable"}
	if got := deviceCollectionStatus(platformprofile.Result{SourceErrors: []platformprofile.SourceError{errorValue}}); got != "unavailable" {
		t.Fatalf("status without usable observations = %q, want unavailable", got)
	}

	partial := platformprofile.Result{
		Observations: moduleprofile.Observations{
			Capabilities: moduleprofile.Capabilities{
				Touch: moduleprofile.No,
			},
		},
		SourceErrors: []platformprofile.SourceError{errorValue},
	}
	if got := deviceCollectionStatus(partial); got != "partial" {
		t.Fatalf("status with usable observations and an error = %q, want partial", got)
	}
}

func TestDeviceProfileTextReportShowsUnknownAndNoMutation(t *testing.T) {
	report := buildDeviceProfileReport(platformprofile.Result{})
	var stdout bytes.Buffer
	writeDeviceProfileText(&stdout, report)
	output := stdout.String()
	for _, expected := range []string{
		"Tipo de equipo: Desconocido",
		"Confianza: Baja",
		"Pantalla táctil: Desconocido",
		"GPU dedicada: Desconocido",
		"Cambios aplicados: no",
	} {
		if !strings.Contains(output, expected) {
			t.Errorf("device profile report does not contain %q: %s", expected, output)
		}
	}
}

func TestDeviceProfileCommandRejectsInvalidArguments(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"device-profile", "--apply"}, &stdout, &stderr); code != 2 {
		t.Fatalf("invalid flag code = %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "uso: soptraz device-profile [--json]") {
		t.Fatalf("unexpected usage: %q", stderr.String())
	}
}

func TestDeviceProfileReportRetainsObservedFormFactorEvidence(t *testing.T) {
	report := buildDeviceProfileReport(platformprofile.Result{
		Observations: moduleprofile.Observations{
			SMBIOSChassisTypes: []uint16{30},
			Capabilities: moduleprofile.Capabilities{
				Touch:          moduleprofile.Yes,
				BatteryPresent: moduleprofile.Yes,
				PowerSource:    moduleprofile.PowerSourceAC,
			},
		},
	})
	if report.Profile.FormFactor != moduleprofile.FormFactorTablet {
		t.Fatalf("form factor = %q, want tablet", report.Profile.FormFactor)
	}
	if report.Profile.Confidence != moduleprofile.ConfidenceMedium {
		t.Fatalf("confidence = %q, want medium", report.Profile.Confidence)
	}
	if len(report.Profile.Evidence) != 1 || report.Profile.Evidence[0].Value != "30" {
		t.Fatalf("unexpected evidence: %#v", report.Profile.Evidence)
	}
}

func TestValidateAcceptsReadOnlyProcessProfileExample(t *testing.T) {
	examplePath := filepath.Join("..", "..", "..", "examples", "contracts", "process-profile.example.json")
	raw, err := os.ReadFile(examplePath)
	if err != nil {
		t.Fatalf("read process profile example: %v", err)
	}
	path := writeTempJSON(t, string(raw))
	var stdout, stderr bytes.Buffer
	code := Run([]string{"validate", "process-profile", path}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("Run() code = %d; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Contrato process-profile válido") {
		t.Fatalf("unexpected output: %q", stdout.String())
	}
}

func TestSystemReportJSONUsesPrivacySafeDefaults(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"system-report", "--json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("Run(system-report --json) code = %d; stderr=%q", code, stderr.String())
	}
	var decoded map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &decoded); err != nil {
		t.Fatalf("invalid system report JSON: %v", err)
	}
	if decoded["schema_version"] != "1.0.0" {
		t.Fatalf("schema_version = %#v", decoded["schema_version"])
	}
	if decoded["mutations_applied"] != false {
		t.Fatalf("mutations_applied = %#v, want false", decoded["mutations_applied"])
	}
	for _, forbidden := range []string{"hostname", "host_id", "hardware_addr", "addresses"} {
		if strings.Contains(stdout.String(), "\""+forbidden+"\"") {
			t.Errorf("default report unexpectedly includes privacy-sensitive field %q", forbidden)
		}
	}
	if !strings.Contains(stdout.String(), "privacy_notice") || !strings.Contains(stdout.String(), "scope_note") {
		t.Fatalf("report is missing privacy/scope notes: %s", stdout.String())
	}
}

func TestSystemReportCanIncludeNetworkAddressesOnlyByExplicitRequest(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"system-report", "--json", "--include-network-addresses"}, &stdout, &stderr); code != 0 {
		t.Fatalf("Run(system-report with explicit addresses) code = %d; stderr=%q", code, stderr.String())
	}
	var decoded map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &decoded); err != nil {
		t.Fatalf("invalid system report JSON: %v", err)
	}
	notice, ok := decoded["privacy_notice"].(string)
	if !ok || !strings.Contains(notice, "se incluyen") {
		t.Fatalf("privacy notice does not disclose the requested addresses: %#v", decoded["privacy_notice"])
	}
}

func TestSystemReportRejectsUnknownArguments(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"system-report", "--execute"}, &stdout, &stderr); code != 2 {
		t.Fatalf("unknown argument code = %d, want 2; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "uso: soptraz system-report") {
		t.Fatalf("unexpected usage message: %q", stderr.String())
	}
}

func TestNetworkTestRequiresExplicitTargetAndRejectsUnknownOptions(t *testing.T) {
	called := false
	probe := func(context.Context, string, time.Duration) (networkprobe.Result, error) {
		called = true
		return networkprobe.Result{}, nil
	}
	for _, args := range [][]string{
		{"network-test"},
		{"network-test", "--target"},
		{"network-test", "--target", "host"},
		{"network-test", "--target", "host:443", "--scan"},
		{"network-test", "--target", "host:443", "--timeout", "30s"},
		{"network-test", "--target", "host:443", "--timeout", "200ms"},
	} {
		called = false
		var stdout, stderr bytes.Buffer
		if code := runNetworkTestWithProbe(args, &stdout, &stderr, probe); code != 2 {
			t.Errorf("args %v: code=%d, want 2; stderr=%q", args, code, stderr.String())
		}
		if called {
			t.Errorf("args %v unexpectedly executed the probe", args)
		}
	}
}

func TestNetworkTestReportsSuccessWithBoundedTarget(t *testing.T) {
	var stdout, stderr bytes.Buffer
	probe := func(ctx context.Context, target string, timeout time.Duration) (networkprobe.Result, error) {
		if target != "192.168.1.1:443" || timeout != 2*time.Second {
			t.Fatalf("probe arguments = %q, %s", target, timeout)
		}
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("probe context has no deadline")
		}
		return networkprobe.Result{
			SchemaVersion:     networkprobe.SchemaVersion,
			Target:            target,
			DNSStatus:         networkprobe.DNSNotRequired,
			TCPStatus:         networkprobe.TCPConnected,
			AttemptCount:      1,
			ConnectedAddress:  target,
			ActiveNetworkTest: true,
			ScopeNote:         "una conexión TCP",
		}, nil
	}
	code := runNetworkTestWithProbe([]string{"network-test", "--target", "192.168.1.1:443", "--timeout", "2s"}, &stdout, &stderr, probe)
	if code != 0 {
		t.Fatalf("code=%d, stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Conexión TCP: establecida") || !strings.Contains(stdout.String(), "Intentos TCP: 1") {
		t.Fatalf("unexpected report: %q", stdout.String())
	}
}

func TestNetworkTestReturnsFailureWhenConnectionCannotBeEstablished(t *testing.T) {
	var stdout, stderr bytes.Buffer
	probe := func(context.Context, string, time.Duration) (networkprobe.Result, error) {
		return networkprobe.Result{
			Target:     "example.invalid:443",
			DNSStatus:  networkprobe.DNSFailed,
			TCPStatus:  networkprobe.TCPNotAttempted,
			ErrorStage: "dns",
			ErrorCode:  "dns_name_not_found",
			ScopeNote:  "no se intentó TCP",
		}, nil
	}
	if code := runNetworkTestWithProbe([]string{"network-test", "--target", "example.invalid:443"}, &stdout, &stderr, probe); code != 1 {
		t.Fatalf("code=%d, want 1; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "dns_name_not_found") {
		t.Fatalf("unexpected output: %q", stdout.String())
	}
}

func TestProcessReportJSONIsBoundedAndReadOnly(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"process-report", "--limit", "5", "--json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("Run(process-report --json) code = %d; stderr=%q", code, stderr.String())
	}
	var decoded struct {
		SchemaVersion    string           `json:"schema_version"`
		CollectionStatus string           `json:"collection_status"`
		TotalProcesses   int              `json:"total_processes"`
		InspectedCount   int              `json:"inspected_count"`
		ReturnedCount    int              `json:"returned_count"`
		Limit            int              `json:"limit"`
		MutationsApplied bool             `json:"mutations_applied"`
		Processes        []map[string]any `json:"processes"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &decoded); err != nil {
		t.Fatalf("invalid process report JSON: %v", err)
	}
	if decoded.SchemaVersion != "1.0.0" || decoded.Limit != 5 {
		t.Fatalf("unexpected process report metadata: %#v", decoded)
	}
	if decoded.ReturnedCount > decoded.Limit || decoded.InspectedCount > 1024 ||
		decoded.TotalProcesses < decoded.InspectedCount {
		t.Fatalf("process report exceeded declared bounds: %#v", decoded)
	}
	if decoded.MutationsApplied {
		t.Fatal("process report must never apply mutations")
	}
	for _, forbidden := range []string{"command_line", "cmdline", "environment", "username", "executable_path", "open_files", "connections"} {
		if strings.Contains(stdout.String(), `"`+forbidden+`"`) {
			t.Errorf("process report exposed forbidden field %q", forbidden)
		}
	}
	for _, process := range decoded.Processes {
		if _, ok := process["pid"]; !ok {
			t.Errorf("process record has no PID: %#v", process)
		}
		if _, ok := process["name"]; !ok {
			t.Errorf("process record has no name: %#v", process)
		}
	}
}

func TestProcessReportRejectsInvalidArguments(t *testing.T) {
	for _, args := range [][]string{
		{"process-report", "--unknown"},
		{"process-report", "--limit"},
		{"process-report", "--limit", "0"},
		{"process-report", "--limit", "101"},
		{"process-report", "--limit", "not-a-number"},
		{"process-report", "--limit", "5", "--limit", "6"},
		{"process-report", "--json", "--json"},
	} {
		var stdout, stderr bytes.Buffer
		if code := Run(args, &stdout, &stderr); code != 2 {
			t.Errorf("Run(%v) code = %d, want 2; stderr=%q", args, code, stderr.String())
		}
	}
}

type fakeServiceReportSource struct {
	snapshot servicereport.Snapshot
	err      error
	called   bool
	maximum  int
}

func (source *fakeServiceReportSource) Snapshot(_ context.Context, maximum int) (servicereport.Snapshot, error) {
	source.called = true
	source.maximum = maximum
	return source.snapshot, source.err
}

func TestServiceReportJSONUsesPortableReadOnlyContract(t *testing.T) {
	pid := uint32(4242)
	source := &fakeServiceReportSource{snapshot: servicereport.Snapshot{
		Source:           "test-service-provider",
		CollectionStatus: servicereport.CollectionOK,
		InspectedCount:   2,
		Services: []servicereport.ServiceInfo{
			{Name: "alpha.service", DisplayName: "Alpha", State: "running", ProcessID: &pid},
			{Name: "beta.service", State: "stopped"},
		},
	}}
	var stdout, stderr bytes.Buffer
	code := runServiceReportWithSource(
		[]string{"service-report", "--limit", "2", "--json"},
		&stdout, &stderr, source,
	)
	if code != 0 {
		t.Fatalf("service-report code = %d, stderr=%q", code, stderr.String())
	}
	if !source.called || source.maximum != servicereport.MaxServicesToInspect {
		t.Fatal("service collector was not called with the bounded source limit")
	}
	var decoded servicereport.Report
	if err := json.Unmarshal(stdout.Bytes(), &decoded); err != nil {
		t.Fatalf("invalid service report JSON: %v", err)
	}
	if decoded.SchemaVersion != servicereport.SchemaVersion ||
		decoded.CollectionStatus != servicereport.CollectionOK ||
		decoded.Source != "test-service-provider" ||
		decoded.Limit != 2 ||
		decoded.ReturnedCount != 2 {
		t.Fatalf("unexpected service report: %#v", decoded)
	}
	if decoded.MutationsApplied {
		t.Fatal("service report must never apply mutations")
	}
	if decoded.Services[0].Name != "alpha.service" || decoded.Services[0].State != "running" {
		t.Fatalf("first service not normalized: %#v", decoded.Services[0])
	}
	if decoded.Services[0].ProcessID == nil || *decoded.Services[0].ProcessID != pid {
		t.Fatal("service process ID not preserved")
	}
}

func TestServiceReportTextExplainsUnsupportedPlatform(t *testing.T) {
	source := &fakeServiceReportSource{err: servicereport.ErrSourceUnsupported}
	var stdout, stderr bytes.Buffer
	if code := runServiceReportWithSource([]string{"service-report"}, &stdout, &stderr, source); code != 0 {
		t.Fatalf("unsupported platform should still produce a diagnostic report, code=%d stderr=%q", code, stderr.String())
	}
	for _, expected := range []string{"INFORME DE SERVICIOS", "no soportada en este sistema", "solo lectura"} {
		if !strings.Contains(strings.ToLower(stdout.String()), strings.ToLower(expected)) {
			t.Errorf("service report does not explain %q: %q", expected, stdout.String())
		}
	}
}

func TestServiceReportRejectsInvalidArguments(t *testing.T) {
	for _, args := range [][]string{
		{"service-report", "--unknown"},
		{"service-report", "--limit"},
		{"service-report", "--limit", "0"},
		{"service-report", "--limit", "501"},
		{"service-report", "--limit", "not-a-number"},
		{"service-report", "--limit", "5", "--limit", "6"},
		{"service-report", "--json", "--json"},
	} {
		var stdout, stderr bytes.Buffer
		if code := Run(args, &stdout, &stderr); code != 2 {
			t.Errorf("Run(%v) code = %d, want 2; stderr=%q", args, code, stderr.String())
		}
	}
}

func TestNTFSScanRequiresExplicitSourceAndPartitionSize(t *testing.T) {
	for _, args := range [][]string{
		{"ntfs-scan"},
		{"ntfs-scan", "--source", "/tmp/disk.img"},
		{"ntfs-scan", "--size", "4096"},
		{"ntfs-scan", "--source", "/tmp/disk.img", "--size", "0"},
		{"ntfs-scan", "--source", "/tmp/disk.img", "--size", "4096", "--offset", "-1"},
		{"ntfs-scan", "--source", "/tmp/disk.img", "--size", "4096", "--max-entries", "0"},
		{"ntfs-scan", "--source", "/tmp/disk.img", "--size", "4096", "--max-entries", "20000001"},
		{"ntfs-scan", "--source", "/tmp/disk.img", "--size", "4096", "--no-streams", "--no-streams"},
		{"ntfs-scan", "--source", "/tmp/disk.img", "--size", "4096", "--active-indexes-only"},
		{"ntfs-scan", "--source", "/tmp/disk.img", "--size", "4096", "--max-index-entries", "100"},
		{"ntfs-scan", "--source", "/tmp/disk.img", "--size", "4096", "--max-residual-index-bytes", "4096"},
		{"ntfs-scan", "--source", "/tmp/disk.img", "--size", "4096", "--max-index-entries", "2000001", "--include-indexes"},
		{"ntfs-scan", "--source", "/tmp/disk.img", "--size", "4096", "--max-residual-index-bytes", "33554433", "--include-indexes"},
		{"ntfs-scan", "--source", "/tmp/disk.img", "--size", "4096", "--include-indexes", "--include-indexes"},
	} {
		var stdout, stderr bytes.Buffer
		if code := Run(args, &stdout, &stderr); code != 2 {
			t.Errorf("Run(%v) code = %d, want 2; stdout=%q stderr=%q", args, code, stdout.String(), stderr.String())
		}
	}
}

func TestNTFSScanHelpIsAvailableWithoutOpeningAnOrigin(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"ntfs-scan", "--help"}, &stdout, &stderr); code != 0 {
		t.Fatalf("ntfs-scan --help code = %d, stderr=%q", code, stderr.String())
	}
	for _, expected := range []string{"--source", "--size", "--offset", "--include-deleted", "--no-streams", "--include-indexes", "--active-indexes-only", "--max-index-entries", "--max-residual-index-bytes", "--ndjson"} {
		if !strings.Contains(stdout.String(), expected) {
			t.Errorf("NTFS scan help omits %q: %s", expected, stdout.String())
		}
	}
}

func TestNTFSCopyRequiresIdentityBoundsAndNewDestination(t *testing.T) {
	for _, args := range [][]string{
		{"ntfs-copy"},
		{"ntfs-copy", "--source", "/tmp/disk.img", "--size", "4096"},
		{"ntfs-copy", "--source", "/tmp/disk.img", "--size", "4096", "--record", "6"},
		{"ntfs-copy", "--source", "/tmp/disk.img", "--size", "4096", "--record", "6", "--sequence", "2"},
		{"ntfs-copy", "--source", "/tmp/disk.img", "--size", "4096", "--record", "6", "--sequence", "2", "--destination", "/tmp/out"},
		{"ntfs-copy", "--source", "/tmp/disk.img", "--size", "4096", "--record", "6", "--sequence", "2", "--destination", "/tmp/out", "--max-bytes", "0"},
		{"ntfs-copy", "--source", "/tmp/disk.img", "--size", "4096", "--record", "6", "--sequence", "65536", "--destination", "/tmp/out", "--max-bytes", "4096"},
		{"ntfs-copy", "--source", "/tmp/disk.img", "--size", "4096", "--record", "6", "--sequence", "2", "--destination", "/tmp/out", "--max-bytes", "4096", "--stream", ""},
	} {
		var stdout, stderr bytes.Buffer
		if code := Run(args, &stdout, &stderr); code != 2 {
			t.Errorf("Run(%v) code = %d, want 2; stdout=%q stderr=%q", args, code, stdout.String(), stderr.String())
		}
	}
}

func TestNTFSCopyHelpIsAvailableWithoutOpeningSourceOrDestination(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"ntfs-copy", "--help"}, &stdout, &stderr); code != 0 {
		t.Fatalf("ntfs-copy --help code = %d, stderr=%q", code, stderr.String())
	}
	for _, expected := range []string{"--record", "--sequence", "--destination", "--max-bytes", "--stream"} {
		if !strings.Contains(stdout.String(), expected) {
			t.Errorf("NTFS copy help omits %q: %s", expected, stdout.String())
		}
	}
}

func TestNTFSPhysicalScanRequiresCompleteStablePartitionSelection(t *testing.T) {
	for _, args := range [][]string{
		{"ntfs-scan-partition"},
		{"ntfs-scan-partition", "--select", "PhysicalDrive0"},
		{"ntfs-scan-partition", "--select", "sha256:" + strings.Repeat("a", 64)},
		{"ntfs-scan-partition", "--select", "sha256:" + strings.Repeat("a", 64), "--partition-scheme", "gpt"},
		{"ntfs-scan-partition", "--select", "sha256:" + strings.Repeat("a", 64), "--partition-scheme", "gpt", "--partition-number", "0"},
		{"ntfs-scan-partition", "--select", "sha256:" + strings.Repeat("a", 64), "--partition-scheme", "gpt", "--partition-number", "1", "--first-lba", "200"},
		{"ntfs-scan-partition", "--select", "sha256:" + strings.Repeat("a", 64), "--partition-scheme", "gpt", "--partition-number", "1", "--first-lba", "200", "--last-lba", "100"},
		{"ntfs-scan-partition", "--select", "sha256:" + strings.Repeat("a", 64), "--partition-scheme", "gpt", "--partition-number", "1", "--first-lba", "200", "--last-lba", "300", "--partition-signature-sha256", "bad"},
	} {
		var stdout, stderr bytes.Buffer
		if code := Run(args, &stdout, &stderr); code != 2 {
			t.Errorf("Run(%v) code=%d want=2 stdout=%q stderr=%q", args, code, stdout.String(), stderr.String())
		}
	}
}

func TestNTFSPhysicalScanHelpIsAvailableWithoutOpeningDisk(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"ntfs-scan-partition", "--help"}, &stdout, &stderr); code != 0 {
		t.Fatalf("help code=%d stderr=%q", code, stderr.String())
	}
	for _, expected := range []string{"--select", "--partition-number", "--first-lba", "--last-lba", "--partition-signature-sha256"} {
		if !strings.Contains(stdout.String(), expected) {
			t.Errorf("physical NTFS help omits %q: %s", expected, stdout.String())
		}
	}
}

func TestNTFSPhysicalCopyRequiresFullSelectionAndIdentity(t *testing.T) {
	base := []string{
		"ntfs-copy-partition",
		"--select", "sha256:" + strings.Repeat("a", 64),
		"--partition-scheme", "gpt",
		"--partition-number", "1",
		"--first-lba", "2048",
		"--last-lba", "4095",
		"--partition-signature-sha256", strings.Repeat("b", 64),
		"--record", "6",
		"--sequence", "4",
		"--destination", filepath.Join(t.TempDir(), "restored.bin"),
		"--max-bytes", "4096",
	}
	for _, args := range [][]string{
		{"ntfs-copy-partition"},
		{"ntfs-copy-partition", "--select", "PhysicalDrive0"},
		append(append([]string{}, base...), "--max-bytes", "8192"),
		{"ntfs-copy-partition", "--select", "sha256:" + strings.Repeat("a", 64), "--partition-scheme", "gpt", "--partition-number", "1", "--first-lba", "2048", "--last-lba", "4095", "--partition-signature-sha256", strings.Repeat("b", 64), "--record", "6", "--sequence", "4", "--destination", "/tmp/out", "--max-bytes", "4096", "--stream", ""},
	} {
		var stdout, stderr bytes.Buffer
		if code := Run(args, &stdout, &stderr); code != 2 {
			t.Errorf("Run(%v) code=%d want=2 stdout=%q stderr=%q", args, code, stdout.String(), stderr.String())
		}
	}
}

func TestNTFSPhysicalCopyHelpIsAvailableWithoutCreatingDestination(t *testing.T) {
	path := filepath.Join(t.TempDir(), "must-not-exist.bin")
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"ntfs-copy-partition", "--help"}, &stdout, &stderr); code != 0 {
		t.Fatalf("help code=%d stderr=%q", code, stderr.String())
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("help must not create destination files")
	}
	for _, expected := range []string{"--select", "--record", "--sequence", "--destination", "--max-bytes"} {
		if !strings.Contains(stdout.String(), expected) {
			t.Errorf("physical NTFS copy help omits %q: %s", expected, stdout.String())
		}
	}
}


func TestValidateAcceptsRiskOverrideAuthorizationExample(t *testing.T) {
	examplePath := filepath.Join("..", "..", "..", "examples", "contracts", "risk-override-authorization.example.json")
	raw, err := os.ReadFile(examplePath)
	if err != nil {
		t.Fatalf("read risk override example: %v", err)
	}
	path := writeTempJSON(t, string(raw))
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"validate", "risk-override-authorization", path}, &stdout, &stderr); code != 0 {
		t.Fatalf("validate risk override code = %d; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Contrato risk-override-authorization válido") {
		t.Fatalf("unexpected output: %q", stdout.String())
	}
}
