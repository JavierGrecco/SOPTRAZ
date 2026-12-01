package cli

import (
	"context"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/fieldinventory"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/pccheck"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/processinventory"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/servicereport"
)

func runPCCheck(args []string, stdout, stderr io.Writer) int {
	jsonOutput := false
	for _, argument := range args[1:] {
		if argument != "--json" || jsonOutput {
			fmt.Fprintf(stderr, "opción no válida para pc-check: %s\n", argument)
			fmt.Fprintln(stderr, "uso: soptraz pc-check [--json]")
			return 2
		}
		jsonOutput = true
	}

	var system fieldinventory.Report
	var processes processinventory.Report
	var services servicereport.Report
	var wait sync.WaitGroup
	wait.Add(3)

	go func() {
		defer wait.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		system = fieldinventory.Collect(ctx, false)
	}()

	go func() {
		defer wait.Done()
		ctx, cancel := context.WithTimeout(context.Background(), processReportTimeout)
		defer cancel()
		processes = processinventory.Collect(ctx, processinventory.NewNativeSource(), processinventory.DefaultLimit)
	}()

	go func() {
		defer wait.Done()
		ctx, cancel := context.WithTimeout(context.Background(), serviceReportTimeout)
		defer cancel()
		services = servicereport.Collect(ctx, servicereport.NewNativeSource(), servicereport.DefaultLimit)
	}()

	wait.Wait()
	report := pccheck.Assess(system, processes, services)
	if jsonOutput {
		return writeJSON(stdout, report)
	}
	writePCCheckText(stdout, report)
	return 0
}

func writePCCheckText(w io.Writer, report pccheck.Report) {
	fmt.Fprintln(w, "DIAGNÓSTICO INICIAL DEL PC")
	fmt.Fprintf(w, "Estado: %s\n", pcCheckStatusLabel(report.Status))
	fmt.Fprintln(w, report.Summary)
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "EQUIPO")
	fmt.Fprintf(w, "  Sistema: %s %s (%s)\n", valueOrUnknown(report.Host.Platform), report.Host.PlatformVersion, valueOrUnknown(report.Host.Architecture))
	fmt.Fprintf(w, "  CPU: %s\n", valueOrUnknown(report.Host.CPUModel))
	fmt.Fprintf(w, "  Recolección: sistema=%s | procesos=%s | servicios=%s\n",
		valueOrUnknown(report.Collections.System), valueOrUnknown(report.Collections.Processes), valueOrUnknown(report.Collections.Services))
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "RECURSOS")
	if report.Memory.Available {
		fmt.Fprintf(w, "  RAM: %.1f%% ocupada | %s disponibles de %s\n",
			report.Memory.UsedPercent, formatBytes(report.Memory.AvailableBytes), formatBytes(report.Memory.TotalBytes))
	} else {
		fmt.Fprintln(w, "  RAM: no disponible")
	}
	if report.Memory.SwapAvailable {
		fmt.Fprintf(w, "  Memoria virtual: %.1f%% usada | %s de %s\n",
			report.Memory.SwapUsedPercent, formatBytes(report.Memory.SwapUsedBytes), formatBytes(report.Memory.SwapTotalBytes))
	} else {
		fmt.Fprintln(w, "  Memoria virtual: no disponible")
	}
	if len(report.Volumes) == 0 {
		fmt.Fprintln(w, "  Volúmenes: no disponibles")
	}
	for _, volume := range report.Volumes {
		fmt.Fprintf(w, "  %s: %s libres de %s (%.1f%% ocupado)\n",
			volume.MountPoint, formatBytes(volume.FreeBytes), formatBytes(volume.TotalBytes), volume.UsedPercent)
	}
	fmt.Fprintf(w, "  Procesos: %d detectados, %d inspeccionados, %d mostrados\n",
		report.Processes.Total, report.Processes.Inspected, report.Processes.Returned)
	fmt.Fprintf(w, "  Servicios: %d inspeccionados, %d mostrados\n",
		report.Services.Inspected, report.Services.Returned)
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "HALLAZGOS")
	if len(report.Findings) == 0 {
		fmt.Fprintln(w, "  No se detectaron señales prioritarias con los datos disponibles.")
	}
	for _, finding := range report.Findings {
		fmt.Fprintf(w, "  [%s] %s — %s\n", pcCheckSeverityLabel(finding.Severity), finding.Title, finding.Evidence)
		fmt.Fprintf(w, "    Siguiente paso: %s\n", finding.Recommendation)
	}
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, report.ScopeNote)
	fmt.Fprintln(w, report.InterpretationNote)
	fmt.Fprintln(w, "Cambios aplicados: no")
}

func pcCheckStatusLabel(value string) string {
	switch value {
	case pccheck.StatusAttention:
		return "requiere revisión"
	case pccheck.StatusIncomplete:
		return "datos incompletos"
	default:
		return "sin alertas prioritarias detectadas"
	}
}

func pcCheckSeverityLabel(value string) string {
	switch value {
	case pccheck.SeverityCritical:
		return "CRÍTICO"
	case pccheck.SeverityWarning:
		return "ATENCIÓN"
	case pccheck.SeverityInfo:
		return "INFO"
	default:
		return "DESCONOCIDO"
	}
}
