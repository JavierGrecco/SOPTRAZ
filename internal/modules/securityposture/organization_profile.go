package securityposture

import (
	"fmt"
	"strings"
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

	OrganizationAlignmentAligned       = "aligned"
	OrganizationAlignmentConflict      = "conflict"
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
	SchemaVersion string                       `json:"schema_version"`
	ID            string                       `json:"id"`
	Name          string                       `json:"name"`
	Version       string                       `json:"version"`
	BaseProfile   string                       `json:"base_profile"`
	Context       OrganizationBusinessContext  `json:"context"`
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
		if character < 0x20 || character == 0x7f {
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
