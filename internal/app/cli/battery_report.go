package cli

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/batteryreport"
)

const batteryReportTimeout = 5 * time.Second

func runBatteryReport(args []string, stdout, stderr io.Writer) int {
	return runBatteryReportWithSource(args, stdout, stderr, batteryreport.NewNativeSource())
}

func runBatteryReportWithSource(args []string, stdout, stderr io.Writer, source batteryreport.Source) int {
	jsonOutput := false
	for _, argument := range args[1:] {
		if argument != "--json" {
			fmt.Fprintf(stderr, "opción no reconocida para battery-report: %s\n", argument)
			fmt.Fprintln(stderr, "uso: soptraz battery-report [--json]")
			return 2
		}
		if jsonOutput {
			fmt.Fprintln(stderr, "opción repetida: --json")
			return 2
		}
		jsonOutput = true
	}
	ctx, cancel := context.WithTimeout(context.Background(), batteryReportTimeout)
	defer cancel()
	report := batteryreport.Collect(ctx, source)
	if jsonOutput {
		return writeJSON(stdout, report)
	}
	writeBatteryReportText(stdout, report)
	return 0
}

func writeBatteryReportText(w io.Writer, report batteryreport.Report) {
	fmt.Fprintln(w, "INFORME DE BATERÍA Y ALIMENTACIÓN")
	fmt.Fprintf(w, "Estado de recolección: %s\n", batteryCollectionLabel(report.CollectionStatus))
	fmt.Fprintf(w, "Fuente de alimentación: %s\n", batteryPowerSourceLabel(report.PowerSource))
	fmt.Fprintf(w, "Batería detectada: %s\n", batteryPresenceLabel(report.BatteryPresent))
	fmt.Fprintf(w, "Baterías observadas: %d\n", report.BatteryCount)
	for _, battery := range report.Batteries {
		fmt.Fprintf(w, "  %s: %s", battery.Name, batteryStateLabel(battery.State))
		if battery.ChargePercent != nil {
			fmt.Fprintf(w, " | carga %.1f%%", *battery.ChargePercent)
		} else {
			fmt.Fprint(w, " | carga desconocida")
		}
		if battery.IsCharging != nil {
			if *battery.IsCharging {
				fmt.Fprint(w, " | cargando")
			} else {
				fmt.Fprint(w, " | no indica carga activa")
			}
		}
		fmt.Fprintln(w)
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

func batteryCollectionLabel(value string) string {
	switch value {
	case batteryreport.CollectionAvailable:
		return "disponible"
	case batteryreport.CollectionPartial:
		return "parcial"
	case batteryreport.CollectionUnsupported:
		return "no soportado"
	case batteryreport.CollectionPermissionDenied:
		return "permisos insuficientes"
	case batteryreport.CollectionTimedOut:
		return "tiempo agotado"
	default:
		return "no disponible"
	}
}

func batteryPowerSourceLabel(value string) string {
	switch value {
	case batteryreport.PowerSourceAC:
		return "corriente alterna"
	case batteryreport.PowerSourceBattery:
		return "batería"
	case batteryreport.PowerSourceUPS:
		return "UPS"
	default:
		return "desconocida"
	}
}

func batteryPresenceLabel(value *bool) string {
	if value == nil {
		return "desconocido"
	}
	if *value {
		return "sí"
	}
	return "no"
}

func batteryStateLabel(value string) string {
	switch value {
	case batteryreport.StateCharging:
		return "cargando"
	case batteryreport.StateDischarging:
		return "descargando"
	case batteryreport.StateFull:
		return "carga completa"
	case batteryreport.StateNotCharging:
		return "sin carga activa"
	default:
		return "desconocido"
	}
}
