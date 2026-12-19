package cli

import (
	"context"
	"fmt"
	"io"
	"runtime"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsstartup"
)

const windowsStartupReportTimeout = 10 * time.Second

func runWindowsStartupReport(args []string, stdout, stderr io.Writer) int {
	jsonOutput := false
	for _, argument := range args[1:] {
		if argument != "--json" || jsonOutput {
			fmt.Fprintf(stderr, "opción no válida para windows-startup-report: %s\n", argument)
			fmt.Fprintln(stderr, "uso: soptraz windows-startup-report [--json]")
			return 2
		}
		jsonOutput = true
	}
	if runtime.GOOS != "windows" {
		fmt.Fprintln(stderr, "windows-startup-report solo está disponible en Windows")
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), windowsStartupReportTimeout)
	defer cancel()
	report := windowsstartup.Collect(ctx, windowsstartup.NewNativeSource())
	if jsonOutput {
		return writeJSON(stdout, report)
	}
	writeWindowsStartupReportText(stdout, report)
	return 0
}

func writeWindowsStartupReportText(w io.Writer, report windowsstartup.Report) {
	fmt.Fprintln(w, "INFORME DE INICIO WINDOWS")
	fmt.Fprintf(w, "Estado: %s | claves: %d (ausentes %d) | carpetas Startup: %d (ausentes %d) | carpetas de tareas: %d | tareas inspeccionadas: %d | no clasificadas: %d\n",
		report.Status, report.InspectedKeys, report.MissingKeys, report.InspectedFolders, report.MissingFolders,
		report.InspectedTaskFolders, report.InspectedTasks, report.UnclassifiedTasks)
	fmt.Fprintf(w, "Entradas Run/Startup observadas: %d", report.EntryCount)
	if report.Truncated {
		fmt.Fprint(w, " | inventario truncado")
	}
	fmt.Fprintln(w)
	fmt.Fprintf(w, "Tareas con triggers BOOT/LOGON: %d\n", report.ScheduledTaskCount)
	for _, entry := range report.Entries {
		approval := startupApprovalLabel(entry.ApprovalState)
		kind := "Run (inicio recurrente)"
		switch entry.Kind {
		case "run_once":
			kind = "RunOnce (una sola vez)"
		case "startup_shortcut":
			kind = "Carpeta de inicio (acceso directo; destino no resuelto)"
		case "startup_script":
			kind = "Carpeta de inicio (script; contenido no leído)"
		case "startup_executable":
			kind = "Carpeta de inicio (ejecutable; no lanzado)"
		case "startup_file":
			kind = "Carpeta de inicio (archivo; tipo no inferido)"
		}
		scope := "equipo"
		if entry.Scope == "current_user" {
			scope = "usuario actual"
		}
		if entry.Source == "startup_folder" {
			fmt.Fprintf(w, "  %s | %s | %s | habilitación registrada: %s\n", entry.Name, kind, scope, approval)
			continue
		}
		fmt.Fprintf(w, "  %s | %s | %s | vista %s | %s | habilitación registrada: %s\n",
			entry.Name, kind, scope, entry.RegistryView, entry.ValueType, approval)
	}
	for _, task := range report.ScheduledTasks {
		taskState := "desconocido"
		if task.TaskEnabledKnown {
			if task.TaskEnabled {
				taskState = "habilitada"
			} else {
				taskState = "deshabilitada"
			}
		}
		bootState := fmt.Sprintf("desconocido (%d identificados)", task.BootTriggerCount)
		if task.BootTriggerEnabledKnown {
			bootState = fmt.Sprintf("habilitados %d/%d", task.EnabledBootTriggerCount, task.BootTriggerCount)
		}
		logonState := fmt.Sprintf("desconocido (%d identificados)", task.LogonTriggerCount)
		if task.LogonTriggerEnabledKnown {
			logonState = fmt.Sprintf("habilitados %d/%d", task.EnabledLogonTriggerCount, task.LogonTriggerCount)
		}
		completeness := ""
		if !task.TriggersComplete {
			completeness = " | triggers incompletos"
		}
		fmt.Fprintf(w, "  %s | tarea %s | BOOT %s | LOGON %s%s\n",
			task.Name, taskState, bootState, logonState, completeness)
	}
	if len(report.Warnings) > 0 {
		fmt.Fprintln(w, "")
		fmt.Fprintln(w, "COBERTURA Y ADVERTENCIAS")
		for _, warning := range report.Warnings {
			fmt.Fprintf(w, "  %s\n", warning.Message)
		}
	}
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, report.PrivacyNotice)
	fmt.Fprintln(w, report.ScopeNote)
	fmt.Fprintln(w, "Cambios aplicados: no | ejecución habilitada: no")
}

func startupApprovalLabel(state string) string {
	switch state {
	case windowsstartup.StartupApprovalEnabled:
		return "habilitada (registro observado)"
	case windowsstartup.StartupApprovalDisabled:
		return "deshabilitada (registro observado)"
	case windowsstartup.StartupApprovalNotRecorded:
		return "sin registro de aprobación"
	case windowsstartup.StartupApprovalUnknown:
		return "desconocida"
	default:
		return "no aplicable"
	}
}
