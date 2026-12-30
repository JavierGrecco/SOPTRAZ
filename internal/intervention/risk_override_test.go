package intervention

import (
	"errors"
	"testing"
	"time"
)

func validRiskOverrideFixture() (RiskOverrideAuthorization, RiskOverrideContext, time.Time) {
	authorizedAt := time.Date(2026, time.December, 30, 12, 0, 0, 0, time.UTC)
	now := authorizedAt.Add(30 * time.Second)
	context := RiskOverrideContext{
		InterventionID: "case-2026-001",
		ActionID:       "soptraz.windows.boot-repair",
		ActionVersion:  "1.2.3",
		TargetIdentity: "windows-install-7f3a",
		PlanDigest:     "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		OverrideableFindingIDs: []string{
			"boot.backup_missing",
			"boot.recovery_partition_unknown",
		},
		RequiredConfirmation: "AUTORIZO REPARAR WINDOWS EN windows-install-7f3a",
	}
	authorization := RiskOverrideAuthorization{
		SchemaVersion:      RiskOverrideSchemaVersion,
		AuthorizationID:    "risk-2026-12-30-001",
		InterventionID:     context.InterventionID,
		ActionID:           context.ActionID,
		ActionVersion:      context.ActionVersion,
		TargetIdentity:     context.TargetIdentity,
		PlanDigest:         context.PlanDigest,
		TechnicianID:       "tech-operator-17",
		Reason:             "El cliente autorizó intentar la reparación aun sin una copia independiente reciente.",
		AcceptedFindingIDs: append([]string(nil), context.OverrideableFindingIDs...),
		TypedConfirmation:  context.RequiredConfirmation,
		AuthorizedAt:       authorizedAt,
		ExpiresAt:          authorizedAt.Add(2 * time.Minute),
	}
	return authorization, context, now
}

func TestRiskOverrideAuthorizationAcceptsExactCurrentScope(t *testing.T) {
	authorization, context, now := validRiskOverrideFixture()
	if err := authorization.ValidateFor(context, now); err != nil {
		t.Fatalf("valid authorization rejected: %v", err)
	}
}

func TestRiskOverrideAuthorizationRejectsChangedScope(t *testing.T) {
	tests := []struct {
		name   string
		change func(*RiskOverrideContext)
	}{
		{name: "different target", change: func(c *RiskOverrideContext) { c.TargetIdentity = "windows-install-other" }},
		{name: "different plan", change: func(c *RiskOverrideContext) {
			c.PlanDigest = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
		}},
		{name: "different action", change: func(c *RiskOverrideContext) { c.ActionID = "soptraz.windows.partition-format" }},
		{name: "different action version", change: func(c *RiskOverrideContext) { c.ActionVersion = "1.2.4" }},
		{name: "new finding", change: func(c *RiskOverrideContext) {
			c.OverrideableFindingIDs = append(c.OverrideableFindingIDs, "boot.efi_unknown")
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			authorization, context, now := validRiskOverrideFixture()
			test.change(&context)
			if err := authorization.ValidateFor(context, now); !errors.Is(err, ErrRiskOverrideScopeMismatch) {
				t.Fatalf("error = %v, want ErrRiskOverrideScopeMismatch", err)
			}
		})
	}
}

func TestRiskOverrideAuthorizationRejectsExpiration(t *testing.T) {
	authorization, context, _ := validRiskOverrideFixture()
	now := authorization.ExpiresAt
	if err := authorization.ValidateFor(context, now); !errors.Is(err, ErrRiskOverrideExpired) {
		t.Fatalf("error = %v, want ErrRiskOverrideExpired", err)
	}
}

func TestRiskOverrideAuthorizationRejectsWrongTypedConfirmation(t *testing.T) {
	authorization, context, now := validRiskOverrideFixture()
	authorization.TypedConfirmation = "AUTORIZO TODO"
	if err := authorization.ValidateFor(context, now); !errors.Is(err, ErrRiskOverrideConfirmation) {
		t.Fatalf("error = %v, want ErrRiskOverrideConfirmation", err)
	}
}

func TestRiskOverrideAuthorizationRejectsDuplicateFindingsAndExcessiveLifetime(t *testing.T) {
	authorization, context, now := validRiskOverrideFixture()
	authorization.AcceptedFindingIDs = append(authorization.AcceptedFindingIDs, authorization.AcceptedFindingIDs[0])
	if err := authorization.ValidateFor(context, now); !errors.Is(err, ErrInvalidRiskOverride) {
		t.Fatalf("duplicate findings error = %v, want ErrInvalidRiskOverride", err)
	}

	authorization, context, now = validRiskOverrideFixture()
	authorization.ExpiresAt = authorization.AuthorizedAt.Add(MaxRiskOverrideLifetime + time.Second)
	if err := authorization.ValidateFor(context, now); !errors.Is(err, ErrInvalidRiskOverride) {
		t.Fatalf("excessive lifetime error = %v, want ErrInvalidRiskOverride", err)
	}
}

func TestRiskOverrideAuthorizationRejectsEmptyOrInvalidFindingContext(t *testing.T) {
	authorization, context, now := validRiskOverrideFixture()
	context.OverrideableFindingIDs = nil
	if err := authorization.ValidateFor(context, now); !errors.Is(err, ErrRiskOverrideScopeMismatch) {
		t.Fatalf("empty context error = %v, want ErrRiskOverrideScopeMismatch", err)
	}
}
