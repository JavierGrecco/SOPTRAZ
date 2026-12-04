package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
)

func runSCSIVPDReport(args []string, stdout, stderr io.Writer) int {
	inputPath := ""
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
		case "--input":
			if seen["--input"] || index+1 >= len(args) || args[index+1] == "" {
				fmt.Fprintln(stderr, "uso: soptraz scsi-vpd-report --input captura-vpd83.bin [--json]")
				return 2
			}
			seen["--input"] = true
			inputPath = args[index+1]
			index++
		default:
			fmt.Fprintf(stderr, "opción no reconocida para scsi-vpd-report: %s\n", args[index])
			fmt.Fprintln(stderr, "uso: soptraz scsi-vpd-report --input captura-vpd83.bin [--json]")
			return 2
		}
	}
	if inputPath == "" {
		fmt.Fprintln(stderr, "uso: soptraz scsi-vpd-report --input captura-vpd83.bin [--json]")
		return 2
	}
	raw, err := readStorageCapture(inputPath)
	if err != nil {
		fmt.Fprintf(stderr, "no se pudo leer la captura VPD SCSI: %v\n", err)
		return 1
	}
	report, err := diskinventory.ParseSCSIVPD83(raw)
	clear(raw)
	if err != nil {
		fmt.Fprintf(stderr, "no se pudo analizar la captura VPD SCSI: %v\n", err)
		return 1
	}
	if jsonOutput {
		return writeJSON(stdout, report)
	}
	writeSCSIVPDReportText(stdout, report)
	return 0
}

func writeSCSIVPDReportText(w io.Writer, report diskinventory.SCSIVPD83Report) {
	fmt.Fprintln(w, "INFORME SCSI VPD 0x83 (CAPTURA OFFLINE)")
	fmt.Fprintf(w, "Descriptores: %d | bytes de página: %d\n", report.DescriptorCount, report.PageLength)
	fmt.Fprintf(w, "Unidad lógica: %d | puerto destino: %d | dispositivo destino: %d\n",
		report.LogicalUnitDesignatorCount, report.TargetPortDesignatorCount, report.TargetDeviceDesignatorCount)
	for _, descriptor := range report.Descriptors {
		fmt.Fprintf(
			w, "  #%d alcance=%s tipo=%s code-set=%s longitud=%d",
			descriptor.Index, scsiVPDAssociationText(descriptor.Association),
			strings.ToUpper(descriptor.DesignatorType), descriptor.CodeSet, descriptor.IdentifierLength,
		)
		if descriptor.ProtocolIdentifierValid && descriptor.ProtocolIdentifier != nil {
			fmt.Fprintf(w, " protocolo=%d", *descriptor.ProtocolIdentifier)
		}
		fmt.Fprintln(w, "")
		fmt.Fprintln(w, "     Valor del identificador: oculto")
	}
	fmt.Fprintf(w, "Identificadores redactados: %t\n", report.IdentifierValuesRedacted)
	fmt.Fprintf(w, "Identidad física verificada: %s\n", scsiYesNo(report.PhysicalIdentityVerified))
	fmt.Fprintf(w, "Dispositivo abierto: %s | herramienta invocada: %s | cambios: %s\n",
		scsiYesNo(report.DeviceOpened), scsiYesNo(report.ToolInvoked), scsiYesNo(report.MutationsApplied))
	fmt.Fprintln(w, report.ScopeNote)
}

func scsiVPDAssociationText(value string) string {
	switch value {
	case "logical_unit":
		return "unidad lógica"
	case "target_port":
		return "puerto destino"
	case "target_device":
		return "dispositivo destino"
	default:
		return "desconocido"
	}
}

func scsiYesNo(value bool) string {
	if value {
		return "sí"
	}
	return "no"
}
