package cli

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsmigration"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowssoftware"
)

func runWindowsMigrationCapture(args []string, stdout, stderr io.Writer) int {
	var driverBundle, installerDirectory, dataDirectory, destination string
	var selected []windowsmigration.SelectedMigrationInstaller
	var selectedDataFiles []string
	jsonOutput := false
	confirmed := false
	seen := make(map[string]bool, 7)
	for index := 1; index < len(args); index++ {
		option := args[index]
		switch option {
		case "--driver-bundle", "--installer-directory", "--data-directory", "--destination",
			"--select-oem-installer", "--select-app-installer", "--select-data-file":
			if index+1 >= len(args) || strings.TrimSpace(args[index+1]) == "" {
				writeWindowsMigrationCaptureUsage(stderr)
				return 2
			}
			value := args[index+1]
			switch option {
			case "--driver-bundle":
				if seen[option] {
					writeWindowsMigrationCaptureUsage(stderr)
					return 2
				}
				seen[option] = true
				driverBundle = value
			case "--installer-directory":
				if seen[option] {
					writeWindowsMigrationCaptureUsage(stderr)
					return 2
				}
				seen[option] = true
				installerDirectory = value
			case "--data-directory":
				if seen[option] {
					writeWindowsMigrationCaptureUsage(stderr)
					return 2
				}
				seen[option] = true
				dataDirectory = value
			case "--destination":
				if seen[option] {
					writeWindowsMigrationCaptureUsage(stderr)
					return 2
				}
				seen[option] = true
				destination = value
			case "--select-oem-installer":
				selected = append(selected, windowsmigration.SelectedMigrationInstaller{
					FileName: value,
					Category: windowsmigration.BundleCategoryOEMInstaller,
				})
			case "--select-app-installer":
				selected = append(selected, windowsmigration.SelectedMigrationInstaller{
					FileName: value,
					Category: windowsmigration.BundleCategoryApplicationInstaller,
				})
			case "--select-data-file":
				selectedDataFiles = append(selectedDataFiles, value)
			}
			index++
		case "--confirm":
			if confirmed {
				writeWindowsMigrationCaptureUsage(stderr)
				return 2
			}
			confirmed = true
		case "--json":
			if jsonOutput {
				fmt.Fprintln(stderr, "opción repetida: --json")
				return 2
			}
			jsonOutput = true
		case "--help", "-h":
			writeWindowsMigrationCaptureUsage(stdout)
			return 0
		default:
			fmt.Fprintf(stderr, "opción no reconocida para windows-migration-capture: %s\n", option)
			writeWindowsMigrationCaptureUsage(stderr)
			return 2
		}
	}
	if driverBundle == "" || destination == "" || !confirmed ||
		!filepath.IsAbs(driverBundle) || !filepath.IsAbs(destination) ||
		(installerDirectory != "" && !filepath.IsAbs(installerDirectory)) ||
		(len(selected) > 0 && installerDirectory == "") ||
		(len(selected) == 0 && installerDirectory != "") ||
		(len(selectedDataFiles) > 0 && dataDirectory == "") ||
		(len(selectedDataFiles) == 0 && dataDirectory != "") ||
		(dataDirectory != "" && !filepath.IsAbs(dataDirectory)) {
		writeWindowsMigrationCaptureUsage(stderr)
		return 2
	}
	if runtime.GOOS != "windows" {
		fmt.Fprintln(stderr, "windows-migration-capture requiere Windows o WinPE; no se habilita en otros sistemas.")
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), windowsmigration.BundleCaptureTimeout)
	defer cancel()
	report, err := windowsmigration.CaptureMigrationBundle(ctx, windowsmigration.MigrationBundleCaptureRequest{
		DriverBundleDirectory: driverBundle,
		InstallerDirectory:    installerDirectory,
		SelectedInstallers:    selected,
		DataDirectory:         dataDirectory,
		SelectedDataFiles:     selectedDataFiles,
		DestinationDirectory:  destination,
	}, windowsmigration.BundleCaptureDependencies{
		Files: windowsmigration.NewNativeBundleFileSystem(),
		InspectDestination: func(ctx context.Context, sourceDiskID, destinationDirectory string) ([]string, error) {
			identity, err := diskinventory.InspectPhysicalDiskExportDestinationNative(ctx, sourceDiskID, destinationDirectory)
			if err != nil {
				return nil, err
			}
			return identity.PhysicalDiskStableIDs, nil
		},
		InspectSourceData: func(ctx context.Context, sourceDiskID, dataDirectory string) ([]string, error) {
			identity, err := diskinventory.InspectPhysicalDiskPathBackingNative(ctx, sourceDiskID, dataDirectory)
			if err != nil {
				return nil, err
			}
			return identity.PhysicalDiskStableIDs, nil
		},
		ValidateInstallerDirectory: windowssoftware.ValidateInstallerCandidateDirectoryNative,
		ScanInstallers: func(ctx context.Context, directory string) (windowssoftware.InstallerCandidateReport, error) {
			return windowssoftware.ScanInstallerCandidates(ctx, directory), nil
		},
		Now: func() time.Time { return time.Now().UTC() },
	})
	if err != nil {
		fmt.Fprintf(stderr, "no se pudo crear el bundle de migración: %v\n", err)
		if jsonOutput {
			_ = writeJSON(stdout, report)
		}
		return 1
	}
	if jsonOutput {
		return writeJSON(stdout, report)
	}
	writeWindowsMigrationCaptureText(stdout, report)
	return 0
}

