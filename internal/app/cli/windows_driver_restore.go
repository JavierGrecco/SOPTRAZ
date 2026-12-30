package cli

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsdrivers"
)

func runWindowsDriverRestore(args []string, stdout, stderr io.Writer) int {
	var bundleDirectory, packagePath string
	approved := false
	jsonOutput := false
	seen := make(map[string]bool, 4)
	for index := 1; index < len(args); index++ {
		switch args[index] {
		case "--bundle", "--package":
			option := args[index]
			if seen[option] || index+1 >= len(args) || strings.TrimSpace(args[index+1]) == "" {
				writeWindowsDriverRestoreUsage(stderr)
				return 2
			}
			seen[option] = true
			if option == "--bundle" {
				bundleDirectory = args[index+1]
			} else {
				packagePath = args[index+1]
			}
			index++
		case "--confirm":
			if approved {
				fmt.Fprintln(stderr, "opción repetida: --confirm")
				return 2
			}
			approved = true
		case "--json":
			if jsonOutput {
				fmt.Fprintln(stderr, "opción repetida: --json")
				return 2
			}
			jsonOutput = true
		case "--help", "-h":
			writeWindowsDriverRestoreUsage(stdout)
			return 0
		default:
			fmt.Fprintf(stderr, "opción no reconocida para windows-driver-restore: %s\n", args[index])
			writeWindowsDriverRestoreUsage(stderr)
			return 2
		}
	}
	if bundleDirectory == "" || packagePath == "" || !filepath.IsAbs(bundleDirectory) || !approved {
		writeWindowsDriverRestoreUsage(stderr)
		return 2
	}
	if runtime.GOOS != "windows" {
		writeWindowsDriverRestoreFailure(stdout, jsonOutput,
			"la restauración online INF requiere Windows instalado; en WinPE se utilizará la ruta offline DISM",
			windowsdrivers.RestoreReport{MutationState: "not_started"})
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), windowsdrivers.DriverRestoreTimeout)
	defer cancel()
	report, err := windowsdrivers.RestoreINFPackage(
		ctx,
		bundleDirectory,
		packagePath,
		approved,
		windowsdrivers.NewNativePackageInstaller(),
	)
	if err != nil {
		writeWindowsDriverRestoreFailure(stdout, jsonOutput, err.Error(), report)
		return 1
	}
	if jsonOutput {
		return writeJSON(stdout, report)
	}
	writeWindowsDriverRestoreText(stdout, report)
	return 0
}

func writeWindowsDriverRestoreUsage(w io.Writer) {
	fmt.Fprintln(w, "uso: soptraz windows-driver-restore --bundle <carpeta-absoluta> --package <ruta-INF-del-manifiesto> --confirm [--json]")
	fmt.Fprintln(w, "Verifica manifiesto y SHA-256 y solicita a PnPUtil agregar un único INF e instalarlo en dispositivos coincidentes. No reinicia automáticamente.")
}

func writeWindowsDriverRestoreFailure(
	w io.Writer,
	jsonOutput bool,
	message string,
	report windowsdrivers.RestoreReport,
) {
	if jsonOutput {
		status := report.Status
		if status == "" {
			status = "blocked"
		}
		_ = writeJSON(w, map[string]any{
			"status":                        status,
			"message":                       message,
			"device_installation_confirmed": false,
			"automatic_reboot_enabled":      false,
			"mutation_state":                report.MutationState,
			"mutations_applied":             report.MutationsApplied,
		})
		return
	}
	fmt.Fprintln(w, "SOPTRAZ FIELD RESCUE — RESTAURACIÓN DE DRIVER INF")
	status := report.Status
	if status == "" {
		status = "blocked"
	}
	fmt.Fprintf(w, "Estado: %s\n", strings.ToUpper(status))
	fmt.Fprintf(w, "Motivo: %s\n", message)
	fmt.Fprintf(w, "Estado de modificación: %s\n", report.MutationState)
	if report.MutationState == "may_have_occurred" {
		fmt.Fprintln(w, "ATENCIÓN: PnPUtil pudo haber realizado cambios parciales; revisar Driver Store y Administrador de dispositivos.")
	}
	fmt.Fprintln(w, "Reinicio automático: deshabilitado")
}

func writeWindowsDriverRestoreText(w io.Writer, report windowsdrivers.RestoreReport) {
	fmt.Fprintln(w, "SOPTRAZ FIELD RESCUE — RESTAURACIÓN DE DRIVER INF")
	fmt.Fprintf(w, "Estado: %s | proveedor: %s | clase: %s | versión: %s\n",
		strings.ToUpper(report.Status), report.Provider, report.Class, report.DriverVersion)
	fmt.Fprintf(w, "INF: %s | catálogo: %s\n", report.PackageINFPath, report.CatalogFile)
	fmt.Fprintf(w, "Archivos verificados: %d | bytes: %d\n", report.BundleFilesVerified, report.BundleBytesVerified)
	fmt.Fprintf(w, "PnPUtil completó la solicitud: %t | salida: %d | modificación: %s\n",
		report.DriverStoreRequestCompleted, report.InstallerExitCode, report.MutationState)
	fmt.Fprintf(w, "Dispositivo confirmado operativo: %t (%s)\n",
		report.DeviceInstallationConfirmed, report.DeviceState)
	fmt.Fprintf(w, "Firma: %s | comprobación independiente: %t\n",
		report.SignatureDecision, report.IndependentSignatureCheck)
	fmt.Fprintln(w, "Reinicio automático: deshabilitado; revisar Administrador de dispositivos y reiniciar manualmente si corresponde.")
	fmt.Fprintln(w, report.ScopeNote)
}
