package trustedtime

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type freshBatchTestProvider struct {
	observations []Evidence
	err          error
	delay        time.Duration
	calls        int
}

func (provider *freshBatchTestProvider) ObserveBatch(ctx context.Context) ([]Evidence, error) {
	provider.calls++
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if provider.err != nil {
		return nil, provider.err
	}
	if provider.delay > 0 {
		time.Sleep(provider.delay)
	}
	return append([]Evidence(nil), provider.observations...), nil
}

func freshBatchTestFixture(start time.Time) (Policy, []Evidence) {
	observations := make([]Evidence, 0, 3)
	allowed := make([]SourcePolicy, 0, 3)
	for index, id := range []string{"source-a", "source-b", "source-c"} {
		operator := []string{"operator-a", "operator-b", "operator-c"}[index]
		anchor := "anchor-" + id
		key := "key-" + id
		allowed = append(allowed, SourcePolicy{
			ID: id, OperatorID: operator, Kind: SourceRoughtime,
			Assurance: AssuranceAttested, TrustAnchorID: anchor,
			AllowedKeyIDs: []string{key},
		})
		observations = append(observations, Evidence{
			Interval: Interval{
				Earliest: start.Add(time.Duration(index) * 100 * time.Millisecond),
				Latest:   start.Add(2*time.Second + time.Duration(index)*100*time.Millisecond),
			},
			Source: Source{
				ID: id, OperatorID: operator, Kind: SourceRoughtime,
				Assurance: AssuranceAttested, TrustAnchorID: anchor, KeyID: key,
			},
			EvidenceSHA256: strings.Repeat(string(rune('a'+index)), 64),
		})
	}
	return Policy{
		AllowedSources: allowed, MinimumAssurance: AssuranceAttested,
		MinimumIndependentOperators: 3, MaximumUncertainty: 5 * time.Second,
	}, observations
}


func TestSuspendAwareMonotonicClockAdvances(t *testing.T) {
	before, err := suspendAwareMonotonicNanos()
	if err != nil {
		t.Fatalf("suspendAwareMonotonicNanos() before sleep: %v", err)
	}
	time.Sleep(20 * time.Millisecond)
	after, err := suspendAwareMonotonicNanos()
	if err != nil {
		t.Fatalf("suspendAwareMonotonicNanos() after sleep: %v", err)
	}
	if after <= before {
		t.Fatalf("suspend-aware monotonic clock did not advance: before=%d after=%d", before, after)
	}
	if elapsed := time.Duration(after - before); elapsed < 10*time.Millisecond {
		t.Fatalf("suspend-aware monotonic elapsed = %s, want at least 10ms", elapsed)
	}
}

func TestObserveFreshBatchCallsProviderOnceAndPreservesProtocolEvidence(t *testing.T) {
	policy, observations := freshBatchTestFixture(time.Now().UTC())
	provider := &freshBatchTestProvider{observations: observations}

	batch, err := ObserveFreshBatch(context.Background(), provider)
	if err != nil {
		t.Fatalf("ObserveFreshBatch() error = %v", err)
	}
	if provider.calls != 1 {
		t.Fatalf("provider calls = %d, want 1", provider.calls)
	}
	accepted, err := batch.Evaluate(policy, nil)
	if err != nil {
		t.Fatalf("FreshBatch.Evaluate() error = %v", err)
	}
	if len(accepted.Observations) != 3 {
		t.Fatalf("accepted observations = %d, want 3", len(accepted.Observations))
	}
}

func TestFreshBatchIncludesProviderLatencyInConservativeAge(t *testing.T) {
	policy, observations := freshBatchTestFixture(time.Now().UTC())
	const providerDelay = 75 * time.Millisecond
	provider := &freshBatchTestProvider{observations: observations, delay: providerDelay}

	batch, err := ObserveFreshBatch(context.Background(), provider)
	if err != nil {
		t.Fatalf("ObserveFreshBatch() error = %v", err)
	}
	accepted, err := batch.Evaluate(policy, nil)
	if err != nil {
		t.Fatalf("FreshBatch.Evaluate() error = %v", err)
	}

	intersectionLatest := observations[0].Interval.Latest
	for _, observation := range observations[1:] {
		if observation.Interval.Latest.Before(intersectionLatest) {
			intersectionLatest = observation.Interval.Latest
		}
	}
	const minimumExpectedAge = providerDelay / 2
	if age := accepted.Interval.Latest.Sub(intersectionLatest); age < minimumExpectedAge {
		t.Fatalf("conservative age = %s, want at least %s to include provider latency", age, minimumExpectedAge)
	}
}

func TestFreshBatchAdvancesOnlyUpperBoundUsingMonotonicElapsed(t *testing.T) {
	policy, observations := freshBatchTestFixture(time.Now().UTC())
	provider := &freshBatchTestProvider{observations: observations}
	batch, err := ObserveFreshBatch(context.Background(), provider)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(15 * time.Millisecond)
	accepted, err := batch.Evaluate(policy, nil)
	if err != nil {
		t.Fatalf("FreshBatch.Evaluate() error = %v", err)
	}
	expectedEarliest := observations[0].Interval.Earliest
	expectedLatest := observations[0].Interval.Latest
	for _, observation := range observations[1:] {
		if observation.Interval.Earliest.After(expectedEarliest) {
			expectedEarliest = observation.Interval.Earliest
		}
		if observation.Interval.Latest.Before(expectedLatest) {
			expectedLatest = observation.Interval.Latest
		}
	}
	if !accepted.Interval.Earliest.Equal(expectedEarliest) {
		t.Fatalf("earliest = %s, want intersection lower bound %s", accepted.Interval.Earliest, expectedEarliest)
	}
	if !accepted.Interval.Latest.After(expectedLatest) {
		t.Fatalf("latest = %s, want conservatively advanced upper bound after %s", accepted.Interval.Latest, expectedLatest)
	}
	width, err := accepted.Interval.Uncertainty()
	if err != nil {
		t.Fatal(err)
	}
	originalIntersectionWidth := expectedLatest.Sub(expectedEarliest)
	if width <= originalIntersectionWidth {
		t.Fatalf("uncertainty = %s, want > original intersection %s", width, originalIntersectionWidth)
	}
}

func TestFreshBatchCannotBeConsumedTwice(t *testing.T) {
	policy, observations := freshBatchTestFixture(time.Now().UTC())
	batch, err := ObserveFreshBatch(context.Background(), &freshBatchTestProvider{observations: observations})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := batch.Evaluate(policy, nil); err != nil {
		t.Fatalf("first Evaluate() error = %v", err)
	}
	if _, err := batch.Evaluate(policy, nil); !errors.Is(err, ErrFreshBatchConsumed) {
		t.Fatalf("second Evaluate() error = %v, want ErrFreshBatchConsumed", err)
	}
}

func TestFreshBatchRejectsZeroValueAndUnavailableProvider(t *testing.T) {
	policy, _ := freshBatchTestFixture(time.Now().UTC())
	if _, err := (FreshBatch{}).Evaluate(policy, nil); !errors.Is(err, ErrInvalidFreshBatch) {
		t.Fatalf("zero-value Evaluate() error = %v, want ErrInvalidFreshBatch", err)
	}
	_, err := ObserveFreshBatch(context.Background(), &freshBatchTestProvider{err: errors.New("provider unavailable")})
	if err == nil || err.Error() != "provider unavailable" {
		t.Fatalf("ObserveFreshBatch() error = %v, want provider error", err)
	}
}
