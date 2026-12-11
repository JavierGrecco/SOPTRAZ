package cli

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/securityposture"
)

const securityPostureReportTimeout = 10 * time.Second

func runSecurityPostureReport(args []string, stdout, stderr io.Writer) int {
	return runSecurityPostureReportWithProvider(args, stdout, stderr, securityposture.NewNativeProvider())
}

func runSecurityPostureReportWithProvider(args []string, stdout, stderr io.Writer, provider securityposture.Provider) int {
	profile := securityposture.ProfileWorkstationStandard
	jsonOutput := false
	seen := map[string]bool{}
	for index := 1; index < len(args); index++ {
		switch args[index] {
		case "--json":
			if seen["--json"] {
				fmt.Fprintln(stderr, "opción repetida: --json")
				return 2
			}
			seen["--json"] = true
			jsonOutput = true
		case "--profile":
			if seen["--profile"] || index+1 >= len(args) {
				fmt.Fprintln(stderr, "falta un perfil válido para --profile")
				fmt.Fprintln(stderr, "uso: soptraz security-posture-report [--profile workstation-standard|workstation-shared|workstation-privileged|server|high-value] [--json]")
				return 2
			}
			seen["--profile"] = true
			profile = args[index+1]
			if err := securityposture.ValidateProfile(profile); err != nil {
				fmt.Fprintln(stderr, "perfil no válido; consulte los perfiles admitidos en la ayuda")
				return 2
			}
			index++
		default:
			fmt.Fprintf(stderr, "opción no reconocida: %s\n", args[index])
			fmt.Fprintln(stderr, "uso: soptraz security-posture-report [--profile workstation-standard|workstation-shared|workstation-privileged|server|high-value] [--json]")
			return 2
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), securityPostureReportTimeout)
	defer cancel()
	report := securityposture.Collect(ctx, provider, profile)
	if jsonOutput {
		return writeJSON(stdout, report)
	}
	writeSecurityPostureReportText(stdout, report)
	return 0
}

func writeSecurityPostureReportText(w io.Writer, report securityposture.Report) {
	fmt.Fprintln(w, "INFORME DE POSTURA DE AUDITORÍA")
	fmt.Fprintf(w, "Plataforma: %s | perfil: %s\n", report.Platform, report.ProfileName)
	fmt.Fprintf(w, "Estado de consulta: %s | alcance de política: %s\n", report.CollectionStatus, valueOrUnknown(report.PolicyScope))
	fmt.Fprintln(w, "")
	for _, control := range report.Controls {
		fmt.Fprintf(w, "%s (%s)\n", control.Name, control.ID)
		fmt.Fprintf(w, "  Configuración actual: %s\n", auditPolicyStateText(control.CurrentState))
		fmt.Fprintf(w, "  Cobertura del objetivo: %s\n", recommendationCoverageText(control.RecommendationCoverage))
		fmt.Fprintf(w, "  Éxitos auditados: %s | fallos auditados: %s\n", optionalBoolText(control.SuccessAudited), optionalBoolText(control.FailureAudited))
		fmt.Fprintf(w, "  Configuración orientativa (no aplicada): éxitos %s | fallos %s\n", optionalBoolText(control.SuggestedSuccessAudit), optionalBoolText(control.SuggestedFailureAudit))
		fmt.Fprintf(w, "  Recomendación: %s\n", auditRecommendationText(control.Recommendation))
		fmt.Fprintf(w, "  Prioridad de atención: %s\n", auditPriorityText(control.Priority))
		fmt.Fprintf(w, "  Motivo: %s\n", control.Reason)
		fmt.Fprintf(w, "  Qué registra: %s\n", control.WhatItRecords)
		fmt.Fprintf(w, "  Impacto operativo: %s\n", control.OperationalImpact)
		fmt.Fprintf(w, "  Privacidad: %s\n", control.PrivacyConsiderations)
		fmt.Fprintf(w, "  Requisitos previos: %s\n\n", control.Prerequisites)
	}
	if len(report.Warnings) > 0 {
		fmt.Fprintln(w, "COBERTURA Y ADVERTENCIAS")
		for _, warning := range report.Warnings {
			fmt.Fprintf(w, "  %s\n", warning)
		}
		fmt.Fprintln(w, "")
	}
	fmt.Fprintln(w, report.ScopeNote)
	fmt.Fprintln(w, report.PrivacyNote)
	fmt.Fprintln(w, "Cambios aplicados: no | ejecución habilitada: no")
}

func recommendationCoverageText(value string) string {
	switch value {
	case securityposture.CoverageMeets:
		return "cumple la recomendación del perfil"
	case securityposture.CoveragePartial:
		return "cobertura parcial"
	case securityposture.CoverageGap:
		return "brecha: no cubre el objetivo sugerido"
	case securityposture.CoverageReview:
		return "requiere definir alcance con la empresa"
	case securityposture.CoverageOptional:
		return "opcional para este perfil"
	case securityposture.CoverageNotApplicable:
		return "no aplica al perfil"
	default:
		return "desconocida / no verificable"
	}
}

func auditPriorityText(value string) string {
	switch value {
	case securityposture.PriorityBaseline:
		return "base para este perfil"
	case securityposture.PriorityRoleSpecific:
		return "propia del rol del equipo"
	case securityposture.PriorityScopeReview:
		return "definir alcance con la empresa antes de proponer cambios"
	case securityposture.PriorityOptional:
		return "opcional; depende de la necesidad"
	case securityposture.PriorityNotApplicable:
		return "no aplica a este perfil"
	default:
		return "desconocida"
	}
}

func auditPolicyStateText(value string) string {
	switch value {
	case securityposture.StateConfigured:
		return "hay auditoría activa en al menos uno de los tipos"
	case securityposture.StateNotConfigured:
		return "no audita éxitos ni fallos"
	default:
		return "desconocido / no consultable"
	}
}

func auditRecommendationText(value string) string {
	switch value {
	case securityposture.DecisionRecommended:
		return "recomendado como base"
	case securityposture.DecisionOptional:
		return "opcional según necesidad"
	case securityposture.DecisionReviewRequired:
		return "requiere evaluación de la empresa"
	case securityposture.DecisionNotRecommended:
		return "no recomendado para este perfil"
	default:
		return "sin recomendación"
	}
}

func optionalBoolText(value *bool) string {
	if value == nil {
		return "desconocido"
	}
	if *value {
		return "sí"
	}
	return "no"
}
