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
	raw[6] = 0xff // Reserved in Apple's NVMeSMARTData structure.
	binary.LittleEndian.PutUint16(raw[1:3], 306)
	binary.LittleEndian.PutUint64(raw[32:40], 1)
	binary.LittleEndian.PutUint64(raw[40:48], 1)
	binary.LittleEndian.PutUint64(raw[48:56], 2)
	binary.LittleEndian.PutUint64(raw[128:136], 1)
	binary.LittleEndian.PutUint64(raw[136:144], 1)
	binary.LittleEndian.PutUint64(raw[160:168], 5)
	binary.LittleEndian.PutUint64(raw[176:184], 7)
	for i := 192; i < len(raw); i++ {
		raw[i] = 0xff // Apple reserves this region; newer log fields must be ignored.
	}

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
		report.NVMe == nil || report.NVMeController == nil {
		t.Fatalf("native NVMe evidence is incomplete or fabricated a pass: %#v", report)
	}
	if report.NVMe.TemperatureCelsius == nil || *report.NVMe.TemperatureCelsius != 33 {
		t.Fatalf("temperature conversion = %#v", report.NVMe.TemperatureCelsius)
	}
	if report.NVMe.PowerOnHours != nil || report.NVMe.MediaErrors == nil || *report.NVMe.MediaErrors != 5 ||
		report.NVMe.ErrorLogEntries == nil || *report.NVMe.ErrorLogEntries != 7 {
		t.Fatalf("summary counters unexpectedly narrowed or lost: %#v", report.NVMe)
	}
	if report.NVMeController.PowerOnHours != "18446744073709551617" ||
		report.NVMeController.DataUnitsRead == nil || *report.NVMeController.DataUnitsRead != "18446744073709551617" ||
		report.NVMeController.DataUnitsWritten == nil || *report.NVMeController.DataUnitsWritten != "2" {
		t.Fatalf("Apple controller counters were not preserved exactly: %#v", report.NVMeController)
	}
	if report.NVMeController.ErrorInformationLogEntries != "7" || report.NVMeController.PowerCycles != "0" {
		t.Fatalf("Apple controller fields were decoded incorrectly: %#v", report.NVMeController)
	}
	if report.ToolInvoked || report.MutationsApplied || report.PreservationPlan.ExecutionEnabled {
		t.Fatalf("read-only NVMe report contains execution flags: %#v", report)
	}
	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"serial_number", "device_name", "namespace_id", "endurance_group_critical_warning_summary", "warning_composite_temperature_time_minutes", "temperature_sensors"} {
		if strings.Contains(strings.ToLower(string(encoded)), field) {
			t.Fatalf("controller report exposed identity or unprovided field %q: %s", field, encoded)
		}
	}
	if !strings.Contains(string(encoded), "nvme_controller_smart_data") {
		t.Fatalf("controller SMART data was not serialized: %s", encoded)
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
	if report.NVMeController == nil || report.NVMeController.PowerOnHours != "0" {
		t.Fatalf("Apple's controller data must be present without invented extended log fields: %#v", report.NVMeController)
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

func TestParseNativeNVMeHealthLogRejectsWrongSizeAndInvalidPercentages(t *testing.T) {
	for _, size := range []int{0, NVMeHealthLogSize - 1, NVMeHealthLogSize + 1} {
		if _, err := ParseNativeNVMeHealthLog(make([]byte, size)); err == nil {
			t.Errorf("size %d was accepted", size)
		}
	}
	for _, offset := range []int{3, 4} {
		raw := make([]byte, NVMeHealthLogSize)
		raw[offset] = 101
		if _, err := ParseNativeNVMeHealthLog(raw); err == nil {
			t.Errorf("invalid percentage at byte %d was accepted", offset)
		}
	}
}
