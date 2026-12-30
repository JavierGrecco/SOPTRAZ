package cli

import (
	"context"
	"fmt"
	"io"
	"runtime"
	"strings"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsoffline"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsofflinephysical"
)

const windowsOfflineDiscoveryTimeout = 20 * time.Second

func runWindowsOfflineDiscovery(args []string, stdout, stderr io.Writer) int {
	jsonOutput := false
	selectionRequested := false
	selectionID := ""
	for index := 1; index < len(args); index++ {
		switch args[index] {
		case "--json":
			if jsonOutput {
				fmt.Fprintln(stderr, "opción repetida: --json")
				return 2
			}
			jsonOutput = true
		case "--select":
			if selectionRequested || index+1 >= len(args) || args[index+1] == "" {
				fmt.Fprintln(stderr, "--select requiere un ID de instalación y solo puede usarse una vez")
				writeWindowsOfflineDiscoveryUsage(stderr)
				return 2
			}
			selectionRequested = true
			selectionID = args[index+1]
			index++
		case "--help", "-h":
			writeWindowsOfflineDiscoveryUsage(stdout)
			return 0
		default:
			fmt.Fprintf(stderr, "opción no reconocida para windows-offline-discovery: %s\n", args[index])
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
	source := windowsofflinephysical.NewNativeSource()
	if selectionRequested {
		report := windowsoffline.SelectInstallation(ctx, source, selectionID)
		if jsonOutput {
			if code := writeJSON(stdout, report); code != 0 {
				return code
			}
		} else {
			writeWindowsOfflineSelectionText(stdout, report)
		}
		if !report.Selected {
			return 1
		}
		return 0
	}

	report := windowsoffline.Collect(ctx, source)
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
	fmt.Fprintln(w, "uso: soptraz windows-offline-discovery [--json] [--select ID]")
	fmt.Fprintln(w, "Enumera volúmenes visibles o vuelve a validar un candidato por su ID; no desbloquea ni modifica discos.")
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

func writeWindowsOfflineSelectionText(w io.Writer, report windowsoffline.SelectionReport) {
	fmt.Fprintln(w, "SOPTRAZ FIELD RESCUE — SELECCIÓN DE INSTALACIÓN WINDOWS")
	fmt.Fprintf(w, "Estado: %s | selección confirmada: %s\n", report.Status, offlinePresenceLabel(report.Selected))
	if report.Selected {
		fmt.Fprintf(w, "ID: %s\n", report.Installation.ID)
		fmt.Fprintf(w, "Volumen: %s | sistema de archivos: %s | letra: %s\n",
			report.Volume.Ref, report.Volume.FileSystem, offlineDriveLabel(report.Volume.DriveLetters))
		fmt.Fprintf(w, "Carpeta Windows: %s | evidencia: %s\n", report.Installation.WindowsDirectory, report.Installation.Status)
		fmt.Fprintf(w, "SYSTEM: %s | SOFTWARE: %s | ntoskrnl.exe: %s | kernel32.dll: %s\n",
			offlinePresenceLabel(report.Installation.SystemHivePresent),
			offlinePresenceLabel(report.Installation.SoftwareHivePresent),
			offlinePresenceLabel(report.Installation.KernelImagePresent),
			offlinePresenceLabel(report.Installation.CoreLibraryPresent))
		fmt.Fprintln(w, "Esta selección solo confirma que el candidato sigue presente. Aún no se leyó versión, edición ni contenido del Registro.")
	} else {
		fmt.Fprintln(w, "No se confirmó el candidato. Volvé a ejecutar el descubrimiento y seleccioná un ID vigente.")
	}
	for _, warning := range report.Warnings {
		fmt.Fprintf(w, "Advertencia: %s\n", warning.Message)
	}
	fmt.Fprintln(w, report.ScopeNote)
	fmt.Fprintf(w, "Cambios aplicados: %t | escrituras de disco: %t | herramientas ejecutadas: %t\n",
		report.MutationsApplied, report.DiskWritesEnabled, report.ToolsInvoked)
}

func offlineDriveLabel(letters []string) string {
	if len(letters) == 0 {
		return "sin letra asignada"
	}
	return strings.Join(letters, ", ")
}

func offlinePresenceLabel(value bool) string {
	if value {
		return "sí"
	}
	return "no"
}
