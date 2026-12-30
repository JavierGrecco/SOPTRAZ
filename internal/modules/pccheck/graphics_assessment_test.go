package pccheck

import (
	"strings"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/graphics"
)

func TestWithGraphicsReportPreservesUnknownAccelerationWithoutDeclaringHealthy(t *testing.T) {
	system, processes, services := baselineReports()
	base := Assess(system, processes, services)
	snapshot := graphics.Report{
		SchemaVersion:      graphics.SchemaVersion,
		CollectionStatus:   graphics.CollectionAvailable,
		AdapterCount:       1,
		Adapters:           []graphics.Adapter{{Name: "Integrated GPU", APIs: []string{}}},
		AccelerationStatus: graphics.AccelerationUnknown,
		Warnings:           []graphics.Warning{},
		MutationsApplied:   false,
	}
	report := WithGraphicsReport(base, snapshot)
	if report.Graphics == nil || report.Collections.Graphics != graphics.CollectionAvailable {
		t.Fatalf("graphics inventory was not attached: %#v", report.Graphics)
	}
	if report.Graphics.AccelerationStatus != graphics.AccelerationUnknown {
		t.Fatalf("acceleration state = %q, want unknown", report.Graphics.AccelerationStatus)
	}
	if report.Status != StatusNoMajorFindings {
		t.Fatalf("status = %q, want no major findings when collection is available and no PnP issue is reported", report.Status)
	}
	if strings.Contains(strings.ToLower(report.Summary), "gpu sana") || !strings.Contains(strings.ToLower(report.InterpretationNote), "no demuestra") {
		t.Fatalf("assessment overstates GPU health: %#v", report)
	}
	if report.MutationsApplied || report.Graphics.MutationsApplied {
		t.Fatal("graphics inventory unexpectedly applied a mutation")
	}
}

func TestWithGraphicsReportCreatesSafeTriageForPnPProblem(t *testing.T) {
	problemCode := uint32(43)
	snapshot := graphics.Report{
		SchemaVersion:    graphics.SchemaVersion,
		CollectionStatus: graphics.CollectionAvailable,
		AdapterCount:     1,
		Adapters: []graphics.Adapter{{
			Name:          "Discrete GPU",
			Vendor:        "Vendor",
			DriverName:    "Package provider",
			DriverVersion: "1.2.3",
			ProblemCode:   &problemCode,
		}},
		AccelerationStatus: graphics.AccelerationUnknown,
	}
	report := WithGraphicsReport(Report{Findings: []Finding{}, Triage: []TriageStep{}}, snapshot)
	found := false
	for _, finding := range report.Findings {
		if finding.Category == "graphics" && finding.Severity == SeverityWarning &&
			strings.Contains(finding.Evidence, "43") && strings.Contains(finding.Evidence, "Discrete GPU") {
			found = true
		}
	}
	if !found {
		t.Fatalf("PnP finding was not generated: %#v", report.Findings)
	}
	var step *TriageStep
	for index := range report.Triage {
		if report.Triage[index].Category == "graphics" {
			step = &report.Triage[index]
			break
		}
	}
	if step == nil || step.ExecutionEnabled || len(step.Checks) < 3 {
		t.Fatalf("missing read-only graphics triage: %#v", report.Triage)
	}
	for _, check := range step.Checks {
		if strings.Contains(strings.ToLower(check), "desinstalar") || strings.Contains(strings.ToLower(check), "actualizar automáticamente") {
			t.Fatalf("triage authorizes an automatic driver change: %#v", step.Checks)
		}
	}
}

func TestWithGraphicsReportKeepsUnsupportedInventoryAsUnknownCoverage(t *testing.T) {
	report := WithGraphicsReport(Report{Findings: []Finding{}, Triage: []TriageStep{}}, graphics.Report{
		SchemaVersion:      graphics.SchemaVersion,
		CollectionStatus:   graphics.CollectionUnsupported,
		Adapters:           []graphics.Adapter{},
		Warnings:           []graphics.Warning{},
		AccelerationStatus: graphics.AccelerationUnknown,
	})
	if report.Status != StatusIncomplete || report.Collections.Graphics != graphics.CollectionUnsupported {
		t.Fatalf("unsupported graphics source was treated as complete: %#v", report)
	}
	found := false
	for _, finding := range report.Findings {
		if finding.Code == "graphics_inventory_incomplete" && finding.Severity == SeverityUnknown {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing explicit graphics coverage finding: %#v", report.Findings)
	}
}
