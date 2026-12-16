package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/deviceerrors"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/eventlogreport"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/pccheck"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/smartreport"
	"github.com/JavierGrecco/SOPTRAZ/internal/platform/darwinsmart"
	pccheckusecase "github.com/JavierGrecco/SOPTRAZ/internal/usecases/pccheck"
)

func runPCCheck(args []string, stdout, stderr io.Writer) int {
	return runPCCheckWithContext(context.Background(), args, stdout, stderr)
}

// runPCCheckWithContext keeps command parsing and presentation in the CLI while
// allowing callers with a lifecycle (for example, a desktop view) to cancel
// the shared diagnostic use case.
func runPCCheckWithContext(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	jsonOutput := false
	storageInput := ""
	storageDevice := ""
	seen := map[string]bool{}
	for index := 1; index < len(args); index++ {
		switch args[index] {
		case "--json":
			if seen["--json"] {
				fmt.Fprintln(stderr, "opción repetida: --json")
				writePCCheckUsage(stderr)
				return 2
			}
			seen["--json"] = true
			jsonOutput = true
		case "--storage-input", "--storage-device":
			option := args[index]
			if seen[option] || index+1 >= len(args) || args[index+1] == "" || strings.HasPrefix(args[index+1], "--") {
				fmt.Fprintf(stderr, "falta un valor válido para %s\n", option)
				writePCCheckUsage(stderr)
				return 2
			}
			seen[option] = true
			if option == "--storage-input" {
				storageInput = args[index+1]
			} else {
				storageDevice = args[index+1]
			}
			index++
		default:
			fmt.Fprintf(stderr, "opción no válida para pc-check: %s\n", args[index])
			writePCCheckUsage(stderr)
			return 2
		}
	}
	if storageInput != "" && storageDevice != "" {
		fmt.Fprintln(stderr, "--storage-input y --storage-device son opciones excluyentes")
		writePCCheckUsage(stderr)
		return 2
	}

	if ctx == nil {
		ctx = context.Background()
	}
	report := pccheckusecase.New().Collect(ctx)
	if storageInput != "" {
		raw, err := readStorageCapture(storageInput)
		if err != nil {
			fmt.Fprintf(stderr, "no se pudo leer la captura SMART: %v\n", err)
			return 1
		}
		storage, err := smartreport.Parse(raw)
		if err != nil {
			fmt.Fprintf(stderr, "no se pudo analizar la captura SMART: %v\n", err)
			return 1
		}
		report = pccheck.WithStorageReport(report, storage)
	}
	if storageDevice != "" {
		storage, err := readNativeStorageReport(ctx, storageDevice, darwinsmart.ReadNVMe, darwinsmart.ReadATA)
		if err != nil {
			fmt.Fprintf(stderr, "no se pudo leer la información SMART del disco seleccionado: %v\n", err)
			return 1
		}
		report = pccheck.WithStorageReport(report, storage)
	}
	if jsonOutput {
		return writeJSON(stdout, report)
	}
	writePCCheckText(stdout, report)
	return 0
}

func writePCCheckUsage(w io.Writer) {
	fmt.Fprintln(w, "uso:")
	fmt.Fprintln(w, "  soptraz pc-check [--json] [--storage-input captura-smartctl.json]")
	fmt.Fprintln(w, "  soptraz pc-check [--json] [--storage-device diskN]  (macOS; disco completo elegido por el técnico)")
}

