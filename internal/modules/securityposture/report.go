// Package securityposture evaluates observable audit-policy coverage without
// changing operating-system configuration.
package securityposture

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sort"
	"strings"
	"time"
)

const (
	SchemaVersion = "1.2.0"

	StatusOK               = "ok"
	StatusPartial          = "partial"
	StatusUnavailable      = "unavailable"
	StatusUnsupported      = "unsupported"
	StatusPermissionDenied = "permission_denied"
	StatusTimedOut         = "timed_out"

	ObservationKnown   = "observed"
	ObservationUnknown = "unknown"

	StateConfigured    = "configured"
	StateNotConfigured = "not_configured"
	StateUnknown       = "unknown"

	DecisionRecommended    = "recommended"
	DecisionOptional       = "optional"
	DecisionReviewRequired = "review_required"
	DecisionNotRecommended = "not_recommended"

	CoverageMeets         = "meets_recommendation"
	CoveragePartial       = "partial"
	CoverageGap           = "gap"
	CoverageReview        = "review_required"
	CoverageOptional      = "optional"
	CoverageNotApplicable = "not_applicable"
	CoverageUnknown       = "unknown"

	PriorityBaseline      = "baseline"
	PriorityRoleSpecific  = "role_specific"
	PriorityScopeReview   = "scope_review"
	PriorityOptional      = "optional"
	PriorityNotApplicable = "not_applicable"

	ProfileWorkstationStandard   = "workstation-standard"
	ProfileWorkstationShared     = "workstation-shared"
	ProfileWorkstationPrivileged = "workstation-privileged"
	ProfileServer                = "server"
	ProfileHighValue             = "high-value"
)

var (
	ErrUnsupported      = errors.New("security posture provider unsupported")
	ErrUnavailable      = errors.New("security posture provider unavailable")
	ErrPermissionDenied = errors.New("security posture permission denied")
)

type Provider interface {
	Snapshot(context.Context) (Snapshot, error)
}

type PolicyObservation struct {
	ID             string `json:"id"`
	SuccessAudited *bool  `json:"success_audited,omitempty"`
	FailureAudited *bool  `json:"failure_audited,omitempty"`
	Status         string `json:"status"`
}

type Snapshot struct {
	Source           string              `json:"source"`
	PolicyScope      string              `json:"policy_scope"`
	CollectionStatus string              `json:"collection_status"`
	Policies         []PolicyObservation `json:"policies"`
	Warnings         []string            `json:"warnings"`
}

type Control struct {
	ID                         string `json:"id"`
	Name                       string `json:"name"`
	CurrentState               string `json:"current_state"`
	RecommendationCoverage     string `json:"recommendation_coverage"`
	SuccessAudited             *bool  `json:"success_audited,omitempty"`
	FailureAudited             *bool  `json:"failure_audited,omitempty"`
	Recommendation             string `json:"recommendation"`
	Priority                   string `json:"priority"`
	Reason                     string `json:"reason"`
	WhatItRecords              string `json:"what_it_records"`
	OperationalImpact          string `json:"operational_impact"`
	PrivacyConsiderations      string `json:"privacy_considerations"`
	Prerequisites              string `json:"prerequisites"`
	SuggestedSuccessAudit      *bool  `json:"suggested_success_audit,omitempty"`
	SuggestedFailureAudit      *bool  `json:"suggested_failure_audit,omitempty"`
	OrganizationIntent         string `json:"organization_intent,omitempty"`
	OrganizationAlignment      string `json:"organization_alignment,omitempty"`
	OrganizationRationale      string `json:"organization_rationale,omitempty"`
	OrganizationScopeReference string `json:"organization_scope_reference,omitempty"`
}

type Report struct {
	SchemaVersion                     string                             `json:"schema_version"`
	GeneratedAt                       time.Time                          `json:"generated_at"`
	Platform                          string                             `json:"platform"`
	Profile                           string                             `json:"profile"`
	ProfileName                       string                             `json:"profile_name"`
	Source                            string                             `json:"source,omitempty"`
	PolicyScope                       string                             `json:"policy_scope,omitempty"`
	CollectionStatus                  string                             `json:"collection_status"`
	Controls                          []Control                          `json:"controls"`
	Warnings                          []string                           `json:"warnings"`
	ExecutionEnabled                  bool                               `json:"execution_enabled"`
	MutationsApplied                  bool                               `json:"mutations_applied"`
	ScopeNote                         string                             `json:"scope_note"`
	PrivacyNote                       string                             `json:"privacy_note"`
	OrganizationProfile               *OrganizationProfileSummary        `json:"organization_profile,omitempty"`
	OrganizationContextConsiderations []OrganizationContextConsideration `json:"organization_context_considerations,omitempty"`
}

