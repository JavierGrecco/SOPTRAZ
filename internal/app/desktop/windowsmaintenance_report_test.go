package desktop

import (
	"testing"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsoptimize"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsstartup"
)

func TestBuildWindowsMaintenanceReportPreservesReadOnlyContract(t *testing.T) {
	optimization := &windowsoptimize.Report{
		Status:            "available",
		ServiceCollection: "ok",
		ExecutionEnabled:  false,
		MutationsApplied:  false,
	}
	startup := &windowsstartup.Report{
		Status:           "available",
		ExecutionEnabled: false,
		MutationsApplied: false,
	}
	generated := time.Date(2026, 12, 11, 23, 0, 0, 0, time.UTC)

	report := buildWindowsMaintenanceReport(generated, "windows", optimization, startup, nil)
	if report.Status != "available" {
		t.Fatalf("status = %q, want available", report.Status)
	}
	if report.ExecutionEnabled || report.MutationsApplied {
		t.Fatal("combined report must never enable execution or claim mutations")
	}
	if report.Optimization != optimization || report.Startup != startup {
		t.Fatal("combined report did not preserve both source reports")
	}
	if !report.GeneratedAt.Equal(generated) {
		t.Fatalf("generated_at = %s, want %s", report.GeneratedAt, generated)
	}
}

func TestBuildWindowsMaintenanceReportMarksIncompleteSourcesPartial(t *testing.T) {
	optimization := &windowsoptimize.Report{
		Status:            "available",
		ServiceCollection: "partial",
		ExecutionEnabled:  false,
		MutationsApplied:  false,
	}
	startup := &windowsstartup.Report{Status: "partial"}

	report := buildWindowsMaintenanceReport(time.Now(), "windows", optimization, startup, nil)
	if report.Status != "partial" {
		t.Fatalf("status = %q, want partial", report.Status)
	}
	if report.ExecutionEnabled || report.MutationsApplied {
		t.Fatal("partial report must remain read-only")
	}
}

func TestBuildWindowsMaintenanceReportRejectsOtherPlatforms(t *testing.T) {
	report := buildWindowsMaintenanceReport(time.Now(), "darwin", nil, nil, nil)
	if report.Status != "unsupported" {
		t.Fatalf("status = %q, want unsupported", report.Status)
	}
	if report.ExecutionEnabled || report.MutationsApplied {
		t.Fatal("unsupported report must not enable execution")
	}
}

func TestBuildWindowsMaintenanceReportPreservesUnsupportedBuildStatus(t *testing.T) {
	optimization := &windowsoptimize.Report{
		Status: "unsupported_build",
		Windows: windowsoptimize.WindowsVersion{
			Build:      99999,
			Recognized: false,
		},
		Recommendations:  []windowsoptimize.Recommendation{},
		ExecutionEnabled: false,
		MutationsApplied: false,
	}
	startup := &windowsstartup.Report{
		Status:           "available",
		ExecutionEnabled: false,
		MutationsApplied: false,
	}

	report := buildWindowsMaintenanceReport(time.Now(), "windows", optimization, startup, nil)
	if report.Status != "partial" {
		t.Fatalf("status = %q, want partial for an unsupported catalog build", report.Status)
	}
	if report.Optimization == nil || report.Optimization.Windows.Recognized {
		t.Fatal("unsupported build metadata must remain visible and unrecognized")
	}
	if len(report.Optimization.Recommendations) != 0 {
		t.Fatalf("unsupported build produced %d recommendations", len(report.Optimization.Recommendations))
	}
	if report.ExecutionEnabled || report.MutationsApplied {
		t.Fatal("unsupported build must remain read-only")
	}
}
