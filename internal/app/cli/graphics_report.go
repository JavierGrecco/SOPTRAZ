package cli

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/graphics"
)

const graphicsReportTimeout = 8 * time.Second

func runGraphicsReport(args []string, stdout, stderr io.Writer) int {
	return runGraphicsReportWithSource(args, stdout, stderr, graphics.NewNativeSource())
}

func runGraphicsReportWithSource(args []string, stdout, stderr io.Writer, source graphics.Source) int {
	jsonOutput := false
	for _, argument := range args[1:] {
		if argument != "--json" {
			fmt.Fprintf(stderr, "opción no reconocida para graphics-report: %s\n", argument)
			fmt.Fprintln(stderr, "uso: soptraz graphics-report [--json]")
			return 2
		}
		if jsonOutput {
			fmt.Fprintln(stderr, "opción repetida: --json")
			return 2
		}
		jsonOutput = true
	}
	ctx, cancel := context.WithTimeout(context.Background(), graphicsReportTimeout)
	defer cancel()
	report := graphics.Collect(ctx, source)
	if jsonOutput {
		return writeJSON(stdout, report)
	}
	writeGraphicsReportText(stdout, report)
	return 0
}

func writeGraphicsReportText(w io.Writer, report graphics.Report) {
	fmt.Fprintln(w, "INVENTARIO GRÁFICO / GPU")
	fmt.Fprintf(w, "Estado de recolección: %s\n", graphicsCollectionLabel(report.CollectionStatus))
	fmt.Fprintf(w, "Adaptadores observados: %d\n", report.AdapterCount)
	fmt.Fprintf(w, "Aceleración gráfica: %s\n", report.AccelerationStatus)
	for index, adapter := range report.Adapters {
		fmt.Fprintf(w, "\nADAPTADOR %02d\n", index+1)
		fmt.Fprintf(w, "  Nombre: %s\n", adapter.Name)
		fmt.Fprintf(w, "  Fabricante: %s\n", valueOrUnknown(adapter.Vendor))
		fmt.Fprintf(w, "  PCI: %s / %s\n", valueOrUnknown(adapter.VendorID), valueOrUnknown(adapter.DeviceID))
		fmt.Fprintf(w, "  Controlador/proveedor: %s\n", valueOrUnknown(adapter.DriverName))
		fmt.Fprintf(w, "  Versión: %s\n", valueOrUnknown(adapter.DriverVersion))
		if adapter.UnifiedMemory == nil {
			fmt.Fprintln(w, "  Memoria unificada: desconocida")
		} else if *adapter.UnifiedMemory {
			fmt.Fprintln(w, "  Memoria unificada: sí")
		} else {
			fmt.Fprintln(w, "  Memoria unificada: no")
		}
		if len(adapter.APIs) == 0 {
			fmt.Fprintln(w, "  APIs gráficas: no consultadas por esta fuente")
		} else {
			fmt.Fprintf(w, "  APIs gráficas expuestas: %v\n", adapter.APIs)
		}
	}
	if len(report.Warnings) > 0 {
		fmt.Fprintln(w, "\nADVERTENCIAS")
		for _, warning := range report.Warnings {
			fmt.Fprintf(w, "  %s (%d): %s\n", warning.Code, warning.Count, warning.Message)
		}
	}
	fmt.Fprintln(w, "\n"+report.ScopeNote)
	fmt.Fprintln(w, report.InterpretationNote)
	fmt.Fprintln(w, "Cambios aplicados: no")
}

func graphicsCollectionLabel(value string) string {
	switch value {
	case graphics.CollectionAvailable:
		return "disponible"
	case graphics.CollectionPartial:
		return "parcial"
	case graphics.CollectionUnsupported:
		return "no soportado"
	case graphics.CollectionPermissionDenied:
		return "permisos insuficientes"
	case graphics.CollectionTimedOut:
		return "tiempo agotado"
	case graphics.CollectionCancelled:
		return "cancelado"
	default:
		return "no disponible"
	}
}