type policyDefinition struct {
	id                    string
	name                  string
	what                  string
	operationalImpact     string
	privacyConsiderations string
	prerequisites         string
}

var policyDefinitions = []policyDefinition{
	{id: "logon", name: "Inicio de sesión", what: "Intentos de inicio de sesión correctos y fallidos; incluye distintos tipos de logon, no solo sesiones interactivas.", operationalImpact: "Volumen bajo a moderado según servicios, autenticación de red y frecuencia de sesiones.", privacyConsiderations: "Puede registrar cuentas, tipos de inicio y datos de origen cuando el evento los expone.", prerequisites: "Revisar tamaño/retención del canal Security y quién puede leerlo."},
	{id: "logoff", name: "Cierre de sesión", what: "Cierres de sesión y cierres iniciados por el usuario.", operationalImpact: "Volumen normalmente bajo a moderado; depende de sesiones y servicios.", privacyConsiderations: "Permite correlacionar duración y actividad de sesiones de usuarios.", prerequisites: "Debe existir una política de retención suficiente para el período que la empresa desea investigar."},
	{id: "account-lockout", name: "Bloqueo de cuentas", what: "Bloqueos de cuentas después de intentos fallidos según las directivas de cuenta.", operationalImpact: "Volumen normalmente bajo; puede crecer durante errores de credenciales o incidentes.", privacyConsiderations: "Expone nombres/SID de cuentas afectadas y señales de autenticación.", prerequisites: "Correlacionar con la política de bloqueo y distinguir errores legítimos de intentos hostiles."},
	{id: "special-logon", name: "Inicio de sesión especial", what: "Sesiones a las que se asignan privilegios especiales.", operationalImpact: "Volumen normalmente bajo; requiere interpretar identidades de sistema y administradores.", privacyConsiderations: "Puede mostrar cuentas privilegiadas y contexto de sesión.", prerequisites: "Mantener una lista organizacional de administradores y cuentas de servicio autorizadas."},
	{id: "other-logon", name: "Otros eventos de inicio/cierre", what: "Otros eventos relacionados con inicio y cierre de sesión que no pertenecen a las subcategorías principales.", operationalImpact: "Variable según características de Windows y servicios instalados.", privacyConsiderations: "Puede ampliar el registro de actividad de autenticación.", prerequisites: "Revisar ejemplos y volumen del entorno antes de definir retención."},
	{id: "user-account-management", name: "Administración de cuentas de usuario", what: "Creación, habilitación, deshabilitación, eliminación y cambios de cuentas de usuario.", operationalImpact: "Volumen bajo en equipos estables; aumenta durante altas/bajas o administración masiva.", privacyConsiderations: "Incluye identidades y cambios de cuenta. No publicar el inventario completo automáticamente.", prerequisites: "Comparar los cambios con un responsable y un inventario de cuentas autorizadas."},
	{id: "security-group-management", name: "Administración de grupos de seguridad", what: "Cambios de membresía y administración de grupos de seguridad.", operationalImpact: "Volumen bajo a moderado, mayor en equipos administrados centralmente.", privacyConsiderations: "Puede mostrar qué identidades reciben permisos o privilegios.", prerequisites: "Definir grupos administrativos permitidos y registrar cambios aprobados."},
	{id: "audit-policy-change", name: "Cambios de política de auditoría", what: "Cambios en la propia política de auditoría.", operationalImpact: "Volumen normalmente bajo.", privacyConsiderations: "Registra cambios de controles de seguridad; acceso restringido recomendado.", prerequisites: "Asegurar retención y, en equipos críticos, envío de eventos a un destino separado."},
	{id: "process-creation", name: "Creación de procesos", what: "Inicio de procesos en el equipo. La línea de comandos es una opción de política separada y no se consulta ni se activa aquí.", operationalImpact: "Puede generar volumen alto en estaciones activas y servidores.", privacyConsiderations: "Identifica procesos/usuarios y, si se habilita otra opción, los argumentos pueden contener secretos.", prerequisites: "Dimensionar almacenamiento, acceso y retención. No habilitar captura de línea de comandos sin evaluación independiente."},
	{id: "file-system", name: "Acceso al sistema de archivos", what: "Accesos auditables a archivos/directorios, únicamente cuando existen SACL aplicables a los objetos.", operationalImpact: "Puede ser muy alto si se aplica a muchos archivos o a todo el volumen.", privacyConsiderations: "Puede registrar nombres/rutas de archivos personales o comerciales y patrones de trabajo.", prerequisites: "Seleccionar carpetas críticas, diseñar SACL y probar volumen. La política sola no configura SACL ni garantiza eventos por archivo."},
	{id: "removable-storage", name: "Acceso a almacenamiento extraíble", what: "Accesos a objetos del sistema de archivos en medios extraíbles.", operationalImpact: "Puede generar numerosos eventos mientras se usan unidades extraíbles.", privacyConsiderations: "Puede registrar operaciones sobre archivos y medios; limitar acceso y retención.", prerequisites: "Confirmar si la empresa permite USB, qué medios cubre y cómo conservar eventos. Conectar un USB no equivale a copiar archivos."},
	{id: "wfp-connection", name: "Conexiones de Windows Filtering Platform", what: "Conexiones permitidas/bloqueadas, listeners y binds que Windows audita a través de WFP.", operationalImpact: "Potencialmente alto, especialmente al auditar conexiones permitidas.", privacyConsiderations: "Puede incluir aplicación/PID, IP, puertos y protocolo; son datos de actividad y red.", prerequisites: "Definir necesidad, filtros, retención y centralización. Una conexión no demuestra contenido transferido ni exfiltración."},
	{id: "detailed-file-share", name: "Acceso detallado a recursos compartidos", what: "Comprobaciones detalladas de acceso a objetos dentro de recursos compartidos.", operationalImpact: "Puede ser alto en servidores de archivos con muchas operaciones.", privacyConsiderations: "Puede revelar identidades, recursos compartidos y rutas de datos empresariales.", prerequisites: "Aplicar solo en servidores/recursos definidos y dimensionar el volumen antes de habilitar."},
}

