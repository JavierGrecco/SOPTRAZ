package securityposture

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	OrganizationProfileSchemaVersion = "1.0.0"
	MaxOrganizationProfileBytes      = 32 * 1024

	OrganizationProfileDeclaredOnly = "declared_not_verified"

	OrganizationIntentRequired    = "required"
	OrganizationIntentPreferred   = "preferred"
	OrganizationIntentOptional    = "optional"
	OrganizationIntentNotRequired = "not_required"
	OrganizationIntentReview      = "review"

	OrganizationAlignmentAligned        = "aligned"
	OrganizationAlignmentConflict       = "conflict"
	OrganizationAlignmentReviewRequired = "review_required"

	DataSensitivityUnknown      = "unknown"
	DataSensitivityInternal     = "internal"
	DataSensitivityConfidential = "confidential"
	DataSensitivityRegulated    = "regulated"

	RemovableMediaUnknown    = "unknown"
	RemovableMediaAllowed    = "allowed"
	RemovableMediaRestricted = "restricted"
	RemovableMediaBlocked    = "blocked"

	SharedResourcesUnknown = "unknown"
	SharedResourcesNone    = "none"
	SharedResourcesClient  = "client"
	SharedResourcesHost    = "host"
	SharedResourcesBoth    = "both"

	CentralLogUnknown     = "unknown"
	CentralLogLocalOnly   = "local_only"
	CentralLogCentralized = "centralized"
)

type OrganizationBusinessContext struct {
	DataSensitivity            string `json:"data_sensitivity"`
	RemovableMediaPolicy       string `json:"removable_media_policy"`
	SharedResourceRole         string `json:"shared_resource_role"`
	CentralLogStrategy         string `json:"central_log_strategy"`
	TargetCentralRetentionDays int    `json:"target_central_retention_days"`
}

type OrganizationControlIntent struct {
	ID             string `json:"control_id"`
	Intent         string `json:"intent"`
	Rationale      string `json:"rationale"`
	ScopeReference string `json:"scope_reference,omitempty"`
}

type OrganizationProfile struct {
	SchemaVersion string                      `json:"schema_version"`
	ID            string                      `json:"id"`
	Name          string                      `json:"name"`
	Version       string                      `json:"version"`
	BaseProfile   string                      `json:"base_profile"`
	Context       OrganizationBusinessContext `json:"context"`
	Controls      []OrganizationControlIntent `json:"controls,omitempty"`
}

type OrganizationProfileSummary struct {
	ID                 string                      `json:"id"`
	Name               string                      `json:"name"`
	Version            string                      `json:"version"`
	BaseProfile        string                      `json:"base_profile"`
	Context            OrganizationBusinessContext `json:"context"`
	VerificationStatus string                      `json:"verification_status"`
}

type OrganizationContextConsideration struct {
	ID              string   `json:"id"`
	Priority        string   `json:"priority"`
	Title           string   `json:"title"`
	Context         string   `json:"context"`
	Recommendation  string   `json:"recommendation"`
	Rationale       string   `json:"rationale"`
	ValidationSteps []string `json:"validation_steps"`
	RelatedControls []string `json:"related_controls"`
}

