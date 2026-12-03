package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func cliSCSIVPD83Fixture() []byte {
	return []byte{
		0x00, 0x83, 0x00, 0x0c,
		0x61, 0x83, 0x00, 0x08, 0x50, 0x01, 0x23, 0x45, 0x67, 0x89, 0xab, 0xcd,
	}
}

func TestSCSIVPDReportParsesLocalCaptureAndRedactsIdentifier(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vpd83.bin")
	if err := os.WriteFile(path, cliSCSIVPD83Fixture(), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"scsi-vpd-report", "--input", path, "--json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("Run() code = %d; stderr=%q", code, stderr.String())
	}
	var report map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("invalid JSON output: %v", err)
	}
	if report["schema_version"] != "1.0.0" || report["physical_identity_verified"] != false ||
		report["device_opened"] != false || report["tool_invoked"] != false ||
		report["mutations_applied"] != false || report["identifier_values_redacted"] != true {
		t.Fatalf("unsafe or incomplete SCSI VPD report: %#v", report)
	}
	if strings.Contains(stdout.String(), "500123456789abcd") {
		t.Fatalf("SCSI designator leaked into JSON: %s", stdout.String())
	}
}

func TestSCSIVPDReportTextExplainsLogicalUnitScope(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vpd83.bin")
	if err := os.WriteFile(path, cliSCSIVPD83Fixture(), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"scsi-vpd-report", "--input", path}, &stdout, &stderr); code != 0 {
		t.Fatalf("Run() code = %d; stderr=%q", code, stderr.String())
	}
	for _, expected := range []string{"INFORME SCSI VPD 0x83", "unidad lógica", "NAA", "Valor del identificador: oculto", "identidad física verificada: no"} {
		if !strings.Contains(stdout.String(), expected) {
			t.Fatalf("text output omitted %q: %s", expected, stdout.String())
		}
	}
}

func TestSCSIVPDReportRejectsMissingDuplicateAndMalformedArguments(t *testing.T) {
	for _, args := range [][]string{
		{"scsi-vpd-report"},
		{"scsi-vpd-report", "--input"},
		{"scsi-vpd-report", "--input", "a.bin", "--input", "b.bin"},
		{"scsi-vpd-report", "--json", "--json", "--input", "a.bin"},
		{"scsi-vpd-report", "--unknown"},
	} {
		var stdout, stderr bytes.Buffer
		if code := Run(args, &stdout, &stderr); code != 2 {
			t.Errorf("Run(%v) code=%d; want 2, stderr=%q", args, code, stderr.String())
		}
	}
}

func TestSCSIVPDReportRejectsInvalidCapture(t *testing.T) {
	path := filepath.Join(t.TempDir(), "invalid.bin")
	if err := os.WriteFile(path, []byte{0x00, 0x83, 0, 5, 0x01}, 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"scsi-vpd-report", "--input", path}, &stdout, &stderr); code != 1 {
		t.Fatalf("Run() code=%d; want 1", code)
	}
	if !strings.Contains(stderr.String(), "captura VPD SCSI") {
		t.Fatalf("unexpected failure: %q", stderr.String())
	}
}
