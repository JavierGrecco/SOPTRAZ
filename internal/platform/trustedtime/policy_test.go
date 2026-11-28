package trustedtime

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func policyTestSource(id, operator string) SourcePolicy {
	return SourcePolicy{
		ID:            id,
		OperatorID:    operator,
		Kind:          SourceRoughtime,
		Assurance:     AssuranceAttested,
		TrustAnchorID: "anchor-" + id,
		AllowedKeyIDs: []string{"key-" + id},
	}
}

func policyTestEvidence(rule SourcePolicy, earliest, latest time.Time, digestByte string) Evidence {
	return Evidence{
		Interval: Interval{Earliest: earliest, Latest: latest},
		Source: Source{
			ID:            rule.ID,
			OperatorID:    rule.OperatorID,
			Kind:          rule.Kind,
			Assurance:     rule.Assurance,
			TrustAnchorID: rule.TrustAnchorID,
			KeyID:         rule.AllowedKeyIDs[0],
		},
		EvidenceSHA256: strings.Repeat(digestByte, 64),
	}
}

func policyTestFixture() (Policy, time.Time, Evidence, Evidence) {
	start := time.Date(2026, time.November, 28, 20, 0, 0, 0, time.UTC)
	first := policyTestSource("roughtime-a", "operator-a")
	second := policyTestSource("roughtime-b", "operator-b")
	policy := Policy{
		AllowedSources:              []SourcePolicy{first, second},
		MinimumAssurance:            AssuranceAuthenticated,
		MinimumIndependentOperators: 2,
		MaximumUncertainty:          time.Second,
	}
	return policy,
		start,
		policyTestEvidence(first, start, start.Add(400*time.Millisecond), "a"),
		policyTestEvidence(second, start.Add(100*time.Millisecond), start.Add(500*time.Millisecond), "b")
}

func TestPolicyEvaluateIntersectsIndependentTimeSources(t *testing.T) {
	policy, start, first, second := policyTestFixture()
	accepted, err := policy.Evaluate([]Evidence{second, first}, nil)
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if !accepted.Interval.Earliest.Equal(start.Add(100 * time.Millisecond)) {
		t.Fatalf("intersection earliest = %s, want %s",
			accepted.Interval.Earliest, start.Add(100*time.Millisecond))
	}
	if !accepted.Interval.Latest.Equal(start.Add(400 * time.Millisecond)) {
		t.Fatalf("intersection latest = %s, want %s",
			accepted.Interval.Latest, start.Add(400*time.Millisecond))
	}
	if len(accepted.Observations) != 2 ||
		accepted.Observations[0].Source.ID != "roughtime-a" ||
		accepted.Observations[1].Source.ID != "roughtime-b" {
		t.Fatalf("observations are not deterministically sorted: %#v", accepted.Observations)
	}
	referenceTime, err := accepted.ReferenceTime()
	if err != nil {
		t.Fatalf("ReferenceTime() error = %v", err)
	}
	if !referenceTime.Equal(start.Add(400 * time.Millisecond)) {
		t.Fatalf("ReferenceTime() = %s, want conservative upper bound %s",
			referenceTime, start.Add(400*time.Millisecond))
	}
}

func TestPolicyAllowsOneOperatorOnlyWhenExplicitlyConfigured(t *testing.T) {
	start := time.Date(2026, time.November, 28, 20, 0, 0, 0, time.UTC)
	source := policyTestSource("roughtime-single", "operator-single")
	policy := Policy{
		AllowedSources:              []SourcePolicy{source},
		MinimumAssurance:            AssuranceAuthenticated,
		MinimumIndependentOperators: 1,
		MaximumUncertainty:          time.Second,
	}
	observation := policyTestEvidence(source, start, start.Add(100*time.Millisecond), "c")
	accepted, err := policy.Evaluate([]Evidence{observation}, nil)
	if err != nil {
		t.Fatalf("single-source policy should be valid when explicitly configured: %v", err)
	}
	if len(accepted.Observations) != 1 {
		t.Fatalf("accepted observations = %d, want 1", len(accepted.Observations))
	}
}

