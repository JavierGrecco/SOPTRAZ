package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/rescuereadiness"
)

func runRescueReadiness(args []string, stdout, stderr io.Writer) int {
	request := rescuereadiness.Request{
		TargetOS: rescuereadiness.OSTargetUnknown, Architecture: rescuereadiness.ArchitectureUnknown,
		DataPriority: rescuereadiness.DataPriorityUnknown, Encryption: rescuereadiness.EncryptionUnknown,
		BootMode: rescuereadiness.BootModeUnknown, SecureBoot: rescuereadiness.SecureBootUnknown,
	}
	jsonOutput := false
	seen := make(map[string]bool)
	for index := 1; index < len(args); index++ {
		option := args[index]
		switch option {
		case "--help", "-h":
			writeRescueReadinessUsage(stdout)
			return 0
		case "--json":
			if seen[option] {
				fmt.Fprintln(stderr, "opción repetida: --json")
				return 2
			}
			seen[option], jsonOutput = true, true
		case "--battery-swollen", "--liquid-damage", "--smoke-or-smell", "--unusual-heat", "--electrical-damage":
			if seen[option] {
				fmt.Fprintf(stderr, "opción repetida: %s\n", option)
				return 2
			}
			seen[option] = true
			switch option {
			case "--battery-swollen":
				request.BatterySwollen = true
			case "--liquid-damage":
				request.LiquidDamage = true
			case "--smoke-or-smell":
				request.SmokeOrSmell = true
			case "--unusual-heat":
				request.UnusualHeat = true
			case "--electrical-damage":
				request.ElectricalDamage = true
			}
		case "--scenario", "--os", "--arch", "--data", "--encryption", "--boot-mode", "--secure-boot":
			if seen[option] || index+1 >= len(args) || args[index+1] == "" || strings.HasPrefix(args[index+1], "--") {
				fmt.Fprintf(stderr, "falta un valor válido para %s\n", option)
				writeRescueReadinessUsage(stderr)
				return 2
			}
			seen[option] = true
			value := args[index+1]
			switch option {
			case "--scenario":
				request.Scenario = value
			case "--os":
				request.TargetOS = value
			case "--arch":
				request.Architecture = value
			case "--data":
				request.DataPriority = value
			case "--encryption":
				request.Encryption = value
			case "--boot-mode":
				request.BootMode = value
			case "--secure-boot":
				request.SecureBoot = value
			}
			index++
		default:
			fmt.Fprintf(stderr, "opción no reconocida para rescue-readiness: %s\n", option)
			writeRescueReadinessUsage(stderr)
			return 2
		}
	}
	if request.Scenario == "" {
		fmt.Fprintln(stderr, "falta --scenario con el síntoma principal")
		writeRescueReadinessUsage(stderr)
		return 2
	}
	if err := request.Validate(); err != nil {
		fmt.Fprintf(stderr, "datos de rescate inválidos: %v\n", err)
		return 2
	}
	report := rescuereadiness.Build(request)
	if jsonOutput {
		return writeJSON(stdout, report)
	}
	writeRescueReadinessText(stdout, report)
	return 0
}

func writeRescueReadinessUsage(w io.Writer) {
	fmt.Fprintln(w, "uso: soptraz rescue-readiness --scenario no-power|no-post|no-display|boot-loop|no-boot|storage-failure [opciones]")
	fmt.Fprintln(w, "  --os windows|linux|macos|unknown --arch x64|arm64|unknown")
	fmt.Fprintln(w, "  --data preserve|reinstall|unknown --encryption none|bitlocker|filevault|luks|unknown")
	fmt.Fprintln(w, "  --boot-mode uefi|legacy|unknown --secure-boot enabled|disabled|unknown")
	fmt.Fprintln(w, "  --battery-swollen --liquid-damage --smoke-or-smell --unusual-heat --electrical-damage")
	fmt.Fprintln(w, "  --json")
	fmt.Fprintln(w, "No detecta hardware, no escribe USB/discos y no ejecuta herramientas.")
}

func writeRescueReadinessText(w io.Writer, report rescuereadiness.Report) {
	fmt.Fprintln(w, "SOPTRAZ FIELD RESCUE — PREPARACIÓN DEL RESCATE")
	fmt.Fprintf(w, "Estado: %s\nSíntoma: %s | Sistema: %s | Arquitectura: %s\n", rescueStatusText(report.Status), report.Scenario, report.TargetOS, report.Architecture)
	fmt.Fprintf(w, "Prioridad de datos: %s | Cifrado: %s\n", report.DataPriority, report.Encryption)
	fmt.Fprintln(w, report.Summary)
	if len(report.StopReasons) > 0 {
		fmt.Fprintln(w, "\nDETENER / DERIVAR")
		for _, reason := range report.StopReasons {
			fmt.Fprintf(w, "  - %s\n", reason)
		}
	}
	if len(report.MediaOptions) > 0 {
		fmt.Fprintln(w, "\nMEDIOS Y HERRAMIENTAS")
		for _, media := range report.MediaOptions {
			fmt.Fprintf(w, "  [%s] %s — %s\n", media.State, media.Name, media.Reason)
			if media.SourceURL != "" {
				fmt.Fprintf(w, "    Fuente oficial: %s\n", media.SourceURL)
			}
			for _, warning := range media.Warnings {
				fmt.Fprintf(w, "    Advertencia: %s\n", warning)
			}
		}
	}
	if len(report.Checklist) > 0 {
		fmt.Fprintln(w, "\nLISTA DE COMPROBACIÓN")
		for index, item := range report.Checklist {
			fmt.Fprintf(w, "  %d. %s (riesgo %s)\n     %s\n", index+1, item.Title, item.Risk, item.Detail)
		}
	}
	if len(report.Warnings) > 0 {
		fmt.Fprintln(w, "\nADVERTENCIAS")
		for _, warning := range report.Warnings {
			fmt.Fprintf(w, "  - %s\n", warning)
		}
	}
	fmt.Fprintf(w, "\nUSB escrito: %t | Herramientas externas ejecutadas: %t | Escrituras de disco: %t | Cambios aplicados: %t\n",
		report.USBWriteEnabled, report.ExternalToolsInvoked, report.DiskWritesEnabled, report.MutationsApplied)
	fmt.Fprintln(w, "Orientación declarativa: no es un diagnóstico físico ni una autorización de reparación.")
}

func rescueStatusText(status string) string {
	switch status {
	case rescuereadiness.StatusStopAndEscalate:
		return "detener y derivar por riesgo físico"
	case rescuereadiness.StatusPreservationFirst:
		return "preservación prioritaria"
	default:
		return "orientación / pruebas pendientes"
	}
}
