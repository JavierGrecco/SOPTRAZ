package cli

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/cleanup"
)

const cleanupReportTimeout = 8 * time.Second

func runCleanupReport(args []string, stdout, stderr io.Writer) int {
	return runCleanupReportWithSource(args, stdout, stderr, cleanup.NewNativeSource())
}

func runCleanupReportWithSource(args []string, stdout, stderr io.Writer, source cleanup.Source) int {
	jsonOutput := false
	for _, argument := range args[1:] {
		if argument != "--json" || jsonOutput {
			fmt.Fprintf(stderr, "opción no válida para cleanup-report: %s\n", argument)
			fmt.Fprintln(stderr, "uso: soptraz cleanup-report [--json]")
			return 2
		}
		jsonOutput = true
	}

	ctx, cancel := context.WithTimeout(context.Background(), cleanupReportTimeout)
	defer cancel()
	report := cleanup.Collect(ctx, source, time.Now().UTC())
	if jsonOutput {
		return writeJSON(stdout, report)
	}
	writeCleanupReportText(stdout, report)
	return 0
}

func writeCleanupReportText(w io.Writer, report cleanup.Report) {
	fmt.Fprintln(w, "INFORME DE INSPECCIÓN DE LIMPIEZA (SOLO LECTURA)")
	fmt.Fprintf(w, "Plataforma: %s | estado: %s\n", valueOrUnknown(report.Platform), report.Status)
	fmt.Fprintf(w, "Carpetas inspeccionadas: %d | entradas: %d | excluidas: %d\n",
		report.RootsInspected, report.InspectedEntries, report.ExcludedEntries)
	fmt.Fprintf(w, "Candidatos: %d | tamaño medido: %d bytes | resultado truncado: %t\n",
		report.CandidateCount, report.PotentialBytes, report.Truncated)
	if len(report.Candidates) > 0 {
		fmt.Fprintln(w, "")
		fmt.Fprintln(w, "CANDIDATOS OBSERVADOS")
		for _, item := range report.Candidates {
			fmt.Fprintf(w, "  %s | %d bytes | antigüedad: %.1f días | %s\n",
				item.Category, item.SizeBytes, float64(item.AgeSeconds)/86400, item.RelativePath)
		}
	}
	if len(report.Warnings) > 0 {
		fmt.Fprintln(w, "")
		fmt.Fprintln(w, "COBERTURA Y ADVERTENCIAS")
		for _, warning := range report.Warnings {
			fmt.Fprintf(w, "  %s\n", warning.Message)
		}
	}
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, report.ScopeNote)
	fmt.Fprintln(w, report.PrivacyNote)
	fmt.Fprintln(w, "Contenido de archivos leído: no | cambios aplicados: no | ejecución habilitada: no")
}
