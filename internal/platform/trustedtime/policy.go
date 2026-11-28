package trustedtime

import (
	"errors"
	"fmt"
	"sort"
	"time"
)

var (
	ErrInvalidPolicy                  = errors.New("política de tiempo confiable inválida")
	ErrNoTimeEvidence                 = errors.New("no se recibió evidencia temporal")
	ErrTimeSourceNotAllowed           = errors.New("fuente temporal no autorizada")
	ErrInsufficientTimeAssurance      = errors.New("garantía temporal inferior al mínimo requerido")
	ErrDuplicateTimeSource            = errors.New("fuente temporal duplicada")
	ErrDuplicateTimeEvidence          = errors.New("la misma evidencia temporal se presentó más de una vez")
	ErrTimeUncertaintyExceeded        = errors.New("incertidumbre temporal superior al límite")
	ErrTimeUncertaintyUnspecified     = errors.New("incertidumbre temporal no declarada")
	ErrInsufficientIndependentSources = errors.New("fuentes temporales independientes insuficientes")
	ErrInconsistentTimeEvidence       = errors.New("los intervalos temporales no coinciden")
	ErrTimeRegression                 = errors.New("la evidencia temporal retrocede respecto del último valor aceptado")
	ErrInvalidAcceptedTime            = errors.New("estado de tiempo confiable aceptado inválido")
)

// SourcePolicy binds a provider identity to configuration provisioned outside
// the time response. A source is not trusted merely because its Evidence
// structure validates: ID, operator, mechanism, assurance and trust anchor
// must match this allowlist exactly.
//
// AllowedKeyIDs supports explicit key rotation. An attested source must list
// at least one permitted key. An empty list means the provider must not claim
// a KeyID. OperatorID may be empty for diagnostics, but such a source cannot
// count toward MinimumIndependentOperators.
type SourcePolicy struct {
	ID            string
	OperatorID    string
	Kind          SourceKind
	Assurance     Assurance
	TrustAnchorID string
	AllowedKeyIDs []string
}

func (source SourcePolicy) Validate() error {
	keyIDs := append([]string(nil), source.AllowedKeyIDs...)
	if source.Assurance == AssuranceAttested && len(keyIDs) == 0 {
		return fmt.Errorf("%w: la fuente atestada %q no tiene claves permitidas", ErrInvalidPolicy, source.ID)
	}
	if source.Assurance == AssuranceSystem && len(keyIDs) != 0 {
		return fmt.Errorf("%w: la fuente system %q no puede autorizar claves criptográficas", ErrInvalidPolicy, source.ID)
	}

	for index, keyID := range keyIDs {
		if err := validateIdentifier("AllowedKeyID", keyID, true); err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidPolicy, err)
		}
		for prior := 0; prior < index; prior++ {
			if keyIDs[prior] == keyID {
				return fmt.Errorf("%w: clave %q repetida en la fuente %q", ErrInvalidPolicy, keyID, source.ID)
			}
		}
	}

	sampleKeyID := ""
	if len(keyIDs) > 0 {
		sampleKeyID = keyIDs[0]
	}
	expected := Source{
		ID:            source.ID,
		OperatorID:    source.OperatorID,
		Kind:          source.Kind,
		Assurance:     source.Assurance,
		TrustAnchorID: source.TrustAnchorID,
		KeyID:         sampleKeyID,
	}
	if err := expected.Validate(); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidPolicy, err)
	}
	return nil
}

func (source SourcePolicy) matches(candidate Source) bool {
	if source.ID != candidate.ID ||
		source.OperatorID != candidate.OperatorID ||
		source.Kind != candidate.Kind ||
		source.Assurance != candidate.Assurance ||
		source.TrustAnchorID != candidate.TrustAnchorID {
		return false
	}
	if len(source.AllowedKeyIDs) == 0 {
		return candidate.KeyID == ""
	}
	for _, keyID := range source.AllowedKeyIDs {
		if candidate.KeyID == keyID {
			return true
		}
	}
	return false
}

// Policy evaluates fresh observations returned by configured
// TrustedTimeProvider implementations. It deliberately has no built-in
// default quorum or uncertainty tolerance: deployments must choose both
// explicitly after reviewing their actual providers and operator independence.
//
// Evaluate does not verify protocol signatures, nonces or network freshness.
// Those are obligations of the provider before Observe returns. Evaluate must
// not be used to re-authorize evidence deserialized from SQLite or another
// cache as though it were a fresh provider observation.
type Policy struct {
	AllowedSources              []SourcePolicy
	MinimumAssurance            Assurance
	MinimumIndependentOperators int
	MaximumUncertainty          time.Duration
}

