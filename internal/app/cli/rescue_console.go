package cli

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
)

const (
	rescueConsoleMaxInputBytes        = 4096
	rescueConsoleMaxSelectedDataFiles = 128
)

type rescueConsoleCommandRunner func([]string, io.Writer, io.Writer) int

func runRescueConsole(args []string, stdout, stderr io.Writer) int {
	for _, arg := range args[1:] {
		switch arg {
		case "--help", "-h":
			writeRescueConsoleUsage(stdout)
			return 0
		default:
			fmt.Fprintf(stderr, "opción no reconocida para rescue-console: %s\n", arg)
			writeRescueConsoleUsage(stderr)
			return 2
		}
	}
	if runtime.GOOS != "windows" {
		fmt.Fprintln(stderr, "rescue-console está disponible en Windows o WinPE; en otros sistemas use los informes compatibles de SOPTRAZ")
		return 2
	}
	return runRescueConsoleWithIO(args, os.Stdin, stdout, stderr, func(command []string, out, errOut io.Writer) int {
		return Run(command, out, errOut)
	})
}

// runRescueConsoleWithIO reuses the same CLI handlers that power Desktop and
// scripted use. It does not open disks itself or create a second remediation
// path; every operation re-enters the existing identity checks and contracts.
func runRescueConsoleWithIO(
	args []string,
	input io.Reader,
	stdout, stderr io.Writer,
	run rescueConsoleCommandRunner,
) int {
	if len(args) > 1 {
		for _, arg := range args[1:] {
			if arg == "--help" || arg == "-h" {
				writeRescueConsoleUsage(stdout)
				return 0
			}
			fmt.Fprintf(stderr, "opción no reconocida para rescue-console: %s\n", arg)
			writeRescueConsoleUsage(stderr)
			return 2
		}
	}
	if input == nil || run == nil {
		fmt.Fprintln(stderr, "la consola requiere entrada y un ejecutor de comandos")
		return 2
	}

	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 1024), rescueConsoleMaxInputBytes)
	fmt.Fprintln(stdout, "SOPTRAZ FIELD RESCUE")
	writesRequested := false
	fmt.Fprintln(stdout, "Diagnóstico y rescate offline. Los informes son de solo lectura.")
	fmt.Fprintln(stdout, "La captura hacia otro disco y la restauración de un INF requieren confirmación explícita; nunca se ejecutan automáticamente.")
	for {
		writeRescueConsoleMenu(stdout)
		choice, ok := readRescueConsoleLine(scanner, stdout, "Seleccioná una opción: ")
		if !ok {
			if err := scanner.Err(); err != nil {
				fmt.Fprintf(stderr, "entrada de consola inválida o demasiado larga: %v\n", err)
				return 1
			}
			if writesRequested {
				fmt.Fprintln(stdout, "\nFin de entrada. Se solicitaron operaciones con escritura; revisá sus informes antes de retirar el medio.")
			} else {
				fmt.Fprintln(stdout, "\nFin de entrada; sesión cerrada sin operaciones con escritura.")
			}
			return 0
		}

		switch choice {
		case "0", "salir":
			if writesRequested {
				fmt.Fprintln(stdout, "Sesión cerrada. Se solicitaron operaciones con escritura; revisá sus informes antes de retirar el medio.")
			} else {
				fmt.Fprintln(stdout, "Sesión cerrada. No se ejecutaron operaciones con escritura.")
			}
			return 0
		case "1":
			fmt.Fprintln(stdout, "\n--- DISCOS FÍSICOS ---")
			run([]string{"disk-list"}, stdout, stderr)
		case "2":
			fmt.Fprintln(stdout, "\n--- INSTALACIONES WINDOWS OFFLINE ---")
			run([]string{"windows-offline-discovery"}, stdout, stderr)
		case "3":
			fingerprint, valid := readRescueConsoleLine(scanner, stdout, "\nPegá la huella completa sha256:<64 hex> del disco objetivo: ")
			if !valid {
				fmt.Fprintln(stdout, "No se recibió una huella; no se inició el expediente.")
				continue
			}
			if !diskinventory.ValidPhysicalDiskFingerprint(fingerprint) {
				fmt.Fprintln(stderr, "Huella inválida. No se seleccionó ningún disco.")
				continue
			}
			fmt.Fprintln(stdout, "\nSe vuelve a enumerar y revalidar la identidad física antes de leer particiones.")
			run([]string{"field-rescue-case", "--select", fingerprint}, stdout, stderr)
		case "4":
			selectionID, valid := readRescueConsoleLine(scanner, stdout, "\nID de instalación Windows mostrado por windows-offline-discovery: ")
			if !valid || selectionID == "" {
				fmt.Fprintln(stderr, "ID vacío; no se abrió ningún registro.")
				continue
			}
			channel, valid := readRescueConsoleLine(scanner, stdout, "Registro a analizar (System o Application): ")
			if !valid || (channel != "System" && channel != "Application") {
				fmt.Fprintln(stderr, "Canal inválido. Solo se admiten System y Application.")
				continue
			}
			fmt.Fprintln(stdout, "\nSe revalida la instalación y se consulta una copia temporal privada; el EVTX original no se modifica.")
			run([]string{"windows-offline-evtx", "--select", selectionID, "--channel", channel}, stdout, stderr)
		case "5":
			selectionID, valid := readRescueConsoleLine(scanner, stdout, "\nID de instalación Windows offline: ")
			if !valid || selectionID == "" {
				fmt.Fprintln(stderr, "ID vacío; no se inició la restauración.")
				continue
			}
			bundle, valid := readRescueConsoleLine(scanner, stdout, "Ruta absoluta del bundle de drivers verificado (otro disco físico): ")
			if !valid || strings.TrimSpace(bundle) == "" {
				fmt.Fprintln(stderr, "Bundle vacío; no se inició la restauración.")
				continue
			}
			packagePath, valid := readRescueConsoleLine(scanner, stdout, "Ruta exacta del archivo INF dentro del bundle: ")
			if !valid || strings.TrimSpace(packagePath) == "" {
				fmt.Fprintln(stderr, "INF vacío; no se inició la restauración.")
				continue
			}
			fmt.Fprintln(stdout, "\nATENCIÓN: DISM agregará únicamente el INF seleccionado a la instalación offline.")
			fmt.Fprintln(stdout, "No se fuerza la firma, no se usa /Recurse y no se garantiza que el dispositivo funcione hasta iniciar Windows.")
			confirmation, valid := readRescueConsoleLine(scanner, stdout, "Para autorizar esta única operación escribí exactamente RESTAURAR INF: ")
			if !valid || confirmation != "RESTAURAR INF" {
				fmt.Fprintln(stdout, "Restauración cancelada. No se llamó a DISM.")
				continue
			}
			writesRequested = true
			run([]string{
				"windows-driver-restore-offline",
				"--select", selectionID,
				"--bundle", bundle,
				"--package", packagePath,
				"--bundle-scope", "other-disk",
				"--confirm",
			}, stdout, stderr)
		case "6":
			bundle, valid := readRescueConsoleLine(scanner, stdout, "\nRuta absoluta del bundle de migración SOPTRAZ: ")
			if !valid || strings.TrimSpace(bundle) == "" {
				fmt.Fprintln(stderr, "Bundle vacío; no se generó ningún plan.")
				continue
			}
			if !filepath.IsAbs(bundle) {
				fmt.Fprintln(stderr, "La ruta del bundle debe ser absoluta; no se abrió ningún archivo.")
				continue
			}
			fmt.Fprintln(stdout, "\nSe verificará el manifiesto y cada archivo; no se ejecutará ni copiará ningún artefacto.")
			run([]string{"windows-migration-plan", "--bundle", bundle}, stdout, stderr)
		case "7":
			driverBundle, valid := readRescueConsoleLine(scanner, stdout, "\nRuta absoluta del bundle INF verificado del Windows de origen: ")
			if !valid || strings.TrimSpace(driverBundle) == "" || !filepath.IsAbs(driverBundle) {
				fmt.Fprintln(stderr, "Bundle de drivers inválido; se canceló la captura.")
				continue
			}
			dataRoot, valid := readRescueConsoleLine(scanner, stdout, "Carpeta raíz de los archivos del Windows de origen (ruta absoluta): ")
			if !valid || strings.TrimSpace(dataRoot) == "" || !filepath.IsAbs(dataRoot) {
				fmt.Fprintln(stderr, "Carpeta de origen inválida; se canceló la captura.")
				continue
			}
			fmt.Fprintln(stdout, "Indicá archivos individuales relativos a esa carpeta. Usá / como separador; una línea vacía termina la selección.")
			selectedFiles := make([]string, 0, 8)
			for len(selectedFiles) < rescueConsoleMaxSelectedDataFiles {
				value, ok := readRescueConsoleLine(scanner, stdout, "Archivo relativo (vacío para terminar): ")
				if !ok {
					fmt.Fprintln(stderr, "No se completó la selección; no se inició la captura.")
					selectedFiles = nil
					break
				}
				if value == "" {
					break
				}
				if !validRescueConsoleDataPath(value) {
					fmt.Fprintf(stderr, "Ruta relativa inválida: %q. No se aceptan rutas absolutas, .., barras invertidas ni comodines.\n", value)
					selectedFiles = nil
					break
				}
				duplicate := false
				for _, previous := range selectedFiles {
					if strings.EqualFold(previous, value) {
						duplicate = true
						break
					}
				}
				if duplicate {
					fmt.Fprintf(stderr, "Ruta repetida: %q. La selección se canceló.\n", value)
					selectedFiles = nil
					break
				}
				selectedFiles = append(selectedFiles, value)
			}
			if len(selectedFiles) == 0 {
				fmt.Fprintln(stderr, "No hay archivos válidos seleccionados; no se inició la captura.")
				continue
			}
			if len(selectedFiles) == rescueConsoleMaxSelectedDataFiles {
				fmt.Fprintf(stdout, "Se alcanzó el límite de %d archivos seleccionados.\n", rescueConsoleMaxSelectedDataFiles)
			}
			destination, valid := readRescueConsoleLine(scanner, stdout, "Carpeta de destino en otro disco físico (ruta absoluta): ")
			if !valid || strings.TrimSpace(destination) == "" || !filepath.IsAbs(destination) {
				fmt.Fprintln(stderr, "Destino inválido; se canceló la captura.")
				continue
			}
			fmt.Fprintf(stdout, "\nREVISIÓN DE CAPTURA\\nOrigen de datos: %s\\nDestino: %s\\nArchivos seleccionados: %d\\n", dataRoot, destination, len(selectedFiles))
			for _, selected := range selectedFiles {
				fmt.Fprintf(stdout, "  - %s\\n", selected)
			}
			fmt.Fprintln(stdout, "ATENCIÓN: se copiará el bundle de drivers y únicamente los archivos que seleccionaste.")
			fmt.Fprintln(stdout, "SOPTRAZ revalidará el disco de origen y exigirá un destino físico diferente. No se copian carpetas, ACL, ADS ni credenciales.")
			confirmation, valid := readRescueConsoleLine(scanner, stdout, "Para autorizar esta copia escribí exactamente CAPTURAR DATOS: ")
			if !valid || confirmation != "CAPTURAR DATOS" {
				fmt.Fprintln(stdout, "Captura cancelada. No se inició ninguna copia.")
				continue
			}
			command := []string{
				"windows-migration-capture",
				"--driver-bundle", driverBundle,
				"--data-directory", dataRoot,
			}
			for _, selected := range selectedFiles {
				command = append(command, "--select-data-file", selected)
			}
			command = append(command, "--destination", destination, "--confirm")
			writesRequested = true
			run(command, stdout, stderr)
		default:
			fmt.Fprintln(stderr, "Opción no válida. Elegí un número del menú.")
		}
	}
}

