package smartreport

import (
	"encoding/binary"
	"encoding/json"
	"strings"
	"testing"
)

type testATAAttribute struct {
	id      byte
	flags   uint16
	current byte
	worst   byte
}

type testATAThreshold struct {
	id        byte
	threshold byte
}

func testATAStructure(attributes []testATAAttribute, thresholds []testATAThreshold) []byte {
	data := make([]byte, ATASmartDataSize)
	binary.LittleEndian.PutUint16(data[:2], 1)
	for index, attribute := range attributes {
		offset := 2 + index*12
		data[offset] = attribute.id
		binary.LittleEndian.PutUint16(data[offset+1:offset+3], attribute.flags)
		data[offset+3] = attribute.current
		data[offset+4] = attribute.worst
	}
	for index, threshold := range thresholds {
		offset := 2 + index*12
		data[offset] = threshold.id
		data[offset+1] = threshold.threshold
	}
	var sum byte
	for _, value := range data[:511] {
		sum += value
	}
	data[511] = -sum
	return data
}

func TestParseATASmartDataReportsCurrentAndHistoricalThresholds(t *testing.T) {
	values := testATAStructure([]testATAAttribute{
		{id: 5, flags: 1, current: 10, worst: 15},
		{id: 9, flags: 0, current: 80, worst: 10},
		{id: 10, flags: 0, current: 10, worst: 10},
		{id: 194, flags: 0, current: 90, worst: 90},
	}, nil)
	thresholds := testATAStructure(nil, []testATAThreshold{
		{id: 5, threshold: 20},
		{id: 9, threshold: 20},
		{id: 10, threshold: 20},
		{id: 194, threshold: 0},
	})

	report, err := ParseATASmartData(values, thresholds)
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != StatusCritical {
		t.Fatalf("status = %q, want critical", report.Status)
	}
	if report.SchemaVersion != "1.2.0" {
		t.Fatalf("schema_version = %q, want 1.1.0", report.SchemaVersion)
	}
	if !report.HealthDataAvailable || !report.ATAThresholdsAvailable {
		t.Fatalf("expected attributes and thresholds to be available: %#v", report)
	}
	if len(report.ATAAttributeAlerts) != 3 {
		t.Fatalf("alerts = %d, want 3: %#v", len(report.ATAAttributeAlerts), report.ATAAttributeAlerts)
	}
	if report.ATAAttributeAlerts[0].ID != 5 || report.ATAAttributeAlerts[0].Severity != "critical" {
		t.Fatalf("unexpected current-threshold alert: %#v", report.ATAAttributeAlerts[0])
	}
	if report.ATAAttributeAlerts[1].ID != 9 || report.ATAAttributeAlerts[1].Severity != "warning" {
		t.Fatalf("unexpected historical-threshold alert: %#v", report.ATAAttributeAlerts[1])
	}
	if report.ATAAttributeAlerts[2].ID != 10 || report.ATAAttributeAlerts[2].Severity != "warning" {
		t.Fatalf("unexpected advisory-threshold alert: %#v", report.ATAAttributeAlerts[2])
	}
	if !hasATAFindingCode(report.Findings, "ata_attribute_advisory") {
		t.Fatalf("current advisory threshold was not reported distinctly: %#v", report.Findings)
	}
	for _, finding := range report.Findings {
		if finding.Code == "ata_attribute_failed_historical" && strings.Contains(finding.Description, "Atributo 10") {
			t.Fatalf("current advisory condition was mislabeled historical: %#v", finding)
		}
	}
	if report.SMARTPassed != nil || report.Status == StatusHealthy {
		t.Fatalf("a two-page read must not manufacture a general SMART pass: %#v", report)
	}
	if report.ToolInvoked || report.MutationsApplied || report.PreservationPlan.ExecutionEnabled {
		t.Fatalf("read-only report contains execution flags: %#v", report)
	}
}

