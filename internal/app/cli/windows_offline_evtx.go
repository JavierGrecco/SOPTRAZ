package cli

import (
	"context"
	"fmt"
	"io"
	"runtime"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsoffline"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsofflinephysical"
)

const windowsOfflineEVTXTimeout = 2 * time.Minute

func runWindowsOfflineEVTX(args []string, stdout, stderr io.Writer) int {
	selectionID := ""
	channel := ""
	jsonOutput := false
	for index := 1; index < len(args); index++ {
		switch args[index] {
		case "--select":
			if selectionID != "" || index+1 >= len(args) || args[index+1] == "" {
				fmt.Fprintln(stderr, "--select requiere un ID de instalación y solo puede usarse una vez")
				writeWindowsOfflineEVTXUsage(stderr)
				return 2
			}
			selectionID = args[index+1]
			index++
		case "--channel":
			if channel != "" || index+1 >= len(args) || args[index+1] == "" {
				fmt.Fprintln(stderr, "--channel requiere System o Application y solo puede usarse una vez")
				writeWindowsOfflineEVTXUsage(stderr)
				return 2
			}
			channel = args[index+1]
			index++
		case "--json":
			if jsonOutput {
				fmt.Fprintln(stderr, "opción repetida: --json")
				return 2
			}
			jsonOutput = true
		case "--help", "-h":
			writeWindowsOfflineEVTXUsage(stdout)
			return 0
		default:
			fmt.Fprintf(stderr, "opción no reconocida para windows-offline-evtx: %s\n", args[index])
			writeWindowsOfflineEVTXUsage(stderr)
			return 2
		}
	}
	if selectionID == "" || channel == "" {
		fmt.Fprintln(stderr, "son obligatorios --select ID y --channel System|Application")
		writeWindowsOfflineEVTXUsage(stderr)
		return 2
	}
	if runtime.GOOS != "windows" {
		fmt.Fprintln(stderr, "windows-offline-evtx solo está disponible en Windows o WinPE")
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), windowsOfflineEVTXTimeout)
	defer cancel()
	report := windowsoffline.ProbeSelectedOfflineEVTX(
		ctx,
		windowsofflinephysical.NewNativeSource(),
		windowsoffline.NewNativeEVTXStagingSource(),
		windowsoffline.NewNativeEVTXProbeSource(),
		selectionID,
		channel,
	)
	if jsonOutput {
		if code := writeJSON(stdout, report); code != 0 {
			return code
		}
	} else {
		writeWindowsOfflineEVTXText(stdout, report)
	}
	if report.Status != windowsoffline.EVTXProbeAvailable {
		return 1
	}
	return 0
}

func writeWindowsOfflineEVTXUsage(w io.Writer) {
	fmt.Fprintln(w, "uso: soptraz windows-offline-evtx --select ID --channel System|Application [--json]")
	fmt.Fprintln(w, "Revalida una instalación, analiza una muestra acotada de eventos recientes y devuelve resúmenes allowlisted; nunca exporta XML ni mensajes.")
}

func writeWindowsOfflineEVTXText(w io.Writer, report windowsoffline.SelectedOfflineEVTXProbeReport) {
	fmt.Fprintln(w, "SOPTRAZ FIELD RESCUE — CONSULTA EVTX OFFLINE")
	fmt.Fprintf(w, "Estado: %s | selección revalidada: %s | canal: %s\n",
		report.Status, offlinePresenceLabel(report.Selection.Selected), report.Channel)
	if report.Selection.Selected {
		fmt.Fprintf(w, "Instalación: %s | volumen: %s | carpeta: %s\n",
			report.Selection.Installation.ID, report.Selection.Installation.VolumeRef, report.Selection.Installation.WindowsDirectory)
	}
	if report.StagedFile.FileSizeBytes > 0 {
		fmt.Fprintf(w, "Copia privada: %s | bytes: %d | SHA-256: %s\n",
			report.StagedFile.SourceFileName, report.StagedFile.FileSizeBytes, report.StagedFile.SnapshotSHA256)
	}
	fmt.Fprintf(w, "Consulta: %s | muestra completada: %s | eventos leídos: %d | eventos relevantes: %d | XML omitidos: %d | truncado: %t\n",
		offlinePresenceLabel(report.Probe.QuerySucceeded),
		offlinePresenceLabel(report.Probe.QueryCompleted),
		report.Probe.EventsInspected, report.Probe.EventsMatched, report.Probe.ParseFailures, report.Probe.Truncated)
	fmt.Fprintf(w, "Análisis: %s (sin coincidencias no equivale a ausencia de fallos)\n", report.Probe.AnalysisStatus)
	for _, event := range report.Probe.Events {
		timestamp := event.Timestamp
		if timestamp == "" {
			timestamp = "fecha no disponible"
		}
		fmt.Fprintf(w, "  %s | %-26s | ID %-5d | %-8s | %s", timestamp, event.Provider, event.EventID, event.Level, event.Category)
		if event.BugcheckCode != "" {
			fmt.Fprintf(w, " | BugCheck %s", event.BugcheckCode)
		}
		fmt.Fprintln(w)
	}
	for _, warning := range report.Warnings {
		fmt.Fprintf(w, "Advertencia: %s\n", warning.Message)
	}
	fmt.Fprintln(w, report.ScopeNote)
	fmt.Fprintf(w, "Cambios aplicados: %t | escrituras temporales habilitadas: %t | copia temporal creada: %t | escrituras en volumen fuente: %t | herramientas ejecutadas: %t\n",
		report.MutationsApplied, report.DiskWritesEnabled, report.StagingCopyCreated, report.SourceVolumeWritesEnabled, report.ToolsInvoked)
}