func TestPolicyRejectsInsufficientDistinctOperators(t *testing.T) {
	policy, start, first, _ := policyTestFixture()
	secondRule := policy.AllowedSources[1]
	secondRule.OperatorID = policy.AllowedSources[0].OperatorID
	policy.AllowedSources[1] = secondRule
	thirdRule := policyTestSource("roughtime-c", "operator-c")
	policy.AllowedSources = append(policy.AllowedSources, thirdRule)
	second := policyTestEvidence(secondRule, start.Add(50*time.Millisecond), start.Add(450*time.Millisecond), "d")

	if err := policy.Validate(); err != nil {
		t.Fatalf("policy with two configured independent operators should validate: %v", err)
	}
	_, err := policy.Evaluate([]Evidence{first, second}, nil)
	if !errors.Is(err, ErrInsufficientIndependentSources) {
		t.Fatalf("Evaluate() error = %v, want ErrInsufficientIndependentSources", err)
	}
}

func TestPolicyRejectsUnlistedSource(t *testing.T) {
	policy, _, first, second := policyTestFixture()
	second.Source.ID = "unlisted-source"
	_, err := policy.Evaluate([]Evidence{first, second}, nil)
	if !errors.Is(err, ErrTimeSourceNotAllowed) {
		t.Fatalf("Evaluate() error = %v, want ErrTimeSourceNotAllowed", err)
	}
}

func TestPolicyRejectsSourceIdentityAndTrustAnchorMismatch(t *testing.T) {
	tests := []struct {
		name string
		edit func(*Evidence)
	}{
		{
			name: "operator mismatch",
			edit: func(e *Evidence) { e.Source.OperatorID = "unexpected-operator" },
		},
		{
			name: "trust anchor mismatch",
			edit: func(e *Evidence) { e.Source.TrustAnchorID = "unexpected-anchor" },
		},
		{
			name: "key not on allowlist",
			edit: func(e *Evidence) { e.Source.KeyID = "unexpected-key" },
		},
		{
			name: "mechanism and assurance mismatch",
			edit: func(e *Evidence) {
				e.Source.Kind = SourceNTS
				e.Source.Assurance = AssuranceAuthenticated
				e.Source.KeyID = ""
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			policy, start, first, second := policyTestFixture()
			tt.edit(&first)
			first.Interval = Interval{Earliest: start, Latest: start.Add(400 * time.Millisecond)}
			_, err := policy.Evaluate([]Evidence{first, second}, nil)
			if !errors.Is(err, ErrTimeSourceNotAllowed) {
				t.Fatalf("Evaluate() error = %v, want ErrTimeSourceNotAllowed", err)
			}
		})
	}
}

func TestPolicyRejectsObservationWithoutDeclaredUncertainty(t *testing.T) {
	policy, start, first, second := policyTestFixture()
	first.Interval = Interval{Earliest: start, Latest: start}
	_, err := policy.Evaluate([]Evidence{first, second}, nil)
	if !errors.Is(err, ErrTimeUncertaintyUnspecified) {
		t.Fatalf("Evaluate() error = %v, want ErrTimeUncertaintyUnspecified", err)
	}
}

func TestPolicyRejectsZeroWidthIntersection(t *testing.T) {
	policy, start, first, second := policyTestFixture()
	first.Interval = Interval{
		Earliest: start,
		Latest:   start.Add(100 * time.Millisecond),
	}
	second.Interval = Interval{
		Earliest: start.Add(100 * time.Millisecond),
		Latest:   start.Add(200 * time.Millisecond),
	}
	_, err := policy.Evaluate([]Evidence{first, second}, nil)
	if !errors.Is(err, ErrTimeUncertaintyUnspecified) {
		t.Fatalf("Evaluate() error = %v, want ErrTimeUncertaintyUnspecified", err)
	}
}

func TestPolicyRejectsSameAttestationDigestFromDifferentSources(t *testing.T) {
	policy, _, first, second := policyTestFixture()
	second.EvidenceSHA256 = first.EvidenceSHA256
	_, err := policy.Evaluate([]Evidence{first, second}, nil)
	if !errors.Is(err, ErrDuplicateTimeEvidence) {
		t.Fatalf("Evaluate() error = %v, want ErrDuplicateTimeEvidence", err)
	}
}

func TestPolicyInvalidEvidencePreservesStructuralError(t *testing.T) {
	policy, _, first, second := policyTestFixture()
	first.Interval = Interval{}
	_, err := policy.Evaluate([]Evidence{first, second}, nil)
	if !errors.Is(err, ErrInvalidEvidence) {
		t.Fatalf("Evaluate() error = %v, want ErrInvalidEvidence", err)
	}
}

func TestPolicyRejectsDuplicateSourceObservation(t *testing.T) {
	policy, _, first, _ := policyTestFixture()
	_, err := policy.Evaluate([]Evidence{first, first}, nil)
	if !errors.Is(err, ErrDuplicateTimeSource) {
		t.Fatalf("Evaluate() error = %v, want ErrDuplicateTimeSource", err)
	}
}

