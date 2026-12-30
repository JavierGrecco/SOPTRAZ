package cli

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/securityevidence"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/securityposture"
)

const securityEvidenceReportTimeout = 20 * time.Second

func runSecurityEvidenceReport(args []string, stdout, stderr io.Writer) int {
	return runSecurityEvidenceReportWithProvider(args, stdout, stderr, securityevidence.NewNativeProvider())
}

func runSecurityEvidenceReportWithProvider(args []string, stdout, stderr io.Writer, provider securityevidence.Provider) int {
	hours := securityevidence.DefaultWindowHours
	limit := securityevidence.DefaultLimit
	profile := securityposture.ProfileWorkstationStandard
	includeProcesses := false
	jsonOutput := false
	seen := map[string]bool{}
	for index := 1; index < len(args); index++ {
		option := args[index]
		switch option {
		case "--json":
			if seen[option] {
				fmt.Fprintln(stderr, "opción repetida: --json")
				return 2
			}
			seen[option] = true
			jsonOutput = true
		case "--include-processes":
			if seen[option] {
				fmt.Fprintln(stderr, "opción repetida: --include-processes")
				return 2
			}
			seen[option] = true
			includeProcesses = true
		case "--hours", "--limit", "--profile":
			if seen[option] || index+1 >= len(args) {
				fmt.Fprintf(stderr, "falta un valor válido para %s\n", option)
				printSecurityEvidenceUsage(stderr)
				return 2
			}
			seen[option] = true
			value := args[index+1]
			index++
			switch option {
			case "--hours":
				parsed, err := strconv.Atoi(value)
				if err != nil || parsed < securityevidence.MinWindowHours || parsed > securityevidence.MaxWindowHours {
					fmt.Fprintln(stderr, "--hours debe estar entre 1 y 168")
					return 2
				}
				hours = parsed
			case "--limit":
				parsed, err := strconv.Atoi(value)
				if err != nil || parsed < securityevidence.MinLimit || parsed > securityevidence.MaxLimit {
					fmt.Fprintln(stderr, "--limit debe estar entre 1 y 500")
					return 2
				}
				limit = parsed
			case "--profile":
				if err := securityposture.ValidateProfile(value); err != nil {
					fmt.Fprintln(stderr, "perfil no válido")
					return 2
				}
				profile = value
			}
		default:
			fmt.Fprintf(stderr, "opción no reconocida: %s\n", option)
			printSecurityEvidenceUsage(stderr)
			return 2
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), securityEvidenceReportTimeout)
	defer cancel()
	report := securityevidence.Collect(ctx, provider, hours, limit, profile, includeProcesses)
	if jsonOutput {
		return writeJSON(stdout, report)
	}
	writeSecurityEvidenceReportText(stdout, report)
	return 0
}

func printSecurityEvidenceUsage(w io.Writer) {
	fmt.Fprintln(w, "uso: soptraz security-evidence-report [--hours 1..168] [--limit 1..500] [--profile workstation-standard|workstation-shared|workstation-privileged|server|high-value] [--include-processes] [--json]")
}