func writeWindowsMigrationCaptureUsage(w io.Writer) {
	fmt.Fprintln(w, "uso: soptraz windows-migration-capture --driver-bundle <carpeta-absoluta> --destination <carpeta-absoluta> --confirm [--installer-directory <carpeta-absoluta> --select-oem-installer <archivo> | --select-app-installer <archivo>]... [--data-directory <carpeta-absoluta> --select-data-file <ruta-relativa>]... [--json]")
	fmt.Fprintln(w, "Copia el bundle INF verificado, instaladores elegidos y solo archivos de usuario seleccionados expresamente a otro disco físico. Los datos deben estar en el disco fuente verificado; no se recorren carpetas ni se copian metadatos/ACL/ADS. Verifica hashes durante la copia y vuelve a leer el destino. No ejecuta instaladores ni restaura datos. Requiere confirmación explícita.")
}

func writeWindowsMigrationCaptureText(w io.Writer, report windowsmigration.MigrationBundleCaptureReport) {
	fmt.Fprintln(w, "SOPTRAZ FIELD RESCUE — CAPTURA DE MIGRACIÓN WINDOWS")
	fmt.Fprintf(w, "Estado: %s | archivos: %d | datos de usuario elegidos: %d | bytes: %d\n", strings.ToUpper(report.Status), report.FilesCopied, report.UserDataFiles, report.BytesCopied)
	fmt.Fprintf(w, "Destino: %s | alcance: %s\n", report.DestinationDirectory, report.DestinationScope)
	fmt.Fprintf(w, "Artefactos declarados: %d | discos físicos destino verificados: %d\n",
		len(report.Manifest.Artifacts), len(report.Manifest.DestinationPhysicalDiskFingerprints))
	fmt.Fprintf(w, "Preparación para restaurar: %s\n", report.Manifest.RestoreReadiness)
	for _, warning := range report.Warnings {
		fmt.Fprintf(w, "Aviso: %s\n", warning.Message)
	}
	fmt.Fprintln(w, "Ejecución de instaladores: no | restauración automática: no | mutaciones en Windows fuente: no")
	if report.UserDataFiles > 0 {
		fmt.Fprintln(w, "Contenido de datos elegido: no inspeccionado para credenciales; revisar sensibilidad antes de transferir. ACL/ADS/fechas/atributos originales: no preservados.")
	}
	fmt.Fprintln(w, "El paquete fue copiado y verificado; antes de una restauración futura todavía requiere revisión del técnico, compatibilidad, licencias y selección de destino para los datos y perfiles.")
}
