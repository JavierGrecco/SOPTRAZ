package thermalreport

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

type staticThermalSource struct {
	snapshot Snapshot
	err      error
}

func (source staticThermalSource) Snapshot(context.Context) (Snapshot, error) {
	return source.snapshot, source.err
}

func TestCollectPreservesMacOSThermalPressureWithoutTemperature(t *testing.T) {
	report := Collect(context.Background(), staticThermalSource{snapshot: Snapshot{
		Source:             darwinThermalSourceTest,
		SystemThermalState: StateSerious,
		Sensors:            []Sensor{},
	}})
	if report.CollectionStatus != CollectionAvailable || report.SystemThermalState != StateSerious || report.SensorCount != 0 {
		t.Fatalf("unexpected report: %#v", report)
	}
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "temperature_celsius") {
		t.Fatalf("system thermal pressure was exported as a sensor temperature: %s", raw)
	}
}

func TestCollectSanitizesAndSortsSensorObservations(t *testing.T) {
	report := Collect(context.Background(), staticThermalSource{snapshot: Snapshot{
		Source:             "linux",
		SystemThermalState: StateUnknown,
		Sensors: []Sensor{
			{Name: "gpu", TemperatureC: 61.5},
			{Name: "cpu\u202e", TemperatureC: 75},
		},
	}})
	if report.CollectionStatus != CollectionAvailable || report.SensorCount != 2 {
		t.Fatalf("unexpected status/count: %q/%d", report.CollectionStatus, report.SensorCount)
	}
	if report.Sensors[0].Name != "cpu" || report.Sensors[1].Name != "gpu" {
		t.Fatalf("sensor order/names = %#v", report.Sensors)
	}
}

func TestCollectRejectsInvalidTemperaturesAndMarksPartial(t *testing.T) {
	report := Collect(context.Background(), staticThermalSource{snapshot: Snapshot{
		Source: "fixture",
		Sensors: []Sensor{
			{Name: "valid", TemperatureC: 70},
			{Name: "invalid", TemperatureC: 999},
		},
	}})
	if report.CollectionStatus != CollectionPartial || report.SensorCount != 1 || len(report.Warnings) != 1 {
		t.Fatalf("unexpected report: %#v", report)
	}
}

func TestCollectMapsUnsupportedAndTimeout(t *testing.T) {
	unsupported := Collect(context.Background(), staticThermalSource{err: ErrSourceUnsupported})
	if unsupported.CollectionStatus != CollectionUnsupported {
		t.Fatalf("unsupported status = %q", unsupported.CollectionStatus)
	}
	timeout := Collect(context.Background(), staticThermalSource{err: context.DeadlineExceeded})
	if timeout.CollectionStatus != CollectionTimedOut {
		t.Fatalf("timeout status = %q", timeout.CollectionStatus)
	}
}

func TestNormalizeThermalStateRejectsUnknownValues(t *testing.T) {
	if normalizeThermalState("CRITICAL") != StateCritical || normalizeThermalState("mystery") != StateUnknown {
		t.Fatal("thermal state normalization did not preserve unknown values")
	}
}

const darwinThermalSourceTest = "fixture-macos"
