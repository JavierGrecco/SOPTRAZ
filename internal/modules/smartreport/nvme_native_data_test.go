package smartreport

import (
	"encoding/binary"
	"encoding/json"
	"strings"
	"testing"
)

func TestParseNativeNVMeHealthLogIsControllerScopedAndPreservesWideCounters(t *testing.T) {
	raw := make([]byte, NVMeHealthLogSize)
	raw[0] = 0x04
	raw[3], raw[4], raw[5] = 96, 10, 23
	binary.LittleEndian.PutUint16(raw[1:3], 306)
	binary.LittleEndian.PutUint64(raw[128:136], 1)
	binary.LittleEndian.PutUint64(raw[136:144], 1)
	binary.LittleEndian.PutUint64(raw[160:168], 5)
	binary.LittleEndian.PutUint64(raw[176:184], 7)

	report, err := ParseNativeNVMeHealthLog(raw)
	if err != nil {
		t.Fatal(err)
	}
	if report.SchemaVersion != "1.2.0" || report.Device.Type != "controller" || report.Device.Protocol != "NVMe" {
		t.Fatalf("native NVMe scope/schema = %#v", report)
	}
	if report.Source.Provider != "macOS IOKit NVMe" || report.Status != StatusCritical {
		t.Fatalf("provider/status = %q/%q", report.Source.Provider, report.Status)
	}
	if report.SMARTAvailable == nil || !*report.SMARTAvailable || report.SMARTPassed != nil ||
		report.NVMe == nil || report.NVMeHealthLog == nil {
		t.Fatalf("native NVMe evidence is incomplete or fabricated a pass: %#v", report)
	}
	if report.NVMe.TemperatureCelsius == nil || *report.NVMe.TemperatureCelsius != 33 {
		t.Fatalf("temperature conversion = %#v", report.NVMe.TemperatureCelsius)
	}
	if report.NVMe.PowerOnHours != nil || report.NVMe.MediaErrors == nil || *report.NVMe.MediaErrors != 5 ||
		report.NVMe.ErrorLogEntries == nil || *report.NVMe.ErrorLogEntries != 7 {
		t.Fatalf("summary counters unexpectedly narrowed or lost: %#v", report.NVMe)
	}
	if report.NVMeHealthLog.PowerOnHours != "18446744073709551617" {
		t.Fatalf("128-bit counter was not preserved: %s", report.NVMeHealthLog.PowerOnHours)
	}
	if report.ToolInvoked || report.MutationsApplied || report.PreservationPlan.ExecutionEnabled {
		t.Fatalf("read-only NVMe report contains execution flags: %#v", report)
	}
	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"serial_number", "device_name", "namespace_id"} {
		if strings.Contains(strings.ToLower(string(encoded)), field) {
			t.Fatalf("controller report exposed identity field %q: %s", field, encoded)
		}
	}
	if !strings.Contains(string(encoded), "nvme_health_log") {
		t.Fatalf("full controller log was not serialized: %s", encoded)
	}
}

func TestParseNativeNVMeHealthLogDoesNotDeclareHealthyWithoutWarnings(t *testing.T) {
	raw := make([]byte, NVMeHealthLogSize)
	raw[3], raw[4], raw[5] = 100, 10, 2
	report, err := ParseNativeNVMeHealthLog(raw)
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != StatusUnknown || report.SMARTPassed != nil {
		t.Fatalf("zero warning bits must not manufacture a health pass: %#v", report)
	}
	found := false
	for _, finding := range report.Findings {
		if finding.Code == "nvme_controller_health_not_namespace_attributed" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing controller scope disclosure: %#v", report.Findings)
	}
}

func TestParseNativeNVMeHealthLogRejectsWrongSize(t *testing.T) {
	for _, size := range []int{0, NVMeHealthLogSize - 1, NVMeHealthLogSize + 1} {
		if _, err := ParseNativeNVMeHealthLog(make([]byte, size)); err == nil {
			t.Errorf("size %d was accepted", size)
		}
	}
}