// Validate checks that the policy is explicit and internally consistent.
// There is no implicit source list, quorum, or uncertainty tolerance.
func (policy Policy) Validate() error {
	if len(policy.AllowedSources) == 0 {
		return fmt.Errorf("%w: no hay fuentes autorizadas", ErrInvalidPolicy)
	}
	if policy.MinimumAssurance != AssuranceAuthenticated &&
		policy.MinimumAssurance != AssuranceAttested {
		return fmt.Errorf("%w: MinimumAssurance debe ser authenticated o attested; system no autoriza TUF", ErrInvalidPolicy)
	}
	if policy.MinimumIndependentOperators < 1 {
		return fmt.Errorf("%w: MinimumIndependentOperators debe ser explícito y mayor que cero", ErrInvalidPolicy)
	}
	if policy.MaximumUncertainty <= 0 {
		return fmt.Errorf("%w: MaximumUncertainty debe ser explícito y mayor que cero", ErrInvalidPolicy)
	}

	sourceIDs := make(map[string]struct{}, len(policy.AllowedSources))
	eligibleOperators := make(map[string]struct{}, len(policy.AllowedSources))
	for _, allowed := range policy.AllowedSources {
		if err := allowed.Validate(); err != nil {
			return err
		}
		if _, exists := sourceIDs[allowed.ID]; exists {
			return fmt.Errorf("%w: ID de fuente %q repetido", ErrInvalidPolicy, allowed.ID)
		}
		sourceIDs[allowed.ID] = struct{}{}
		if allowed.OperatorID != "" &&
			assuranceRank(allowed.Assurance) >= assuranceRank(policy.MinimumAssurance) {
			eligibleOperators[allowed.OperatorID] = struct{}{}
		}
	}
	if policy.MinimumIndependentOperators > len(eligibleOperators) {
		return fmt.Errorf(
			"%w: se requieren %d operadores con assurance %q, pero solo hay %d configurados",
			ErrInvalidPolicy,
			policy.MinimumIndependentOperators,
			policy.MinimumAssurance,
			len(eligibleOperators),
		)
	}
	return nil
}

// assuranceRank returns the strength ordering used by Policy. System clock
// observations are diagnostic only; authenticated and attested are eligible
// for an explicitly configured TUF time policy.
func assuranceRank(assurance Assurance) int {
	switch assurance {
	case AssuranceSystem:
		return 0
	case AssuranceAuthenticated:
		return 1
	case AssuranceAttested:
		return 2
	default:
		return -1
	}
}

// AcceptedTime is the result of applying a Policy to a set of fresh provider
// observations. Interval is the intersection common to all accepted sources.
// Observations preserve exact source provenance and response digests for later
// audit/persistence. ReferenceTime returns Interval.Latest, the conservative
// upper bound that must be used for TUF expiry decisions.
type AcceptedTime struct {
	Interval     Interval
	Observations []Evidence
}

