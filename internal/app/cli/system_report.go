package cli

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/fieldinventory"
)

const systemReportTimeout = 15 * time.Second

func runSystemReport(args []string, stdout, stderr io.Writer) int {
	jsonOutput := false
	includeNetworkAddresses := false
	for _, argument := range args[1:] {
		switch argument {
		case "--json":
			jsonOutput = true
		case "--include-network-addresses":
			includeNetworkAddresses = true
		default:
			fmt.Fprintf(stderr, "argumento no reconocido para system-report: %s\n", argument)
			fmt.Fprintln(stderr, "uso: soptraz system-report [--json] [--include-network-addresses]")
			return 2
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), systemReportTimeout)
	defer cancel()
	report := fieldinventory.Collect(ctx, includeNetworkAddresses)
	if jsonOutput {
		return writeJSON(stdout, report)
	}
	writeSystemReportText(stdout, report)
	return 0
}

func writeSystemReportText(w io.Writer, report fieldinventory.Report) {
	fmt.Fprintln(w, "INFORME TÉCNICO DEL EQUIPO")
	fmt.Fprintf(w, "Estado de recolección: %s\n", collectionStatusLabel(report.CollectionStatus))
	fmt.Fprintf(w, "Fecha de captura local: %s\n", report.GeneratedAt.Format(time.RFC3339))
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "SISTEMA")
	fmt.Fprintf(w, "  Sistema operativo: %s\n", operatingSystemLabel(report.Host.OS))
	fmt.Fprintf(w, "  Distribución/plataforma: %s\n", platformLabel(report.Host.Platform, report.Host.PlatformVersion))
	fmt.Fprintf(w, "  Kernel: %s\n", valueOrUnknown(report.Host.KernelVersion))
	fmt.Fprintf(w, "  Arquitectura: %s\n", valueOrUnknown(report.Host.Architecture))
	fmt.Fprintf(w, "  Tiempo encendido: %s\n", durationLabel(report.Host.UptimeSeconds))
	fmt.Fprintf(w, "  Procesos detectados: %s\n", unsignedCountLabel(report.Host.ProcessCount))

	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "PROCESADOR")
	fmt.Fprintf(w, "  Modelo: %s\n", valueOrUnknown(strings.Join(report.CPU.ModelNames, "; ")))
	fmt.Fprintf(w, "  Fabricante: %s\n", valueOrUnknown(strings.Join(report.CPU.VendorIDs, "; ")))
	fmt.Fprintf(w, "  Núcleos físicos: %s\n", integerPointerLabel(report.CPU.PhysicalCores))
	fmt.Fprintf(w, "  Procesadores lógicos: %s\n", integerPointerLabel(report.CPU.LogicalCores))

	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "MEMORIA")
	if report.Memory.Available {
		fmt.Fprintf(w, "  RAM total: %s\n", formatBytes(report.Memory.TotalBytes))
		fmt.Fprintf(w, "  RAM en uso: %s (%.1f%%)\n", formatBytes(report.Memory.UsedBytes), report.Memory.UsedPercent)
		fmt.Fprintf(w, "  RAM disponible: %s\n", formatBytes(report.Memory.AvailableBytes))
	} else {
		fmt.Fprintln(w, "  RAM: no disponible")
	}
	if report.Memory.SwapAvailable {
		fmt.Fprintf(w, "  Memoria virtual: %s total, %s en uso (%.1f%%)\n", formatBytes(report.Memory.SwapTotalBytes), formatBytes(report.Memory.SwapUsedBytes), report.Memory.SwapUsedPercent)
	} else {
		fmt.Fprintln(w, "  Memoria virtual: no disponible")
	}

	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "ALMACENAMIENTO")
	if len(report.Volumes) == 0 {
		fmt.Fprintln(w, "  Volúmenes: no disponibles")
	}
	for _, volume := range report.Volumes {
		fmt.Fprintf(w, "  %s [%s]: %s libres de %s (%.1f%% usado)\n",
			volume.MountPoint, valueOrUnknown(volume.FileSystem), formatBytes(volume.FreeBytes),
			formatBytes(volume.TotalBytes), volume.UsedPercent)
	}

	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "RED")
	if len(report.Network) == 0 {
		fmt.Fprintln(w, "  Interfaces: no disponibles")
	}
	for _, item := range report.Network {
		state := "inactiva"
		if item.IsUp {
			state = "activa"
		}
		fmt.Fprintf(w, "  %s: %s, MTU %d, direcciones detectadas %d\n", item.Name, state, item.MTU, item.AddressCount)
		if len(item.Addresses) > 0 {
			fmt.Fprintf(w, "    IP: %s\n", strings.Join(item.Addresses, ", "))
		}
	}

	if len(report.Warnings) > 0 {
		fmt.Fprintln(w, "")
		fmt.Fprintln(w, "ADVERTENCIAS")
		for _, warning := range report.Warnings {
			fmt.Fprintf(w, "  - %s: %s\n", warning.Source, warning.Message)
		}
	}
	fmt.Fprintln(w, "")
	fmt.Fprintf(w, "Privacidad: %s\n", report.PrivacyNotice)
	fmt.Fprintf(w, "Alcance: %s\n", report.ScopeNote)
	fmt.Fprintln(w, "Cambios aplicados: no")
}

func collectionStatusLabel(status string) string {
	switch status {
	case fieldinventory.CollectionOK:
		return "completo"
	case fieldinventory.CollectionPartial:
		return "parcial"
	default:
		return "no disponible"
	}
}

func platformLabel(platform, version string) string {
	value := strings.TrimSpace(strings.TrimSpace(platform) + " " + strings.TrimSpace(version))
	return valueOrUnknown(value)
}

func valueOrUnknown(value string) string {
	if strings.TrimSpace(value) == "" {
		return "desconocido"
	}
	return value
}

func integerPointerLabel(value *int) string {
	if value == nil {
		return "desconocido"
	}
	return fmt.Sprintf("%d", *value)
}

func durationLabel(seconds uint64) string {
	if seconds == 0 {
		return "desconocido"
	}
	days := seconds / 86400
	hours := (seconds % 86400) / 3600
	minutes := (seconds % 3600) / 60
	if days > 0 {
		return fmt.Sprintf("%d días, %d h %d min", days, hours, minutes)
	}
	return fmt.Sprintf("%d h %d min", hours, minutes)
}

func formatBytes(value uint64) string {
	const unit = 1024
	if value < unit {
		return fmt.Sprintf("%d B", value)
	}
	size := float64(value)
	units := []string{"KiB", "MiB", "GiB", "TiB", "PiB", "EiB"}
	for _, label := range units {
		size /= unit
		if size < unit || label == units[len(units)-1] {
			return fmt.Sprintf("%.1f %s", size, label)
		}
	}
	return fmt.Sprintf("%d B", value)
}


func operatingSystemLabel(value string) string {
	switch value {
	case "windows":
		return "Windows"
	case "darwin":
		return "macOS"
	case "linux":
		return "Linux"
	default:
		return valueOrUnknown(value)
	}
}

func unsignedCountLabel(value uint64) string {
	if value == 0 {
		return "no disponible"
	}
	return fmt.Sprintf("%d", value)
}