func TestPolicyRejectsUncertaintyAboveConfiguredMaximum(t *testing.T) {
	policy, start, first, second := policyTestFixture()
	first.Interval.Latest = start.Add(2 * time.Second)
	_, err := policy.Evaluate([]Evidence{first, second}, nil)
	if !errors.Is(err, ErrTimeUncertaintyExceeded) {
		t.Fatalf("Evaluate() error = %v, want ErrTimeUncertaintyExceeded", err)
	}
}

func TestPolicyRejectsNonOverlappingIntervals(t *testing.T) {
	policy, start, first, second := policyTestFixture()
	first.Interval = Interval{Earliest: start, Latest: start.Add(100 * time.Millisecond)}
	second.Interval = Interval{
		Earliest: start.Add(200 * time.Millisecond),
		Latest:   start.Add(300 * time.Millisecond),
	}
	_, err := policy.Evaluate([]Evidence{first, second}, nil)
	if !errors.Is(err, ErrInconsistentTimeEvidence) {
		t.Fatalf("Evaluate() error = %v, want ErrInconsistentTimeEvidence", err)
	}
}

func TestPolicyRejectsTimeRegressionAgainstLastAccepted(t *testing.T) {
	policy, start, first, second := policyTestFixture()
	lastFirst := policyTestEvidence(
		policy.AllowedSources[0],
		start.Add(time.Second),
		start.Add(1500*time.Millisecond),
		"e",
	)
	lastSecond := policyTestEvidence(
		policy.AllowedSources[1],
		start.Add(1250*time.Millisecond),
		start.Add(2*time.Second),
		"f",
	)
	lastAccepted, err := policy.Evaluate([]Evidence{lastFirst, lastSecond}, nil)
	if err != nil {
		t.Fatalf("create last accepted state: %v", err)
	}

	_, err = policy.Evaluate([]Evidence{first, second}, &lastAccepted)
	if !errors.Is(err, ErrTimeRegression) {
		t.Fatalf("Evaluate() error = %v, want ErrTimeRegression", err)
	}
}

func TestPolicyAllowsEqualOrForwardLastAcceptedUpperBound(t *testing.T) {
	policy, start, _, _ := policyTestFixture()
	lastFirst := policyTestEvidence(
		policy.AllowedSources[0],
		start,
		start.Add(500*time.Millisecond),
		"1",
	)
	lastSecond := policyTestEvidence(
		policy.AllowedSources[1],
		start.Add(100*time.Millisecond),
		start.Add(600*time.Millisecond),
		"2",
	)
	lastAccepted, err := policy.Evaluate([]Evidence{lastFirst, lastSecond}, nil)
	if err != nil {
		t.Fatalf("create last accepted state: %v", err)
	}

	equalFirst := policyTestEvidence(
		policy.AllowedSources[0],
		start.Add(50*time.Millisecond),
		start.Add(500*time.Millisecond),
		"3",
	)
	equalSecond := policyTestEvidence(
		policy.AllowedSources[1],
		start.Add(200*time.Millisecond),
		start.Add(550*time.Millisecond),
		"4",
	)
	equal, err := policy.Evaluate([]Evidence{equalFirst, equalSecond}, &lastAccepted)
	if err != nil {
		t.Fatalf("equal upper bound should not regress: %v", err)
	}
	if !equal.Interval.Latest.Equal(lastAccepted.Interval.Latest) {
		t.Fatalf("equal upper bound = %s, previous = %s", equal.Interval.Latest, lastAccepted.Interval.Latest)
	}

	forwardFirst := policyTestEvidence(
		policy.AllowedSources[0],
		start.Add(time.Second),
		start.Add(1400*time.Millisecond),
		"5",
	)
	forwardSecond := policyTestEvidence(
		policy.AllowedSources[1],
		start.Add(1100*time.Millisecond),
		start.Add(1500*time.Millisecond),
		"6",
	)
	forward, err := policy.Evaluate([]Evidence{forwardFirst, forwardSecond}, &lastAccepted)
	if err != nil {
		t.Fatalf("forward upper bound should be accepted: %v", err)
	}
	if !forward.Interval.Latest.After(lastAccepted.Interval.Latest) {
		t.Fatalf("forward upper bound %s did not advance beyond %s",
			forward.Interval.Latest, lastAccepted.Interval.Latest)
	}
}


