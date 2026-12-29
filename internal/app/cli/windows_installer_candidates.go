package cli

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"runtime"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowssoftware"
)

func runWindowsInstallerCandidates(args []string, stdout, stderr io.Writer) int {
	directory := ""
	jsonOutput := false
	seenDirectory := false
	for index := 1; index < len(args); index++ {
		switch args[index] {
		case "--directory":
			if seenDirectory || index+1 >= len(args) || args[index+1] == "" {
				fmt.Fprintln(stderr, "uso: soptraz windows-installer-candidates --directory <carpeta-local-absoluta> [--json]")
				return 2
			}
			seenDirectory = true
			directory = args[index+1]
			index++
		case "--json":
			if jsonOutput {
				fmt.Fprintln(stderr, "opción repetida: --json")
				return 2
			}
			jsonOutput = true
		case "--help", "-h":
			fmt.Fprintln(stdout, "uso: soptraz windows-installer-candidates --directory <carpeta-local-absoluta> [--json]")
			return 0
		default:
			fmt.Fprintf(stderr, "opción no reconocida para windows-installer-candidates: %s\n", args[index])
			return 2
		}
	}
	if !seenDirectory || !filepath.IsAbs(directory) {
		fmt.Fprintln(stderr, "se requiere --directory con una ruta absoluta")
		return 2
	}
	if runtime.GOOS != "windows" {
		fmt.Fprintln(stderr, "windows-installer-candidates solo está disponible en Windows")
		return 2
	}
	if err := windowssoftware.ValidateInstallerCandidateDirectoryNative(directory); err != nil {
		report := windowssoftware.BlockedInstallerCandidateReport(err.Error())
		if jsonOutput {
			return writeJSON(stdout, report)
		}
		fmt.Fprintln(stdout, "INVENTARIO DE INSTALADORES WINDOWS")
		fmt.Fprintln(stdout, "Estado: BLOQUEADO")
		fmt.Fprintf(stdout, "Motivo: %s\n", err.Error())
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), windowssoftware.InstallerCandidateReadTimeout)
	defer cancel()
	report := windowssoftware.ScanInstallerCandidates(ctx, directory)
	if jsonOutput {
		return writeJSON(stdout, report)
	}
	writeWindowsInstallerCandidatesText(stdout, report)
	return 0
}

func writeWindowsInstallerCandidatesText(w io.Writer, report windowssoftware.InstallerCandidateReport) {
	fmt.Fprintln(w, "CANDIDATOS LOCALES DE INSTALADORES WINDOWS")
	fmt.Fprintf(w, "Estado: %s | entradas inspeccionadas: %d | candidatos hasheados: %d | omitidos: %d | bytes leídos: %d\n",
		report.Status, report.DirectoryEntriesInspected, report.CandidatesHashed, report.CandidatesSkipped, report.BytesHashed)
	for _, candidate := range report.Candidates {
		fmt.Fprintf(w, "  %s | %s | %d bytes | SHA-256 %s | firma %s | licencia %s\n",
			candidate.FileName, candidate.PackageKind, candidate.SizeBytes, candidate.SHA256, candidate.SignatureStatus, candidate.LicenseStatus)
	}
	if len(report.Warnings) > 0 {
		fmt.Fprintln(w, "")
		fmt.Fprintln(w, "COBERTURA Y ADVERTENCIAS")
		for _, warning := range report.Warnings {
			fmt.Fprintf(w, "  %s\n", warning.Message)
		}
	}
	fmt.Fprintln(w, report.PrivacyNotice)
	fmt.Fprintln(w, report.ScopeNote)
	fmt.Fprintln(w, "Archivos copiados: no | instaladores ejecutados: no | listos para restaurar: no")
}