type policyRule struct {
	decision string
	priority string
	reason   string
}

func ValidProfile(profile string) bool {
	switch profile {
	case ProfileWorkstationStandard, ProfileWorkstationShared, ProfileWorkstationPrivileged, ProfileServer, ProfileHighValue:
		return true
	default:
		return false
	}
}

func ProfileName(profile string) string {
	switch profile {
	case ProfileWorkstationStandard:
		return "Estación de trabajo estándar"
	case ProfileWorkstationShared:
		return "Estación compartida / mostrador"
	case ProfileWorkstationPrivileged:
		return "Estación privilegiada"
	case ProfileServer:
		return "Servidor / equipo de servicio"
	case ProfileHighValue:
		return "Equipo de información crítica"
	default:
		return "Perfil desconocido"
	}
}

func defaultProfileRule(id, profile string) policyRule {
	switch id {
	case "logon", "logoff", "account-lockout", "special-logon", "user-account-management", "security-group-management", "audit-policy-change":
		return policyRule{decision: DecisionRecommended, priority: PriorityBaseline, reason: "Aporta trazabilidad básica de autenticación, identidades y cambios de seguridad en equipos de negocio."}
	case "other-logon":
		return policyRule{decision: DecisionOptional, priority: PriorityOptional, reason: "Amplía el contexto de autenticación; revisar los eventos concretos y la retención del entorno."}
	case "process-creation":
		switch profile {
		case ProfileWorkstationPrivileged, ProfileServer, ProfileHighValue:
			return policyRule{decision: DecisionRecommended, priority: PriorityRoleSpecific, reason: "Este rol maneja privilegios o datos de mayor impacto; registrar creación de procesos puede ayudar a investigar ejecuciones."}
		case ProfileWorkstationShared:
			return policyRule{decision: DecisionReviewRequired, priority: PriorityScopeReview, reason: "Puede mejorar la trazabilidad de una estación compartida, pero debe evaluarse volumen, sesión y privacidad."}
		default:
			return policyRule{decision: DecisionOptional, priority: PriorityOptional, reason: "Puede ayudar en investigaciones, pero genera más eventos que la auditoría básica de autenticación."}
		}
	case "file-system":
		return policyRule{decision: DecisionReviewRequired, priority: PriorityScopeReview, reason: "La necesidad depende de qué carpetas críticas deben auditarse y de las SACL existentes; no se recomienda una auditoría global."}
	case "removable-storage":
		return policyRule{decision: DecisionReviewRequired, priority: PriorityScopeReview, reason: "La decisión depende de si la empresa permite USB y necesita registrar accesos a medios; puede generar un volumen alto."}
	case "wfp-connection":
		switch profile {
		case ProfileWorkstationPrivileged, ProfileServer, ProfileHighValue:
			return policyRule{decision: DecisionReviewRequired, priority: PriorityScopeReview, reason: "Puede ser útil para investigar conexiones por aplicación, pero la auditoría de conexiones permitidas puede generar mucho volumen."}
		default:
			return policyRule{decision: DecisionOptional, priority: PriorityOptional, reason: "Reservar para equipos con una necesidad concreta de trazabilidad de red y capacidad de retención."}
		}
	case "detailed-file-share":
		switch profile {
		case ProfileServer, ProfileHighValue:
			return policyRule{decision: DecisionReviewRequired, priority: PriorityScopeReview, reason: "Evaluar en servidores que compartan información sensible y seleccionar los recursos que requieren auditoría."}
		default:
			return policyRule{decision: DecisionNotRecommended, priority: PriorityNotApplicable, reason: "No suele aportar valor en una estación que no hospeda recursos compartidos de negocio."}
		}
	default:
		return policyRule{decision: DecisionReviewRequired, priority: PriorityScopeReview, reason: "No hay una regla de recomendación validada para este control y perfil."}
	}
}

