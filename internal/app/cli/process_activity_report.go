package cli

import (
	"context"
	"fmt"
	"io"
	"runtime"
	"strconv"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/processactivity"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/processinventory"
)

func runProcessActivityReport(args []string, stdout, stderr io.Writer) int {
	interval := processactivity.DefaultInterval
	limit := processinventory.DefaultLimit
	jsonOutput := false
	seen := map[string]bool{}
	for index := 1; index < len(args); index++ {
		argument := args[index]
		switch argument {
		case "--json":
			if seen[argument] {
				fmt.Fprintln(stderr, "opción repetida: --json")
				return 2
			}
			seen[argument] = true
			jsonOutput = true
		case "--interval":
			if seen[argument] || index+1 >= len(args) {
				fmt.Fprintln(stderr, "falta un valor válido para --interval")
				fmt.Fprintln(stderr, "uso: soptraz process-activity-report [--interval 1s..30s] [--limit 1..100] [--json]")
				return 2
			}
			seen[argument] = true
			value, err := time.ParseDuration(args[index+1])
			if err != nil || value < processactivity.MinInterval || value > processactivity.MaxInterval || value%time.Second != 0 {
				fmt.Fprintln(stderr, "intervalo inválido: debe ser una duración entera entre 1s y 30s")
				return 2
			}
			interval = value
			index++
		case "--limit":
			if seen[argument] || index+1 >= len(args) {
				fmt.Fprintln(stderr, "falta un valor válido para --limit")
				fmt.Fprintln(stderr, "uso: soptraz process-activity-report [--interval 1s..30s] [--limit 1..100] [--json]")
				return 2
			}
			seen[argument] = true
			value, err := strconv.Atoi(args[index+1])
			if err != nil || value < processinventory.MinLimit || value > processinventory.MaxLimit {
				fmt.Fprintf(stderr, "límite inválido: debe estar entre %d y %d procesos\n", processinventory.MinLimit, processinventory.MaxLimit)
				return 2
			}
			limit = value
			index++
		default:
			fmt.Fprintf(stderr, "opción no reconocida: %s\n", argument)
			fmt.Fprintln(stderr, "uso: soptraz process-activity-report [--interval 1s..30s] [--limit 1..100] [--json]")
			return 2
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), interval+20*time.Second)
	defer cancel()
	report := processactivity.Collect(ctx, processinventory.NewNativeSource(), interval, runtime.NumCPU(), limit)
	if jsonOutput {
		if code := writeJSON(stdout, report); code != 0 {
			return code
		}
	} else {
		writeProcessActivityReportText(stdout, report)
	}
	if report.CollectionStatus == processactivity.CollectionUnavailable {
		return 1
	}
	return 0
}

func writeProcessActivityReportText(w io.Writer, report processactivity.Report) {
	fmt.Fprintln(w, "INFORME DE ACTIVIDAD DE PROCESOS")
	fmt.Fprintf(w, "Estado de recolección: %s\n", report.CollectionStatus)
	fmt.Fprintf(w, "Intervalo: %ds solicitados | %.2f s reales | CPU lógicas: %d\n",
		int(report.RequestedIntervalSeconds), report.ElapsedSeconds, report.LogicalCPUCount)
	fmt.Fprintf(w, "Procesos: primera muestra %d | segunda muestra %d | filas %d de %d\n",
		report.FirstProcessCount, report.SecondProcessCount, report.ReturnedCount, report.Limit)
	fmt.Fprintf(w, "Iniciados: %d | finalizados: %d | PID reutilizados: %d\n",
		report.StartedProcessCount, report.FinishedProcessCount, report.PIDReuseCount)
	if report.Truncated {
		fmt.Fprintln(w, "Alcance: resultado limitado o captura parcial; no se muestran todos los procesos.")
	}
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "PID    CPU % TOTAL   RAM ACTUAL    CAMBIO RAM   LECTURA/s      ESCRITURA/s    FUENTE E/S   INTERVALO                 NOMBRE")
	for _, item := range report.Processes {
		cpu, memory, delta := "no disponible", "no disponible", "no disponible"
		if item.CPUPercentTotalCapacity != nil {
			cpu = fmt.Sprintf("%.1f%%", *item.CPUPercentTotalCapacity)
		}
		if item.RSSBytes != nil {
			memory = formatBytes(*item.RSSBytes)
		}
		if item.RSSDeltaBytes != nil {
			delta = formatSignedBytes(*item.RSSDeltaBytes)
		}
		readRate, writeRate, ioScope := activityIORates(item)
		fmt.Fprintf(w, "%-6d %-13s %-13s %-12s %-14s %-14s %-12s %-25s %s\n",
			item.PID, cpu, memory, delta, readRate, writeRate, ioScope, activityStateLabel(item.IntervalState), item.Name)
	}
	writeGPUActivityReportText(w, report.GPUActivity)
	if len(report.Warnings) > 0 {
		fmt.Fprintln(w, "")
		fmt.Fprintln(w, "ADVERTENCIAS")
		for _, item := range report.Warnings {
			fmt.Fprintf(w, "  - %s (%d): %s\n", item.Code, item.Count, item.Message)
		}
	}
	fmt.Fprintln(w, "")
	fmt.Fprintf(w, "Privacidad: %s\n", report.PrivacyNotice)
	fmt.Fprintf(w, "Alcance: %s\n", report.ScopeNote)
	fmt.Fprintln(w, "Cambios aplicados: no")
}

