package intervention

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

const (
	RiskOverrideSchemaVersion = "1.0.0"
	MaxRiskOverrideLifetime   = 5 * time.Minute
)

var (
	ErrInvalidRiskOverride       = errors.New("autorización de riesgo inválida")
	ErrRiskOverrideExpired       = errors.New("la autorización de riesgo venció")
	ErrRiskOverrideScopeMismatch = errors.New("la autorización no corresponde al plan, objetivo o hallazgos actuales")
	ErrRiskOverrideConfirmation  = errors.New("la confirmación escrita no coincide con la operación")
)

var (
	riskOverrideIDPattern = regexp.MustCompile("^risk-[a-z0-9][a-z0-9-]{6,120}$")
	riskOverrideToken     = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._:-]{2,159}$")
	riskOverrideAction    = regexp.MustCompile("^soptraz\\.[a-z0-9]+([.-][a-z0-9]+)*$")
	riskOverrideSemver    = regexp.MustCompile("^(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)(-((0|[1-9][0-9]*|[0-9A-Za-z-]*[A-Za-z-][0-9A-Za-z-]*)(\\.(0|[1-9][0-9]*|[0-9A-Za-z-]*[A-Za-z-][0-9A-Za-z-]*))*))?(\\+[0-9A-Za-z-]+(\\.[0-9A-Za-z-]+)*)?$")
	riskOverrideFinding   = regexp.MustCompile("^[a-z][a-z0-9._-]{2,159}$")
	riskOverrideDigest    = regexp.MustCompile("^sha256:[a-f0-9]{64}$")
)

// RiskOverrideAuthorization acknowledges explicitly overrideable findings for
// one operation. It is bound to an intervention, action, target, plan digest,
// technician and short validity window.
//
// This value is not proof of identity, a signature, an audit event or permission
// to bypass data-integrity checks. Callers must persist the grant in the audit
// store and revalidate the bound plan immediately before using it.
type RiskOverrideAuthorization struct {
	SchemaVersion      string    `json:"schemaVersion"`
	AuthorizationID    string    `json:"authorizationId"`
	InterventionID     string    `json:"interventionId"`
	ActionID           string    `json:"actionId"`
	ActionVersion      string    `json:"actionVersion"`
	TargetIdentity     string    `json:"targetIdentity"`
	PlanDigest         string    `json:"planDigest"`
	TechnicianID       string    `json:"technicianId"`
	Reason             string    `json:"reason"`
	AcceptedFindingIDs []string  `json:"acceptedFindingIds"`
	TypedConfirmation  string    `json:"typedConfirmation"`
	AuthorizedAt       time.Time `json:"authorizedAt"`
	ExpiresAt          time.Time `json:"expiresAt"`
}

// RiskOverrideContext is freshly assembled from the current intervention,
// proposed action, target, plan and the findings eligible for operator override.
type RiskOverrideContext struct {
	InterventionID         string
	ActionID               string
	ActionVersion          string
	TargetIdentity         string
	PlanDigest             string
	OverrideableFindingIDs []string
	RequiredConfirmation   string
}

// ValidateFor rejects stale, over-broad, expired or mismatched authorizations.
// Accepted finding IDs must equal the complete current set of overrideable
// findings; a new finding requires a new human decision.
func (authorization RiskOverrideAuthorization) ValidateFor(
	context RiskOverrideContext,
	now time.Time,
) error {
	invalid := func(reason string) error {
		return fmt.Errorf("%w: %s", ErrInvalidRiskOverride, reason)
	}

	if authorization.SchemaVersion != RiskOverrideSchemaVersion {
		return invalid("versión de esquema no soportada")
	}
	if !riskOverrideIDPattern.MatchString(authorization.AuthorizationID) {
		return invalid("authorizationId inválido")
	}
	if !validRiskOverrideToken(authorization.InterventionID) ||
		!validRiskOverrideToken(authorization.TechnicianID) ||
		!validRiskOverrideToken(authorization.TargetIdentity) {
		return invalid("interventionId, technicianId o targetIdentity inválido")
	}
	if !riskOverrideAction.MatchString(authorization.ActionID) {
		return invalid("actionId inválido")
	}
	if !riskOverrideSemver.MatchString(authorization.ActionVersion) || len(authorization.ActionVersion) > 80 {
		return invalid("actionVersion debe usar SemVer 2.0.0")
	}
	if !riskOverrideDigest.MatchString(authorization.PlanDigest) {
		return invalid("planDigest debe ser sha256 seguido de 64 caracteres hexadecimales minúsculos")
	}
	if len(strings.TrimSpace(authorization.Reason)) < 20 || len(authorization.Reason) > 1000 {
		return invalid("reason debe explicar el riesgo y tener entre 20 y 1000 bytes")
	}
	if len(authorization.AcceptedFindingIDs) == 0 || len(authorization.AcceptedFindingIDs) > 64 {
		return invalid("acceptedFindingIds debe contener entre uno y 64 hallazgos")
	}
	if authorization.AuthorizedAt.IsZero() || authorization.ExpiresAt.IsZero() || now.IsZero() {
		return invalid("las marcas de tiempo son obligatorias")
	}
	if !authorization.ExpiresAt.After(authorization.AuthorizedAt) ||
		authorization.ExpiresAt.Sub(authorization.AuthorizedAt) > MaxRiskOverrideLifetime {
		return invalid("la autorización debe vencer dentro de los cinco minutos posteriores a su emisión")
	}
	if now.Before(authorization.AuthorizedAt.Add(-30 * time.Second)) {
		return invalid("la hora de autorización está demasiado adelantada respecto del reloj actual")
	}
	if !now.Before(authorization.ExpiresAt) {
		return ErrRiskOverrideExpired
	}

	seen := make(map[string]struct{}, len(authorization.AcceptedFindingIDs))
	for _, findingID := range authorization.AcceptedFindingIDs {
		if !riskOverrideFinding.MatchString(findingID) {
			return invalid("acceptedFindingIds contiene un identificador inválido")
		}
		if _, exists := seen[findingID]; exists {
			return invalid("acceptedFindingIds contiene duplicados")
		}
		seen[findingID] = struct{}{}
	}

	if context.RequiredConfirmation == "" ||
		authorization.TypedConfirmation != context.RequiredConfirmation {
		return ErrRiskOverrideConfirmation
	}
	if authorization.InterventionID != context.InterventionID ||
		authorization.ActionID != context.ActionID ||
		authorization.ActionVersion != context.ActionVersion ||
		authorization.TargetIdentity != context.TargetIdentity ||
		authorization.PlanDigest != context.PlanDigest {
		return ErrRiskOverrideScopeMismatch
	}

	currentFindings := make(map[string]struct{}, len(context.OverrideableFindingIDs))
	for _, findingID := range context.OverrideableFindingIDs {
		if !riskOverrideFinding.MatchString(findingID) {
			return invalid("el contexto contiene un hallazgo anulable inválido")
		}
		if _, exists := currentFindings[findingID]; exists {
			return invalid("el contexto contiene hallazgos anulables duplicados")
		}
		currentFindings[findingID] = struct{}{}
	}
	if len(currentFindings) != len(seen) {
		return ErrRiskOverrideScopeMismatch
	}
	for findingID := range currentFindings {
		if _, exists := seen[findingID]; !exists {
			return ErrRiskOverrideScopeMismatch
		}
	}
	return nil
}

func validRiskOverrideToken(value string) bool {
	return riskOverrideToken.MatchString(value)
}
