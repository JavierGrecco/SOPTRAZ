package cli

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsdrivers"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsoffline"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsofflinephysical"
)

func runWindowsDriverRestoreOffline(args []string, stdout, stderr io.Writer) int {
	var selectionID, bundleDirectory, packagePath string
	bundleScope := windowsdrivers.DestinationScopeOtherDisk
	approved, jsonOutput := false, false
	seen := make(map[string]bool, 5)
	for index := 1; index < len(args); index++ {
		switch args[index] {
		case "--select", "--bundle", "--package", "--bundle-scope":
			option := args[index]
			if seen[option] || index+1 >= len(args) || strings.TrimSpace(args[index+1]) == "" {
				writeWindowsDriverRestoreOfflineUsage(stderr)
				return 2
			}
			seen[option] = true
			switch option {
			case "--select":
				selectionID = args[index+1]
			case "--bundle":
				bundleDirectory = args[index+1]
			case "--package":
				packagePath = args[index+1]
			case "--bundle-scope":
				bundleScope = args[index+1]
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
			writeWindowsDriverRestoreOfflineUsage(stdout)
			return 0
		default:
			fmt.Fprintf(stderr, "opción no reconocida para windows-driver-restore-offline: %s\n", args[index])
			writeWindowsDriverRestoreOfflineUsage(stderr)
			return 2
		}
	}
	if selectionID == "" || bundleDirectory == "" || packagePath == "" ||
		!filepath.IsAbs(bundleDirectory) || !approved ||
		(bundleScope != windowsdrivers.DestinationScopeOtherDisk &&
			bundleScope != windowsdrivers.DestinationScopeOtherPartition) {
		writeWindowsDriverRestoreOfflineUsage(stderr)
		return 2
	}
	if runtime.GOOS != "windows" {
		writeWindowsDriverRestoreOfflineFailure(stdout, jsonOutput,
			"la inyección offline requiere Windows o WinPE; DISM debe ejecutarse en el entorno de rescate Windows",
			windowsdrivers.OfflineRestoreReport{MutationState: "not_started"})
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), windowsdrivers.DriverRestoreTimeout)
	defer cancel()
	source := windowsofflinephysical.NewNativeSource()
	resolve := func(ctx context.Context, id string) (windowsoffline.SelectionReport, error) {
		report := windowsoffline.SelectInstallation(ctx, source, id)
		if !report.Selected {
			return report, fmt.Errorf("la instalación Windows seleccionada ya no está disponible")
		}
		return report, nil
	}
	selection, err := resolve(ctx, selectionID)
	if err != nil {
		writeWindowsDriverRestoreOfflineFailure(stdout, jsonOutput, err.Error(),
			windowsdrivers.OfflineRestoreReport{MutationState: "not_started"})
		return 1
	}
	verifyBundleSource := func(
		ctx context.Context,
		scope, targetStableID, targetVolumeRef, bundleRoot string,
	) error {
		switch scope {
		case windowsdrivers.DestinationScopeOtherDisk:
			return diskinventory.VerifyPhysicalDiskExportDestinationNative(ctx, targetStableID, bundleRoot)
		case windowsdrivers.DestinationScopeOtherPartition:
			return diskinventory.VerifyPhysicalDiskPartitionExportDestinationNative(
				ctx, targetStableID, targetVolumeRef, bundleRoot,
			)
		default:
			return diskinventory.ErrExportDestinationUnverified
		}
	}
	report, err := windowsdrivers.RestoreINFPackageOffline(
		ctx, selection, bundleDirectory, packagePath, approved,
		windowsdrivers.OfflineRestoreDependencies{
			Installer:           windowsdrivers.NewNativeOfflinePackageInstaller(),
			ResolveSelection:    resolve,
			VerifyBundleSource:  verifyBundleSource,
			VerifyOfflineTarget: windowsdrivers.VerifyNativeOfflineTarget,
			BundleScope:         bundleScope,
		},
	)
	if err != nil {
		writeWindowsDriverRestoreOfflineFailure(stdout, jsonOutput, err.Error(), report)
		return 1
	}
	if jsonOutput {
		return writeJSON(stdout, report)
	}
	writeWindowsDriverRestoreOfflineText(stdout, report)
	return 0
}