func writeSecurityEvidenceReportText(w io.Writer, report securityevidence.Report) {
	fmt.Fprintln(w, "INFORME DE EVIDENCIA DE SEGURIDAD")
	fmt.Fprintf(w, "Perfil: %s | período: últimas %d horas\n", report.ProfileName, report.WindowHours)
	fmt.Fprintf(w, "Consulta: %s | inspeccionados: %d | devueltos: %d | truncado: %t\n", report.CollectionStatus, report.InspectedCount, report.ReturnedCount, report.Truncated)
	if report.OldestEventAt != nil && report.NewestEventAt != nil {
		fmt.Fprintf(w, "Eventos observados: %s a %s\n", report.OldestEventAt.Format(time.RFC3339), report.NewestEventAt.Format(time.RFC3339))
	}
	fmt.Fprintln(w, "")
	for _, event := range report.Events {
		fmt.Fprintf(w, "%s | ID %d | %s | %s\n", event.TimeCreated.Format(time.RFC3339), event.EventID, strings.ToUpper(event.Severity), event.Summary)
		if event.Provider != "" {
			fmt.Fprintf(w, "  Proveedor: %s\n", event.Provider)
		}
		if event.Actor != nil {
			fmt.Fprintf(w, "  Actor: %s\n", securityEvidenceIdentityText(event.Actor))
		}
		if event.Target != nil {
			fmt.Fprintf(w, "  Objetivo: %s\n", securityEvidenceIdentityText(event.Target))
		}
		if event.Member != nil {
			fmt.Fprintf(w, "  Miembro: %s\n", securityEvidenceIdentityText(event.Member))
		}
		if event.TargetServer != "" {
			fmt.Fprintf(w, "  Servidor de destino: %s\n", event.TargetServer)
		}
		if event.LogonType != nil {
			fmt.Fprintf(w, "  Tipo de inicio: %d (%s)\n", *event.LogonType, event.LogonTypeLabel)
		}
		if event.SubjectLogonID != "" || event.TargetLogonID != "" {
			fmt.Fprintf(w, "  Logon ID (actor/objetivo): %s / %s\n", valueOrUnknown(event.SubjectLogonID), valueOrUnknown(event.TargetLogonID))
		}
		if event.SourceAddress != "" {
			fmt.Fprintf(w, "  Origen de red: %s | estación: %s\n", event.SourceAddress, valueOrUnknown(event.Workstation))
		}
		if event.PreviousTime != nil || event.NewTime != nil {
			fmt.Fprintf(w, "  Hora del sistema (UTC, anterior/nueva): %s / %s\n", securityEvidenceTimeText(event.PreviousTime), securityEvidenceTimeText(event.NewTime))
		}
		if event.FailureStatus != "" || event.FailureSubStatus != "" {
			fmt.Fprintf(w, "  Estado de fallo: %s / %s\n", valueOrUnknown(event.FailureStatus), valueOrUnknown(event.FailureSubStatus))
		}
		if event.ProcessName != "" {
			fmt.Fprintf(w, "  Proceso nuevo: %s | PID: %s | PID creador: %s | padre: %s\n", event.ProcessName, valueOrUnknown(event.ProcessID), valueOrUnknown(event.CreatorProcessID), valueOrUnknown(event.ParentProcessName))
		}
		if event.TokenElevationType != "" {
			fmt.Fprintf(w, "  Token de elevación: %s (%s)\n", event.TokenElevationType, event.TokenElevationLabel)
		}
		if event.AuditSubcategory != "" || event.AuditChanges != "" {
			fmt.Fprintf(w, "  Política: %s | GUID: %s | cambios: %s\n", valueOrUnknown(event.AuditSubcategory), valueOrUnknown(event.AuditSubcategoryGUID), valueOrUnknown(event.AuditChanges))
		}
		if event.BootStartedAt == nil {
			fmt.Fprintln(w, "  Correlación: límite de arranque desconocido; no correlacionar Logon ID entre reinicios")
		} else {
			fmt.Fprintf(w, "  Arranque: %s\n", event.BootStartedAt.Format(time.RFC3339))
		}
		fmt.Fprintf(w, "  Recomendación: %s\n\n", event.Recommendation)
	}
	if len(report.Events) == 0 {
		fmt.Fprintln(w, "No se encontraron eventos admitidos dentro de la ventana consultada.")
		fmt.Fprintln(w, "Esto no demuestra que no haya habido actividad: las políticas pueden no haber estado activas o los registros pueden haber rotado.")
	}
	if len(report.Warnings) > 0 {
		fmt.Fprintln(w, "COBERTURA Y ADVERTENCIAS")
		for _, warning := range report.Warnings {
			fmt.Fprintf(w, "  %s (%d): %s\n", warning.Code, warning.Count, warning.Message)
		}
		fmt.Fprintln(w, "")
	}
	fmt.Fprintln(w, report.ScopeNote)
	fmt.Fprintln(w, report.PrivacyNotice)
	fmt.Fprintln(w, "Cambios aplicados: no | ejecución habilitada: no")
}

func securityEvidenceTimeText(value *time.Time) string {
	if value == nil {
		return "desconocida"
	}
	return value.UTC().Format(time.RFC3339Nano)
}
func securityEvidenceIdentityText(identity *securityevidence.Identity) string {
	if identity == nil {
		return "desconocido"
	}
	value := identity.Name
	if identity.Domain != "" {
		if value != "" {
			value = identity.Domain + "\\" + value
		} else {
			value = identity.Domain
		}
	}
	if identity.SID != "" {
		if value != "" {
			return value + " [" + identity.SID + "]"
		}
		return identity.SID
	}
	return valueOrUnknown(value)
}