func buildOrganizationContextConsiderations(profile *OrganizationProfile) []OrganizationContextConsideration {
	if profile == nil {
		return nil
	}
	business := profile.Context
	items := make([]OrganizationContextConsideration, 0, 4)
	sensitive := business.DataSensitivity == DataSensitivityConfidential || business.DataSensitivity == DataSensitivityRegulated
	if sensitive {
		label := "confidenciales"
		if business.DataSensitivity == DataSensitivityRegulated {
			label = "regulados"
		}
		items = append(items, OrganizationContextConsideration{
			ID: "critical-data-audit-scope", Priority: PriorityScopeReview, Title: "Delimitar la auditoría de datos críticos",
			Context:         fmt.Sprintf("La empresa declara que maneja datos %s.", label),
			Recommendation:  "Definir qué conjuntos de carpetas o recursos críticos requieren trazabilidad y aplicar un alcance selectivo. No activar auditoría global sobre todo el volumen.",
			Rationale:       "La sensibilidad declarada no identifica por sí sola qué objetos deben auditarse. El control File System necesita la subcategoría de auditoría y SACL en los objetos seleccionados; puede generar volumen y exponer rutas.",
			ValidationSteps: []string{"Aprobar una referencia lógica de alcance para los datos críticos, sin incluir rutas reales en el perfil.", "Comprobar la subcategoría efectiva y las SACL de los objetos seleccionados.", "Medir el volumen y revisar acceso, privacidad y retención antes de ampliar el alcance."},
			RelatedControls: []string{"file-system"},
		})
		switch business.CentralLogStrategy {
		case CentralLogUnknown, CentralLogLocalOnly:
			centralContext := "La estrategia de registros no está definida."
			if business.CentralLogStrategy == CentralLogLocalOnly {
				centralContext = "La empresa declara que conserva los registros solo localmente."
			}
			items = append(items, OrganizationContextConsideration{
				ID: "sensitive-data-central-logging", Priority: PriorityScopeReview, Title: "Evaluar la conservación de evidencia fuera del equipo", Context: centralContext,
				Recommendation:  "Decidir si los eventos relevantes deben enviarse a un colector o SIEM con permisos y dominio de fallo independientes del equipo.",
				Rationale:       "Los registros locales pueden desaparecer o ser alterados junto con el equipo. La sensibilidad declarada justifica evaluar la centralización, pero no demuestra que exista un colector ni impone por sí sola un plazo legal.",
				ValidationSteps: []string{"Definir qué fuentes y eventos necesita conservar la empresa.", "Verificar reenvío real, sincronización horaria, permisos del destino y alertas de pérdida de comunicación.", "Validar el plazo de retención con responsables de seguridad y, para datos regulados, con el área legal o de cumplimiento."},
				RelatedControls: []string{"logon", "audit-policy-change"},
			})
		case CentralLogCentralized:
			if business.TargetCentralRetentionDays == 0 {
				items = append(items, OrganizationContextConsideration{
					ID: "central-retention-objective", Priority: PriorityScopeReview, Title: "Definir el objetivo de retención central",
					Context:         "La empresa declara centralización, pero no definió una cantidad de días como objetivo.",
					Recommendation:  "Acordar una ventana de conservación medible y documentar qué fuentes quedan cubiertas. No adoptar un número universal sin revisar necesidades operativas y obligaciones aplicables.",
					Rationale:       "Centralizar no garantiza que los eventos se reciban ni que permanezcan disponibles durante el período requerido.",
					ValidationSteps: []string{"Definir el período con responsables de seguridad, operación y cumplimiento.", "Verificar en el colector la recepción y retención efectiva con eventos de prueba.", "Probar permisos de lectura, protección frente a borrado y alertas cuando se interrumpe el envío."},
					RelatedControls: []string{"logon", "audit-policy-change"},
				})
			} else {
				items = append(items, OrganizationContextConsideration{
					ID: "central-retention-verification", Priority: PriorityScopeReview, Title: "Verificar la retención central declarada",
					Context:         fmt.Sprintf("La empresa declara un objetivo de retención de %d días; ese objetivo aún no está verificado.", business.TargetCentralRetentionDays),
					Recommendation:  "Comprobar en el destino central que las fuentes relevantes se reciben y permanecen disponibles durante el período declarado.",
					Rationale:       "El número de días del perfil es una meta declarada, no una medición del colector ni evidencia de conservación. Para datos regulados, el plazo debe validarse con el área responsable.",
					ValidationSteps: []string{"Consultar la política efectiva de retención del colector o SIEM.", "Verificar con eventos fechados que la ventana real coincide con el objetivo.", "Documentar excepciones, fuentes no reenviadas y permisos de eliminación."},
					RelatedControls: []string{"logon", "audit-policy-change"},
				})
			}
		}
	}
	if business.RemovableMediaPolicy == RemovableMediaRestricted || business.RemovableMediaPolicy == RemovableMediaBlocked {
		label := "restringidos"
		if business.RemovableMediaPolicy == RemovableMediaBlocked {
			label = "bloqueados"
		}
		items = append(items, OrganizationContextConsideration{
			ID: "removable-media-enforcement-and-audit", Priority: PriorityScopeReview, Title: "Separar el bloqueo USB de la auditoría de uso",
			Context:         fmt.Sprintf("La empresa declara que los medios extraíbles están %s.", label),
			Recommendation:  "Verificar por separado la aplicación efectiva del bloqueo mediante GPO, MDM o Device Control y decidir si también necesita registrar conexiones, intentos o accesos a archivos.",
			Rationale:       "La declaración no verifica que la restricción esté aplicada. Un evento de conexión PnP no demuestra lectura ni copia; la auditoría de acceso a archivos requiere política y SACL aplicables.",
			ValidationSteps: []string{"Comprobar la política efectiva y su origen de administración.", "Definir qué equipos, medios y tipos de acceso deben quedar cubiertos.", "Probar conexión y acceso a archivos en un equipo de laboratorio y revisar la evidencia retenida."},
			RelatedControls: []string{"removable-storage"},
		})
	}
	if business.SharedResourceRole == SharedResourcesHost || business.SharedResourceRole == SharedResourcesBoth {
		label := "anfitrión"
		if business.SharedResourceRole == SharedResourcesBoth {
			label = "cliente y anfitrión"
		}
		items = append(items, OrganizationContextConsideration{
			ID: "shared-resource-audit-scope", Priority: PriorityScopeReview, Title: "Definir el alcance de los recursos compartidos",
			Context:         fmt.Sprintf("La empresa declara que este equipo actúa como %s de recursos compartidos.", label),
			Recommendation:  "Identificar qué recursos compartidos de negocio necesitan trazabilidad y evaluar auditoría detallada solo para esos recursos. No activar auditoría global.",
			Rationale:       "La auditoría detallada de recursos compartidos tiene sentido en equipos que realmente los hospedan y puede generar muchos eventos. El acceso a los archivos también depende de SACL, permisos y retención.",
			ValidationSteps: []string{"Confirmar el rol real del equipo y el inventario aprobado de recursos compartidos.", "Definir una referencia lógica de alcance sin registrar rutas reales en el perfil.", "Revisar permisos, SACL, volumen y retención mediante pruebas controladas."},
			RelatedControls: []string{"detailed-file-share", "file-system"},
		})
	}
	return items
}
func (profile OrganizationProfile) Validate() error {
	if profile.SchemaVersion != OrganizationProfileSchemaVersion {
		return fmt.Errorf("schema_version del perfil empresarial debe ser %q", OrganizationProfileSchemaVersion)
	}
	if !validOrganizationSlug(profile.ID) {
		return fmt.Errorf("id del perfil empresarial debe ser un identificador ASCII estable")
	}
	if !validOrganizationText(profile.Name, 3, 80) {
		return fmt.Errorf("name del perfil empresarial debe tener entre 3 y 80 caracteres sin controles")
	}
	if !validOrganizationVersion(profile.Version) {
		return fmt.Errorf("version del perfil empresarial debe usar SemVer x.y.z")
	}
	if !ValidProfile(profile.BaseProfile) {
		return fmt.Errorf("base_profile del perfil empresarial no es válido")
	}
	if !oneOf(profile.Context.DataSensitivity, DataSensitivityUnknown, DataSensitivityInternal, DataSensitivityConfidential, DataSensitivityRegulated) {
		return fmt.Errorf("data_sensitivity no es válida")
	}
	if !oneOf(profile.Context.RemovableMediaPolicy, RemovableMediaUnknown, RemovableMediaAllowed, RemovableMediaRestricted, RemovableMediaBlocked) {
		return fmt.Errorf("removable_media_policy no es válida")
	}
	if !oneOf(profile.Context.SharedResourceRole, SharedResourcesUnknown, SharedResourcesNone, SharedResourcesClient, SharedResourcesHost, SharedResourcesBoth) {
		return fmt.Errorf("shared_resource_role no es válido")
	}
	if !oneOf(profile.Context.CentralLogStrategy, CentralLogUnknown, CentralLogLocalOnly, CentralLogCentralized) {
		return fmt.Errorf("central_log_strategy no es válida")
	}
	if profile.Context.TargetCentralRetentionDays < 0 || profile.Context.TargetCentralRetentionDays > 3650 {
		return fmt.Errorf("target_central_retention_days debe estar entre 0 y 3650")
	}
	if profile.Context.TargetCentralRetentionDays > 0 && profile.Context.CentralLogStrategy != CentralLogCentralized {
		return fmt.Errorf("la retención central objetivo requiere central_log_strategy centralized")
	}
	if len(profile.Controls) > len(policyDefinitions) {
		return fmt.Errorf("el perfil empresarial contiene más controles que los admitidos")
	}

	seen := make(map[string]struct{}, len(profile.Controls))
	for _, control := range profile.Controls {
		if !knownPolicyID(control.ID) {
			return fmt.Errorf("control_id empresarial desconocido %q", control.ID)
		}
		if _, exists := seen[control.ID]; exists {
			return fmt.Errorf("control_id empresarial duplicado %q", control.ID)
		}
		seen[control.ID] = struct{}{}
		if !oneOf(control.Intent, OrganizationIntentRequired, OrganizationIntentPreferred, OrganizationIntentOptional, OrganizationIntentNotRequired, OrganizationIntentReview) {
			return fmt.Errorf("intent empresarial no válido para %s", control.ID)
		}
		if !validOrganizationText(control.Rationale, 10, 400) {
			return fmt.Errorf("rationale empresarial debe tener entre 10 y 400 caracteres sin controles")
		}
		if control.ScopeReference != "" && !validOrganizationSlug(control.ScopeReference) {
			return fmt.Errorf("scope_reference de %s debe ser un identificador lógico ASCII", control.ID)
		}
		if organizationScopeSensitive(control.ID) &&
			(control.Intent == OrganizationIntentRequired || control.Intent == OrganizationIntentPreferred) &&
			control.ScopeReference == "" {
			return fmt.Errorf("el control %s requiere scope_reference antes de declararse required o preferred", control.ID)
		}
	}
	return nil
}