func suggestedAuditFlags(id, profile string) (*bool, *bool) {
	flag := func(value bool) *bool { return &value }
	switch id {
	case "logon":
		return flag(true), flag(true)
	case "logoff":
		return flag(true), flag(false)
	case "account-lockout":
		return flag(false), flag(true)
	case "special-logon":
		return flag(true), flag(false)
	case "user-account-management", "security-group-management", "audit-policy-change":
		return flag(true), flag(true)
	case "process-creation":
		if profile == ProfileWorkstationPrivileged || profile == ProfileServer || profile == ProfileHighValue {
			return flag(true), flag(false)
		}
	case "file-system", "removable-storage", "wfp-connection", "detailed-file-share":
		// These controls need explicit business scope, volume estimates, and a
		// privacy/retention decision. A role alone is not enough to propose flags.
	}
	return nil, nil
}

func currentStateForObservation(observation PolicyObservation) string {
	if observation.Status != ObservationKnown || observation.SuccessAudited == nil || observation.FailureAudited == nil {
		return StateUnknown
	}
	if *observation.SuccessAudited || *observation.FailureAudited {
		return StateConfigured
	}
	return StateNotConfigured
}

func recommendationCoverage(observation PolicyObservation, rule policyRule, suggestedSuccess, suggestedFailure *bool) string {
	if observation.Status != ObservationKnown || observation.SuccessAudited == nil || observation.FailureAudited == nil {
		return CoverageUnknown
	}
	if rule.decision == DecisionNotRecommended {
		return CoverageNotApplicable
	}
	if suggestedSuccess == nil && suggestedFailure == nil {
		if rule.decision == DecisionReviewRequired {
			return CoverageReview
		}
		return CoverageOptional
	}
	required := 0
	covered := 0
	if suggestedSuccess != nil && *suggestedSuccess {
		required++
		if *observation.SuccessAudited {
			covered++
		}
	}
	if suggestedFailure != nil && *suggestedFailure {
		required++
		if *observation.FailureAudited {
			covered++
		}
	}
	if required == 0 {
		return CoverageOptional
	}
	switch {
	case covered == required:
		return CoverageMeets
	case covered > 0:
		return CoveragePartial
	default:
		return CoverageGap
	}
}

func Collect(ctx context.Context, provider Provider, profile string) Report {
	return collect(ctx, provider, profile, nil)
}

func CollectForOrganization(ctx context.Context, provider Provider, profile OrganizationProfile) (Report, error) {
	if err := profile.Validate(); err != nil {
		return Report{}, err
	}
	return collect(ctx, provider, profile.BaseProfile, &profile), nil
}

