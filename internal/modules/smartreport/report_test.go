package smartreport

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParseHealthyNVMe(t *testing.T) {
	input := `{
		"json_format_version":[1,0],
		"smartctl":{"version":[7,5],"exit_status":0,"argv":["smartctl","-j","-x","/dev/nvme0"]},
		"device":{"name":"/dev/nvme0","type":"nvme","protocol":"NVMe"},
		"model_name":"Example NVMe","serial_number":"SECRET-SERIAL",
		"smart_support":{"available":true,"enabled":true},
		"smart_status":{"passed":true},
		"nvme_smart_health_information_log":{
			"critical_warning":0,"temperature":35,"available_spare":100,
			"available_spare_threshold":10,"percentage_used":12,"media_errors":0,
			"num_err_log_entries":0,"power_on_hours":1200,"unsafe_shutdowns":2
		}
	}`
	report, err := Parse([]byte(input))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if report.PreservationPlan.Priority != "routine" || report.PreservationPlan.ExecutionEnabled {
		t.Fatalf("healthy report has unsafe preservation plan: %#v", report.PreservationPlan)
	}
	if report.Status != StatusHealthy {
		t.Fatalf("status = %q, want healthy", report.Status)
	}
	if report.Source.Version != "7.5" {
		t.Fatalf("smartctl version = %q", report.Source.Version)
	}
	if report.NVMe == nil || report.NVMe.PowerOnHours == nil || *report.NVMe.PowerOnHours != 1200 {
		t.Fatalf("NVMe metrics missing: %#v", report.NVMe)
	}
	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "SECRET-SERIAL") || strings.Contains(string(encoded), "argv") {
		t.Fatalf("sensitive SMART input copied to report: %s", encoded)
	}
	if report.ToolInvoked || report.MutationsApplied {
		t.Fatalf("report must be read-only: %#v", report)
	}
	if strings.Contains(string(encoded), "/dev/nvme0") {
		t.Fatalf("original device path leaked: %s", encoded)
	}
}

func TestParseATAHistoricalThresholdIsAttentionNotCritical(t *testing.T) {
	input := `{
		"json_format_version":[1,0],
		"smartctl":{"version":[7,5],"exit_status":32},
		"device":{"name":"/dev/sda","type":"sat","protocol":"ATA"},
		"model_name":"Example SATA",
		"smart_support":{"available":true,"enabled":true},
		"smart_status":{"passed":true},
		"ata_smart_attributes":{"table":[
			{"id":5,"name":"Reallocated_Sector_Ct","value":100,"worst":90,"thresh":10,"when_failed":"-"},
			{"id":197,"name":"Current_Pending_Sector","value":100,"worst":95,"thresh":0,"when_failed":"In_the_past"}
		]}
	}`
	report, err := Parse([]byte(input))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if report.Status != StatusAttention {
		t.Fatalf("status = %q, want attention", report.Status)
	}
	if len(report.ATAAttributeAlerts) != 1 || report.ATAAttributeAlerts[0].Severity != "warning" {
		t.Fatalf("unexpected attribute alerts: %#v", report.ATAAttributeAlerts)
	}
	if len(report.Source.ExitStatusDecoded) != 1 || report.Source.ExitStatusDecoded[0] != "attribute_threshold_past" {
		t.Fatalf("exit bits not decoded: %#v", report.Source.ExitStatusDecoded)
	}
}