func writeWindowsDriverRestoreOfflineUsage(w io.Writer) {
	fmt.Fprintln(w, "uso: soptraz windows-driver-restore-offline --select win-<sha256> --bundle <carpeta-absoluta> --package <ruta-INF> --confirm [--bundle-scope other-disk|other-partition] [--json]")
	fmt.Fprintln(w, "Inyecta un INF verificado en una instalación Windows offline mediante DISM. Por defecto exige otro disco físico; other-partition permite otra partición del mismo disco con menor garantía. No usa /ForceUnsigned ni /Recurse y no reinicia.")
}

func writeWindowsDriverRestoreOfflineFailure(w io.Writer, jsonOutput bool, message string, report windowsdrivers.OfflineRestoreReport) {
	if jsonOutput {
		status := report.Status
		if status == "" {
			status = windowsdrivers.RestoreStatusBlocked
		}
		_ = writeJSON(w, map[string]any{
			"status":                           status,
			"message":                          message,
			"driver_store_servicing_completed": report.DriverStoreServicingCompleted,
			"device_activation_confirmed":      false,
			"operating_system_boot_verified":   false,
			"automatic_reboot_enabled":         false,
			"mutation_state":                   report.MutationState,
			"mutations_applied":                report.MutationsApplied,
		})
		return
	}
	fmt.Fprintln(w, "SOPTRAZ FIELD RESCUE — INYECCIÓN OFFLINE DE DRIVER INF")
	status := report.Status
	if status == "" {
		status = windowsdrivers.RestoreStatusBlocked
	}
	fmt.Fprintf(w, "Estado: %s\n", strings.ToUpper(status))
	fmt.Fprintf(w, "Motivo: %s\n", message)
	fmt.Fprintf(w, "Estado de modificación: %s\n", report.MutationState)
	if report.MutationState == "may_have_occurred" || report.MutationState == "completed" {
		fmt.Fprintln(w, "ATENCIÓN: comprobar el almacén de controladores de la imagen y revisar el informe antes de continuar la instalación.")
	}
	fmt.Fprintln(w, "Dispositivo operativo / Windows iniciado: no confirmado")
	fmt.Fprintln(w, "Reinicio automático: deshabilitado")
}

func writeWindowsDriverRestoreOfflineText(w io.Writer, report windowsdrivers.OfflineRestoreReport) {
	fmt.Fprintln(w, "SOPTRAZ FIELD RESCUE — INYECCIÓN OFFLINE DE DRIVER INF")
	fmt.Fprintf(w, "Estado: %s | proveedor: %s | clase: %s | versión: %s\n",
		strings.ToUpper(report.Status), report.Provider, report.Class, report.DriverVersion)
	fmt.Fprintf(w, "Windows objetivo: %s | volumen: %s\n", report.TargetInstallationID, report.TargetVolumeRef)
	fmt.Fprintf(w, "Disco fuente: %s | alcance del bundle: %s\n", report.TargetPhysicalDiskFingerprint, report.BundleScope)
	fmt.Fprintf(w, "INF: %s | catálogo: %s\n", report.PackageINFPath, report.CatalogFile)
	fmt.Fprintf(w, "Archivos verificados: %d | bytes: %d\n", report.BundleFilesVerified, report.BundleBytesVerified)
	fmt.Fprintf(w, "DISM completó la solicitud: %t | salida: %d | modificación: %s\n",
		report.DriverStoreServicingCompleted, report.InstallerExitCode, report.MutationState)
	fmt.Fprintln(w, "Activación PnP / estado operativo / arranque: no confirmado; comprobar tras iniciar Windows.")
	fmt.Fprintf(w, "Firma: %s | compatibilidad hardware: %s\n", report.SignatureDecision, report.HardwareCompatibility)
	fmt.Fprintln(w, "Reinicio automático: deshabilitado")
	fmt.Fprintln(w, report.ScopeNote)
}
