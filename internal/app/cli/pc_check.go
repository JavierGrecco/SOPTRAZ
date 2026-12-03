package cli

import (
	"context"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/batteryreport"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/deviceerrors"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/eventlogreport"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/fieldinventory"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/pccheck"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/processinventory"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/servicereport"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/thermalreport"
)

const deviceErrorsPCCheckTimeout = 10 * time.Second
const eventLogPCCheckTimeout = 15 * time.Second

func runPCCheck(args []string, stdout, stderr io.Writer) int {
	jsonOutput := false
	for _, argument := range args[1:] {
		if argument != "--json" || jsonOutput {
			fmt.Fprintf(stderr, "opción no válida para pc-check: %s\n", argument)
			fmt.Fprintln(stderr, "uso: soptraz pc-check [--json]")
			return 2
		}
		jsonOutput = true
	}

	var system fieldinventory.Report
	var processes processinventory.Report
	var services servicereport.Report
	var battery batteryreport.Report
	var thermal thermalreport.Report
	var pnp deviceerrors.Report
	var eventLogs eventlogreport.Report
	var wait sync.WaitGroup
	wait.Add(7)

	go func() {
		defer wait.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		system = fieldinventory.Collect(ctx, false)
	}()

	go func() {
		defer wait.Done()
		ctx, cancel := context.WithTimeout(context.Background(), processReportTimeout)
		defer cancel()
		processes = processinventory.Collect(ctx, processinventory.NewNativeSource(), processinventory.DefaultLimit)
	}()

	go func() {
		defer wait.Done()
		ctx, cancel := context.WithTimeout(context.Background(), serviceReportTimeout)
		defer cancel()
		services = servicereport.Collect(ctx, servicereport.NewNativeSource(), servicereport.DefaultLimit)
	}()

	go func() {
		defer wait.Done()
		ctx, cancel := context.WithTimeout(context.Background(), batteryReportTimeout)
		defer cancel()
		battery = batteryreport.Collect(ctx, batteryreport.NewNativeSource())
	}()

	go func() {
		defer wait.Done()
		ctx, cancel := context.WithTimeout(context.Background(), thermalReportTimeout)
		defer cancel()
		thermal = thermalreport.Collect(ctx, thermalreport.NewNativeSource())
	}()

	go func() {
		defer wait.Done()
		ctx, cancel := context.WithTimeout(context.Background(), deviceErrorsPCCheckTimeout)
		defer cancel()
		pnp = deviceerrors.Collect(ctx, deviceerrors.NewNativeSource(), deviceerrors.DefaultLimit)
	}()

	go func() {
		defer wait.Done()
		ctx, cancel := context.WithTimeout(context.Background(), eventLogPCCheckTimeout)
		defer cancel()
		eventLogs = eventlogreport.Collect(ctx, eventlogreport.NewNativeSource(), eventlogreport.DefaultWindowHours, eventlogreport.DefaultLimit)
	}()

	wait.Wait()
	report := pccheck.AssessWithEventLogs(system, processes, services, battery, thermal, pnp, eventLogs)
	if jsonOutput {
		return writeJSON(stdout, report)
	}
	writePCCheckText(stdout, report)
	return 0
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
