package cli

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/processinventory"
)

const processReportTimeout = 10 * time.Second

func runProcessReport(args []string, stdout, stderr io.Writer) int {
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
		case "--limit":
			if seen[argument] || index+1 >= len(args) {
				fmt.Fprintln(stderr, "falta un valor válido para --limit")
				fmt.Fprintln(stderr, "uso: soptraz process-report [--limit 1..100] [--json]")
				return 2
			}
			seen[argument] = true
			value, err := strconv.Atoi(args[index+1])
			if err != nil || value < processinventory.MinLimit || value > processinventory.MaxLimit {
				fmt.Fprintf(stderr, "límite inválido: debe estar entre %d y %d procesos\n",
					processinventory.MinLimit, processinventory.MaxLimit)
				return 2
			}
			limit = value
			index++
		default:
			fmt.Fprintf(stderr, "opción no reconocida: %s\n", argument)
			fmt.Fprintln(stderr, "uso: soptraz process-report [--limit 1..100] [--json]")
			return 2
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), processReportTimeout)
	defer cancel()
	report := processinventory.Collect(ctx, processinventory.NewNativeSource(), limit)
	if jsonOutput {
		if code := writeJSON(stdout, report); code != 0 {
			return code
		}
	} else {
		writeProcessReportText(stdout, report)
	}
	if report.CollectionStatus == processinventory.CollectionUnavailable {
		return 1
	}
	return 0
}

func writeProcessReportText(w io.Writer, report processinventory.Report) {
	fmt.Fprintln(w, "INFORME DE PROCESOS")
	fmt.Fprintf(w, "Estado de recolección: %s\n", collectionStatusLabel(report.CollectionStatus))
	fmt.Fprintf(w, "Fecha de captura (UTC): %s\n", report.GeneratedAt.Format(time.RFC3339))
	fmt.Fprintf(w, "Procesos detectados: %d | inspeccionados: %d | mostrados: %d de %d\n",
		report.TotalProcesses, report.InspectedCount, report.ReturnedCount, report.Limit)
	if report.Truncated {
		fmt.Fprintln(w, "Alcance: resultado limitado; no se muestran todos los procesos.")
	}
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "PID    RAM RES.      MEM VIRTUAL  HILOS  CPU USUARIO/SISTEMA (ACUMULADO)   ESTADO                 NOMBRE")
	for _, item := range report.Processes {
		rss := "no disponible"
		if item.RSSBytes != nil {
			rss = formatBytes(*item.RSSBytes)
		}
		virtual := "no disponible"
		if item.VirtualBytes != nil {
			virtual = formatBytes(*item.VirtualBytes)
		}
		threads := "?"
		if item.ThreadCount != nil {
			threads = fmt.Sprintf("%d", *item.ThreadCount)
		}
		cpu := "no disponible"
		if item.CPUUserSeconds != nil && item.CPUSystemSeconds != nil {
			cpu = fmt.Sprintf("%.1f s / %.1f s", *item.CPUUserSeconds, *item.CPUSystemSeconds)
		}
		fmt.Fprintf(w, "%-6d %-13s %-13s %-6s %-31s %-22s %s\n",
			item.PID, rss, virtual, threads, cpu, item.State, item.Name)
	}
	if len(report.Warnings) > 0 {
		fmt.Fprintln(w, "")
		fmt.Fprintln(w, "ADVERTENCIAS")
		for _, warning := range report.Warnings {
			fmt.Fprintf(w, "  - %s (%d): %s\n", warning.Code, warning.Count, warning.Message)
		}
	}
	fmt.Fprintln(w, "")
	fmt.Fprintf(w, "Privacidad: %s\n", report.PrivacyNotice)
	fmt.Fprintf(w, "Alcance: %s\n", report.ScopeNote)
	fmt.Fprintln(w, "Cambios aplicados: no")
}
