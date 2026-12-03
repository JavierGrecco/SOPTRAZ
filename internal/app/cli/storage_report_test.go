package cli

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/contracts"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/smartreport"
	"github.com/JavierGrecco/SOPTRAZ/internal/platform/darwinsmart"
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

func TestStorageReportParsesRawNVMeHealthLogWithoutOpeningDevices(t *testing.T) {
	raw := make([]byte, 512)
	raw[0], raw[3], raw[4], raw[5] = 0x04, 100, 10, 125
	raw[232] = 0xa5 // Reserved NVMe log bytes must not become an invented metric.
	binary.LittleEndian.PutUint16(raw[1:3], 305)
	binary.LittleEndian.PutUint64(raw[128:136], 8760)
	path := filepath.Join(t.TempDir(), "nvme-health.bin")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"storage-report", "--input", path, "--format", "nvme-health-log", "--json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("Run() code = %d; stderr=%q", code, stderr.String())
	}
	var report map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if report["critical_warning"] != float64(4) || report["power_on_hours"] != "8760" ||
		report["composite_temperature_kelvin"] != float64(305) ||
		report["composite_temperature_celsius"] != float64(32) {
		t.Fatalf("unexpected parsed NVMe values: %#v", report)
	}
	if _, exists := report["serial_number"]; exists || strings.Contains(stdout.String(), "/dev/") {
		t.Fatalf("raw NVMe log report must not invent or expose device identity: %s", stdout.String())
	}
	if _, exists := report["operational_lifetime_energy_consumed_wh"]; exists {
		t.Fatalf("reserved bytes must not be exposed as an energy metric: %s", stdout.String())
	}
}

func TestStorageReportRawNVMeHealthLogTextDeclaresNoHealthVerdict(t *testing.T) {
	raw := make([]byte, 512)
	raw[3] = 100
	binary.LittleEndian.PutUint16(raw[1:3], 305)
	binary.LittleEndian.PutUint16(raw[200:202], 309)
	raw[232] = 0xa5 // Reserved NVMe log bytes must be ignored in text output too.
	path := filepath.Join(t.TempDir(), "nvme-health.bin")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"storage-report", "--input", path, "--format", "nvme-health-log"}, &stdout, &stderr); code != 0 {
		t.Fatalf("Run() code = %d; stderr=%q", code, stderr.String())
	}
	for _, expected := range []string{"INFORME NVMe SMART/HEALTH", "Temperatura compuesta: 305 K (32 °C)", "Sensor térmico 1: 309 K (36 °C)", "Advertencias críticas", "No se infiere un estado de salud", "No se realizaron pruebas"} {
		if !strings.Contains(stdout.String(), expected) {
			t.Fatalf("text report missing %q: %s", expected, stdout.String())
		}
	}
	if strings.Contains(stdout.String(), "Energía operativa acumulada") {
		t.Fatalf("reserved bytes must not be rendered as an energy metric: %s", stdout.String())
	}
}

func TestStorageReportRawNVMeHealthLogRejectsInvalidLengthAndFormat(t *testing.T) {
	path := filepath.Join(t.TempDir(), "short.bin")
	if err := os.WriteFile(path, make([]byte, 511), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"storage-report", "--input", path, "--format", "nvme-health-log"},
		{"storage-report", "--input", path, "--format", "unknown"},
		{"storage-report", "--input", path, "--format", "nvme-health-log", "--format", "nvme-health-log"},
	} {
		var stdout, stderr bytes.Buffer
		if code := Run(args, &stdout, &stderr); code == 0 {
			t.Errorf("Run(%v) unexpectedly succeeded", args)
		}
	}
}

func TestStorageReportNativeDeviceRequiresWholeDiskAndExclusiveInput(t *testing.T) {
	for _, args := range [][]string{
		{"storage-report", "--device", "/dev/disk0s1"},
		{"storage-report", "--device", "rdisk0"},
	} {
		var stdout, stderr bytes.Buffer
		if code := Run(args, &stdout, &stderr); code != 1 {
			t.Errorf("Run(%v) code = %d, want 1; stderr=%q", args, code, stderr.String())
		}
		if !strings.Contains(stderr.String(), "disco completo (no partición)") {
			t.Errorf("Run(%v) did not explain whole-disk requirement: %q", args, stderr.String())
		}
	}

	for _, args := range [][]string{
		{"storage-report", "--device", "disk0", "--input", "capture.json"},
		{"storage-report", "--device", "disk0", "--format", "smartctl-json"},
		{"storage-report", "--device", "disk0", "--device", "disk1"},
	} {
		var stdout, stderr bytes.Buffer
		if code := Run(args, &stdout, &stderr); code != 2 {
			t.Errorf("Run(%v) code = %d, want 2; stderr=%q", args, code, stderr.String())
		}
	}
}

