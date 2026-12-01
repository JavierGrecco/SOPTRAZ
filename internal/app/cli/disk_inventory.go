package cli

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
)

const diskInventoryTimeout = 8 * time.Second

func runDiskInventory(args []string, stdout, stderr io.Writer) int {
	return runDiskInventoryWithSource(args, stdout, stderr, diskinventory.NewNativeSource())
}

func runDiskInventoryWithSource(args []string, stdout, stderr io.Writer, source diskinventory.Source) int {
	sourcePath := ""
	destinationPath := ""
	jsonOutput := false
	seen := map[string]bool{}
	for index := 1; index < len(args); index++ {
		switch args[index] {
		case "--source", "--destination":
			option := args[index]
			if seen[option] || index+1 >= len(args) || strings.TrimSpace(args[index+1]) == "" {
				fmt.Fprintf(stderr, "falta un valor válido para %s\n", option)
				fmt.Fprintln(stderr, "uso: soptraz disk-inventory --source /dev/disco --destination /ruta/destino [--json]")
				return 2
			}
			seen[option] = true
			if option == "--source" {
				sourcePath = args[index+1]
			} else {
				destinationPath = args[index+1]
			}
			index++
		case "--json":
			if seen["--json"] {
				fmt.Fprintln(stderr, "opción repetida: --json")
				return 2
			}
			seen["--json"] = true
			jsonOutput = true
		default:
			fmt.Fprintf(stderr, "opción no reconocida: %s\n", args[index])
			fmt.Fprintln(stderr, "uso: soptraz disk-inventory --source /dev/disco --destination /ruta/destino [--json]")
			return 2
		}
	}
	if sourcePath == "" || destinationPath == "" {
		fmt.Fprintln(stderr, "debes indicar --source y --destination explícitamente")
		fmt.Fprintln(stderr, "uso: soptraz disk-inventory --source /dev/disco --destination /ruta/destino [--json]")
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), diskInventoryTimeout)
	defer cancel()
	report := diskinventory.Collect(ctx, source, sourcePath, destinationPath)
	if jsonOutput {
		if code := writeJSON(stdout, report); code != 0 {
			return code
		}
	} else {
		writeDiskInventoryText(stdout, report)
	}
	if report.Assessment == diskinventory.AssessmentBlocked {
		return 1
	}
	return 0
}

func writeDiskInventoryText(w io.Writer, report diskinventory.Report) {
	fmt.Fprintln(w, "INVENTARIO FÍSICO PARA PRESERVACIÓN")
	if report.Assessment == diskinventory.AssessmentBlocked {
		fmt.Fprintln(w, "Evaluación: BLOQUEADO")
	} else {
		fmt.Fprintln(w, "Evaluación: REQUIERE REVISIÓN")
	}
	fmt.Fprintf(w, "Recolección: %s\n", report.CollectionStatus)
	fmt.Fprintf(w, "Disco de origen: %s (%s) | capacidad: %d bytes\n",
		valueOrUnknown(report.Source.Name), valueOrUnknown(report.Source.MajorMinor), report.Source.CapacityBytes)
	fmt.Fprintf(w, "Sistema de archivos destino: %s (%s)\n",
		valueOrUnknown(report.Destination.Filesystem), valueOrUnknown(report.Destination.MajorMinor))
	fmt.Fprintf(w, "Independencia física confirmada: %s\n", diskInventoryYesNoUnknown(report.MediaIndependenceConfirmed, report.NativeIdentityVerified))
	fmt.Fprintf(w, "Origen montado en namespace actual: %s\n", diskInventoryYesNoUnknown(report.SourceMounted, report.SourceUseCheckComplete))
	fmt.Fprintf(w, "Uso activo observado: %s\n", diskInventoryYesNoUnknown(report.SourceBusy, report.SourceUseCheckComplete))
	fmt.Fprintf(w, "Identidad nativa: %s\n", diskInventoryYesNoUnknown(report.NativeIdentityVerified, report.TopologyComplete))
	fmt.Fprintln(w, "Ejecución GNU ddrescue: deshabilitada")
	if len(report.Source.PhysicalMedia) > 0 {
		fmt.Fprintln(w, "Medios físicos del origen:")
		for _, device := range report.Source.PhysicalMedia {
			fmt.Fprintf(w, "  - %s | ID %s | %d bytes\n", device.Name, device.StableID, device.CapacityBytes)
		}
	}
	if len(report.Destination.PhysicalMedia) > 0 {
		fmt.Fprintln(w, "Medios físicos del destino:")
		for _, device := range report.Destination.PhysicalMedia {
			fmt.Fprintf(w, "  - %s | ID %s | %d bytes\n", device.Name, device.StableID, device.CapacityBytes)
		}
	}
	if len(report.Findings) > 0 {
		fmt.Fprintln(w, "Hallazgos:")
		for _, finding := range report.Findings {
			fmt.Fprintf(w, "  [%s] %s: %s\n", strings.ToUpper(finding.Severity), finding.Code, finding.Message)
		}
	}
	fmt.Fprintln(w, report.ScopeNote)
	fmt.Fprintln(w, "Cambios aplicados: no | Herramientas invocadas: no")
}

func diskInventoryYesNoUnknown(value, known bool) string {
	if !known {
		return "desconocido"
	}
	if value {
		return "sí"
	}
	return "no"
}
