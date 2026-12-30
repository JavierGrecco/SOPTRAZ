package cli

import (
	"context"
	"fmt"
	"io"
	"runtime"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsoffline"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsofflinephysical"
)

const windowsOfflineMetadataTimeout = 2 * time.Minute

func runWindowsOfflineMetadata(args []string, stdout, stderr io.Writer) int {
	selectionID := ""
	jsonOutput := false
	for index := 1; index < len(args); index++ {
		switch args[index] {
		case "--select":
			if selectionID != "" || index+1 >= len(args) || args[index+1] == "" {
				fmt.Fprintln(stderr, "--select requiere un ID de instalación y solo puede usarse una vez")
				fmt.Fprintln(stderr, "uso: soptraz windows-offline-metadata --select ID [--json]")
				return 2
			}
			selectionID = args[index+1]
			index++
		case "--json":
			if jsonOutput {
				fmt.Fprintln(stderr, "opción repetida: --json")
				return 2
			}
			jsonOutput = true
		case "--help", "-h":
			fmt.Fprintln(stdout, "uso: soptraz windows-offline-metadata --select ID [--json]")
			fmt.Fprintln(stdout, "Revalida la instalación y lee solo la allowlist fija de SOFTWARE y SYSTEM. No repara, no desbloquea y no escribe.")
			return 0
		default:
			fmt.Fprintf(stderr, "opción no reconocida para windows-offline-metadata: %s\n", args[index])
			fmt.Fprintln(stderr, "uso: soptraz windows-offline-metadata --select ID [--json]")
			return 2
		}
	}
	if selectionID == "" {
		fmt.Fprintln(stderr, "es obligatorio indicar --select ID")
		fmt.Fprintln(stderr, "uso: soptraz windows-offline-metadata --select ID [--json]")
		return 2
	}
	if runtime.GOOS != "windows" {
		fmt.Fprintln(stderr, "windows-offline-metadata solo está disponible en Windows o WinPE")
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), windowsOfflineMetadataTimeout)
	defer cancel()
	report := windowsoffline.ReadSelectedRegistryMetadataBundle(
		ctx,
		windowsofflinephysical.NewNativeSource(),
		windowsoffline.NewNativeRegistryHiveSnapshotSource(),
		selectionID,
	)
	if jsonOutput {
		if code := writeJSON(stdout, report); code != 0 {
			return code
		}
	} else {
		writeWindowsOfflineMetadataText(stdout, report)
	}
	if report.Status == windowsoffline.RegistryMetadataUnavailable ||
		report.Status == windowsoffline.RegistryMetadataUnsupported {
		return 1
	}
	return 0
}

func writeWindowsOfflineMetadataText(w io.Writer, report windowsoffline.SelectedRegistryMetadataBundleReport) {
	fmt.Fprintln(w, "SOPTRAZ FIELD RESCUE — METADATOS REGISTRO WINDOWS OFFLINE")
	fmt.Fprintf(w, "Estado global: %s | selección revalidada: %s\n", report.Status, offlinePresenceLabel(report.Selection.Selected))
	if report.Selection.Selected {
		fmt.Fprintf(w, "Instalación: %s | volumen: %s | carpeta: %s\n",
			report.Selection.Installation.ID, report.Selection.Installation.VolumeRef, report.Selection.Installation.WindowsDirectory)
	}
	writeWindowsOfflineHiveMetadataText(w, "SOFTWARE", report.Software)
	writeWindowsOfflineHiveMetadataText(w, "SYSTEM", report.System)
	for _, warning := range report.Warnings {
		fmt.Fprintf(w, "Advertencia: %s\n", warning.Message)
	}
	fmt.Fprintln(w, report.ScopeNote)
	fmt.Fprintf(w, "Cambios aplicados: %t | escrituras de disco: %t | herramientas ejecutadas: %t\n",
		report.MutationsApplied, report.DiskWritesEnabled, report.ToolsInvoked)
}

func writeWindowsOfflineHiveMetadataText(w io.Writer, title string, report windowsoffline.RegistryMetadataReport) {
	fmt.Fprintf(w, "\n%s | estado: %s | estructura REGF: %s | bytes: %d\n",
		title, report.Status, report.StructuralStatus, report.SnapshotSizeBytes)
	if report.SnapshotSHA256 != "" {
		fmt.Fprintf(w, "  SHA-256 de la captura: %s\n", report.SnapshotSHA256)
	}
	for _, field := range report.Fields {
		fmt.Fprintf(w, "  %-18s %-14s %s\n", field.Name, field.State, registryMetadataFieldText(field))
	}
	for _, warning := range report.Warnings {
		fmt.Fprintf(w, "  Advertencia: %s\n", warning.Message)
	}
}

func registryMetadataFieldText(field windowsoffline.RegistryMetadataField) string {
	if field.State != windowsoffline.RegistryMetadataPresent {
		switch field.State {
		case windowsoffline.RegistryMetadataMissing:
			return "No encontrado"
		case windowsoffline.RegistryMetadataInvalidType:
			return "Tipo inesperado"
		case windowsoffline.RegistryMetadataInvalidData:
			return "Dato inválido"
		case windowsoffline.RegistryMetadataNotRead:
			return "No leído"
		default:
			return "No disponible"
		}
	}
	if field.StringValue != "" {
		return field.StringValue
	}
	if field.DWordValue != nil {
		return fmt.Sprint(*field.DWordValue)
	}
	return "Presente (sin valor normalizado)"
}
