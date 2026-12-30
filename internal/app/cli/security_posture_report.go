package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/contracts"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/securityposture"
)

const securityPostureReportTimeout = 10 * time.Second

func runSecurityPostureReport(args []string, stdout, stderr io.Writer) int {
	return runSecurityPostureReportWithProvider(args, stdout, stderr, securityposture.NewNativeProvider())
}

func runSecurityPostureReportWithProvider(args []string, stdout, stderr io.Writer, provider securityposture.Provider) int {
	profile := securityposture.ProfileWorkstationStandard
	organizationProfilePath := ""
	profileWasSet := false
	jsonOutput := false
	seen := map[string]bool{}
	usage := "uso: soptraz security-posture-report [--profile <id> | --organization-profile perfil.json] [--json]"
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
			if seen["--profile"] || index+1 >= len(args) || seen["--organization-profile"] {
				fmt.Fprintln(stderr, "no se puede repetir --profile ni combinarlo con --organization-profile")
				fmt.Fprintln(stderr, usage)
				return 2
			}
			seen["--profile"] = true
			profileWasSet = true
			profile = args[index+1]
			if err := securityposture.ValidateProfile(profile); err != nil {
				fmt.Fprintln(stderr, "perfil no válido; consulte los perfiles admitidos en la ayuda")
				return 2
			}
			index++
		case "--organization-profile":
			if seen["--organization-profile"] || index+1 >= len(args) || args[index+1] == "" || profileWasSet {
				fmt.Fprintln(stderr, "no se puede repetir --organization-profile ni combinarlo con --profile")
				fmt.Fprintln(stderr, usage)
				return 2
			}
			seen["--organization-profile"] = true
			organizationProfilePath = args[index+1]
			index++
		default:
			fmt.Fprintf(stderr, "opción no reconocida: %s\n", args[index])
			fmt.Fprintln(stderr, usage)
			return 2
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), securityPostureReportTimeout)
	defer cancel()
	var report securityposture.Report
	if organizationProfilePath == "" {
		report = securityposture.Collect(ctx, provider, profile)
	} else {
		raw, err := readContractFile(organizationProfilePath)
		if err != nil {
			fmt.Fprintf(stderr, "no se pudo leer el perfil empresarial: %v\n", err)
			return 1
		}
		if err := contracts.ValidateDocument("organization-security-profile", raw); err != nil {
			fmt.Fprintf(stderr, "perfil empresarial inválido: %v\n", err)
			return 2
		}
		var organization securityposture.OrganizationProfile
		if err := json.Unmarshal(raw, &organization); err != nil {
			fmt.Fprintf(stderr, "no se pudo decodificar el perfil empresarial: %v\n", err)
			return 2
		}
		var collectErr error
		report, collectErr = securityposture.CollectForOrganization(ctx, provider, organization)
		if collectErr != nil {
			fmt.Fprintf(stderr, "perfil empresarial inválido: %v\n", collectErr)
			return 2
		}
	}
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
	if report.OrganizationProfile != nil {
		organization := report.OrganizationProfile
		fmt.Fprintf(w, "Perfil empresarial: %s (ID %s, versión %s)\n", organization.Name, organization.ID, organization.Version)
		fmt.Fprintln(w, "Verificación del perfil: declarado por la empresa; no verificado contra la configuración efectiva.")
		fmt.Fprintf(w, "Contexto declarado: datos %s | medios extraíbles %s | recursos compartidos %s | registros %s\n",
			organizationDataSensitivityText(organization.Context.DataSensitivity),
			organizationRemovableMediaText(organization.Context.RemovableMediaPolicy),
			organizationSharedResourcesText(organization.Context.SharedResourceRole),
			organizationCentralLogText(organization.Context.CentralLogStrategy))
		if organization.Context.TargetCentralRetentionDays > 0 {
			fmt.Fprintf(w, "Retención central objetivo declarada: %d días (no comprobada).\n", organization.Context.TargetCentralRetentionDays)
		} else {
			fmt.Fprintln(w, "Retención central objetivo declarada: sin objetivo definido.")
		}
	}
	fmt.Fprintln(w, "")
	if len(report.OrganizationContextConsiderations) > 0 {
		fmt.Fprintln(w, "RECOMENDACIONES CONTEXTUALES PARA LA EMPRESA")
		fmt.Fprintln(w, "Son revisiones basadas en el contexto declarado; no verifican la configuración ni aplican cambios.")
		for _, item := range report.OrganizationContextConsiderations {
			fmt.Fprintf(w, "\n%s | prioridad: %s\n", item.Title, auditPriorityText(item.Priority))
			fmt.Fprintf(w, "  Contexto declarado: %s\n", item.Context)
			fmt.Fprintf(w, "  Recomendación: %s\n", item.Recommendation)
			fmt.Fprintf(w, "  Por qué importa: %s\n", item.Rationale)
			for _, step := range item.ValidationSteps {
				fmt.Fprintf(w, "  Validar: %s\n", step)
			}
			if len(item.RelatedControls) > 0 {
				fmt.Fprintf(w, "  Controles relacionados: %s\n", strings.Join(item.RelatedControls, ", "))
			}
		}
		fmt.Fprintln(w, "")
	}
	for _, control := range report.Controls {
		fmt.Fprintf(w, "%s (%s)\n", control.Name, control.ID)
		fmt.Fprintf(w, "  Configuración actual: %s\n", auditPolicyStateText(control.CurrentState))
		fmt.Fprintf(w, "  Cobertura del objetivo: %s\n", recommendationCoverageText(control.RecommendationCoverage))
		fmt.Fprintf(w, "  Éxitos auditados: %s | fallos auditados: %s\n", optionalBoolText(control.SuccessAudited), optionalBoolText(control.FailureAudited))
		fmt.Fprintf(w, "  Configuración orientativa (no aplicada): éxitos %s | fallos %s\n", optionalBoolText(control.SuggestedSuccessAudit), optionalBoolText(control.SuggestedFailureAudit))
		fmt.Fprintf(w, "  Recomendación: %s\n", auditRecommendationText(control.Recommendation))
		fmt.Fprintf(w, "  Prioridad de atención: %s\n", auditPriorityText(control.Priority))
		if control.OrganizationIntent != "" {
			fmt.Fprintf(w, "  Intención empresarial (declarada): %s | alineación: %s\n",
				organizationIntentText(control.OrganizationIntent), organizationAlignmentText(control.OrganizationAlignment))
			fmt.Fprintf(w, "  Motivo empresarial declarado: %s\n", control.OrganizationRationale)
			if control.OrganizationScopeReference != "" {
				fmt.Fprintf(w, "  Referencia lógica de alcance: %s\n", control.OrganizationScopeReference)
			}
		}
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
func organizationIntentText(value string) string {
	switch value {
	case securityposture.OrganizationIntentRequired:
		return "requerido por la empresa"
	case securityposture.OrganizationIntentPreferred:
		return "preferido por la empresa"
	case securityposture.OrganizationIntentOptional:
		return "opcional para la empresa"
	case securityposture.OrganizationIntentNotRequired:
		return "no requerido por la empresa"
	case securityposture.OrganizationIntentReview:
		return "pendiente de decisión empresarial"
	default:
		return "desconocido"
	}
}

func organizationAlignmentText(value string) string {
	switch value {
	case securityposture.OrganizationAlignmentAligned:
		return "alineado con la regla base"
	case securityposture.OrganizationAlignmentConflict:
		return "conflicto: revisar con el responsable"
	case securityposture.OrganizationAlignmentReviewRequired:
		return "requiere definir alcance y validar antes de proponer cambios"
	default:
		return "sin evaluar"
	}
}

func organizationDataSensitivityText(value string) string {
	switch value {
	case securityposture.DataSensitivityInternal:
		return "interna"
	case securityposture.DataSensitivityConfidential:
		return "confidencial"
	case securityposture.DataSensitivityRegulated:
		return "regulada"
	default:
		return "desconocida"
	}
}

func organizationRemovableMediaText(value string) string {
	switch value {
	case securityposture.RemovableMediaAllowed:
		return "permitidos"
	case securityposture.RemovableMediaRestricted:
		return "restringidos"
	case securityposture.RemovableMediaBlocked:
		return "bloqueados"
	default:
		return "desconocida"
	}
}

func organizationSharedResourcesText(value string) string {
	switch value {
	case securityposture.SharedResourcesNone:
		return "sin recursos compartidos"
	case securityposture.SharedResourcesClient:
		return "cliente de recursos compartidos"
	case securityposture.SharedResourcesHost:
		return "anfitrión de recursos compartidos"
	case securityposture.SharedResourcesBoth:
		return "cliente y anfitrión"
	default:
		return "desconocida"
	}
}

func organizationCentralLogText(value string) string {
	switch value {
	case securityposture.CentralLogLocalOnly:
		return "solo local"
	case securityposture.CentralLogCentralized:
		return "centralización declarada"
	default:
		return "desconocida"
	}
}
