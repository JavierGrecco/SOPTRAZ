package cli

import (
	"context"
	"fmt"
	"io"
	"runtime"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsoffline"
)

const windowsOfflineEVTXProbeTimeout = 20 * time.Second

func runWindowsOfflineEVTXProbe(args []string, stdout, stderr io.Writer) int {
	return runWindowsOfflineEVTXProbeWithSource(args, stdout, stderr, windowsoffline.NewNativeEVTXProbeSource())
}

func runWindowsOfflineEVTXProbeWithSource(
	args []string,
	stdout, stderr io.Writer,
	source windowsoffline.EVTXProbeSource,
) int {
	fixturePath := ""
	jsonOutput := false
	for index := 1; index < len(args); index++ {
		switch args[index] {
		case "--fixture":
			if fixturePath != "" || index+1 >= len(args) || args[index+1] == "" {
				fmt.Fprintln(stderr, "--fixture requiere una ruta absoluta a soptraz-probe.evtx y solo puede usarse una vez")
				writeWindowsOfflineEVTXProbeUsage(stderr)
				return 2
			}
			fixturePath = args[index+1]
			index++
		case "--json":
			if jsonOutput {
				fmt.Fprintln(stderr, "opción repetida: --json")
				return 2
			}
			jsonOutput = true
		case "--help", "-h":
			writeWindowsOfflineEVTXProbeUsage(stdout)
			return 0
		default:
			fmt.Fprintf(stderr, "opción no reconocida para windows-offline-evtx-probe: %s\n", args[index])
			writeWindowsOfflineEVTXProbeUsage(stderr)
			return 2
		}
	}
	if fixturePath == "" {
		fmt.Fprintln(stderr, "es obligatorio indicar --fixture con el archivo benigno soptraz-probe.evtx")
		writeWindowsOfflineEVTXProbeUsage(stderr)
		return 2
	}
	if runtime.GOOS != "windows" {
		fmt.Fprintln(stderr, "windows-offline-evtx-probe solo se ejecuta en Windows o WinPE")
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), windowsOfflineEVTXProbeTimeout)
	defer cancel()
	report := windowsoffline.ProbeOfflineEVTX(ctx, source, fixturePath)
	if jsonOutput {
		if code := writeJSON(stdout, report); code != 0 {
			return code
		}
	} else {
		writeWindowsOfflineEVTXProbeText(stdout, report)
	}
	if report.Status != windowsoffline.EVTXProbeAvailable {
		return 1
	}
	return 0
}

func writeWindowsOfflineEVTXProbeUsage(w io.Writer) {
	fmt.Fprintln(w, "uso: soptraz windows-offline-evtx-probe --fixture <ruta-absoluta/soptraz-probe.evtx> [--json]")
	fmt.Fprintln(w, "Prueba EvtQueryFilePath con la muestra benigna soptraz-probe.evtx. No usar el System.evtx del Windows averiado.")
}

func writeWindowsOfflineEVTXProbeText(w io.Writer, report windowsoffline.EVTXProbeReport) {
	fmt.Fprintln(w, "SOPTRAZ FIELD RESCUE — PRUEBA DE API EVTX OFFLINE")
	fmt.Fprintf(w, "Estado: %s | entorno: %s/%s\n", report.Status, report.Platform, report.Architecture)
	fmt.Fprintf(w, "Tamaño de la muestra: %d bytes\n", report.FileSizeBytes)
	fmt.Fprintf(w, "Wevtapi y funciones requeridas: %s\n", offlinePresenceLabel(report.APIAvailable))
	fmt.Fprintf(w, "EvtQueryFilePath: %s | EvtNext: %s | EvtRender: %s\n",
		offlinePresenceLabel(report.QuerySucceeded),
		offlinePresenceLabel(report.EventRetrieved),
		offlinePresenceLabel(report.EventRendered))
	fmt.Fprintf(w, "Cierre del evento: %s | cierre de consulta: %s\n",
		offlinePresenceLabel(report.EventClosed), offlinePresenceLabel(report.QueryClosed))
	if report.ErrorStage != "" {
		fmt.Fprintf(w, "Etapa incompleta: %s\n", report.ErrorStage)
	}
	for _, warning := range report.Warnings {
		fmt.Fprintf(w, "Advertencia: %s\n", warning.Message)
	}
	fmt.Fprintln(w, report.ScopeNote)
	fmt.Fprintf(w, "Cambios aplicados: %t | escrituras de disco: %t | herramientas ejecutadas: %t\n",
		report.MutationsApplied, report.DiskWritesEnabled, report.ToolsInvoked)
}