func writePCCheckText(w io.Writer, report pccheck.Report) {
	fmt.Fprintln(w, "DIAGNÓSTICO INICIAL DEL PC")
	fmt.Fprintf(w, "Estado: %s\n", pcCheckStatusLabel(report.Status))
	fmt.Fprintln(w, report.Summary)
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "EQUIPO")
	fmt.Fprintf(w, "  Sistema: %s %s (%s)\n", valueOrUnknown(report.Host.Platform), report.Host.PlatformVersion, valueOrUnknown(report.Host.Architecture))
	fmt.Fprintf(w, "  CPU: %s\n", valueOrUnknown(report.Host.CPUModel))
	fmt.Fprintf(w, "  Recolección: sistema=%s | procesos=%s | servicios=%s | batería=%s\n",
		valueOrUnknown(report.Collections.System), valueOrUnknown(report.Collections.Processes),
		valueOrUnknown(report.Collections.Services), batteryCollectionLabel(report.Collections.Battery))
	fmt.Fprintf(w, "  Recolección térmica: %s\n", thermalCollectionLabel(report.Collections.Thermal))
	fmt.Fprintf(w, "  Recolección PnP: %s\n", deviceErrorsCollectionLabel(report.Collections.DeviceErrors))
	fmt.Fprintf(w, "  Recolección gráfica / GPU: %s\n", graphicsCollectionLabel(report.Collections.Graphics))
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "RECURSOS")
	if report.Memory.Available {
		fmt.Fprintf(w, "  RAM: %.1f%% ocupada | %s disponibles de %s\n",
			report.Memory.UsedPercent, formatBytes(report.Memory.AvailableBytes), formatBytes(report.Memory.TotalBytes))
	} else {
		fmt.Fprintln(w, "  RAM: no disponible")
	}
	if report.Memory.SwapAvailable {
		fmt.Fprintf(w, "  Memoria virtual: %.1f%% usada | %s de %s\n",
			report.Memory.SwapUsedPercent, formatBytes(report.Memory.SwapUsedBytes), formatBytes(report.Memory.SwapTotalBytes))
	} else {
		fmt.Fprintln(w, "  Memoria virtual: no disponible")
	}
	if len(report.Volumes) == 0 {
		fmt.Fprintln(w, "  Volúmenes: no disponibles")
	}
	for _, volume := range report.Volumes {
		fmt.Fprintf(w, "  %s: %s libres de %s (%.1f%% ocupado)\n",
			volume.MountPoint, formatBytes(volume.FreeBytes), formatBytes(volume.TotalBytes), volume.UsedPercent)
	}
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "BATERÍA Y ALIMENTACIÓN")
	if report.Battery == nil {
		fmt.Fprintln(w, "  Captura de batería: no incluida")
	} else {
		fmt.Fprintf(w, "  Fuente: %s | batería detectada: %s\n",
			batteryPowerSourceLabel(report.Battery.PowerSource), batteryPresenceLabel(report.Battery.BatteryPresent))
		for _, item := range report.Battery.Batteries {
			fmt.Fprintf(w, "  %s: %s", item.Name, batteryStateLabel(item.State))
			if item.ChargePercent != nil {
				fmt.Fprintf(w, " | carga %.1f%%", *item.ChargePercent)
			} else {
				fmt.Fprint(w, " | carga desconocida")
			}
			fmt.Fprintln(w)
		}
	}
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "TEMPERATURA Y ESTADO TÉRMICO")
	if report.Thermal == nil {
		fmt.Fprintln(w, "  Captura térmica: no incluida")
	} else {
		fmt.Fprintf(w, "  Estado del sistema: %s\n", thermalStateLabel(report.Thermal.SystemThermalState))
		for _, sensor := range report.Thermal.Sensors {
			fmt.Fprintf(w, "  %s: %.1f °C\n", sensor.Name, sensor.TemperatureC)
		}
	}
	fmt.Fprintf(w, "  Procesos: %d detectados, %d inspeccionados, %d mostrados\n",
		report.Processes.Total, report.Processes.Inspected, report.Processes.Returned)
	fmt.Fprintf(w, "  Servicios: %d inspeccionados, %d mostrados\n",
		report.Services.Inspected, report.Services.Returned)
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "DISPOSITIVOS PNP")
	if report.DeviceErrors == nil {
		fmt.Fprintln(w, "  Captura PnP: no incluida")
	} else {
		fmt.Fprintf(w, "  %d dispositivos inspeccionados; %d con códigos de problema", report.DeviceErrors.Inspected, report.DeviceErrors.Returned)
		if report.DeviceErrors.Truncated {
			fmt.Fprint(w, " (lista resumida)")
		}
		fmt.Fprintln(w)
		for _, issue := range report.DeviceErrors.Issues {
			fmt.Fprintf(w, "  %s [%s]: %s (código %d)\n",
				issue.Name, valueOrUnknown(issue.Class), issue.ProblemName, issue.ProblemCode)
		}
		if report.DeviceErrors.Returned == 0 && report.Collections.DeviceErrors == deviceerrors.CollectionOK {
			fmt.Fprintln(w, "  No se recibieron códigos de problema para los dispositivos visibles consultados.")
		}
	}
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "GRÁFICOS / GPU")
	if report.Graphics == nil {
		fmt.Fprintln(w, "  Inventario gráfico: no incluido")
	} else {
		fmt.Fprintf(w, "  Recolección: %s | adaptadores: %d | aceleración: %s\n",
			graphicsCollectionLabel(report.Graphics.CollectionStatus),
			report.Graphics.AdapterCount,
			valueOrUnknown(report.Graphics.AccelerationStatus))
		for index, adapter := range report.Graphics.Adapters {
			fmt.Fprintf(w, "  %02d. %s\n", index+1, adapter.Name)
			if adapter.Vendor != "" {
				fmt.Fprintf(w, "      Fabricante: %s\n", adapter.Vendor)
			}
			fmt.Fprintf(w, "      Proveedor/controlador: %s | versión: %s\n",
				valueOrUnknown(adapter.DriverName), valueOrUnknown(adapter.DriverVersion))
			if len(adapter.APIs) > 0 {
				fmt.Fprintf(w, "      API informada: %s\n", strings.Join(adapter.APIs, ", "))
			} else {
				fmt.Fprintln(w, "      API gráfica: no consultada por esta fuente")
			}
			if adapter.UnifiedMemory == nil {
				fmt.Fprintln(w, "      Memoria unificada: desconocida")
			} else if *adapter.UnifiedMemory {
				fmt.Fprintln(w, "      Memoria unificada: sí")
			} else {
				fmt.Fprintln(w, "      Memoria unificada: no")
			}
			if adapter.ProblemCode != nil && *adapter.ProblemCode != 0 {
				fmt.Fprintf(w, "      Código de problema PnP: %d\n", *adapter.ProblemCode)
			}
		}
		for _, warning := range report.Graphics.Warnings {
			fmt.Fprintf(w, "  Advertencia %s (%d): %s\n", warning.Code, warning.Count, warning.Message)
		}
		fmt.Fprintln(w, "  Aceleración activa, utilización global, VRAM global y temperatura GPU no se deducen del inventario.")
	}
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "ALMACENAMIENTO / SMART")
	if report.Storage == nil {
		fmt.Fprintln(w, "  Captura SMART: no incluida; no se sondearon ni abrieron discos automáticamente.")
		fmt.Fprintln(w, "  Para agregar evidencia, indicá --storage-input con una captura smartctl existente o --storage-device con un disco completo seleccionado en macOS.")
	} else {
		fmt.Fprintf(w, "  Evaluación SMART: %s | protocolo: %s\n",
			storageStatusLabel(report.Storage.Status), valueOrUnknown(report.Storage.Device.Protocol))
		if report.Storage.Device.Model != "" {
			fmt.Fprintf(w, "  Modelo informado: %s\n", report.Storage.Device.Model)
		}
		if report.Storage.Source.Provider != "" {
			fmt.Fprintf(w, "  Fuente: %s\n", report.Storage.Source.Provider)
		}
		if report.Storage.NVMeController != nil {
			fmt.Fprintln(w, "  Alcance: controlador NVMe; no se atribuye a un namespace o medio físico individual.")
		}
		fmt.Fprintf(w, "  Datos de salud específicos disponibles: %t\n", report.Storage.HealthDataAvailable)
		if report.Storage.PreservationPlan.Priority != "" {
			fmt.Fprintf(w, "  Plan recomendado: %s — %s\n", report.Storage.PreservationPlan.Priority, report.Storage.PreservationPlan.Title)
		}
		fmt.Fprintf(w, "  Ejecución del plan: %t\n", report.Storage.PreservationPlan.ExecutionEnabled)
	}
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "EVENTOS DEL SISTEMA")
	if report.EventLogs == nil {
		fmt.Fprintln(w, "  Captura de eventos: no incluida")
	} else {
		fmt.Fprintf(w, "  Recolección: %s | ventana: %d h | inspeccionados: %d | devueltos: %d\n",
			eventLogCollectionLabel(report.Collections.EventLogs), report.EventLogs.WindowHours,
			report.EventLogs.InspectedCount, report.EventLogs.ReturnedCount)
		for _, item := range report.EventLogs.Recent {
			fmt.Fprintf(w, "  [%s] %s / ID %d — %s\n", item.Channel, item.Provider, item.EventID, item.Summary)
		}
		writeWindowsBootSequenceText(w, report.EventLogs.BootSequence)
	}
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "HALLAZGOS")
	if len(report.Findings) == 0 {
		fmt.Fprintln(w, "  No se detectaron señales prioritarias con los datos disponibles.")
	}
	for _, finding := range report.Findings {
		fmt.Fprintf(w, "  [%s] %s — %s\n", pcCheckSeverityLabel(finding.Severity), finding.Title, finding.Evidence)
		fmt.Fprintf(w, "    Siguiente paso: %s\n", finding.Recommendation)
	}
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, report.ScopeNote)
	fmt.Fprintln(w, report.InterpretationNote)
	fmt.Fprintln(w, "Cambios aplicados: no")
}

func pcCheckStatusLabel(value string) string {
	switch value {
	case pccheck.StatusAttention:
		return "requiere revisión"
	case pccheck.StatusIncomplete:
		return "datos incompletos"
	default:
		return "sin alertas prioritarias detectadas"
	}
}

func eventLogCollectionLabel(value string) string {
	switch value {
	case eventlogreport.CollectionOK:
		return "completa"
	case eventlogreport.CollectionPartial:
		return "parcial"
	case eventlogreport.CollectionUnsupported:
		return "no soportada en este sistema"
	case eventlogreport.CollectionPermissionDenied:
		return "permisos insuficientes"
	case eventlogreport.CollectionTimedOut:
		return "tiempo agotado"
	default:
		return "no disponible"
	}
}

func deviceErrorsCollectionLabel(value string) string {
	switch value {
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

func pcCheckSeverityLabel(value string) string {
	switch value {
	case pccheck.SeverityCritical:
		return "CRÍTICO"
	case pccheck.SeverityWarning:
		return "ATENCIÓN"
	case pccheck.SeverityInfo:
		return "INFO"
	default:
		return "DESCONOCIDO"
	}
}