func collect(ctx context.Context, provider Provider, profile string, organization *OrganizationProfile) Report {
	if !ValidProfile(profile) {
		profile = ProfileWorkstationStandard
	}
	report := Report{
		SchemaVersion:    SchemaVersion,
		GeneratedAt:      time.Now().UTC().Round(0),
		Platform:         runtime.GOOS,
		Profile:          profile,
		ProfileName:      ProfileName(profile),
		CollectionStatus: StatusUnavailable,
		Controls:         make([]Control, 0, len(policyDefinitions)),
		Warnings:         []string{},
		ExecutionEnabled: false,
		MutationsApplied: false,
		ScopeNote:        "Primera etapa: consulta de solo lectura de la política de auditoría del sistema. No consulta el historial del canal Security, políticas específicas por usuario, SACL por archivo, configuración/retención del canal, GPO/MDM de origen ni evidencia centralizada. El estado de política no demuestra que cada evento se haya generado o conservado.",
		PrivacyNote:      "La captura de postura no lee nombres de usuario, SID, rutas, mensajes de eventos, argumentos de procesos ni contenido de archivos. Las recomendaciones explican qué datos podría generar cada política; compartir el informe requiere revisión de la organización.",
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		report.CollectionStatus = StatusTimedOut
		if errors.Is(err, context.Canceled) {
			report.CollectionStatus = StatusUnavailable
		}
		report.Warnings = append(report.Warnings, "La consulta fue interrumpida antes de leer la política.")
		return buildControlsWithOrganization(report, nil, organization)
	}
	if provider == nil {
		report.Warnings = append(report.Warnings, "No hay un adaptador de postura de auditoría disponible.")
		return buildControlsWithOrganization(report, nil, organization)
	}
	snapshot, err := provider.Snapshot(ctx)
	if err != nil {
		switch {
		case errors.Is(err, ErrUnsupported):
			report.CollectionStatus = StatusUnsupported
			report.Warnings = append(report.Warnings, "Este sistema todavía no dispone de un adaptador nativo de postura de auditoría.")
		case errors.Is(err, ErrPermissionDenied):
			report.CollectionStatus = StatusPermissionDenied
			report.Warnings = append(report.Warnings, "Windows denegó la consulta de política de auditoría. SOPTRAZ no elevó privilegios ni modificó permisos.")
		case errors.Is(err, context.DeadlineExceeded):
			report.CollectionStatus = StatusTimedOut
			report.Warnings = append(report.Warnings, "Se agotó el tiempo límite de consulta.")
		default:
			report.CollectionStatus = StatusUnavailable
			report.Warnings = append(report.Warnings, "No se pudo consultar la política de auditoría del sistema.")
		}
		return buildControlsWithOrganization(report, nil, organization)
	}

	report.Source = sanitize(snapshot.Source, 96)
	report.PolicyScope = sanitize(snapshot.PolicyScope, 64)
	report.CollectionStatus = validStatus(snapshot.CollectionStatus)
	if report.CollectionStatus == "" {
		report.CollectionStatus = StatusUnavailable
	}
	for _, warning := range snapshot.Warnings {
		warning = sanitize(warning, 300)
		if warning != "" {
			report.Warnings = append(report.Warnings, warning)
		}
	}
	observations := make(map[string]PolicyObservation, len(snapshot.Policies))
	duplicates := make(map[string]bool)
	unknownObservation := false
	for _, observation := range snapshot.Policies {
		if !knownPolicyID(observation.ID) {
			continue
		}
		if duplicates[observation.ID] {
			continue
		}
		if _, duplicate := observations[observation.ID]; duplicate {
			duplicates[observation.ID] = true
			unknownObservation = true
			delete(observations, observation.ID)
			report.Warnings = append(report.Warnings, "La fuente devolvió una subcategoría duplicada; se conserva como desconocida.")
			continue
		}
		if observation.Status != ObservationKnown || observation.SuccessAudited == nil || observation.FailureAudited == nil {
			unknownObservation = true
			observations[observation.ID] = PolicyObservation{ID: observation.ID, Status: ObservationUnknown}
			continue
		}
		success := *observation.SuccessAudited
		failure := *observation.FailureAudited
		observations[observation.ID] = PolicyObservation{
			ID: observation.ID, SuccessAudited: &success, FailureAudited: &failure, Status: ObservationKnown,
		}
	}
	if (len(observations) != len(policyDefinitions) || unknownObservation) && report.CollectionStatus == StatusOK {
		report.CollectionStatus = StatusPartial
	}
	return buildControlsWithOrganization(report, observations, organization)
}

