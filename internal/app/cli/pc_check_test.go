package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/batteryreport"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/pccheck"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/thermalreport"
)

func TestPCCheckRejectsUnknownAndRepeatedArguments(t *testing.T) {
	for _, args := range [][]string{{"pc-check", "--repair"}, {"pc-check", "--json", "--json"}} {
		var stdout, stderr bytes.Buffer
		if code := runPCCheck(args, &stdout, &stderr); code != 2 {
			t.Fatalf("runPCCheck(%v) = %d, want 2", args, code)
		}
		if !strings.Contains(stderr.String(), "uso: soptraz pc-check [--json]") {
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
