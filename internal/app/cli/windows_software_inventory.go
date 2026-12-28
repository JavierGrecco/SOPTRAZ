package cli

import (
	"context"
	"fmt"
	"io"
	"runtime"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowssoftware"
)

const windowsSoftwareInventoryTimeout = 10 * time.Second

func runWindowsSoftwareInventory(args []string, stdout, stderr io.Writer) int {
	jsonOutput := false
	for _, argument := range args[1:] {
		if argument != "--json" || jsonOutput {
			fmt.Fprintf(stderr, "opción no válida para windows-software-inventory: %s\n", argument)
			fmt.Fprintln(stderr, "uso: soptraz windows-software-inventory [--json]")
			return 2
		}
		jsonOutput = true
	}
	if runtime.GOOS != "windows" {
		fmt.Fprintln(stderr, "windows-software-inventory solo está disponible en Windows")
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), windowsSoftwareInventoryTimeout)
	defer cancel()
	report := windowssoftware.Collect(ctx, windowssoftware.NewNativeSource())
	if jsonOutput {
		return writeJSON(stdout, report)
	}
	writeWindowsSoftwareInventoryText(stdout, report)
	return 0
}

func writeWindowsSoftwareInventoryText(w io.Writer, report windowssoftware.Report) {
	fmt.Fprintln(w, "INVENTARIO DE APLICACIONES WINDOWS")
	fmt.Fprintf(w, "Estado: %s | entradas: %d | vistas inspeccionadas: %d | ausentes: %d\n",
		report.Status, report.EntryCount, report.InspectedKeys, report.MissingKeys)
	for _, entry := range report.Entries {
		installer := "tipo de instalador desconocido"
		switch entry.InstallerType {
		case windowssoftware.InstallerMSI:
			installer = "registrado como MSI"
		case windowssoftware.InstallerNotMSI:
			installer = "no marcado como MSI (formato no determinado)"
		}
		version := entry.DisplayVersion
		if version == "" {
			version = "versión desconocida"
		}
		publisher := entry.Publisher
		if publisher == "" {
			publisher = "publicador desconocido"
		}
		fmt.Fprintf(w, "  %s | %s | %s | %s | %s\n",
			entry.DisplayName, version, publisher, entry.InstallScope, installer)
	}
	if len(report.Warnings) > 0 {
		fmt.Fprintln(w, "")
		fmt.Fprintln(w, "COBERTURA Y ADVERTENCIAS")
		for _, warning := range report.Warnings {
			fmt.Fprintf(w, "  %s\n", warning.Message)
		}
	}
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, report.PrivacyNotice)
	fmt.Fprintln(w, report.ScopeNote)
	fmt.Fprintln(w, "Preparación para restaurar: solo inventario | instaladores capturados: no | instalación automática: no")
}