func TestParseATASmartDataWithoutThresholdsRemainsUnknown(t *testing.T) {
	values := testATAStructure([]testATAAttribute{
		{id: 5, flags: 1, current: 99, worst: 99},
	}, nil)
	report, err := ParseATASmartData(values, nil)
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != StatusUnknown || report.ATAThresholdsAvailable || !report.HealthDataAvailable {
		t.Fatalf("missing thresholds must remain explicitly incomplete: %#v", report)
	}
	if len(report.ATAAttributeAlerts) != 0 {
		t.Fatalf("no thresholds means no inferred alerts: %#v", report.ATAAttributeAlerts)
	}
	if !hasATAFindingCode(report.Findings, "ata_smart_thresholds_unavailable") ||
		!hasATAFindingCode(report.Findings, "ata_smart_overall_status_not_queried") {
		t.Fatalf("missing required limitation findings: %#v", report.Findings)
	}
}

func TestParseATASmartDataRejectsMalformedStructures(t *testing.T) {
	validValues := testATAStructure([]testATAAttribute{{id: 5, current: 80, worst: 80}}, nil)
	validThresholds := testATAStructure(nil, []testATAThreshold{{id: 5, threshold: 10}})
	badChecksum := append([]byte(nil), validValues...)
	badChecksum[80] ^= 0x01
	badThresholdChecksum := append([]byte(nil), validThresholds...)
	badThresholdChecksum[50] ^= 0x01
	badRevision := append([]byte(nil), validThresholds...)
	binary.LittleEndian.PutUint16(badRevision[:2], 2)
	fixATAChecksum(badRevision)

	for name, fixture := range map[string]struct {
		values     []byte
		thresholds []byte
	}{
		"short values":           {values: validValues[:511]},
		"bad value checksum":     {values: badChecksum},
		"short thresholds":       {values: validValues, thresholds: validThresholds[:511]},
		"bad threshold checksum": {values: validValues, thresholds: badThresholdChecksum},
		"revision mismatch":      {values: validValues, thresholds: badRevision},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseATASmartData(fixture.values, fixture.thresholds); err == nil {
				t.Fatal("ParseATASmartData() unexpectedly succeeded")
			}
		})
	}
}

func TestParseATASmartDataRejectsDuplicateAttributeIDs(t *testing.T) {
	values := testATAStructure([]testATAAttribute{
		{id: 5, current: 80, worst: 80},
		{id: 5, current: 70, worst: 70},
	}, nil)
	if _, err := ParseATASmartData(values, nil); err == nil || !strings.Contains(err.Error(), "duplicado") {
		t.Fatalf("expected duplicate attribute error, got %v", err)
	}
	thresholds := testATAStructure(nil, []testATAThreshold{
		{id: 5, threshold: 10},
		{id: 5, threshold: 20},
	})
	values = testATAStructure([]testATAAttribute{{id: 5, current: 80, worst: 80}}, nil)
	if _, err := ParseATASmartData(values, thresholds); err == nil || !strings.Contains(err.Error(), "duplicado") {
		t.Fatalf("expected duplicate threshold error, got %v", err)
	}
}

func TestParseATASmartDataDoesNotExposeRawIdentityOrRawAttributeBytes(t *testing.T) {
	values := testATAStructure([]testATAAttribute{{id: 194, current: 60, worst: 60}}, nil)
	values[7] = 'S'
	values[8] = 'E'
	values[9] = 'C'
	fixATAChecksum(values)
	report, err := ParseATASmartData(values, nil)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"SEC", "serial_number", "device_name", "wwn"} {
		if strings.Contains(string(encoded), secret) {
			t.Fatalf("report exposed raw or identity data %q: %s", secret, encoded)
		}
	}
}

func fixATAChecksum(data []byte) {
	var sum byte
	for _, value := range data[:511] {
		sum += value
	}
	data[511] = -sum
}

func hasATAFindingCode(findings []Finding, code string) bool {
	for _, finding := range findings {
		if finding.Code == code {
			return true
		}
	}
	return false
}