func organizationScopeSensitive(id string) bool {
	switch id {
	case "file-system", "removable-storage", "wfp-connection", "detailed-file-share":
		return true
	default:
		return false
	}
}

func organizationIntentAlignment(intent OrganizationControlIntent, baseDecision string) string {
	switch intent.Intent {
	case OrganizationIntentReview:
		return OrganizationAlignmentReviewRequired
	case OrganizationIntentRequired, OrganizationIntentPreferred:
		if organizationScopeSensitive(intent.ID) || baseDecision == DecisionReviewRequired {
			return OrganizationAlignmentReviewRequired
		}
		if baseDecision == DecisionNotRecommended || baseDecision == DecisionOptional {
			return OrganizationAlignmentConflict
		}
	case OrganizationIntentOptional, OrganizationIntentNotRequired:
		if baseDecision == DecisionRecommended {
			return OrganizationAlignmentConflict
		}
	}
	return OrganizationAlignmentAligned
}

func validOrganizationSlug(value string) bool {
	if len(value) < 3 || len(value) > 80 {
		return false
	}
	previousSeparator := true
	for index := 0; index < len(value); index++ {
		character := value[index]
		switch {
		case character >= 'a' && character <= 'z', character >= '0' && character <= '9':
			previousSeparator = false
		case (character == '-' || character == '.') && !previousSeparator && index < len(value)-1:
			previousSeparator = true
		default:
			return false
		}
	}
	return !previousSeparator
}

func validOrganizationVersion(value string) bool {
	if value == "" || len(value) > 32 {
		return false
	}
	parts := strings.Split(value, ".")
	if len(parts) != 3 {
		return false
	}
	for _, part := range parts {
		if part == "" || (len(part) > 1 && part[0] == '0') {
			return false
		}
		for _, character := range part {
			if character < '0' || character > '9' {
				return false
			}
		}
	}
	return true
}

func validOrganizationText(value string, minimum, maximum int) bool {
	if !utf8.ValidString(value) {
		return false
	}
	length := len([]rune(value))
	if length < minimum || length > maximum || strings.TrimSpace(value) != value {
		return false
	}
	for _, character := range value {
		// Reject control and Unicode format characters (including bidi overrides
		// and invisible separators) so profile text renders consistently in reports.
		if unicode.IsControl(character) || unicode.In(character, unicode.Categories["Cf"]) {
			return false
		}
	}
	return true
}

func oneOf(value string, allowed ...string) bool {
	for _, candidate := range allowed {
		if value == candidate {
			return true
		}
	}
	return false
}
