package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/JavierGrecco/SOPTRAZ/internal/contracts"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/smartreport"
	"github.com/JavierGrecco/SOPTRAZ/internal/platform/darwinsmart"
)

func runStorageReport(args []string, stdout, stderr io.Writer) int {
	inputPath := ""
	deviceName := ""
	inputFormat := "smartctl-json"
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
				writeStorageReportUsage(stderr, "falta un archivo válido para --input")
				return 2
			}
			seen["--input"] = true
			inputPath = args[index+1]
			index++
		case "--format":
			if seen["--format"] || index+1 >= len(args) || args[index+1] == "" {
				writeStorageReportUsage(stderr, "falta un formato válido para --format")
				return 2
			}
			seen["--format"] = true
			inputFormat = args[index+1]
			index++
		case "--device":
			if seen["--device"] || index+1 >= len(args) || args[index+1] == "" {
				writeStorageReportUsage(stderr, "falta un disco válido para --device")
				return 2
			}
			seen["--device"] = true
			deviceName = args[index+1]
			index++
		default:
			writeStorageReportUsage(stderr, fmt.Sprintf("opción no reconocida para storage-report: %s", args[index]))
			return 2
		}
	}
	if inputPath != "" && deviceName != "" {
		writeStorageReportUsage(stderr, "--input y --device son opciones excluyentes")
		return 2
	}
	if deviceName != "" {
		if seen["--format"] {
			writeStorageReportUsage(stderr, "--format solo se utiliza con --input")
			return 2
		}
		report, err := readNativeStorageReport(
			context.Background(), deviceName, darwinsmart.ReadNVMe, darwinsmart.ReadATA,
		)
		if err != nil {
			fmt.Fprintf(stderr, "no se pudo leer la información SMART del disco seleccionado: %v\n", err)
			return 1
		}
		if jsonOutput {
			return writeJSON(stdout, report)
		}
		writeStorageReportText(stdout, report)
		return 0
	}
	if inputPath == "" {
		writeStorageReportUsage(stderr, "falta --input con una captura o --device con un disco")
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
	switch inputFormat {
	case "smartctl-json":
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
	case "nvme-health-log":
		log, err := smartreport.ParseNVMeHealthLog(raw)
		if err != nil {
			fmt.Fprintf(stderr, "no se pudo analizar el log NVMe: %v\n", err)
			return 1
		}
		if jsonOutput {
			return writeJSON(stdout, log)
		}
		writeNVMeHealthLogText(stdout, log)
		return 0
	default:
		writeStorageReportUsage(stderr, fmt.Sprintf("formato no soportado: %s", inputFormat))
		return 2
	}
}


func readNativeStorageReport(
	ctx context.Context,
	device string,
	readNVMe func(context.Context, string) (darwinsmart.NVMeCapture, error),
	readATA func(context.Context, string) (darwinsmart.Capture, error),
) (smartreport.Report, error) {
	nvmeCapture, nvmeErr := readNVMe(ctx, device)
	if nvmeErr == nil {
		return smartreport.ParseNativeNVMeHealthLog(nvmeCapture.Data[:])
	}
	if !errors.Is(nvmeErr, darwinsmart.ErrProviderUnsupported) {
		return smartreport.Report{}, nvmeErr
	}
	ataCapture, ataErr := readATA(ctx, device)
	if ataErr != nil {
		if errors.Is(ataErr, darwinsmart.ErrProviderUnsupported) {
			return smartreport.Report{}, errors.New("el disco seleccionado no expone un provider NVMe ni ATA SMART compatible")
		}
		return smartreport.Report{}, ataErr
	}
	var thresholds []byte
	if ataCapture.ThresholdsAvailable {
		thresholds = ataCapture.Thresholds[:]
	}
	return smartreport.ParseATASmartData(ataCapture.Data[:], thresholds)
}

func writeStorageReportUsage(w io.Writer, message string) {
	if message != "" {
		fmt.Fprintln(w, message)
	}
	fmt.Fprintln(w, "uso:")
	fmt.Fprintln(w, "  soptraz storage-report --input captura-smartctl.json [--format smartctl-json] [--json]")
	fmt.Fprintln(w, "  soptraz storage-report --input captura-nvme-health.bin --format nvme-health-log [--json]")
	fmt.Fprintln(w, "  soptraz storage-report --device disk0 [--json]  (macOS; disco ATA/NVMe completo seleccionado)")
}

