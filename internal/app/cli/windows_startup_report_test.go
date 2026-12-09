package cli

import (
	"bytes"
	"runtime"
	"strings"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsstartup"
)

func TestWindowsStartupReportRejectsInvalidArguments(t *testing.T) {
	var stdout, stderr bytes.Buffer
	for _, args := range [][]string{
		{"windows-startup-report", "--unknown"},
		{"windows-startup-report", "--json", "--json"},
	} {
		stdout.Reset()
		stderr.Reset()
		if code := runWindowsStartupReport(args, &stdout, &stderr); code != 2 {
			t.Errorf("args %v code = %d, want 2", args, code)
		}
	}
}

func TestWindowsStartupReportIsWindowsOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("native registry source is exercised by Windows CI")
	}
	var stdout, stderr bytes.Buffer
	if code := runWindowsStartupReport([]string{"windows-startup-report"}, &stdout, &stderr); code != 2 {
		t.Fatalf("non-Windows code = %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "solo está disponible en Windows") {
		t.Fatalf("unexpected error: %q", stderr.String())
	}
}

func TestWindowsStartupTextExplainsLimits(t *testing.T) {
	report := windowsstartup.Collect(nil, nil)
	var output bytes.Buffer
	writeWindowsStartupReportText(&output, report)
	for _, expected := range []string{
		"INFORME DE INICIO WINDOWS",
		"no se leen comandos",
		"no demuestra que Windows la haya habilitado",
		"RunOnce",
		"carpetas de inicio inspeccionadas",
		"no se resuelven accesos directos",
		"Cambios aplicados: no",
	} {
		if !strings.Contains(strings.ToLower(output.String()), strings.ToLower(expected)) {
			t.Errorf("text report does not explain %q: %s", expected, output.String())
		}
	}
}