func TestPolicyValidateExcludesSystemOperatorsFromAuthenticatedQuorum(t *testing.T) {
	source := SourcePolicy{
		ID:         "system-time",
		OperatorID: "local-os",
		Kind:       SourceSystem,
		Assurance:  AssuranceSystem,
	}
	policy := Policy{
		AllowedSources:              []SourcePolicy{source},
		MinimumAssurance:            AssuranceAuthenticated,
		MinimumIndependentOperators: 1,
		MaximumUncertainty:          time.Second,
	}
	if err := policy.Validate(); !errors.Is(err, ErrInvalidPolicy) {
		t.Fatalf("Validate() error = %v, want ErrInvalidPolicy because no source reaches minimum assurance", err)
	}
}

func TestPolicyRejectsSystemOnlyTimeForTUF(t *testing.T) {
	start := time.Date(2026, time.November, 28, 20, 0, 0, 0, time.UTC)
	source := SourcePolicy{
		ID:         "system-time",
		OperatorID: "local-os",
		Kind:       SourceSystem,
		Assurance:  AssuranceSystem,
	}
	policy := Policy{
		AllowedSources:              []SourcePolicy{source},
		MinimumAssurance:            AssuranceAuthenticated,
		MinimumIndependentOperators: 1,
		MaximumUncertainty:          time.Second,
	}
	observation := Evidence{
		Interval: Interval{Earliest: start, Latest: start.Add(100 * time.Millisecond)},
		Source: Source{
			ID:         source.ID,
			OperatorID: source.OperatorID,
			Kind:       source.Kind,
			Assurance:  source.Assurance,
		},
	}
	_, err := policy.Evaluate([]Evidence{observation}, nil)
	if !errors.Is(err, ErrInvalidPolicy) {
		t.Fatalf("Evaluate() error = %v, want ErrInvalidPolicy because no source reaches minimum assurance", err)
	}
}

func TestPolicyRequiresExplicitMinimumAssurance(t *testing.T) {
	valid, _, _, _ := policyTestFixture()
	valid.MinimumAssurance = AssuranceSystem
	if err := valid.Validate(); !errors.Is(err, ErrInvalidPolicy) {
		t.Fatalf("Validate() error = %v, want ErrInvalidPolicy for system-only policy", err)
	}
	valid.MinimumAssurance = ""
	if err := valid.Validate(); !errors.Is(err, ErrInvalidPolicy) {
		t.Fatalf("Validate() error = %v, want ErrInvalidPolicy for missing assurance", err)
	}
}

func TestAuthenticatedTimeIsAcceptedWhenMinimumAssuranceIsAuthenticated(t *testing.T) {
	start := time.Date(2026, time.November, 28, 20, 0, 0, 0, time.UTC)
	source := SourcePolicy{
		ID:            "nts-source",
		OperatorID:    "nts-operator",
		Kind:          SourceNTS,
		Assurance:     AssuranceAuthenticated,
		TrustAnchorID: "nts-root-ca",
	}
	policy := Policy{
		AllowedSources:              []SourcePolicy{source},
		MinimumAssurance:            AssuranceAuthenticated,
		MinimumIndependentOperators: 1,
		MaximumUncertainty:          time.Second,
	}
	observation := Evidence{
		Interval: Interval{Earliest: start, Latest: start.Add(250 * time.Millisecond)},
		Source: Source{
			ID:            source.ID,
			OperatorID:    source.OperatorID,
			Kind:          source.Kind,
			Assurance:     source.Assurance,
			TrustAnchorID: source.TrustAnchorID,
		},
	}
	accepted, err := policy.Evaluate([]Evidence{observation}, nil)
	if err != nil {
		t.Fatalf("authenticated NTS evidence rejected: %v", err)
	}
	if got := accepted.Observations[0].Source.Assurance; got != AssuranceAuthenticated {
		t.Fatalf("accepted assurance = %q, want authenticated", got)
	}
}

func TestPolicyValidateRequiresExplicitSourcesQuorumAndUncertainty(t *testing.T) {
	valid, _, _, _ := policyTestFixture()
	tests := []struct {
		name   string
		policy Policy
	}{
		{name: "no source allowlist", policy: Policy{MinimumIndependentOperators: 1, MaximumUncertainty: time.Second}},
		{name: "no operator quorum", policy: Policy{AllowedSources: valid.AllowedSources, MinimumAssurance: AssuranceAuthenticated, MaximumUncertainty: time.Second}},
		{name: "no uncertainty limit", policy: Policy{AllowedSources: valid.AllowedSources, MinimumAssurance: AssuranceAuthenticated, MinimumIndependentOperators: 2}},
		{name: "too many required operators", policy: Policy{AllowedSources: valid.AllowedSources, MinimumAssurance: AssuranceAuthenticated, MinimumIndependentOperators: 3, MaximumUncertainty: time.Second}},
		{name: "negative uncertainty limit", policy: Policy{AllowedSources: valid.AllowedSources, MinimumAssurance: AssuranceAuthenticated, MinimumIndependentOperators: 2, MaximumUncertainty: -time.Second}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.policy.Validate(); !errors.Is(err, ErrInvalidPolicy) {
				t.Fatalf("Validate() error = %v, want ErrInvalidPolicy", err)
			}
		})
	}
}

