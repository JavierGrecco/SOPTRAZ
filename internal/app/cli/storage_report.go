package cli

import (
	"fmt"
	"io"
	"os"

	"github.com/JavierGrecco/SOPTRAZ/internal/contracts"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/smartreport"
)

func runStorageReport(args []string, stdout, stderr io.Writer) int {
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
				fmt.Fprintln(stderr, "falta un archivo válido para --input")
				fmt.Fprintln(stderr, "uso: soptraz storage-report --input captura-smartctl.json [--json]")
				return 2
			}
			seen["--input"] = true
			inputPath = args[index+1]
			index++
		default:
			fmt.Fprintf(stderr, "opción no reconocida para storage-report: %s\n", args[index])
			fmt.Fprintln(stderr, "uso: soptraz storage-report --input captura-smartctl.json [--json]")
			return 2
		}
	}
	if inputPath == "" {
		fmt.Fprintln(stderr, "falta --input con una captura JSON de smartctl")
		fmt.Fprintln(stderr, "uso: soptraz storage-report --input captura-smartctl.json [--json]")
		return 2
	}

	raw, err := readStorageCapture(inputPath)
	if err != nil {
		fmt.Fprintf(stderr, "no se pudo leer la captura SMART: %v\n", err)
		return 1
	}
	if len(raw) > contracts.MaxDocumentBytes {
		fmt.Fprintf(stderr, "la captura SMART supera el límite de %d bytes\n", contracts.MaxDocumentBytes)
		return 1
	}
	report, err := smartreport.Parse(raw)
	if err != nil {
		fmt.Fprintf(stderr, "no se pudo analizar la captura SMART: %v\n", err)
		return 1
	}
	if jsonOutput {
		return writeJSON(stdout, report)
	}
	writeStorageReportText(stdout, report)
	return 0
}

func writeStorageReportText(w io.Writer, report smartreport.Report) {
	fmt.Fprintln(w, "INFORME DE SALUD DE ALMACENAMIENTO")
	fmt.Fprintf(w, "Evaluación: %s\n", storageStatusLabel(report.Status))
	fmt.Fprintf(w, "Modelo: %s | protocolo: %s\n", valueOrUnknown(report.Device.Model), valueOrUnknown(report.Device.Protocol))
	fmt.Fprintf(w, "Firmware: %s | smartctl: %s\n", valueOrUnknown(report.Device.Firmware), valueOrUnknown(report.Source.Version))
	if report.Source.ExitStatus != nil {
		fmt.Fprintf(w, "Código de salida smartctl: %d\n", *report.Source.ExitStatus)
	} else {
		fmt.Fprintln(w, "Código de salida smartctl: no disponible")
	}
	if report.SMARTAvailable != nil {
		fmt.Fprintf(w, "SMART disponible: %t\n", *report.SMARTAvailable)
	} else {
		fmt.Fprintln(w, "SMART disponible: desconocido")
	}
	if report.SMARTEnabled != nil {
		fmt.Fprintf(w, "SMART habilitado: %t\n", *report.SMARTEnabled)
	}
	if report.SMARTPassed != nil {
		fmt.Fprintf(w, "Prueba general SMART: %t\n", *report.SMARTPassed)
	} else {
		fmt.Fprintln(w, "Prueba general SMART: no informada")
	}
	if report.NVMe != nil {
		fmt.Fprintln(w, "")
		fmt.Fprintln(w, "MÉTRICAS NVMe")
		writeOptionalInt(w, "Temperatura", report.NVMe.TemperatureCelsius, " °C")
		writeOptionalInt(w, "Reserva disponible", report.NVMe.AvailableSpare, "%")
		writeOptionalInt(w, "Umbral de reserva", report.NVMe.SpareThreshold, "%")
		writeOptionalInt(w, "Uso estimado de resistencia", report.NVMe.PercentageUsed, "%")
		writeOptionalUint(w, "Errores de medio", report.NVMe.MediaErrors)
		writeOptionalUint(w, "Entradas en registro de errores", report.NVMe.ErrorLogEntries)
		writeOptionalUint(w, "Horas encendido", report.NVMe.PowerOnHours)
		writeOptionalUint(w, "Apagados no seguros", report.NVMe.UnsafeShutdowns)
	}
	if len(report.ATAAttributeAlerts) > 0 {
		fmt.Fprintln(w, "")
		fmt.Fprintln(w, "ATRIBUTOS ATA CON ADVERTENCIAS")
		for _, item := range report.ATAAttributeAlerts {
			fmt.Fprintf(w, "  ID %d %s: %s (estado %s)\n", item.ID, valueOrUnknown(item.Name), attributeValue(item.Current), item.Condition)
		}
		if report.AttributesTruncated {
			fmt.Fprintln(w, "  La lista fue limitada para mantener acotado el informe.")
		}
	}
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "HALLAZGOS")
	if len(report.Findings) == 0 {
		fmt.Fprintln(w, "  No se detectaron alertas en los campos disponibles.")
	}
	for _, finding := range report.Findings {
		fmt.Fprintf(w, "  [%s] %s — %s\n", finding.Severity, finding.Title, finding.Description)
	}
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "PLAN DE PRESERVACIÓN")
	fmt.Fprintf(w, "Prioridad: %s — %s\n", report.PreservationPlan.Priority, report.PreservationPlan.Title)
	fmt.Fprintf(w, "Motivo: %s\n", report.PreservationPlan.Reason)
	fmt.Fprintf(w, "Detenerse antes de reparar: %t | mantener origen de solo lectura: %t\n",
		report.PreservationPlan.StopBeforeRepair, report.PreservationPlan.KeepSourceReadOnly)
	fmt.Fprintf(w, "Imagen de disco recomendada: %t | mapfile obligatorio: %t\n",
		report.PreservationPlan.RecommendDiskImage, report.PreservationPlan.MapfileRequired)
	for index, action := range report.PreservationPlan.Actions {
		fmt.Fprintf(w, "  %d. %s\n", index+1, action)
	}
	if len(report.PreservationPlan.Avoid) > 0 {
		fmt.Fprintln(w, "EVITAR")
		for _, item := range report.PreservationPlan.Avoid {
			fmt.Fprintf(w, "  - %s\n", item)
		}
	}
	fmt.Fprintln(w, "Ejecución automática del plan: deshabilitada")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, report.ScopeNote)
	fmt.Fprintln(w, report.PrivacyNote)
	fmt.Fprintln(w, "Cambios aplicados: no")
}

