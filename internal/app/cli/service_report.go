package cli

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/servicereport"
)

const serviceReportTimeout = 12 * time.Second

func runServiceReport(args []string, stdout, stderr io.Writer) int {
	return runServiceReportWithSource(args, stdout, stderr, servicereport.NewNativeSource())
}

func runServiceReportWithSource(
	args []string,
	stdout, stderr io.Writer,
	source servicereport.Source,
) int {
	limit := servicereport.DefaultLimit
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
				fmt.Fprintf(stderr, "uso: soptraz service-report [--limit %d..%d] [--json]\n",
					servicereport.MinLimit, servicereport.MaxLimit)
				return 2
			}
			seen[argument] = true
			value, err := strconv.Atoi(args[index+1])
			if err != nil || value < servicereport.MinLimit || value > servicereport.MaxLimit {
				fmt.Fprintf(stderr, "límite inválido: debe estar entre %d y %d servicios\n",
					servicereport.MinLimit, servicereport.MaxLimit)
				return 2
			}
			limit = value
			index++
		default:
			fmt.Fprintf(stderr, "opción no reconocida: %s\n", argument)
			fmt.Fprintf(stderr, "uso: soptraz service-report [--limit %d..%d] [--json]\n",
				servicereport.MinLimit, servicereport.MaxLimit)
			return 2
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), serviceReportTimeout)
	defer cancel()

	report := servicereport.Collect(ctx, source, limit)
	if jsonOutput {
		return writeJSON(stdout, report)
	}
	writeServiceReportText(stdout, report)
	return 0
}

func writeServiceReportText(w io.Writer, report servicereport.Report) {
	fmt.Fprintln(w, "INFORME DE SERVICIOS")
	fmt.Fprintf(w, "Estado de recolección: %s\n", serviceCollectionStatusLabel(report.CollectionStatus))
	fmt.Fprintf(w, "Fuente: %s\n", valueOrUnknown(report.Source))
	fmt.Fprintf(w, "Fecha de captura (UTC): %s\n", report.GeneratedAt.Format(time.RFC3339))
	fmt.Fprintf(w, "Servicios inspeccionados: %d | mostrados: %d de %d\n",
		report.InspectedCount, report.ReturnedCount, report.Limit)
	if report.Truncated {
		fmt.Fprintln(w, "Alcance: resultado limitado; no se muestran todos los servicios.")
	}

	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "ESTADO     TIPO                  PID      NOMBRE / DESCRIPCIÓN")
	for _, item := range report.Services {
		pid := "—"
		if item.ProcessID != nil {
			pid = strconv.FormatUint(uint64(*item.ProcessID), 10)
		}
		displayName := item.DisplayName
		if displayName == "" {
			displayName = "—"
		}
		fmt.Fprintf(w, "%-10s %-21s %-8s %s", serviceInventoryStateText(item.State), item.ServiceType, pid, item.Name)
		if displayName != "—" {
			fmt.Fprintf(w, " — %s", displayName)
		}
		fmt.Fprintln(w)
		if item.NativeState != "" {
			fmt.Fprintf(w, "           Estado nativo: %s\n", item.NativeState)
		}
	}

	if len(report.Warnings) > 0 {
		fmt.Fprintln(w, "")
		fmt.Fprintln(w, "ADVERTENCIAS")
		for _, warning := range report.Warnings {
			fmt.Fprintf(w, "  %s (%d): %s\n", warning.Code, warning.Count, warning.Message)
		}
	}
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, report.ScopeNote)
	fmt.Fprintln(w, report.PrivacyNotice)
}

func serviceCollectionStatusLabel(status string) string {
	switch status {
	case servicereport.CollectionOK:
		return "completa"
	case servicereport.CollectionPartial:
		return "parcial"
	case servicereport.CollectionUnsupported:
		return "no soportada en este sistema"
	case servicereport.CollectionPermissionDenied:
		return "permisos insuficientes"
	case servicereport.CollectionTimedOut:
		return "tiempo agotado"
	default:
		return "no disponible"
	}
}

func serviceInventoryStateText(state string) string {
	switch state {
	case "running":
		return "en ejecución"
	case "active":
		return "activo"
	case "stopped":
		return "detenido"
	case "paused":
		return "pausado"
	case "start_pending":
		return "iniciando"
	case "stop_pending":
		return "deteniendo"
	case "continue_pending":
		return "reanudar"
	case "pause_pending":
		return "pausando"
	case "failed":
		return "fallido"
	default:
		return "desconocido"
	}
}