// Canonical validates the accepted state, removes process-local monotonic
// readings, sorts observations by source ID and confirms that Interval is
// exactly the intersection of their source intervals.
func (accepted AcceptedTime) Canonical() (AcceptedTime, error) {
	if len(accepted.Observations) == 0 {
		return AcceptedTime{}, fmt.Errorf("%w: no contiene observaciones", ErrInvalidAcceptedTime)
	}
	observations := make([]Evidence, 0, len(accepted.Observations))
	seenSources := make(map[string]struct{}, len(accepted.Observations))
	seenDigests := make(map[string]string, len(accepted.Observations))
	var intersection Interval
	for index, observation := range accepted.Observations {
		canonical, err := observation.Canonical()
		if err != nil {
			return AcceptedTime{}, fmt.Errorf("%w: observación %d: %w", ErrInvalidAcceptedTime, index, err)
		}
		if _, exists := seenSources[canonical.Source.ID]; exists {
			return AcceptedTime{}, fmt.Errorf("%w: fuente %q repetida", ErrInvalidAcceptedTime, canonical.Source.ID)
		}
		seenSources[canonical.Source.ID] = struct{}{}
		if canonical.EvidenceSHA256 != "" {
			if previousSource, exists := seenDigests[canonical.EvidenceSHA256]; exists {
				return AcceptedTime{}, fmt.Errorf("%w: fuentes %q y %q comparten digest %s",
					ErrDuplicateTimeEvidence, previousSource, canonical.Source.ID, canonical.EvidenceSHA256)
			}
			seenDigests[canonical.EvidenceSHA256] = canonical.Source.ID
		}
		observations = append(observations, canonical)

		if index == 0 {
			intersection = canonical.Interval
			continue
		}
		if canonical.Interval.Earliest.After(intersection.Earliest) {
			intersection.Earliest = canonical.Interval.Earliest
		}
		if canonical.Interval.Latest.Before(intersection.Latest) {
			intersection.Latest = canonical.Interval.Latest
		}
	}
	if intersection.Latest.Before(intersection.Earliest) {
		return AcceptedTime{}, fmt.Errorf("%w: intervalos sin intersección", ErrInvalidAcceptedTime)
	}
	width, err := intersection.Uncertainty()
	if err != nil {
		return AcceptedTime{}, fmt.Errorf("%w: calcular anchura de intersección: %w", ErrInvalidAcceptedTime, err)
	}
	if width == 0 {
		return AcceptedTime{}, fmt.Errorf("%w: intersección sin incertidumbre", ErrTimeUncertaintyUnspecified)
	}
	expected, err := accepted.Interval.Canonical()
	if err != nil {
		return AcceptedTime{}, fmt.Errorf("%w: intervalo combinado: %w", ErrInvalidAcceptedTime, err)
	}
	if !expected.Earliest.Equal(intersection.Earliest) || !expected.Latest.Equal(intersection.Latest) {
		return AcceptedTime{}, fmt.Errorf("%w: el intervalo guardado no coincide con la intersección de observaciones", ErrInvalidAcceptedTime)
	}
	sort.Slice(observations, func(i, j int) bool {
		return observations[i].Source.ID < observations[j].Source.ID
	})
	return AcceptedTime{Interval: expected, Observations: observations}, nil
}

func (accepted AcceptedTime) Validate() error {
	_, err := accepted.Canonical()
	return err
}

// ReferenceTime returns the upper bound of the accepted interval. TUF expiry
// checks must reject metadata when expires <= this instant; uncertainty must
// never extend metadata lifetime.
func (accepted AcceptedTime) ReferenceTime() (time.Time, error) {
	canonical, err := accepted.Canonical()
	if err != nil {
		return time.Time{}, err
	}
	return canonical.Interval.Latest.UTC().Round(0), nil
}