func writeNVMeHealthLogText(w io.Writer, log smartreport.NVMeHealthLog) {
	fmt.Fprintln(w, "INFORME NVMe SMART/HEALTH (CAPTURA BINARIA)")
	fmt.Fprintf(w, "Advertencias críticas (byte sin interpretar): 0x%02x\n", log.CriticalWarning)
	fmt.Fprintf(w, "Resumen de advertencias de grupos de resistencia (byte sin interpretar): 0x%02x\n", log.EnduranceGroupCriticalWarningSummary)
	writeOptionalUint16(w, "Temperatura compuesta (valor crudo)", log.CompositeTemperatureKelvin, " K")
	fmt.Fprintf(w, "Reserva disponible: %d%%\n", log.AvailableSparePercent)
	fmt.Fprintf(w, "Umbral de reserva disponible: %d%%\n", log.AvailableSpareThresholdPercent)
	fmt.Fprintf(w, "Uso estimado de resistencia: %d%%\n", log.PercentageUsed)
	writeOptionalString(w, "Unidades de datos leídas (miles de unidades de 512 bytes, redondeadas hacia arriba)", log.DataUnitsRead)
	writeOptionalString(w, "Unidades de datos escritas (miles de unidades de 512 bytes, redondeadas hacia arriba)", log.DataUnitsWritten)
	fmt.Fprintf(w, "Comandos de lectura completados: %s\n", log.HostReadCommands)
	fmt.Fprintf(w, "Comandos de escritura completados: %s\n", log.HostWriteCommands)
	fmt.Fprintf(w, "Tiempo ocupado del controlador: %s minutos\n", log.ControllerBusyTimeMinutes)
	fmt.Fprintf(w, "Ciclos de encendido: %s\n", log.PowerCycles)
	fmt.Fprintf(w, "Horas encendido: %s\n", log.PowerOnHours)
	fmt.Fprintf(w, "Pérdidas inesperadas de alimentación: %s\n", log.UnexpectedPowerLosses)
	fmt.Fprintf(w, "Errores de integridad de medio/datos: %s\n", log.MediaAndDataIntegrityErrors)
	fmt.Fprintf(w, "Entradas del registro de errores: %s\n", log.ErrorInformationLogEntries)
	fmt.Fprintf(w, "Tiempo sobre umbral térmico de advertencia: %d minutos\n", log.WarningCompositeTemperatureTimeMinutes)
	fmt.Fprintf(w, "Tiempo sobre umbral térmico crítico: %d minutos\n", log.CriticalCompositeTemperatureTimeMinutes)
	for _, sensor := range log.TemperatureSensors {
		fmt.Fprintf(w, "Sensor térmico %d: %d K\n", sensor.Index, sensor.Kelvin)
	}
	fmt.Fprintf(w, "Transiciones de gestión térmica T1/T2: %d / %d\n",
		log.ThermalManagementTemp1TransitionCount, log.ThermalManagementTemp2TransitionCount)
	fmt.Fprintf(w, "Tiempo acumulado de gestión térmica T1/T2: %d / %d segundos\n",
		log.TotalThermalManagementTemp1Seconds, log.TotalThermalManagementTemp2Seconds)
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "No se infiere un estado de salud a partir de este volcado aislado.")
	fmt.Fprintln(w, "SOPTRAZ no abrió el dispositivo ni obtuvo esta captura; solo analizó el archivo indicado.")
	fmt.Fprintln(w, "No se realizaron pruebas, escrituras, self-tests ni reparaciones.")
}

func writeOptionalUint16(w io.Writer, label string, value *uint16, suffix string) {
	if value == nil {
		fmt.Fprintf(w, "%s: no informada\n", label)
		return
	}
	fmt.Fprintf(w, "%s: %d%s\n", label, *value, suffix)
}

func writeOptionalString(w io.Writer, label string, value *string) {
	if value == nil {
		fmt.Fprintf(w, "%s: no informado\n", label)
		return
	}
	fmt.Fprintf(w, "%s: %s\n", label, *value)
}

func writeStorageReportText(w io.Writer, report smartreport.Report) {
	fmt.Fprintln(w, "INFORME DE SALUD DE ALMACENAMIENTO")
	fmt.Fprintf(w, "Evaluación: %s\n", storageStatusLabel(report.Status))
	fmt.Fprintf(w, "Modelo: %s | protocolo: %s\n", valueOrUnknown(report.Device.Model), valueOrUnknown(report.Device.Protocol))
	if report.Source.Provider != "" {
		fmt.Fprintf(w, "Fuente SMART: %s\n", report.Source.Provider)
		if report.Device.Protocol == "ATA" {
			fmt.Fprintf(w, "Umbrales ATA disponibles: %t\n", report.ATAThresholdsAvailable)
		}
		if report.NVMeHealthLog != nil {
			fmt.Fprintln(w, "Alcance SMART NVMe: controlador (no namespace)")
		}
	} else {
		fmt.Fprintf(w, "Firmware: %s | smartctl: %s\n", valueOrUnknown(report.Device.Firmware), valueOrUnknown(report.Source.Version))
		if report.Source.ExitStatus != nil {
			fmt.Fprintf(w, "Código de salida smartctl: %d\n", *report.Source.ExitStatus)
		} else {
			fmt.Fprintln(w, "Código de salida smartctl: no disponible")
		}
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

	if report.NVMeHealthLog != nil {
		log := report.NVMeHealthLog
		fmt.Fprintln(w, "Contadores exactos del controlador (NVMe):")
		writeOptionalString(w, "Unidades de datos leídas (miles de unidades de 512 bytes)", log.DataUnitsRead)
		writeOptionalString(w, "Unidades de datos escritas (miles de unidades de 512 bytes)", log.DataUnitsWritten)
		fmt.Fprintf(w, "Comandos de lectura completados: %s\n", log.HostReadCommands)
		fmt.Fprintf(w, "Comandos de escritura completados: %s\n", log.HostWriteCommands)
		fmt.Fprintf(w, "Tiempo ocupado del controlador: %s minutos\n", log.ControllerBusyTimeMinutes)
		fmt.Fprintf(w, "Ciclos de encendido: %s\n", log.PowerCycles)
		fmt.Fprintf(w, "Pérdidas inesperadas de alimentación: %s\n", log.UnexpectedPowerLosses)
		fmt.Fprintf(w, "Tiempo sobre umbral térmico de advertencia/crítico: %d / %d minutos\n",
			log.WarningCompositeTemperatureTimeMinutes, log.CriticalCompositeTemperatureTimeMinutes)
		for _, sensor := range log.TemperatureSensors {
			fmt.Fprintf(w, "Sensor térmico %d: %d K\n", sensor.Index, sensor.Kelvin)
		}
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
