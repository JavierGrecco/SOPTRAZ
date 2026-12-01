package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/contracts"
)

func TestStorageReportReadsSMARTCaptureWithoutExposingSerial(t *testing.T) {
	input := `{
		"json_format_version":[1,0],
		"smartctl":{"version":[7,5],"exit_status":0},
		"device":{"name":"/dev/nvme0","protocol":"NVMe"},
		"model_name":"Example Drive","serial_number":"PRIVATE-SERIAL",
		"smart_support":{"available":true,"enabled":true},
		"smart_status":{"passed":true},
		"nvme_smart_health_information_log":{"critical_warning":0,"temperature":38,"available_spare":100,"available_spare_threshold":10,"percentage_used":7,"media_errors":0,"num_err_log_entries":0}
	}`
	path := filepath.Join(t.TempDir(), "smart.json")
	if err := os.WriteFile(path, []byte(input), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if code := Run([]string{"storage-report", "--input", path, "--json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("Run() code = %d; stderr=%q", code, stderr.String())
	}
	var report map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if report["status"] != "healthy" {
		t.Fatalf("unexpected status: %#v", report["status"])
	}
	if strings.Contains(stdout.String(), "PRIVATE-SERIAL") || strings.Contains(stdout.String(), "/dev/nvme0") {
		t.Fatalf("sensitive device identifier leaked: %s", stdout.String())
	}
	plan, ok := report["preservation_plan"].(map[string]any)
	if !ok || plan["execution_enabled"] != false || plan["priority"] != "routine" {
		t.Fatalf("missing or unsafe preservation plan: %#v", report["preservation_plan"])
	}
	if report["tool_invoked"] != false || report["mutations_applied"] != false {
		t.Fatalf("report must declare no execution or mutation: %#v", report)
	}
}

func TestStorageReportRequiresInputAndRejectsDuplicateOptions(t *testing.T) {
	for _, args := range [][]string{
		{"storage-report"},
		{"storage-report", "--json", "--json", "--input", "capture.json"},
		{"storage-report", "--input", "capture.json", "--input", "other.json"},
	} {
		var stdout, stderr bytes.Buffer
		if code := Run(args, &stdout, &stderr); code != 2 {
			t.Errorf("Run(%v) code = %d, want 2; stderr=%q", args, code, stderr.String())
		}
	}
}

func TestStorageReportRejectsInvalidCapture(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"storage-report", "--input", path}, &stdout, &stderr); code != 1 {
		t.Fatalf("Run() code = %d, want 1; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "captura SMART") {
		t.Fatalf("unexpected error: %q", stderr.String())
	}
}

func TestStorageReportRejectsSymlinkCapture(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.json")
	link := filepath.Join(dir, "link.json")
	if err := os.WriteFile(target, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("no se pueden crear symlinks en esta plataforma/entorno: %v", err)
	}
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"storage-report", "--input", link}, &stdout, &stderr); code != 1 {
		t.Fatalf("Run() code = %d, want 1; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "archivo regular") {
		t.Fatalf("unexpected symlink error: %q", stderr.String())
	}
}

func TestStorageReportRejectsOversizedCapture(t *testing.T) {
	path := filepath.Join(t.TempDir(), "oversized.json")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Truncate(contracts.MaxDocumentBytes + 1); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if code := Run([]string{"storage-report", "--input", path}, &stdout, &stderr); code != 1 {
		t.Fatalf("Run() code = %d, want 1; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "supera el límite") {
		t.Fatalf("unexpected size-limit error: %q", stderr.String())
	}
}

func TestStorageReportTextShowsPreservationInstructions(t *testing.T) {
	input := `{"json_format_version":[1,0],"smartctl":{"version":[7,5],"exit_status":8},"device":{"protocol":"NVMe"},"smart_support":{"available":true,"enabled":true},"smart_status":{"passed":false},"nvme_smart_health_information_log":{"critical_warning":4}}`
	path := filepath.Join(t.TempDir(), "critical.json")
	if err := os.WriteFile(path, []byte(input), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"storage-report", "--input", path}, &stdout, &stderr); code != 0 {
		t.Fatalf("Run() code = %d; stderr=%q", code, stderr.String())
	}
	for _, expected := range []string{"PLAN DE PRESERVACIÓN", "Prioridad: urgent", "GNU ddrescue", "mapfile obligatorio: true", "Ejecución automática del plan: deshabilitada"} {
		if !strings.Contains(stdout.String(), expected) {
			t.Fatalf("report missing %q: %s", expected, stdout.String())
		}
	}
}