// Evaluate validates candidate evidence against the configured allowlist,
// computes the conservative intersection, requires the configured number of
// distinct non-empty operators, and rejects regression against lastAccepted.
// Repeated endpoints under one operator do not increase the independent
// operator count. Empty OperatorID values never count as independent.
func (policy Policy) Evaluate(observations []Evidence, lastAccepted *AcceptedTime) (AcceptedTime, error) {
	if err := policy.Validate(); err != nil {
		return AcceptedTime{}, err
	}
	if len(observations) == 0 {
		return AcceptedTime{}, ErrNoTimeEvidence
	}

	allowedByID := make(map[string]SourcePolicy, len(policy.AllowedSources))
	for _, allowed := range policy.AllowedSources {
		allowedByID[allowed.ID] = allowed
	}
	seenSources := make(map[string]struct{}, len(observations))
	seenDigests := make(map[string]string, len(observations))
	operators := make(map[string]struct{}, len(observations))
	accepted := make([]Evidence, 0, len(observations))
	var intersection Interval

	for index, observation := range observations {
		canonical, err := observation.Canonical()
		if err != nil {
			return AcceptedTime{}, fmt.Errorf("observación temporal %d inválida: %w", index, err)
		}
		sourceID := canonical.Source.ID
		if _, duplicate := seenSources[sourceID]; duplicate {
			return AcceptedTime{}, fmt.Errorf("%w: %q", ErrDuplicateTimeSource, sourceID)
		}
		seenSources[sourceID] = struct{}{}
		if canonical.EvidenceSHA256 != "" {
			if previousSource, exists := seenDigests[canonical.EvidenceSHA256]; exists {
				return AcceptedTime{}, fmt.Errorf("%w: fuentes %q y %q comparten digest %s",
					ErrDuplicateTimeEvidence, previousSource, sourceID, canonical.EvidenceSHA256)
			}
			seenDigests[canonical.EvidenceSHA256] = sourceID
		}

		allowed, exists := allowedByID[sourceID]
		if !exists || !allowed.matches(canonical.Source) {
			return AcceptedTime{}, fmt.Errorf("%w: %q", ErrTimeSourceNotAllowed, sourceID)
		}
		if assuranceRank(canonical.Source.Assurance) < assuranceRank(policy.MinimumAssurance) {
			return AcceptedTime{}, fmt.Errorf(
				"%w: fuente %q informa %q, mínimo %q",
				ErrInsufficientTimeAssurance,
				sourceID,
				canonical.Source.Assurance,
				policy.MinimumAssurance,
			)
		}
		uncertainty, err := canonical.Interval.Uncertainty()
		if err != nil {
			return AcceptedTime{}, fmt.Errorf("%w: calcular incertidumbre: %w", ErrInvalidPolicy, err)
		}
		if uncertainty == 0 {
			return AcceptedTime{}, fmt.Errorf("%w: fuente %q informó un intervalo puntual sin incertidumbre", ErrTimeUncertaintyUnspecified, sourceID)
		}
		if uncertainty > policy.MaximumUncertainty {
			return AcceptedTime{}, fmt.Errorf(
				"%w: fuente %q informa %s, límite %s",
				ErrTimeUncertaintyExceeded,
				sourceID,
				uncertainty,
				policy.MaximumUncertainty,
			)
		}

		if canonical.Source.OperatorID != "" {
			operators[canonical.Source.OperatorID] = struct{}{}
		}
		accepted = append(accepted, canonical)
		if index == 0 {
			intersection = canonical.Interval
			continue
		}
		if canonical.Interval.Earliest.After(intersection.Earliest) {
			intersection.Earliest = canonical.Interval.Earliest
		}
		if canonical.Interval.Latest.Before(intersection.Latest) {
			intersection.Latest = canonical.Interval.Latest
		}
	}
	if len(operators) < policy.MinimumIndependentOperators {
		return AcceptedTime{}, fmt.Errorf(
			"%w: se requieren %d operadores distintos y se observaron %d",
			ErrInsufficientIndependentSources,
			policy.MinimumIndependentOperators,
			len(operators),
		)
	}
	if intersection.Latest.Before(intersection.Earliest) {
		return AcceptedTime{}, ErrInconsistentTimeEvidence
	}
	combinedUncertainty, err := intersection.Uncertainty()
	if err != nil {
		return AcceptedTime{}, fmt.Errorf("%w: calcular intersección: %w", ErrInconsistentTimeEvidence, err)
	}
	if combinedUncertainty == 0 {
		return AcceptedTime{}, ErrTimeUncertaintyUnspecified
	}
	if combinedUncertainty > policy.MaximumUncertainty {
		return AcceptedTime{}, fmt.Errorf(
			"%w: intersección %s, límite %s",
			ErrTimeUncertaintyExceeded,
			combinedUncertainty,
			policy.MaximumUncertainty,
		)
	}

	sort.Slice(accepted, func(i, j int) bool {
		return accepted[i].Source.ID < accepted[j].Source.ID
	})
	result := AcceptedTime{Interval: intersection, Observations: accepted}
	if lastAccepted != nil {
		previous, err := lastAccepted.Canonical()
		if err != nil {
			return AcceptedTime{}, fmt.Errorf("%w: último estado: %w", ErrInvalidAcceptedTime, err)
		}
		// No tolerance is applied: a new accepted upper bound may stay equal
		// or move forward, but must never move backwards.
		if result.Interval.Latest.Before(previous.Interval.Latest) {
			return AcceptedTime{}, fmt.Errorf(
				"%w: nuevo límite superior %s, último aceptado %s",
				ErrTimeRegression,
				result.Interval.Latest.UTC().Format(time.RFC3339Nano),
				previous.Interval.Latest.UTC().Format(time.RFC3339Nano),
			)
		}
	}
	canonicalResult, err := result.Canonical()
	if err != nil {
		return AcceptedTime{}, err
	}
	return canonicalResult, nil
}
