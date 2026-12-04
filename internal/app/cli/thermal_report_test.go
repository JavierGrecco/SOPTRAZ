package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/thermalreport"
)

type fixedThermalSource struct {
	snapshot thermalreport.Snapshot
	err      error
}

func (source fixedThermalSource) Snapshot(context.Context) (thermalreport.Snapshot, error) {
	return source.snapshot, source.err
}

func TestThermalReportCommandRendersJSONWithoutInventingTemperature(t *testing.T) {
	source := fixedThermalSource{snapshot: thermalreport.Snapshot{
		Source:             "macos-fixture",
		SystemThermalState: thermalreport.StateSerious,
		Sensors:            []thermalreport.Sensor{},
	}}
	var stdout, stderr bytes.Buffer
	if code := runThermalReportWithSource([]string{"thermal-report", "--json"}, &stdout, &stderr, source); code != 0 {
		t.Fatalf("command code = %d; stderr=%q", code, stderr.String())
	}
	var report thermalreport.Report
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if report.SystemThermalState != thermalreport.StateSerious || report.SensorCount != 0 {
		t.Fatalf("unexpected report: %#v", report)
	}
	if strings.Contains(stdout.String(), "temperature_celsius") {
		t.Fatalf("thermal pressure was incorrectly exported as a sensor temperature: %s", stdout.String())
	}
}

func TestThermalReportCommandRendersLinuxSensorTemperatures(t *testing.T) {
	source := fixedThermalSource{snapshot: thermalreport.Snapshot{
		Source:             "linux-fixture",
		SystemThermalState: thermalreport.StateUnknown,
		Sensors:            []thermalreport.Sensor{{Name: "x86_pkg_temp", TemperatureC: 72.5}},
	}}
	var stdout, stderr bytes.Buffer
	if code := runThermalReportWithSource([]string{"thermal-report"}, &stdout, &stderr, source); code != 0 {
		t.Fatalf("command code = %d; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "x86_pkg_temp: 72.5 °C") || !strings.Contains(stdout.String(), "estado térmico") {
		t.Fatalf("unexpected thermal text output: %q", stdout.String())
	}
}

func TestThermalReportRejectsUnknownAndRepeatedArguments(t *testing.T) {
	for _, args := range [][]string{{"thermal-report", "--stress"}, {"thermal-report", "--json", "--json"}} {
		var stdout, stderr bytes.Buffer
		if code := runThermalReportWithSource(args, &stdout, &stderr, fixedThermalSource{}); code != 2 {
			t.Fatalf("args %v code = %d, want 2; stderr=%q", args, code, stderr.String())
		}
	}
}