func TestStorageReportNativeTextDoesNotPretendToBeSmartctl(t *testing.T) {
	report := smartreport.Report{
		Status:                 smartreport.StatusUnknown,
		Device:                 smartreport.Device{Type: "disk", Protocol: "ATA"},
		Source:                 smartreport.Source{Provider: "macOS IOKit ATA"},
		ATAThresholdsAvailable: true,
		ATAAttributeAlerts:     []smartreport.AttributeAlert{},
		Findings:               []smartreport.Finding{},
		PreservationPlan:       smartreport.PreservationPlan{},
	}
	var output bytes.Buffer
	writeStorageReportText(&output, report)
	text := output.String()
	if !strings.Contains(text, "Fuente SMART: macOS IOKit ATA") ||
		!strings.Contains(text, "Umbrales ATA disponibles: true") {
		t.Fatalf("native report source was not rendered: %s", text)
	}
	if strings.Contains(text, "smartctl") || strings.Contains(text, "Firmware:") {
		t.Fatalf("native report was mislabeled as smartctl output: %s", text)
	}
}

func TestStorageReportNativeDeviceIsUnavailableOutsideDarwin(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("no se debe acceder a un disco físico desde una prueba automatizada de macOS")
	}
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"storage-report", "--device", "disk0"}, &stdout, &stderr); code != 1 {
		t.Fatalf("Run() code = %d, want 1; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "solo está disponible en macOS") {
		t.Fatalf("unexpected platform error: %q", stderr.String())
	}
}

func TestReadNativeStorageReportPrefersControllerScopedNVMe(t *testing.T) {
	raw := make([]byte, darwinsmart.NVMeDataSize)
	raw[3], raw[4] = 100, 10
	var nvmeCalls, ataCalls int
	report, err := readNativeStorageReport(context.Background(), "disk0",
		func(_ context.Context, device string) (darwinsmart.NVMeCapture, error) {
			nvmeCalls++
			if device != "disk0" {
				t.Fatalf("NVMe reader received %q", device)
			}
			var capture darwinsmart.NVMeCapture
			copy(capture.Data[:], raw)
			return capture, nil
		},
		func(_ context.Context, _ string) (darwinsmart.Capture, error) {
			ataCalls++
			return darwinsmart.Capture{}, errors.New("ATA fallback must not be called")
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if nvmeCalls != 1 || ataCalls != 0 || report.Device.Type != "controller" || report.NVMeController == nil {
		t.Fatalf("NVMe was not preferred or scope was lost: calls NVMe=%d ATA=%d report=%#v", nvmeCalls, ataCalls, report)
	}
}

func TestReadNativeStorageReportFallsBackToATAOnlyWhenNVMeUnsupported(t *testing.T) {
	var ataData [darwinsmart.ATADataSize]byte
	ataData[0] = 1
	var checksum byte
	for _, value := range ataData[:511] {
		checksum += value
	}
	ataData[511] = -checksum
	var ataCalls int
	report, err := readNativeStorageReport(context.Background(), "disk0",
		func(_ context.Context, _ string) (darwinsmart.NVMeCapture, error) {
			return darwinsmart.NVMeCapture{}, darwinsmart.ErrProviderUnsupported
		},
		func(_ context.Context, _ string) (darwinsmart.Capture, error) {
			ataCalls++
			return darwinsmart.Capture{Data: ataData}, nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if ataCalls != 1 || report.Device.Protocol != "ATA" || report.Source.Provider != "macOS IOKit ATA" {
		t.Fatalf("ATA fallback was not used correctly: calls=%d report=%#v", ataCalls, report)
	}
}

func TestReadNativeStorageReportDoesNotFallbackAfterNVMePermissionFailure(t *testing.T) {
	var ataCalls int
	_, err := readNativeStorageReport(context.Background(), "disk0",
		func(_ context.Context, _ string) (darwinsmart.NVMeCapture, error) {
			return darwinsmart.NVMeCapture{}, darwinsmart.ErrPermissionDenied
		},
		func(_ context.Context, _ string) (darwinsmart.Capture, error) {
			ataCalls++
			return darwinsmart.Capture{}, nil
		},
	)
	if !errors.Is(err, darwinsmart.ErrPermissionDenied) || ataCalls != 0 {
		t.Fatalf("permission failure was masked by fallback: err=%v ATA calls=%d", err, ataCalls)
	}
}

func TestReadNativeStorageReportRejectsDisksWithoutCompatibleProvider(t *testing.T) {
	_, err := readNativeStorageReport(context.Background(), "disk0",
		func(_ context.Context, _ string) (darwinsmart.NVMeCapture, error) {
			return darwinsmart.NVMeCapture{}, darwinsmart.ErrProviderUnsupported
		},
		func(_ context.Context, _ string) (darwinsmart.Capture, error) {
			return darwinsmart.Capture{}, darwinsmart.ErrProviderUnsupported
		},
	)
	if err == nil || !strings.Contains(err.Error(), "no expone un provider NVMe ni ATA") {
		t.Fatalf("missing SMART provider was not reported explicitly: %v", err)
	}
}