func readRescueConsoleLine(scanner *bufio.Scanner, stdout io.Writer, prompt string) (string, bool) {
	fmt.Fprint(stdout, prompt)
	if !scanner.Scan() {
		return "", false
	}
	return strings.TrimSpace(scanner.Text()), true
}

func validRescueConsoleDataPath(value string) bool {
	if value == "" || len(value) > 1024 || strings.TrimSpace(value) != value ||
		strings.HasPrefix(value, "/") || strings.ContainsAny(value, "\\\\:") ||
		strings.Contains(value, "//") || strings.ContainsAny(value, "<>|?*") || strings.Contains(value, string('"')) {
		return false
	}
	for _, part := range strings.Split(value, "/") {
		if part == "" || part == "." || part == ".." ||
			strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") {
			return false
		}
	}
	return true
}

func writeRescueConsoleMenu(w io.Writer) {
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "  1. Inventariar discos físicos (solo lectura)")
	fmt.Fprintln(w, "  2. Detectar instalaciones Windows offline")
	fmt.Fprintln(w, "  3. Crear expediente unificado del disco (UEFI / EFI / BCD / NTFS)")
	fmt.Fprintln(w, "  4. Analizar eventos offline (System / Application)")
	fmt.Fprintln(w, "  5. Restaurar un único driver INF desde un bundle verificado (requiere aprobación)")
	fmt.Fprintln(w, "  6. Verificar bundle de migración y generar plan de restauración (solo lectura)")
	fmt.Fprintln(w, "  7. Capturar drivers y archivos elegidos a otro disco físico (requiere aprobación)")
	fmt.Fprintln(w, "  0. Salir")
}

func writeRescueConsoleUsage(w io.Writer) {
	fmt.Fprintln(w, "uso: soptraz rescue-console [--help]")
	fmt.Fprintln(w, "Consola de texto para Windows/WinPE. Reutiliza inventario físico, Windows offline, Field Rescue, EVTX y DISM.")
	fmt.Fprintln(w, "No repara EFI/BCD ni particiones. Los archivos de usuario pueden capturarse de forma selectiva; todavía no se restauran en el Windows nuevo.")
	fmt.Fprintln(w, "La escritura USB y la creación de imágenes arrancables no se realizan desde esta consola.")
}