func TestParseCurrentATAThresholdIsCritical(t *testing.T) {
	input := `{
		"json_format_version":[1,0],
		"smartctl":{"version":[7,5],"exit_status":16},
		"device":{"name":"/dev/sdb","protocol":"ATA"},
		"smart_status":{"passed":true},
		"ata_smart_attributes":{"table":[
			{"id":5,"name":"Reallocated_Sector_Ct","value":1,"worst":1,"thresh":10,"when_failed":"FAILING_NOW"}
		]}
	}`
	report, err := Parse([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != StatusCritical {
		t.Fatalf("status = %q, want critical", report.Status)
	}
}

func TestNVMeCriticalWarningIsCritical(t *testing.T) {
	input := `{
		"json_format_version":[1,0],
		"smartctl":{"version":[7,5],"exit_status":0},
		"smart_status":{"passed":true},
		"nvme_smart_health_information_log":{"critical_warning":12,"temperature":40}
	}`
	report, err := Parse([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != StatusCritical {
		t.Fatalf("status = %q, want critical", report.Status)
	}
}

func TestDeviceAccessFailureDoesNotClaimDiskFailure(t *testing.T) {
	input := `{
		"json_format_version":[1,0],
		"smartctl":{"version":[7,5],"exit_status":2},
		"device":{"name":"/dev/sda"}
	}`
	report, err := Parse([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != StatusUnavailable {
		t.Fatalf("status = %q, want unavailable", report.Status)
	}
	if len(report.Findings) == 0 || report.Findings[0].Severity != "unknown" {
		t.Fatalf("missing access failure finding: %#v", report.Findings)
	}
}

func TestUnrecognizedNVMeBitsRemainUnknown(t *testing.T) {
	input := `{"json_format_version":[1,0],"smartctl":{"version":[7,5],"exit_status":0},"smart_status":{"passed":true},"nvme_smart_health_information_log":{"critical_warning":32}}`
	report, err := Parse([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != StatusUnknown {
		t.Fatalf("status = %q, want unknown", report.Status)
	}
}

func TestExplicitSMARTFailureIsCritical(t *testing.T) {
	input := `{"json_format_version":[1,0],"smartctl":{"version":[7,5],"exit_status":0},"smart_status":{"passed":false}}`
	report, err := Parse([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != StatusCritical {
		t.Fatalf("status = %q, want critical", report.Status)
	}
}

func TestInputControlCharactersAreRemovedFromDisplayFields(t *testing.T) {
	input := `{"json_format_version":[1,0],"smartctl":{"version":[7,5],"exit_status":0},"device":{"name":"/dev/disk/by-id/PRIVATE-SERIAL"},"model_name":"Model\u001b[31m","smart_support":{"available":true,"enabled":true},"smart_status":{"passed":true}}`
	report, err := Parse([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "\\u001b") || strings.Contains(string(encoded), "PRIVATE-SERIAL") {
		t.Fatalf("untrusted display input was retained: %s", encoded)
	}
}

func TestHealthyATARequiresDeviceAttributeTable(t *testing.T) {
	input := `{"json_format_version":[1,0],"smartctl":{"version":[7,5],"exit_status":0},"device":{"protocol":"ATA"},"smart_support":{"available":true,"enabled":true},"smart_status":{"passed":true},"ata_smart_attributes":{"table":[{"id":5,"name":"Reallocated_Sector_Ct","value":100,"worst":100,"thresh":10,"when_failed":"-"}]}}`
	report, err := Parse([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != StatusHealthy || !report.HealthDataAvailable {
		t.Fatalf("status = %q, data available=%t", report.Status, report.HealthDataAvailable)
	}
}

func TestSCSIProtocolIsNotReportedHealthy(t *testing.T) {
	input := `{"json_format_version":[1,0],"smartctl":{"version":[7,5],"exit_status":0},"device":{"protocol":"SCSI"},"smart_support":{"available":true,"enabled":true},"smart_status":{"passed":true}}`
	report, err := Parse([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != StatusUnsupported {
		t.Fatalf("status = %q, want unsupported", report.Status)
	}
	if report.HealthDataAvailable {
		t.Fatal("SCSI data should not be marked available")
	}
}

func TestNVMeWithoutCriticalWarningRemainsUnknown(t *testing.T) {
	input := `{"json_format_version":[1,0],"smartctl":{"version":[7,5],"exit_status":0},"device":{"protocol":"NVMe"},"smart_support":{"available":true,"enabled":true},"smart_status":{"passed":true},"nvme_smart_health_information_log":{"temperature":35}}`
	report, err := Parse([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != StatusUnknown {
		t.Fatalf("status = %q, want unknown", report.Status)
	}
}

func TestSMARTPassedWithoutSupportStateRemainsUnknown(t *testing.T) {
	input := `{"json_format_version":[1,0],"smartctl":{"version":[7,5],"exit_status":0},"smart_status":{"passed":true}}`
	report, err := Parse([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != StatusUnknown {
		t.Fatalf("status = %q, want unknown", report.Status)
	}
}

func TestMissingHealthRemainsUnknown(t *testing.T) {
	input := `{"json_format_version":[1,0],"smartctl":{"version":[7,5],"exit_status":0}}`
	report, err := Parse([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != StatusUnknown {
		t.Fatalf("status = %q, want unknown", report.Status)
	}
}

func TestRejectsUnsupportedJSONFormat(t *testing.T) {
	for _, input := range []string{
		`{"json_format_version":[2,0]}`,
		`{"json_format_version":[1,1]}`,
		`{"json_format_version":[1]}`,
	} {
		if _, err := Parse([]byte(input)); err == nil {
			t.Fatalf("Parse(%s) succeeded, want error", input)
		}
	}
}

func TestRejectsExitStatusOutsideByteRange(t *testing.T) {
	input := `{"json_format_version":[1,0],"smartctl":{"exit_status":256}}`
	if _, err := Parse([]byte(input)); err == nil {
		t.Fatal("Parse() succeeded, want error")
	}
}

func TestCollectionFailureOverridesHistoricalWarning(t *testing.T) {
	input := `{"json_format_version":[1,0],"smartctl":{"version":[7,5],"exit_status":34},"device":{"protocol":"ATA"},"smart_support":{"available":true,"enabled":true},"smart_status":{"passed":true},"ata_smart_attributes":{"table":[{"id":197,"name":"Current_Pending_Sector","value":100,"worst":95,"thresh":0,"when_failed":"In_the_past"}]}}`
	report, err := Parse([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != StatusUnavailable {
		t.Fatalf("status = %q, want unavailable when device access failed", report.Status)
	}
	if report.PreservationPlan.Priority != "cannot_assess" || report.PreservationPlan.ExecutionEnabled {
		t.Fatalf("inaccessible device received unsafe plan: %#v", report.PreservationPlan)
	}
}

func TestIncompleteCollectionOverridesHistoricalWarning(t *testing.T) {
	input := `{"json_format_version":[1,0],"smartctl":{"version":[7,5],"exit_status":36},"device":{"protocol":"ATA"},"smart_support":{"available":true,"enabled":true},"smart_status":{"passed":true},"ata_smart_attributes":{"table":[{"id":197,"name":"Current_Pending_Sector","value":100,"worst":95,"thresh":0,"when_failed":"In_the_past"}]}}`
	report, err := Parse([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != StatusUnknown {
		t.Fatalf("status = %q, want unknown when collection is incomplete", report.Status)
	}
	if report.PreservationPlan.Priority != "cannot_assess" {
		t.Fatalf("incomplete collection received non-conservative plan: %#v", report.PreservationPlan)
	}
}

func TestCriticalHealthFindingIsNotDowngradedByAccessFailure(t *testing.T) {
	input := `{"json_format_version":[1,0],"smartctl":{"version":[7,5],"exit_status":10},"smart_status":{"passed":false},"device":{"protocol":"ATA"},"ata_smart_attributes":{"table":[{"id":5,"name":"Reallocated_Sector_Ct","value":1,"worst":1,"thresh":10,"when_failed":"FAILING_NOW"}]}}`
	report, err := Parse([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != StatusCritical || report.PreservationPlan.Priority != "urgent" {
		t.Fatalf("critical health evidence was downgraded: status=%q plan=%#v", report.Status, report.PreservationPlan)
	}
}
