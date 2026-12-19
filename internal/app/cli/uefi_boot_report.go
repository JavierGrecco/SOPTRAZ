package cli

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/uefiboot"
)

const uefiBootReportTimeout = 12 * time.Second

func runUEFIBootReport(args []string, stdout, stderr io.Writer) int {
	jsonOutput := false
	for index := 1; index < len(args); index++ {
		switch args[index] {
		case "--json":
			if jsonOutput {
				fmt.Fprintln(stderr, "opción repetida: --json")
				return 2
			}
			jsonOutput = true
		case "--help", "-h":
			writeUEFIBootReportUsage(stdout)
			return 0
		default:
			fmt.Fprintf(stderr, "opción no reconocida para uefi-boot-report: %s\n", args[index])
			writeUEFIBootReportUsage(stderr)
			return 2
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), uefiBootReportTimeout)
	defer cancel()
	report := uefiboot.Collect(ctx, uefiboot.NewNativeSource())
	if jsonOutput {
		if code := writeJSON(stdout, report); code != 0 {
			return code
		}
	} else {
		writeUEFIBootReportText(stdout, report)
	}
	if report.Status == uefiboot.StatusUnavailable || report.Status == uefiboot.StatusUnsupported {
		return 1
	}
	return 0
}

func writeUEFIBootReportUsage(w io.Writer) {
	fmt.Fprintln(w, "uso: soptraz uefi-boot-report [--json]")
	fmt.Fprintln(w, "Lee BootCurrent, BootNext, BootOrder y entradas Boot#### sin cambiar NVRAM.")
}

func writeUEFIBootReportText(w io.Writer, report uefiboot.Report) {
	fmt.Fprintln(w, "SOPTRAZ FIELD RESCUE — INVENTARIO DE ARRANQUE UEFI")
	fmt.Fprintf(w, "Estado: %s | firmware: %s | opciones en orden: %d | opciones leídas: %d\n",
		report.Status, report.FirmwareType, len(report.BootOrder), len(report.Options))
	fmt.Fprintf(w, "BootCurrent: %s | BootNext: %s\n", unknownUEFIBootValue(report.BootCurrent), unknownUEFIBootValue(report.BootNext))
	if len(report.BootOrder) > 0 {
		fmt.Fprintln(w, "\nORDEN DECLARADO POR EL FIRMWARE")
		for index, number := range report.BootOrder {
			fmt.Fprintf(w, "  %02d. %s\n", index+1, number)
		}
	}
	if len(report.Options) > 0 {
		fmt.Fprintln(w, "\nENTRADAS DE ARRANQUE")
		for _, option := range report.Options {
			active := "inactiva"
			if option.Active {
				active = "activa"
			}
			fmt.Fprintf(w, "  %s | %s | %s | %s\n", option.Number, active, option.LoaderFamily, option.Description)
			for _, node := range option.DevicePath {
				switch node.Kind {
				case "hard_drive":
					fmt.Fprintf(w, "     Partición declarada: n.º %d | inicio LBA %d | tamaño LBA %d | firma %s (%s)\n",
						node.PartitionNumber, node.PartitionStartLBA, node.PartitionSizeLBA,
						unknownUEFIBootValue(node.PartitionSignatureSHA256), unknownUEFIBootValue(node.PartitionSignatureType))
				case "file_path":
					fmt.Fprintf(w, "     Ruta EFI: %s\n", node.Path)
				}
			}
			if option.OptionalDataPresent {
				fmt.Fprintln(w, "     Datos opcionales presentes: sí (contenido no leído ni exportado)")
			}
		}
	}
	if len(report.Findings) > 0 {
		fmt.Fprintln(w, "\nCOBERTURA Y ADVERTENCIAS")
		for _, finding := range report.Findings {
			fmt.Fprintf(w, "  - %s\n", finding.Message)
		}
	}
	fmt.Fprintln(w, "\n"+report.ScopeNote)
	fmt.Fprintln(w, report.PrivacyNotice)
	fmt.Fprintf(w, "Cambios NVRAM: %t | escrituras de firmware habilitadas: %t\n", report.MutationsApplied, report.FirmwareWritesEnabled)
}

func unknownUEFIBootValue(value string) string {
	if value == "" {
		return "desconocido / no disponible"
	}
	return value
}
