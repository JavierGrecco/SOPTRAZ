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

func TestWindowsStartupTextShowsTaskAndTriggerStatesSeparately(t *testing.T) {
	report := windowsstartup.Report{
		Status:             "partial",
		InspectedTaskFolders: 2,
		InspectedTasks:      15,
		ScheduledTaskCount:  1,
		ScheduledTasks: []windowsstartup.ScheduledTask{{
			Name:                     "UpdateAtBoot",
			TaskEnabled:              false,
			TaskEnabledKnown:         true,
			BootTriggerCount:         1,
			EnabledBootTriggerCount:  1,
			LogonTriggerCount:        1,
			EnabledLogonTriggerCount: 0,
			BootTriggerEnabledKnown:  true,
			LogonTriggerEnabledKnown: true,
			TriggersComplete:         true,
		}},
		PrivacyNotice: "No se leen comandos.",
		ScopeNote:     "Se leen tipos y estado de triggers.",
	}
	var output bytes.Buffer
	writeWindowsStartupReportText(&output, report)
	text := output.String()
	for _, expected := range []string{
		"UpdateAtBoot | tarea deshabilitada",
		"BOOT habilitados 1/1",
		"LOGON habilitados 0/1",
	} {
		if !strings.Contains(text, expected) {
			t.Errorf("scheduled task report does not explain %q: %s", expected, text)
		}
	}
}

func TestWindowsStartupTextReportsUnknownTriggerState(t *testing.T) {
	report := windowsstartup.Report{
		Status:              "partial",
		UnclassifiedTasks:   1,
		ScheduledTaskCount:  1,
		ScheduledTasks: []windowsstartup.ScheduledTask{{
			Name:              "PartialTask",
			TaskEnabledKnown:  false,
			BootTriggerCount:  1,
			TriggersComplete:  false,
		}},
	}
	var output bytes.Buffer
	writeWindowsStartupReportText(&output, report)
	text := output.String()
	for _, expected := range []string{
		"no clasificadas: 1",
		"tarea desconocido",
		"BOOT desconocido (1 identificados)",
		"LOGON desconocido (0 identificados)",
		"triggers incompletos",
	} {
		if !strings.Contains(text, expected) {
			t.Errorf("task report does not preserve unknown state %q: %s", expected, text)
		}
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
		"acciones",
		"tareas programadas",
		"Cambios aplicados: no",
	} {
		if !strings.Contains(strings.ToLower(output.String()), strings.ToLower(expected)) {
			t.Errorf("text report does not explain %q: %s", expected, output.String())
		}
	}
}
