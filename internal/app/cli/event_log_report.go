package cli

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/eventlogreport"
)

const eventLogReportTimeout = 15 * time.Second

func runEventLogReport(args []string, stdout, stderr io.Writer) int {
	return runEventLogReportWithSource(args, stdout, stderr, eventlogreport.NewNativeSource())
}

func runEventLogReportWithSource(args []string, stdout, stderr io.Writer, source eventlogreport.Source) int {
	hours, limit := eventlogreport.DefaultWindowHours, eventlogreport.DefaultLimit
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
		case "--hours", "--limit":
			option := args[index]
			if seen[option] || index+1 >= len(args) {
				fmt.Fprintf(stderr, "falta un valor válido para %s\n", option)
				fmt.Fprintln(stderr, "uso: soptraz event-log-report [--hours 1..168] [--limit 1..500] [--json]")
				return 2
			}
			seen[option] = true
			value, err := strconv.Atoi(args[index+1])
			if err != nil {
				fmt.Fprintf(stderr, "valor inválido para %s\n", option)
				return 2
			}
			if option == "--hours" {
				if value < eventlogreport.MinWindowHours || value > eventlogreport.MaxWindowHours {
					fmt.Fprintf(stderr, "--hours debe estar entre %d y %d\n", eventlogreport.MinWindowHours, eventlogreport.MaxWindowHours)
					return 2
				}
				hours = value
			} else {
				if value < eventlogreport.MinLimit || value > eventlogreport.MaxLimit {
					fmt.Fprintf(stderr, "--limit debe estar entre %d y %d\n", eventlogreport.MinLimit, eventlogreport.MaxLimit)
					return 2
				}
				limit = value
			}
			index++
		default:
			fmt.Fprintf(stderr, "opción no reconocida: %s\n", args[index])
			fmt.Fprintln(stderr, "uso: soptraz event-log-report [--hours 1..168] [--limit 1..500] [--json]")
			return 2
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), eventLogReportTimeout)
	defer cancel()
	report := eventlogreport.Collect(ctx, source, hours, limit)
	if jsonOutput {
		return writeJSON(stdout, report)
	}
	writeEventLogReportText(stdout, report)
	return 0
}

func writeEventLogReportText(w io.Writer, report eventlogreport.Report) {
	fmt.Fprintln(w, "INFORME DE EVENTOS DEL SISTEMA")
	fmt.Fprintf(w, "Estado de recolección: %s\n", eventLogStatusLabel(report.CollectionStatus))
	fmt.Fprintf(w, "Ventana: últimas %d horas | inspeccionados: %d | devueltos: %d de %d\n",
		report.WindowHours, report.InspectedCount, report.ReturnedCount, report.Limit)
	if report.Truncated {
		fmt.Fprintln(w, "Alcance: resultado limitado; puede haber más eventos en el período.")
	}
	for _, channel := range report.Channels {
		fmt.Fprintf(w, "Canal %s: %s (%d registros)\n",
			channel.Name, eventLogStatusLabel(channel.CollectionStatus), channel.InspectedCount)
	}
	if len(report.Events) == 0 {
		fmt.Fprintln(w, "\nNo se encontraron eventos dentro de los filtros y el período consultado.")
	}
	writeWindowsBootSequenceText(w, report.BootSequence)
	for _, item := range report.Events {
		timestamp := "hora no disponible"
		if item.TimeCreated != nil {
			timestamp = item.TimeCreated.Format(time.RFC3339)
		}
		if item.EventID != 0 {
			fmt.Fprintf(w, "\n%s | %s | ID %d | %s\n", timestamp, item.Channel, item.EventID, item.Severity)
		} else if item.NativeCategory != "" {
			fmt.Fprintf(w, "\n%s | %s | %s / %s | %s\n", timestamp, item.Channel, item.Provider, item.NativeCategory, item.Severity)
		} else {
			fmt.Fprintf(w, "\n%s | %s | %s | %s\n", timestamp, item.Channel, item.Provider, item.Severity)
		}
		fmt.Fprintf(w, "  Proveedor: %s\n  Tipo: %s\n  %s\n  Siguiente paso: %s\n",
			item.Provider, item.Category, item.Summary, item.Recommendation)
	}
	if len(report.Warnings) > 0 {
		fmt.Fprintln(w, "\nADVERTENCIAS")
		for _, warning := range report.Warnings {
			fmt.Fprintf(w, "  %s (%d): %s\n", warning.Code, warning.Count, warning.Message)
		}
	}
	fmt.Fprintln(w, "\n"+report.ScopeNote)
	fmt.Fprintln(w, report.PrivacyNotice)
	fmt.Fprintln(w, "Cambios aplicados: no")
}

func writeWindowsBootSequenceText(w io.Writer, sequence *eventlogreport.WindowsBootSequenceSummary) {
	if sequence == nil {
		return
	}
	fmt.Fprintln(w, "\nSECUENCIA DE INICIO WINDOWS")
	fmt.Fprintf(w, "  Estado: %s\n", sequence.Status)
	fmt.Fprintf(w, "  Marcadores: inicios=%d | apagados normales=%d | solicitudes planificadas=%d | reinicios inesperados=%d | BugCheck=%d\n",
		sequence.BootStartMarkers, sequence.NormalShutdownMarkers, sequence.PlannedShutdownRequests,
		sequence.UnexpectedShutdownMarkers, sequence.BugcheckMarkers)
	fmt.Fprintf(w, "  %s\n", sequence.Summary)
	for _, marker := range sequence.RestartMarkers {
		fmt.Fprintf(w, "  %s | %s / ID %d | señales cercanas: %d\n",
			marker.TimeCreated.Format(time.RFC3339), marker.Provider, marker.EventID, marker.RelatedSignalCount)
		for _, signal := range marker.RelatedSignals {
			fmt.Fprintf(w, "    ±30 min: %s / ID %d (%s) — %s\n",
				signal.Provider, signal.EventID, signal.Category, signal.TimeCreated.Format(time.RFC3339))
		}
		if marker.RelatedSignalsTruncated {
			fmt.Fprintln(w, "    Lista de señales cercanas limitada.")
		}
	}
	fmt.Fprintf(w, "  Alcance: %s\n", sequence.InterpretationNote)
}

func eventLogStatusLabel(status string) string {
	switch status {
	case eventlogreport.CollectionOK:
		return "completa"
	case eventlogreport.CollectionPartial:
		return "parcial"
	case eventlogreport.CollectionUnsupported:
		return "no soportada en este sistema"
	case eventlogreport.CollectionPermissionDenied:
		return "permisos insuficientes"
	case eventlogreport.CollectionTimedOut:
		return "tiempo agotado"
	default:
		return "no disponible"
	}
}
