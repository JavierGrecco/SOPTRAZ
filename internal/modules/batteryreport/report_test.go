package batteryreport

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

type staticSource struct {
	snapshot Snapshot
	err error
}

func (source staticSource) Snapshot(context.Context) (Snapshot, error) {
	return source.snapshot, source.err
}

func TestCollectNormalizesUnknownsAndDoesNotInventHealth(t *testing.T) {
	present := true
	percent := 58.5
	report := Collect(context.Background(), staticSource{snapshot: Snapshot{
		Source: "native\u202e-source",
		PowerSource: "unexpected",
		BatteryPresent: &present,
		Batteries: []Battery{{Name: "battery\n1", State: "mystery", ChargePercent: &percent}},
	}})
	if report.Source != "native-source" || report.PowerSource != PowerSourceUnknown {
		t.Fatalf("source/power = %q/%q", report.Source, report.PowerSource)
	}
	if report.Batteries[0].Name != "battery1" || report.Batteries[0].State != StateUnknown {
		t.Fatalf("battery = %#v", report.Batteries[0])
	}
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(string(raw)), "health") || strings.Contains(strings.ToLower(string(raw)), "cycle_count") {
		t.Fatalf("report claims unsupported health/cycle data: %s", raw)
	}
}

func TestCollectRejectsInvalidPercentAndMarksPartial(t *testing.T) {
	value := 255.0
	report := Collect(context.Background(), staticSource{snapshot: Snapshot{
		PowerSource: PowerSourceBattery,
		Batteries: []Battery{{Name: "battery", State: StateDischarging, ChargePercent: &value}},
	}})
	if report.CollectionStatus != CollectionPartial {
		t.Fatalf("status = %q, want partial", report.CollectionStatus)
	}
	if report.Batteries[0].ChargePercent != nil {
		t.Fatalf("invalid percentage was retained: %#v", report.Batteries[0])
	}
}

func TestCollectMapsUnsupportedAndTimeout(t *testing.T) {
	unsupported := Collect(context.Background(), staticSource{err: ErrSourceUnsupported})
	if unsupported.CollectionStatus != CollectionUnsupported {
		t.Fatalf("unsupported status = %q", unsupported.CollectionStatus)
	}
	timeout := Collect(context.Background(), staticSource{err: context.DeadlineExceeded})
	if timeout.CollectionStatus != CollectionTimedOut {
		t.Fatalf("timeout status = %q", timeout.CollectionStatus)
	}
	permission := Collect(context.Background(), staticSource{err: ErrSourcePermissionDenied})
	if permission.CollectionStatus != CollectionPermissionDenied {
		t.Fatalf("permission status = %q", permission.CollectionStatus)
	}
	if !errors.Is(context.DeadlineExceeded, context.DeadlineExceeded) {
		t.Fatal("deadline sentinel unexpectedly changed")
	}
}

func TestPercentFromValuesIsConservative(t *testing.T) {
	if PercentFromValues(10, 0) != nil || PercentFromValues(101, 100) != nil {
		t.Fatal("invalid capacity values produced a percentage")
	}
	value := PercentFromValues(25, 100)
	if value == nil || *value != 25 {
		t.Fatalf("percentage = %#v, want 25", value)
	}
}