func buildControls(report Report, observations map[string]PolicyObservation) Report {
	return buildControlsWithOrganization(report, observations, nil)
}

func buildControlsWithOrganization(report Report, observations map[string]PolicyObservation, organization *OrganizationProfile) Report {
	intents := make(map[string]OrganizationControlIntent)
	if organization != nil {
		report.OrganizationProfile = &OrganizationProfileSummary{
			ID:                 organization.ID,
			Name:               sanitize(organization.Name, 80),
			Version:            organization.Version,
			BaseProfile:        organization.BaseProfile,
			Context:            organization.Context,
			VerificationStatus: OrganizationProfileDeclaredOnly,
		}
		report.OrganizationContextConsiderations = buildOrganizationContextConsiderations(organization)
		for _, intent := range organization.Controls {
			intents[intent.ID] = intent
		}
	}
	for _, definition := range policyDefinitions {
		observation, exists := observations[definition.id]
		if !exists {
			observation = PolicyObservation{ID: definition.id, Status: ObservationUnknown}
		}
		rule := defaultProfileRule(definition.id, report.Profile)
		suggestedSuccess, suggestedFailure := suggestedAuditFlags(definition.id, report.Profile)
		control := Control{
			ID:                     definition.id,
			Name:                   definition.name,
			CurrentState:           currentStateForObservation(observation),
			RecommendationCoverage: recommendationCoverage(observation, rule, suggestedSuccess, suggestedFailure),
			SuccessAudited:         cloneBool(observation.SuccessAudited),
			FailureAudited:         cloneBool(observation.FailureAudited),
			Recommendation:         rule.decision,
			Priority:               rule.priority,
			Reason:                 rule.reason,
			WhatItRecords:          definition.what,
			OperationalImpact:      definition.operationalImpact,
			PrivacyConsiderations:  definition.privacyConsiderations,
			Prerequisites:          definition.prerequisites,
			SuggestedSuccessAudit:  suggestedSuccess,
			SuggestedFailureAudit:  suggestedFailure,
		}
		if intent, declared := intents[definition.id]; declared {
			control.OrganizationIntent = intent.Intent
			control.OrganizationAlignment = organizationIntentAlignment(intent, rule.decision)
			control.OrganizationRationale = sanitize(intent.Rationale, 400)
			control.OrganizationScopeReference = intent.ScopeReference
			if control.OrganizationAlignment == OrganizationAlignmentConflict {
				report.Warnings = append(report.Warnings, fmt.Sprintf(
					"La intención empresarial para %s entra en conflicto con la regla base del perfil %s; requiere revisión del responsable.",
					definition.name, report.ProfileName,
				))
			}
		}
		report.Controls = append(report.Controls, control)
	}
	sort.Slice(report.Controls, func(i, j int) bool {
		left, right := report.Controls[i], report.Controls[j]
		leftRank, rightRank := priorityRank(left.Priority), priorityRank(right.Priority)
		if leftRank != rightRank {
			return leftRank < rightRank
		}
		return left.ID < right.ID
	})
	return report
}
func priorityRank(priority string) int {
	switch priority {
	case PriorityBaseline:
		return 0
	case PriorityRoleSpecific:
		return 1
	case PriorityScopeReview:
		return 2
	case PriorityOptional:
		return 3
	case PriorityNotApplicable:
		return 4
	default:
		return 5
	}
}

func knownPolicyID(id string) bool {
	for _, definition := range policyDefinitions {
		if definition.id == id {
			return true
		}
	}
	return false
}

func cloneBool(value *bool) *bool {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func validStatus(value string) string {
	switch value {
	case StatusOK, StatusPartial, StatusUnavailable, StatusUnsupported, StatusPermissionDenied, StatusTimedOut:
		return value
	default:
		return ""
	}
}

func sanitize(value string, maximum int) string {
	var builder strings.Builder
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			continue
		}
		if builder.Len() >= maximum {
			break
		}
		builder.WriteRune(r)
	}
	return strings.TrimSpace(builder.String())
}

func ValidateProfile(profile string) error {
	if !ValidProfile(profile) {
		return fmt.Errorf("perfil no reconocido %q", profile)
	}
	return nil
}
