package cli

import (
	"bytes"
	"runtime"
	"strings"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsoptimize"
)

func TestWindowsOptimizationReportRejectsInvalidArguments(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := runWindowsOptimizationReport([]string{"windows-optimization-report", "--unknown"}, &stdout, &stderr); code != 2 {
		t.Fatalf("unknown option code = %d, want 2", code)
	}
	stdout.Reset()
	stderr.Reset()
	if code := runWindowsOptimizationReport([]string{"windows-optimization-report", "--json", "--json"}, &stdout, &stderr); code != 2 {
		t.Fatalf("duplicate JSON option code = %d, want 2", code)
	}
}

func TestWindowsOptimizationReportIsWindowsOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("platform-specific command is exercised by Windows CI")
	}
	var stdout, stderr bytes.Buffer
	if code := runWindowsOptimizationReport([]string{"windows-optimization-report"}, &stdout, &stderr); code != 2 {
		t.Fatalf("non-Windows code = %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "solo está disponible en Windows") {
		t.Fatalf("unexpected error: %q", stderr.String())
	}
}

func TestWindowsOptimizationTextReportDisclosesScopeAndUnknowns(t *testing.T) {
	report := windowsoptimize.BuildReport(
		windowsoptimize.WindowsVersion{Build: 26200, Edition: "Professional", Architecture: "amd64"},
		nil,
		nil,
		"partial",
		nil,
	)
	var output bytes.Buffer
	writeWindowsOptimizationReportText(&output, report)
	for _, expected := range []string{
		"Windows 11 25H2",
		"no confirmada",
		"No recomendar cambios",
		"Cambios aplicados: no",
		"ejecución habilitada: no",
	} {
		if !strings.Contains(output.String(), expected) {
			t.Errorf("report does not disclose %q: %s", expected, output.String())
		}
	}
}
