package cli

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/systemactivity"
)

func runSystemActivityReport(args []string, stdout, stderr io.Writer) int {
	interval := systemactivity.DefaultInterval
	jsonOutput := false
	seen := map[string]bool{}
	for index := 1; index < len(args); index++ {
		switch args[index] {
		case "--json":
			if seen["--json"] {
				fmt.Fprintln(stderr, "opción repetida: --json")
				return 2
			}
			seen["--json"] = true
			jsonOutput = true
		case "--interval":
			if seen["--interval"] || index+1 >= len(args) {
				fmt.Fprintln(stderr, "falta un valor válido para --interval")
				fmt.Fprintln(stderr, "uso: soptraz system-activity-report [--interval 1s..30s] [--json]")
				return 2
			}
			seen["--interval"] = true
			value, err := time.ParseDuration(args[index+1])
			if err != nil || value < systemactivity.MinInterval || value > systemactivity.MaxInterval || value%time.Second != 0 {
				fmt.Fprintln(stderr, "intervalo inválido: debe ser una duración entera entre 1s y 30s")
				return 2
			}
			interval = value
			index++
		default:
			fmt.Fprintf(stderr, "opción no reconocida: %s\n", args[index])
			fmt.Fprintln(stderr, "uso: soptraz system-activity-report [--interval 1s..30s] [--json]")
			return 2
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), interval+20*time.Second)
	defer cancel()
	report := systemactivity.Collect(ctx, systemactivity.NewNativeSource(), interval)
	if jsonOutput {
		if code := writeJSON(stdout, report); code != 0 {
			return code
		}
	} else {
		writeSystemActivityReportText(stdout, report)
	}
	if report.CollectionStatus == systemactivity.CollectionUnavailable {
		return 1
	}
	return 0
}

func writeSystemActivityReportText(w io.Writer, report systemactivity.Report) {
	fmt.Fprintln(w, "INFORME DE ACTIVIDAD DEL EQUIPO")
	fmt.Fprintf(w, "Estado: %s | intervalo solicitado: %.0f s | tiempo real: %.2f s\n",
		report.CollectionStatus, report.RequestedIntervalSeconds, report.ElapsedSeconds)
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "CPU")
	if report.CPU.UtilizationPercent == nil {
		fmt.Fprintln(w, "  Uso total: no disponible (se requieren dos contadores válidos)")
	} else {
		fmt.Fprintf(w, "  Uso total: %.1f%% | usuario: %s | kernel: %s | espera de E/S: %s\n",
			*report.CPU.UtilizationPercent, optionalPercent(report.CPU.UserPercent),
			optionalPercent(report.CPU.SystemPercent), optionalPercent(report.CPU.IOWaitPercent))
	}
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "MEMORIA RAM")
	if !report.Memory.Available {
		fmt.Fprintln(w, "  No disponible")
	} else {
		fmt.Fprintf(w, "  Uso actual: %s de %s (%s) | disponible: %s\n",
			formatBytes(report.Memory.UsedBytes), formatBytes(report.Memory.TotalBytes),
			optionalPercent(report.Memory.UsedPercent), formatBytes(report.Memory.AvailableBytes))
		fmt.Fprintf(w, "  Variación de memoria disponible: %s | memoria usada: %s\n",
			optionalSignedBytes(report.Memory.AvailableDeltaBytes), optionalSignedBytes(report.Memory.UsedDeltaBytes))
	}
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "MEMORIA VIRTUAL")
	if !report.Swap.Available {
		fmt.Fprintln(w, "  No disponible")
	} else {
		fmt.Fprintf(w, "  Uso actual: %s de %s (%s) | libre: %s | variación usada: %s\n",
			formatBytes(report.Swap.UsedBytes), formatBytes(report.Swap.TotalBytes),
			optionalPercent(report.Swap.UsedPercent), formatBytes(report.Swap.FreeBytes),
			optionalSignedBytes(report.Swap.UsedDeltaBytes))
	}
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "ACTIVIDAD DE ALMACENAMIENTO")
	if len(report.Disks) == 0 {
		fmt.Fprintln(w, "  Contadores: no disponibles")
	}
	for _, item := range report.Disks {
		readRate := formatRate(item.ReadBytesPerSecond)
		writeRate := formatRate(item.WriteBytesPerSecond)
		fmt.Fprintf(w, "  %s (%s): lectura %s | escritura %s | tiempo medio/op lectura %s | escritura %s\n",
			item.Name, item.CounterScope, readRate, writeRate,
			optionalMillisecondsPerOperation(item.ReadTimeMSPerOperation),
			optionalMillisecondsPerOperation(item.WriteTimeMSPerOperation))
	}
	fmt.Fprintf(w, "  Alcance: %s\n", report.DiskScopeNote)
	fmt.Fprintf(w, "  Tiempo por operación: %s\n", report.DiskTimingNote)
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "ACTIVIDAD DE RED")
	if len(report.NetworkInterfaces) == 0 {
		fmt.Fprintln(w, "  Contadores: no disponibles")
	}
	for _, item := range report.NetworkInterfaces {
		fmt.Fprintf(w, "  %s: recepción %s | envío %s | paquetes recibidos %s/s | enviados %s/s\n",
			item.Name, formatRate(item.ReceiveBytesPerSecond), formatRate(item.SendBytesPerSecond),
			optionalRate(item.ReceivePacketsPerSecond), optionalRate(item.SendPacketsPerSecond))
		if item.ReceiveErrorsDelta != nil || item.SendErrorsDelta != nil || item.ReceiveDropsDelta != nil || item.SendDropsDelta != nil {
			fmt.Fprintf(w, "    Errores Δ RX/TX: %s/%s | descartes Δ RX/TX: %s/%s\n",
				optionalCount(item.ReceiveErrorsDelta), optionalCount(item.SendErrorsDelta),
				optionalCount(item.ReceiveDropsDelta), optionalCount(item.SendDropsDelta))
		}
	}
	fmt.Fprintf(w, "  Alcance: %s\n", report.NetworkScopeNote)
	if len(report.Warnings) > 0 {
		fmt.Fprintln(w, "")
		fmt.Fprintln(w, "ADVERTENCIAS")
		for _, warning := range report.Warnings {
			fmt.Fprintf(w, "  - %s (%d): %s\n", warning.Code, warning.Count, warning.Message)
		}
	}
	fmt.Fprintln(w, "")
	fmt.Fprintf(w, "Privacidad: %s\n", report.PrivacyNotice)
	fmt.Fprintf(w, "Interpretación: %s\n", report.InterpretationNote)
	fmt.Fprintln(w, "Cambios aplicados: no")
}

func optionalMillisecondsPerOperation(value *float64) string {
	if value == nil {
		return "no disponible"
	}
	return strconv.FormatFloat(*value, 'f', 2, 64) + " ms/op"
}

func optionalPercent(value *float64) string {
	if value == nil {
		return "no disponible"
	}
	return strconv.FormatFloat(*value, 'f', 1, 64) + "%"
}

func optionalRate(value *float64) string {
	if value == nil {
		return "no disponible"
	}
	return strconv.FormatFloat(*value, 'f', 1, 64)
}

func optionalSignedBytes(value *int64) string {
	if value == nil {
		return "no disponible"
	}
	return formatSignedBytes(*value)
}

func optionalCount(value *uint64) string {
	if value == nil {
		return "no disponible"
	}
	return strconv.FormatUint(*value, 10)
}
