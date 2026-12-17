package cli

import (
	"context"
	"fmt"
	"io"
	"runtime"
	"strings"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsoffline"
)

const windowsOfflineDiscoveryTimeout = 20 * time.Second

func runWindowsOfflineDiscovery(args []string, stdout, stderr io.Writer) int {
	jsonOutput := false
	for _, argument := range args[1:] {
		switch argument {
		case "--json":
			if jsonOutput {
				fmt.Fprintln(stderr, "opción repetida: --json")
				return 2
			}
			jsonOutput = true
		case "--help", "-h":
			writeWindowsOfflineDiscoveryUsage(stdout)
			return 0
		default:
			fmt.Fprintf(stderr, "opción no reconocida para windows-offline-discovery: %s\n", argument)
			writeWindowsOfflineDiscoveryUsage(stderr)
			return 2
		}
	}
	if runtime.GOOS != "windows" {
		fmt.Fprintln(stderr, "windows-offline-discovery solo está disponible en Windows o WinPE")
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), windowsOfflineDiscoveryTimeout)
	defer cancel()
	report := windowsoffline.Collect(ctx, windowsoffline.NewNativeSource())
	if jsonOutput {
		if code := writeJSON(stdout, report); code != 0 {
			return code
		}
	} else {
		writeWindowsOfflineDiscoveryText(stdout, report)
	}
	if report.Status == windowsoffline.StatusUnavailable || report.Status == windowsoffline.StatusUnsupported {
		return 1
	}
	return 0
}

func writeWindowsOfflineDiscoveryUsage(w io.Writer) {
	fmt.Fprintln(w, "uso: soptraz windows-offline-discovery [--json]")
	fmt.Fprintln(w, "Enumera volúmenes visibles y busca evidencias de instalaciones Windows; no desbloquea ni modifica discos.")
}

func writeWindowsOfflineDiscoveryText(w io.Writer, report windowsoffline.Report) {
	fmt.Fprintln(w, "SOPTRAZ FIELD RESCUE — DESCUBRIMIENTO WINDOWS OFFLINE")
	fmt.Fprintf(w, "Estado: %s | volúmenes visibles: %d | instalaciones candidatas: %d",
		report.Status, report.VolumeCount, report.InstallationCount)
	if report.Truncated {
		fmt.Fprint(w, " | inventario limitado")
	}
	fmt.Fprintln(w)
	if len(report.Volumes) > 0 {
		fmt.Fprintln(w, "\nVOLÚMENES VISIBLES")
		for index, volume := range report.Volumes {
			drive := "sin letra asignada"
			if len(volume.DriveLetters) > 0 {
				drive = strings.Join(volume.DriveLetters, ", ")
			}
			fmt.Fprintf(w, "  %02d | %s | %s | %s | entradas raíz inspeccionadas: %d\n",
				index+1, drive, volume.FileSystem, volume.InspectionStatus, volume.RootEntriesInspected)
			fmt.Fprintf(w, "     Referencia exacta: %s\n", volume.Ref)
			if volume.RootEntriesTruncated {
				fmt.Fprintln(w, "     Advertencia: se alcanzó el límite de entradas raíz.")
			}
		}
	}
	if len(report.Installations) > 0 {
		fmt.Fprintln(w, "\nINSTALACIONES WINDOWS CANDIDATAS")
		for _, item := range report.Installations {
			fmt.Fprintf(w, "  %s | %s | carpeta raíz: \\%s | clasificación: %s\n",
				item.ID, item.VolumeRef, item.WindowsDirectory, item.Status)
			fmt.Fprintf(w, "     Hives SYSTEM/SOFTWARE: %s/%s | ntoskrnl.exe: %s | kernel32.dll: %s\n",
				offlinePresenceLabel(item.SystemHivePresent), offlinePresenceLabel(item.SoftwareHivePresent),
				offlinePresenceLabel(item.KernelImagePresent), offlinePresenceLabel(item.CoreLibraryPresent))
		}
	} else {
		fmt.Fprintln(w, "\nNo se encontraron candidatos con los indicadores inspeccionados. Esto no demuestra que no exista Windows: el volumen puede estar bloqueado, no expuesto o contener una instalación no estándar.")
	}
	if len(report.Warnings) > 0 {
		fmt.Fprintln(w, "\nCOBERTURA Y ADVERTENCIAS")
		for _, warning := range report.Warnings {
			fmt.Fprintf(w, "  - %s\n", warning.Message)
		}
	}
	fmt.Fprintln(w, "\n"+report.PrivacyNotice)
	fmt.Fprintln(w, report.ScopeNote)
	fmt.Fprintf(w, "Cambios aplicados: %t | escrituras de disco: %t | herramientas ejecutadas: %t\n",
		report.MutationsApplied, report.DiskWritesEnabled, report.ToolsInvoked)
}

func offlinePresenceLabel(value bool) string {
	if value {
		return "sí"
	}
	return "no"
}
