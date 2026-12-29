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
)

const windowsMigrationPlanTimeout = 60 * time.Minute

func runWindowsMigrationPlan(args []string, stdout, stderr io.Writer) int {
	var bundleDirectory string
	jsonOutput := false
	seen := make(map[string]bool, 2)
	for index := 1; index < len(args); index++ {
		switch args[index] {
		case "--bundle":
			if seen["--bundle"] || index+1 >= len(args) || strings.TrimSpace(args[index+1]) == "" {
				writeWindowsMigrationPlanUsage(stderr)
				return 2
			}
			seen["--bundle"] = true
			bundleDirectory = args[index+1]
			index++
		case "--json":
			if seen["--json"] {
				fmt.Fprintln(stderr, "opción repetida: --json")
				return 2
			}
			seen["--json"] = true
			jsonOutput = true
		case "--help", "-h":
			writeWindowsMigrationPlanUsage(stdout)
			return 0
		default:
			fmt.Fprintf(stderr, "opción no reconocida para windows-migration-plan: %s\n", args[index])
			writeWindowsMigrationPlanUsage(stderr)
			return 2
		}
	}
	if bundleDirectory == "" || !filepath.IsAbs(bundleDirectory) {
		writeWindowsMigrationPlanUsage(stderr)
		return 2
	}
	if runtime.GOOS != "windows" {
		fmt.Fprintln(stderr, "windows-migration-plan requiere Windows o WinPE; no se habilita en otros sistemas.")
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), windowsMigrationPlanTimeout)
	defer cancel()
	report, err := windowsmigration.BuildMigrationRestorePlan(
		ctx, bundleDirectory, windowsmigration.NewNativeBundleFileSystem(),
	)
	if err != nil {
		if jsonOutput {
			_ = writeJSON(stdout, map[string]any{
				"status":                    "blocked",
				"message":                   "El manifiesto o uno de los archivos del bundle no superó la verificación completa.",
				"execution_enabled":         false,
				"automatic_restore_enabled": false,
				"mutations_applied":         false,
			})
		} else {
			fmt.Fprintln(stdout, "SOPTRAZ FIELD RESCUE — PLAN DE RESTAURACIÓN")
			fmt.Fprintln(stdout, "Estado: BLOQUEADO")
			fmt.Fprintln(stdout, "El manifiesto o uno de los archivos no superó la verificación completa.")
			fmt.Fprintln(stdout, "No se ejecutó ningún artefacto ni se modificó Windows.")
		}
		return 1
	}
	if jsonOutput {
		return writeJSON(stdout, report)
	}
	writeWindowsMigrationPlanText(stdout, report)
	return 0
}

func writeWindowsMigrationPlanUsage(w io.Writer) {
	fmt.Fprintln(w, "uso: soptraz windows-migration-plan --bundle <carpeta-absoluta> [--json]")
	fmt.Fprintln(w, "Verifica el manifiesto y cada archivo del bundle, y presenta un plan de revisión por categoría. Solo lectura: no ejecuta instaladores ni restaura datos.")
}

func writeWindowsMigrationPlanText(w io.Writer, report windowsmigration.MigrationRestorePlanReport) {
	fmt.Fprintln(w, "SOPTRAZ FIELD RESCUE — PLAN DE RESTAURACIÓN")
	fmt.Fprintf(w, "Estado: %s | artefactos verificados: %d | bytes verificados: %d\n",
		strings.ToUpper(report.Status), report.ArtifactsVerified, report.BytesVerified)
	fmt.Fprintf(w, "Drivers: %d | instaladores OEM/aplicaciones: %d | datos: %d | informes: %d\n",
		report.DriverFiles, report.InstallerFiles, report.UserDataFiles, report.InventoryReports)
	fmt.Fprintf(w, "Destino declarado: %s | discos destino: %d | compatibilidad: %s\n",
		report.DestinationScope, report.DestinationDiskCount, report.TargetCompatibility)
	for _, item := range report.Items {
		fmt.Fprintf(w, "\n[%s] %s\n", strings.ToUpper(item.Disposition), item.RelativePath)
		fmt.Fprintf(w, "  categoría: %s | tamaño: %d | SHA-256: %s\n",
			item.Category, item.SizeBytes, item.SHA256)
		fmt.Fprintf(w, "  firma: %s | licencia: %s\n", item.SignatureStatus, item.LicenseStatus)
		for _, blocker := range item.Blockers {
			fmt.Fprintf(w, "  BLOQUEO: %s\n", blocker)
		}
		if item.TechnicianNext != "" {
			fmt.Fprintf(w, "  Siguiente paso: %s\n", item.TechnicianNext)
		}
	}
	for _, warning := range report.Warnings {
		fmt.Fprintf(w, "\nAVISO [%s]: %s\n", warning.Code, warning.Message)
	}
	fmt.Fprintln(w, "\nCompatibilidad hardware/Windows: no evaluada.")
	fmt.Fprintln(w, "Ejecución: no | restauración automática: no | modificaciones aplicadas: no")
}
