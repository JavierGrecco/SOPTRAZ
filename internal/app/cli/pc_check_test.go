package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/batteryreport"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/graphics"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/pccheck"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/thermalreport"
)

func TestPCCheckRejectsUnknownAndRepeatedArguments(t *testing.T) {
	for _, args := range [][]string{
		{"pc-check", "--repair"},
		{"pc-check", "--json", "--json"},
		{"pc-check", "--storage-input", "one.json", "--storage-input", "two.json"},
		{"pc-check", "--storage-input"},
		{"pc-check", "--storage-input", "one.json", "--storage-device", "disk0"},
	} {
		var stdout, stderr bytes.Buffer
		if code := runPCCheck(args, &stdout, &stderr); code != 2 {
			t.Fatalf("runPCCheck(%v) = %d, want 2", args, code)
		}
		if !strings.Contains(stderr.String(), "uso:") || !strings.Contains(stderr.String(), "pc-check") {
			t.Fatalf("unexpected usage for %v: %q", args, stderr.String())
		}
	}
}

func TestPCCheckTextStatesNoAutomaticChangesAndScope(t *testing.T) {
	report := pccheck.Report{
		Status:      pccheck.StatusIncomplete,
		Summary:     "La captura no cubre todas las fuentes.",
		Collections: pccheck.CollectionSummary{System: "ok", Processes: "partial", Services: "unsupported", Battery: "available", Thermal: "available", DeviceErrors: "ok"},
		DeviceErrors: &pccheck.DeviceErrorSummary{
			Inspected: 200, Returned: 1, Limit: 50,
			Issues: []pccheck.DeviceErrorItem{{Name: "Controlador de audio", Class: "Media", ProblemCode: 10, ProblemName: "CM_PROB_FAILED_START"}},
		},
		Findings: []pccheck.Finding{{
			Severity: pccheck.SeverityUnknown, Title: "Inventario parcial",
			Evidence: "Servicios no soportados", Recommendation: "No inferir estado.",
		}},
		ScopeNote:          "Solo lectura; sin Internet.",
		InterpretationNote: "No certifica salud.",
		Thermal: &thermalreport.Report{
			CollectionStatus:   thermalreport.CollectionAvailable,
			SystemThermalState: thermalreport.StateSerious,
			Sensors:            []thermalreport.Sensor{},
		},
		Battery: &batteryreport.Report{
			CollectionStatus: batteryreport.CollectionAvailable,
			PowerSource:      batteryreport.PowerSourceAC,
			BatteryPresent:   func() *bool { value := true; return &value }(),
			BatteryCount:     1,
			Batteries:        []batteryreport.Battery{{Name: "batería 1", State: batteryreport.StateCharging, ChargePercent: func() *float64 { value := 62.0; return &value }()}},
		},
	}
	var output bytes.Buffer
	writePCCheckText(&output, report)
	text := output.String()
	for _, expected := range []string{"datos incompletos", "Servicios no soportados", "BATERÍA Y ALIMENTACIÓN", "corriente alterna", "62.0%", "TEMPERATURA Y ESTADO TÉRMICO", "elevado", "Recolección PnP: completa",
		"DISPOSITIVOS PNP", "Controlador de audio", "CM_PROB_FAILED_START", "200 dispositivos inspeccionados", "Solo lectura", "No certifica salud", "Cambios aplicados: no"} {
		if !strings.Contains(text, expected) {
			t.Errorf("pc-check text is missing %q: %s", expected, text)
		}
	}
}

func TestPCCheckIncludesExplicitSMARTCaptureWithoutExposingDeviceIdentity(t *testing.T) {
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
	if code := runPCCheck([]string{"pc-check", "--storage-input", path, "--json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("runPCCheck() code = %d; stderr=%q", code, stderr.String())
	}
	var report map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	storage, ok := report["storage"].(map[string]any)
	if !ok || storage["status"] != "healthy" {
		t.Fatalf("explicit SMART evidence was not attached: %#v", report["storage"])
	}
	collections, ok := report["collections"].(map[string]any)
	if !ok || collections["storage"] != "healthy" {
		t.Fatalf("storage collection state missing: %#v", report["collections"])
	}
	if strings.Contains(stdout.String(), "PRIVATE-SERIAL") || strings.Contains(stdout.String(), "/dev/nvme0") {
		t.Fatalf("sensitive device identifier leaked into pc-check: %s", stdout.String())
	}
	if report["mutations_applied"] != false || report["active_network_tests"] != false {
		t.Fatalf("pc-check enabled an operation unexpectedly: %#v", report)
	}
}

func TestPCCheckRejectsInvalidSMARTCapture(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad-smart.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := runPCCheck([]string{"pc-check", "--storage-input", path}, &stdout, &stderr); code != 1 {
		t.Fatalf("runPCCheck() code = %d, want 1; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "captura SMART") {
		t.Fatalf("unexpected parse error: %q", stderr.String())
	}
}

func TestPCCheckTextShowsGPUInventoryWithoutClaimingAcceleration(t *testing.T) {
	unified := true
	problemCode := uint32(43)
	report := pccheck.Report{
		Status:      pccheck.StatusIncomplete,
		Summary:     "La captura incluye inventario gráfico.",
		Collections: pccheck.CollectionSummary{Graphics: "partial"},
		Graphics: &graphics.Report{
			CollectionStatus:   graphics.CollectionPartial,
			AdapterCount:       1,
			AccelerationStatus: graphics.AccelerationUnknown,
			Adapters: []graphics.Adapter{{
				Name: "GPU de prueba", Vendor: "Fabricante",
				DriverName: "Proveedor", DriverVersion: "1.2.3",
				UnifiedMemory: &unified, ProblemCode: &problemCode,
				APIs: []string{"Metal"},
			}},
			Warnings:           []graphics.Warning{{Code: "partial", Count: 1, Message: "Cobertura parcial"}},
			InterpretationNote: "No se mide utilización ni temperatura global.",
		},
		ScopeNote:          "Solo lectura.",
		InterpretationNote: "No certifica salud.",
	}
	var output bytes.Buffer
	writePCCheckText(&output, report)
	for _, expected := range []string{
		"GRÁFICOS / GPU", "GPU de prueba", "aceleración: unknown",
		"Memoria unificada: sí", "Código de problema PnP: 43",
		"utilización global", "Cambios aplicados: no",
	} {
		if !strings.Contains(output.String(), expected) {
			t.Errorf("pc-check text is missing %q: %s", expected, output.String())
		}
	}
}
