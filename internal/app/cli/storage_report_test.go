package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
	if err := os.WriteFile(path, []byte(input), 0o600); err != nil { t.Fatal(err) }

	var stdout, stderr bytes.Buffer
	if code := Run([]string{"storage-report", "--input", path, "--json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("Run() code = %d; stderr=%q", code, stderr.String())
	}
	var report map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil { t.Fatalf("invalid JSON: %v", err) }
	if report["status"] != "healthy" { t.Fatalf("unexpected status: %#v", report["status"]) }
	if strings.Contains(stdout.String(), "PRIVATE-SERIAL") { t.Fatalf("serial leaked: %s", stdout.String()) }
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
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil { t.Fatal(err) }
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"storage-report", "--input", path}, &stdout, &stderr); code != 1 {
		t.Fatalf("Run() code = %d, want 1; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "captura SMART") { t.Fatalf("unexpected error: %q", stderr.String()) }
}
