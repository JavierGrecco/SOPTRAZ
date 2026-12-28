package cli

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsoffline"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsofflinephysical"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsdrivers"
)

func runWindowsDriverBackup(args []string, stdout, stderr io.Writer) int {
	var selectionID, destination string
	jsonOutput := false
	seen := make(map[string]bool, 3)
	for index := 1; index < len(args); index++ {
		switch args[index] {
		case "--select", "--destination":
			option := args[index]
			if seen[option] || index+1 >= len(args) || strings.TrimSpace(args[index+1]) == "" {
				writeWindowsDriverBackupUsage(stderr)
				return 2
			}
			seen[option] = true
			if option == "--select" {
				selectionID = args[index+1]
			} else {
				destination = args[index+1]
			}
			index++
		case "--json":
			if jsonOutput {
				fmt.Fprintln(stderr, "opción repetida: --json")
				return 2
			}
			jsonOutput = true
		case "--help", "-h":
			writeWindowsDriverBackupUsage(stdout)
			return 0
		default:
			fmt.Fprintf(stderr, "opción no reconocida para windows-driver-backup: %s\n", args[index])
			writeWindowsDriverBackupUsage(stderr)
			return 2
		}
	}
	if selectionID == "" || destination == "" || !filepath.IsAbs(destination) {
		writeWindowsDriverBackupUsage(stderr)
		return 2
	}
	if runtime.GOOS != "windows" {
		writeWindowsDriverBackupFailure(stdout, jsonOutput, selectionID,
			"la preservación de drivers de instalaciones Windows offline requiere Windows o WinPE")
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), windowsdrivers.BackupTimeout)
	defer cancel()
	source := windowsofflinephysical.NewNativeSource()
	resolve := func(ctx context.Context, id string) (windowsoffline.SelectionReport, error) {
		return windowsoffline.SelectInstallation(ctx, source, id), nil
	}
	selection, err := resolve(ctx, selectionID)
	if err != nil || !selection.Selected {
		writeWindowsDriverBackupFailure(stdout, jsonOutput, selectionID,
			"no se pudo revalidar la instalación Windows seleccionada; volvé a ejecutar windows-offline-discovery")
		return 1
	}

	report, err := windowsdrivers.CaptureDriverBackup(ctx, selection, destination, windowsdrivers.Dependencies{
		Exporter:          windowsdrivers.NewNativeExporter(),
		ResolveSelection:  resolve,
		VerifyDestination: diskinventory.VerifyPhysicalDiskExportDestinationNative,
	})
	if err != nil {
		writeWindowsDriverBackupFailure(stdout, jsonOutput, selectionID, err.Error())
		return 1
	}
	if jsonOutput {
		return writeJSON(stdout, report)
	}
	writeWindowsDriverBackupText(stdout, report)
	return 0
}

func writeWindowsDriverBackupUsage(w io.Writer) {
	fmt.Fprintln(w, "uso: soptraz windows-driver-backup --select win-<sha256> --destination <carpeta-absoluta> [--json]")
	fmt.Fprintln(w, "Exporta paquetes de terceros INF de una instalación Windows offline a otro disco físico local verificado. No instala ni restaura drivers.")
}

func writeWindowsDriverBackupFailure(w io.Writer, jsonOutput bool, selectionID, message string) {
	if jsonOutput {
		_ = writeJSON(w, map[string]any{
			"status": "blocked",
			"selection_id": selectionID,
			"message": message,
			"automatic_restore_enabled": false,
			"driver_installation_enabled": false,
			"destination_verified_different_disk": false,
		})
		return
	}
	fmt.Fprintln(w, "SOPTRAZ FIELD RESCUE — RESPALDO DE DRIVERS OEM")
	fmt.Fprintln(w, "Estado: BLOQUEADO")
	fmt.Fprintf(w, "Motivo: %s\n", message)
	fmt.Fprintln(w, "Instalación/restauración automática: deshabilitada")
}

func writeWindowsDriverBackupText(w io.Writer, report windowsdrivers.Report) {
	manifest := report.Manifest
	fmt.Fprintln(w, "SOPTRAZ FIELD RESCUE — RESPALDO DE DRIVERS OEM")
	fmt.Fprintf(w, "Estado: %s | paquetes INF: %d | archivos: %d | bytes: %d\n",
		strings.ToUpper(report.Status), manifest.PackagesCount, manifest.FilesCount, manifest.TotalBytes)
	fmt.Fprintf(w, "Instalación de origen: %s | disco fuente: %s\n",
		manifest.SourceInstallationID, manifest.SourcePhysicalDiskFingerprint)
	fmt.Fprintf(w, "Destino verificado en otro disco físico: %t\n", report.DestinationVerifiedDifferentDisk)
	fmt.Fprintf(w, "Carpeta exportada: %s\n", report.DestinationPath)
	fmt.Fprintf(w, "Firma de paquetes: %s | compatibilidad con destino: %s\n",
		manifest.DriverSignatureStatus, manifest.HardwareCompatibilityStatus)
	for _, finding := range manifest.Findings {
		fmt.Fprintf(w, "Aviso: %s\n", finding)
	}
	fmt.Fprintln(w, "Instalación/restauración automática: deshabilitada")
	fmt.Fprintln(w, manifest.ScopeNote)
}

