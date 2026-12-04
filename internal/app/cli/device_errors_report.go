package cli

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/deviceerrors"
)

const deviceErrorsReportTimeout = 12 * time.Second

func runDeviceErrorsReport(args []string, stdout, stderr io.Writer) int {
	return runDeviceErrorsReportWithSource(args, stdout, stderr, deviceerrors.NewNativeSource())
}

func runDeviceErrorsReportWithSource(args []string, stdout, stderr io.Writer, source deviceerrors.Source) int {
	limit := deviceerrors.DefaultLimit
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
		case "--limit":
			if seen["--limit"] || index+1 >= len(args) {
				fmt.Fprintf(stderr, "uso: soptraz device-errors-report [--limit %d..%d] [--json]\n", deviceerrors.MinLimit, deviceerrors.MaxLimit)
				return 2
			}
			seen["--limit"] = true
			value, err := strconv.Atoi(args[index+1])
			if err != nil || value < deviceerrors.MinLimit || value > deviceerrors.MaxLimit {
				fmt.Fprintf(stderr, "el límite debe estar entre %d y %d dispositivos\n", deviceerrors.MinLimit, deviceerrors.MaxLimit)
				return 2
			}
			limit = value
			index++
		default:
			fmt.Fprintf(stderr, "opción no reconocida: %s\n", args[index])
			fmt.Fprintf(stderr, "uso: soptraz device-errors-report [--limit %d..%d] [--json]\n", deviceerrors.MinLimit, deviceerrors.MaxLimit)
			return 2
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), deviceErrorsReportTimeout)
	defer cancel()
	report := deviceerrors.Collect(ctx, source, limit)
	if jsonOutput {
		return writeJSON(stdout, report)
	}
	writeDeviceErrorsReportText(stdout, report)
	return 0
}

func writeDeviceErrorsReportText(w io.Writer, report deviceerrors.Report) {
	fmt.Fprintln(w, "INFORME DE ERRORES DE DISPOSITIVOS")
	fmt.Fprintf(w, "Estado de recolección: %s\n", deviceErrorCollectionLabel(report.CollectionStatus))
	fmt.Fprintf(w, "Fuente: %s\n", valueOrUnknown(report.Source))
	fmt.Fprintf(w, "Fecha de captura (UTC): %s\n", report.GeneratedAt.Format(time.RFC3339))
	fmt.Fprintf(w, "Dispositivos inspeccionados: %d | incidencias devueltas: %d de %d\n",
		report.InspectedCount, report.ReturnedCount, report.Limit)
	if report.Truncated {
		fmt.Fprintln(w, "Alcance: captura o lista limitada; puede haber más dispositivos.")
	}
	if len(report.Issues) == 0 {
		fmt.Fprintln(w, "\nNo se recibieron códigos de problema de dispositivos en el alcance consultado.")
	}
	for _, issue := range report.Issues {
		fmt.Fprintf(w, "\n%s\n", issue.Name)
		if issue.Class != "" {
			fmt.Fprintf(w, "  Clase: %s\n", issue.Class)
		}
		fmt.Fprintf(w, "  Código: %d (%s)\n", issue.ProblemCode, issue.ProblemName)
		fmt.Fprintf(w, "  Interpretación: %s\n", issue.Explanation)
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

func deviceErrorCollectionLabel(status string) string {
	switch status {
	case deviceerrors.CollectionOK:
		return "completa"
	case deviceerrors.CollectionPartial:
		return "parcial"
	case deviceerrors.CollectionUnsupported:
		return "no soportada en este sistema"
	case deviceerrors.CollectionPermissionDenied:
		return "permisos insuficientes"
	case deviceerrors.CollectionTimedOut:
		return "tiempo agotado"
	default:
		return "no disponible"
	}
}