func storageStatusLabel(status string) string {
	switch status {
	case smartreport.StatusHealthy:
		return "sin alertas en los campos disponibles (no garantiza ausencia de fallos)"
	case smartreport.StatusAttention:
		return "requiere revisión"
	case smartreport.StatusCritical:
		return "alerta crítica comunicada por el dispositivo"
	case smartreport.StatusUnavailable:
		return "no accesible"
	case smartreport.StatusUnsupported:
		return "SMART no soportado o no disponible"
	default:
		return "desconocida / información insuficiente"
	}
}

func writeOptionalInt(w io.Writer, label string, value *int, suffix string) {
	if value == nil {
		fmt.Fprintf(w, "%s: desconocido\n", label)
		return
	}
	fmt.Fprintf(w, "%s: %d%s\n", label, *value, suffix)
}

func writeOptionalUint(w io.Writer, label string, value *uint64) {
	if value == nil {
		fmt.Fprintf(w, "%s: desconocido\n", label)
		return
	}
	fmt.Fprintf(w, "%s: %d\n", label, *value)
}

func attributeValue(value *int) string {
	if value == nil {
		return "no disponible"
	}
	return fmt.Sprintf("%d", *value)
}

func readStorageCapture(path string) ([]byte, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if before.Mode()&os.ModeSymlink != 0 || !before.Mode().IsRegular() {
		return nil, fmt.Errorf("la captura debe ser un archivo regular, no un enlace ni archivo especial")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !opened.Mode().IsRegular() || !os.SameFile(before, opened) {
		return nil, fmt.Errorf("la identidad del archivo cambió durante la apertura")
	}
	raw, err := io.ReadAll(io.LimitReader(file, contracts.MaxDocumentBytes+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > contracts.MaxDocumentBytes {
		return nil, fmt.Errorf("la captura supera el límite de %d bytes", contracts.MaxDocumentBytes)
	}
	after, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !os.SameFile(opened, after) || opened.Size() != after.Size() || !opened.ModTime().Equal(after.ModTime()) {
		return nil, fmt.Errorf("la captura cambió durante la lectura")
	}
	return raw, nil
}