func activityStateLabel(state string) string {
	switch state {
	case processactivity.StateObserved:
		return "observado en ambas"
	case processactivity.StateStarted:
		return "iniciado en intervalo"
	case processactivity.StateFinished:
		return "finalizado en intervalo"
	default:
		return "desconocido"
	}
}

func formatSignedBytes(value int64) string {
	if value >= 0 {
		return "+" + formatBytes(uint64(value))
	}
	magnitude := uint64(-(value + 1)) + 1
	return "-" + formatBytes(magnitude)
}

func activityIORates(item processactivity.ProcessActivity) (string, string, string) {
	if item.DiskIOReadBytesPerSecond != nil || item.DiskIOWriteBytesPerSecond != nil {
		return formatRate(item.DiskIOReadBytesPerSecond), formatRate(item.DiskIOWriteBytesPerSecond), "disco"
	}
	if item.ProcessIOReadBytesPerSecond != nil || item.ProcessIOWriteBytesPerSecond != nil {
		return formatRate(item.ProcessIOReadBytesPerSecond), formatRate(item.ProcessIOWriteBytesPerSecond), "proceso"
	}
	return "no disponible", "no disponible", "no disponible"
}

func formatRate(value *float64) string {
	if value == nil {
		return "no disponible"
	}
	return formatBytes(uint64(*value)) + "/s"
}

func writeGPUActivityReportText(w io.Writer, report *processactivity.GPUActivityReport) {
	if report == nil {
		return
	}
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "ACTIVIDAD GPU POR PROCESO")
	switch report.Source {
	case "windows_pdh_gpu_engine":
		fmt.Fprintf(w, "Fuente: Windows PDH GPU Engine | estado: %s | instancias: %d/%d | procesos inspeccionados: %d/%d\n",
			report.CollectionStatus, report.ReturnedInstances, report.EnumeratedInstances,
			report.PreviousInspectedProcesses, report.CurrentInspectedProcesses)
	case "linux_drm_fdinfo":
		fmt.Fprintf(w, "Fuente: Linux DRM fdinfo | estado: %s | clientes comparables: %d | procesos inspeccionados: %d/%d | fdinfo: %d/%d\n",
			report.CollectionStatus, report.MatchedClients, report.PreviousInspectedProcesses,
			report.CurrentInspectedProcesses, report.PreviousInspectedFDs, report.CurrentInspectedFDs)
	default:
		fmt.Fprintf(w, "Fuente: %s | estado: %s | procesos inspeccionados: %d/%d\n",
			report.Source, report.CollectionStatus,
			report.PreviousInspectedProcesses, report.CurrentInspectedProcesses)
	}
	if len(report.Activities) == 0 {
		fmt.Fprintln(w, "No hay métricas de motores GPU comparables; no significa 0 %.")
	}
	countLabel := "clientes"
	if report.Source == "windows_pdh_gpu_engine" {
		countLabel = "instancias"
	}
	for _, item := range report.Activities {
		device := item.PCIAddress
		if device == "" {
			device = item.AdapterID
		}
		if device == "" {
			device = "adaptador no disponible"
		}
		busyTime := "no disponible"
		if item.BusyTimeAvailable {
			busyTime = fmt.Sprintf("%.1f ms", float64(item.BusyNanosecondsDelta)/1e6)
		}
		fmt.Fprintf(w, "PID %-6d %-24s %-25s %-10s %-12s %6.1f%% | ocupado: %-14s (%d %s)\n",
			item.PID, item.Name, device, item.Driver, item.Engine,
			item.UtilizationPercent, busyTime, item.ClientCount, countLabel)
	}
	for _, warning := range report.Warnings {
		fmt.Fprintf(w, "  - GPU %s (%d): %s\n", warning.Code, warning.Count, warning.Message)
	}
	fmt.Fprintf(w, "Alcance GPU: %s\n", report.ScopeNote)
}