func TestPolicyValidateRejectsDuplicateIDsAndMissingAttestedKey(t *testing.T) {
	valid, _, _, _ := policyTestFixture()
	duplicate := valid
	duplicate.AllowedSources = append(append([]SourcePolicy(nil), valid.AllowedSources...), valid.AllowedSources[0])
	if err := duplicate.Validate(); !errors.Is(err, ErrInvalidPolicy) {
		t.Fatalf("duplicate source ID Validate() error = %v, want ErrInvalidPolicy", err)
	}

	missingKey := valid
	missingKey.AllowedSources = append([]SourcePolicy(nil), valid.AllowedSources...)
	missingKey.AllowedSources[0].AllowedKeyIDs = nil
	if err := missingKey.Validate(); !errors.Is(err, ErrInvalidPolicy) {
		t.Fatalf("attested source without allowed keys Validate() error = %v, want ErrInvalidPolicy", err)
	}
}

func TestAcceptedTimeCanonicalRejectsTamperedIntersection(t *testing.T) {
	policy, _, first, second := policyTestFixture()
	accepted, err := policy.Evaluate([]Evidence{first, second}, nil)
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	accepted.Interval.Latest = accepted.Interval.Latest.Add(time.Second)
	if err := accepted.Validate(); !errors.Is(err, ErrInvalidAcceptedTime) {
		t.Fatalf("Validate() error = %v, want ErrInvalidAcceptedTime", err)
	}
}

func TestAcceptedTimeCanonicalRejectsZeroWidthIntersection(t *testing.T) {
	policy, start, first, second := policyTestFixture()
	first.Interval = Interval{
		Earliest: start,
		Latest:   start.Add(100 * time.Millisecond),
	}
	second.Interval = Interval{
		Earliest: start.Add(100 * time.Millisecond),
		Latest:   start.Add(200 * time.Millisecond),
	}
	accepted := AcceptedTime{
		Interval: Interval{
			Earliest: start.Add(100 * time.Millisecond),
			Latest:   start.Add(100 * time.Millisecond),
		},
		Observations: []Evidence{first, second},
	}
	if err := policy.Validate(); err != nil {
		t.Fatalf("test policy invalid: %v", err)
	}
	if err := accepted.Validate(); !errors.Is(err, ErrTimeUncertaintyUnspecified) {
		t.Fatalf("AcceptedTime.Validate() error = %v, want ErrTimeUncertaintyUnspecified", err)
	}
}

func TestAcceptedTimeCanonicalRejectsDuplicateAttestationDigest(t *testing.T) {
	policy, _, first, second := policyTestFixture()
	second.EvidenceSHA256 = first.EvidenceSHA256
	accepted, err := policy.Evaluate([]Evidence{first, second}, nil)
	if !errors.Is(err, ErrDuplicateTimeEvidence) {
		t.Fatalf("Policy.Evaluate() error = %v, want ErrDuplicateTimeEvidence", err)
	}

	// A persisted or externally reconstructed AcceptedTime must enforce the
	// same invariant instead of trusting that it once came from Evaluate.
	second.EvidenceSHA256 = first.EvidenceSHA256
	accepted = AcceptedTime{
		Interval: Interval{
			Earliest: first.Interval.Earliest,
			Latest:   second.Interval.Latest,
		},
		Observations: []Evidence{first, second},
	}
	if err := accepted.Validate(); !errors.Is(err, ErrDuplicateTimeEvidence) {
		t.Fatalf("AcceptedTime.Validate() error = %v, want ErrDuplicateTimeEvidence", err)
	}
}

func TestPolicyRejectsEmptyEvidence(t *testing.T) {
	policy, _, _, _ := policyTestFixture()
	if _, err := policy.Evaluate(nil, nil); !errors.Is(err, ErrNoTimeEvidence) {
		t.Fatalf("Evaluate() error = %v, want ErrNoTimeEvidence", err)
	}
}
