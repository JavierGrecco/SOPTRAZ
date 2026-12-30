package cli

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsmigration"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowssoftware"
)

const windowsMigrationInventoryTimeout = 15 * time.Minute

func runWindowsMigrationInventory(args []string, stdout, stderr io.Writer) int {
	var driverBundle, installerDirectory string
	jsonOutput := false
	seen := make(map[string]bool, 3)
	for index := 1; index < len(args); index++ {
		switch args[index] {
		case "--driver-bundle", "--installer-directory":
			option := args[index]
			if seen[option] || index+1 >= len(args) || strings.TrimSpace(args[index+1]) == "" {
				writeWindowsMigrationInventoryUsage(stderr)
				return 2
			}
			seen[option] = true
			if option == "--driver-bundle" {
				driverBundle = args[index+1]
			} else {
				installerDirectory = args[index+1]
			}
			index++
		case "--json":
			if jsonOutput {
				fmt.Fprintln(stderr, "opción repetida: --json")
				return 2
			}
			jsonOutput = true
		case "--help", "-h":
			writeWindowsMigrationInventoryUsage(stdout)
			return 0
		default:
			fmt.Fprintf(stderr, "opción no reconocida para windows-migration-inventory: %s\n", args[index])
			writeWindowsMigrationInventoryUsage(stderr)
			return 2
		}
	}
	if (driverBundle != "" && !filepath.IsAbs(driverBundle)) ||
		(installerDirectory != "" && !filepath.IsAbs(installerDirectory)) {
		writeWindowsMigrationInventoryUsage(stderr)
		return 2
	}
	if runtime.GOOS != "windows" {
		fmt.Fprintln(stderr, "windows-migration-inventory solo está disponible en Windows")
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), windowsMigrationInventoryTimeout)
	defer cancel()
	applications := windowssoftware.Collect(ctx, windowssoftware.NewNativeSource())

	var installerScan *windowssoftware.InstallerCandidateReport
	if installerDirectory != "" {
		if err := windowssoftware.ValidateInstallerCandidateDirectoryNative(installerDirectory); err != nil {
			blocked := windowssoftware.BlockedInstallerCandidateReport(err.Error())
			installerScan = &blocked
		} else {
			scan := windowssoftware.ScanInstallerCandidates(ctx, installerDirectory)
			installerScan = &scan
		}
	}

	report, err := windowsmigration.BuildInventory(ctx, windowsmigration.Inputs{
		Applications:  applications,
		Drivers:       windowsmigration.DriverBundleInput{Requested: driverBundle != "", Directory: driverBundle},
		InstallerScan: installerScan,
	})
	if err != nil {
		fmt.Fprintf(stderr, "no se pudo construir el inventario de migración: %v\n", err)
		return 1
	}
	if jsonOutput {
		return writeJSON(stdout, report)
	}
	writeWindowsMigrationInventoryText(stdout, report)
	return 0
}

func writeWindowsMigrationInventoryUsage(w io.Writer) {
	fmt.Fprintln(w, "uso: soptraz windows-migration-inventory [--driver-bundle <bundle-INF-absoluto>] [--installer-directory <carpeta-local-absoluta>] [--json]")
	fmt.Fprintln(w, "Combina inventario de aplicaciones, un bundle INF verificado y/o candidatos de instaladores. No copia ni ejecuta archivos.")
}

func writeWindowsMigrationInventoryText(w io.Writer, report windowsmigration.Report) {
	fmt.Fprintln(w, "SOPTRAZ FIELD RESCUE — INVENTARIO DE MIGRACIÓN WINDOWS")
	fmt.Fprintf(w, "Estado de evidencia: %s | preparación para restaurar: %s\n", strings.ToUpper(report.Status), report.RestoreReadiness)
	fmt.Fprintf(w, "Aplicaciones: %s | entradas: %d | vistas inspeccionadas: %d\n",
		report.ApplicationInventory.Status, report.ApplicationInventory.EntryCount, report.ApplicationInventory.InspectedRegistryKeys)
	fmt.Fprintf(w, "Drivers INF: %s | archivos verificados: %d | paquetes: %d | bytes: %d\n",
		report.DriverBackup.Status, report.DriverBackup.FilesVerified, len(report.DriverBackup.Packages), report.DriverBackup.BytesVerified)
	if report.DriverBackup.Status == windowsmigration.DriverStatusVerified {
		fmt.Fprintf(w, "Destino de drivers: %s | otro disco físico: %t | comparte disco fuente: %t\n",
			report.DriverBackup.DestinationScope, report.DriverBackup.DestinationIsIndependentDisk, report.DriverBackup.DestinationSharesSourceDisk)
	}
	fmt.Fprintf(w, "Instaladores: %s | candidatos: %d | omitidos: %d | bytes hasheados: %d\n",
		report.InstallerCandidates.Status, report.InstallerCandidates.CandidatesHashed,
		report.InstallerCandidates.CandidatesSkipped, report.InstallerCandidates.BytesHashed)
	for _, warning := range report.Warnings {
		fmt.Fprintf(w, "Aviso: %s\n", warning.Message)
	}
	fmt.Fprintln(w, "Bundle final creado: no | archivos copiados: no | instaladores ejecutados: no | restauración automática: no")
	fmt.Fprintln(w, report.PrivacyNotice)
	fmt.Fprintln(w, report.ScopeNote)
}
