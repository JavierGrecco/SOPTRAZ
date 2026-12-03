package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/batteryreport"
)

type fixedBatterySource struct {
	snapshot batteryreport.Snapshot
	err      error
}

func (source fixedBatterySource) Snapshot(context.Context) (batteryreport.Snapshot, error) {
	return source.snapshot, source.err
}

func TestBatteryReportCommandRendersReadOnlyJSON(t *testing.T) {
	percent := 64.0
	charging := true
	present := true
	source := fixedBatterySource{snapshot: batteryreport.Snapshot{
		Source:         "fixture",
		PowerSource:    batteryreport.PowerSourceAC,
		BatteryPresent: &present,
		Batteries:      []batteryreport.Battery{{Name: "batería 1", State: batteryreport.StateCharging, ChargePercent: &percent, IsCharging: &charging}},
	}}
	var stdout, stderr bytes.Buffer
	if code := runBatteryReportWithSource([]string{"battery-report", "--json"}, &stdout, &stderr, source); code != 0 {
		t.Fatalf("command code = %d; stderr=%q", code, stderr.String())
	}
	var report batteryreport.Report
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if report.CollectionStatus != batteryreport.CollectionAvailable || report.PowerSource != batteryreport.PowerSourceAC || report.BatteryCount != 1 {
		t.Fatalf("unexpected report: %#v", report)
	}
	if report.MutationsApplied {
		t.Fatal("battery report must remain read-only")
	}
	if strings.Contains(strings.ToLower(stdout.String()), "cycle_count") {
		t.Fatal("report exposed an unsupported cycle count")
	}
}

func TestBatteryReportRejectsUnknownAndRepeatedOptions(t *testing.T) {
	for _, args := range [][]string{{"battery-report", "--verbose"}, {"battery-report", "--json", "--json"}} {
		var stdout, stderr bytes.Buffer
		if code := runBatteryReportWithSource(args, &stdout, &stderr, fixedBatterySource{}); code != 2 {
			t.Fatalf("args %v code = %d, want 2; stderr=%q", args, code, stderr.String())
		}
	}
}
