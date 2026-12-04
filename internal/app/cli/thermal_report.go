package cli

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/thermalreport"
)

const thermalReportTimeout = 5 * time.Second

func runThermalReport(args []string, stdout, stderr io.Writer) int {
	return runThermalReportWithSource(args, stdout, stderr, thermalreport.NewNativeSource())
}

func runThermalReportWithSource(args []string, stdout, stderr io.Writer, source thermalreport.Source) int {
	jsonOutput := false
	for _, argument := range args[1:] {
		if argument != "--json" {
			fmt.Fprintf(stderr, "opción no reconocida para thermal-report: %s\n", argument)
			fmt.Fprintln(stderr, "uso: soptraz thermal-report [--json]")
			return 2
		}
		if jsonOutput {
			fmt.Fprintln(stderr, "opción repetida: --json")
			return 2
		}
		jsonOutput = true
	}
	ctx, cancel := context.WithTimeout(context.Background(), thermalReportTimeout)
	defer cancel()
	report := thermalreport.Collect(ctx, source)
	if jsonOutput {
		return writeJSON(stdout, report)
	}
	writeThermalReportText(stdout, report)
	return 0
}

func writeThermalReportText(w io.Writer, report thermalreport.Report) {
	fmt.Fprintln(w, "INFORME TÉRMICO")
	fmt.Fprintf(w, "Estado de recolección: %s\n", thermalCollectionLabel(report.CollectionStatus))
	fmt.Fprintf(w, "Estado térmico del sistema: %s\n", thermalStateLabel(report.SystemThermalState))
	fmt.Fprintf(w, "Sensores observados: %d\n", report.SensorCount)
	for _, sensor := range report.Sensors {
		fmt.Fprintf(w, "  %s: %.1f °C\n", sensor.Name, sensor.TemperatureC)
	}
	if len(report.Warnings) > 0 {
		fmt.Fprintln(w, "ADVERTENCIAS")
		for _, warning := range report.Warnings {
			fmt.Fprintf(w, "  %s (%d): %s\n", warning.Code, warning.Count, warning.Message)
		}
	}
	fmt.Fprintln(w, report.ScopeNote)
	fmt.Fprintln(w, report.InterpretationNote)
	fmt.Fprintln(w, "Cambios aplicados: no")
}

func thermalCollectionLabel(value string) string {
	switch value {
	case thermalreport.CollectionAvailable:
		return "disponible"
	case thermalreport.CollectionPartial:
		return "parcial"
	case thermalreport.CollectionUnsupported:
		return "no soportado"
	case thermalreport.CollectionPermissionDenied:
		return "permisos insuficientes"
	case thermalreport.CollectionTimedOut:
		return "tiempo agotado"
	default:
		return "no disponible"
	}
}

func thermalStateLabel(value string) string {
	switch value {
	case thermalreport.StateNominal:
		return "normal"
	case thermalreport.StateFair:
		return "ligeramente elevado"
	case thermalreport.StateSerious:
		return "elevado"
	case thermalreport.StateCritical:
		return "crítico"
	default:
		return "desconocido"
	}
}
