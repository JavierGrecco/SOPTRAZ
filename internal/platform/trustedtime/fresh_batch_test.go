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

// ObserveTimedBatch models a protocol provider that projects its evidence
// through the end of acquisition before returning a monotonic completion mark.
func (provider *freshBatchTestProvider) ObserveTimedBatch(ctx context.Context) (TimedEvidenceBatch, error) {
	startedAt, err := suspendAwareMonotonicNanos()
	if err != nil {
		return TimedEvidenceBatch{}, err
	}
	observations, err := provider.ObserveBatch(ctx)
	if err != nil {
		return TimedEvidenceBatch{}, err
	}
	completedAt, err := suspendAwareMonotonicNanos()
	if err != nil {
		return TimedEvidenceBatch{}, err
	}
	if completedAt < startedAt {
		return TimedEvidenceBatch{}, ErrMonotonicClockRegressed
	}
	projection := time.Duration(completedAt - startedAt)
	for index := range observations {
		observations[index].Interval.Earliest = observations[index].Interval.Earliest.Add(projection)
		observations[index].Interval.Latest = observations[index].Interval.Latest.Add(projection)
	}
	return newTimedEvidenceBatchAt(observations, completedAt)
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

func TestFreshBatchDoesNotDoubleCountProviderLatency(t *testing.T) {
	policy, observations := freshBatchTestFixture(time.Now().UTC())
	const providerDelay = 150 * time.Millisecond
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
	age := accepted.Interval.Latest.Sub(intersectionLatest)
	if age < providerDelay-25*time.Millisecond {
		t.Fatalf("provider projection = %s, want at least %s", age, providerDelay-25*time.Millisecond)
	}
	if age > providerDelay+75*time.Millisecond {
		t.Fatalf("provider latency appears to be counted twice: age=%s, provider delay=%s", age, providerDelay)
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

type legacyFreshBatchTestProvider struct {
	observations []Evidence
	delay        time.Duration
	calls        int
}

func (provider *legacyFreshBatchTestProvider) ObserveBatch(ctx context.Context) ([]Evidence, error) {
	provider.calls++
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	startedAt, err := suspendAwareMonotonicNanos()
	if err != nil {
		return nil, err
	}
	if provider.delay > 0 {
		time.Sleep(provider.delay)
	}
	completedAt, err := suspendAwareMonotonicNanos()
	if err != nil {
		return nil, err
	}
	observations := append([]Evidence(nil), provider.observations...)
	projection := time.Duration(completedAt - startedAt)
	for index := range observations {
		observations[index].Interval.Earliest = observations[index].Interval.Earliest.Add(projection)
		observations[index].Interval.Latest = observations[index].Interval.Latest.Add(projection)
	}
	return observations, nil
}

func TestFreshBatchLegacyProviderIsTimestampedOnReturn(t *testing.T) {
	policy, observations := freshBatchTestFixture(time.Now().UTC())
	const providerDelay = 100 * time.Millisecond
	provider := &legacyFreshBatchTestProvider{observations: observations, delay: providerDelay}

	batch, err := ObserveFreshBatch(context.Background(), provider)
	if err != nil {
		t.Fatalf("ObserveFreshBatch() error = %v", err)
	}
	accepted, err := batch.Evaluate(policy, nil)
	if err != nil {
		t.Fatalf("FreshBatch.Evaluate() error = %v", err)
	}
	if provider.calls != 1 {
		t.Fatalf("legacy provider calls = %d, want 1", provider.calls)
	}
	intersectionLatest := observations[0].Interval.Latest
	for _, observation := range observations[1:] {
		if observation.Interval.Latest.Before(intersectionLatest) {
			intersectionLatest = observation.Interval.Latest
		}
	}
	age := accepted.Interval.Latest.Sub(intersectionLatest)
	if age < providerDelay-25*time.Millisecond || age > providerDelay+75*time.Millisecond {
		t.Fatalf("legacy provider latency was not represented exactly once: age=%s provider delay=%s", age, providerDelay)
	}
}

func TestFreshBatchAddsOnlyTimeAfterProviderCompletion(t *testing.T) {
	policy, observations := freshBatchTestFixture(time.Now().UTC())
	provider := &freshBatchTestProvider{observations: observations}
	batch, err := ObserveFreshBatch(context.Background(), provider)
	if err != nil {
		t.Fatalf("ObserveFreshBatch() error = %v", err)
	}

	intersectionLatest := observations[0].Interval.Latest
	for _, observation := range observations[1:] {
		if observation.Interval.Latest.Before(intersectionLatest) {
			intersectionLatest = observation.Interval.Latest
		}
	}
	time.Sleep(25 * time.Millisecond)
	accepted, err := batch.Evaluate(policy, nil)
	if err != nil {
		t.Fatalf("FreshBatch.Evaluate() error = %v", err)
	}
	if age := accepted.Interval.Latest.Sub(intersectionLatest); age < 15*time.Millisecond {
		t.Fatalf("post-completion age = %s, want at least 15ms", age)
	}
	expectedEarliest := observations[0].Interval.Earliest
	for _, observation := range observations[1:] {
		if observation.Interval.Earliest.After(expectedEarliest) {
			expectedEarliest = observation.Interval.Earliest
		}
	}
	if !accepted.Interval.Earliest.Equal(expectedEarliest) {
		t.Fatalf("earliest bound moved after batch completion: got %s, want %s",
			accepted.Interval.Earliest, expectedEarliest)
	}
}

type fixedTimedBatchProvider struct {
	batch TimedEvidenceBatch
	err   error
}

func (provider *fixedTimedBatchProvider) ObserveBatch(context.Context) ([]Evidence, error) {
	return provider.batch.Evidence(), provider.err
}

func (provider *fixedTimedBatchProvider) ObserveTimedBatch(context.Context) (TimedEvidenceBatch, error) {
	return provider.batch, provider.err
}

func TestObserveFreshBatchRejectsCompletionMarkerOutsideProviderCall(t *testing.T) {
	_, observations := freshBatchTestFixture(time.Now().UTC())
	startedAt, err := suspendAwareMonotonicNanos()
	if err != nil {
		t.Fatal(err)
	}
	for name, completedAt := range map[string]int64{
		"before call": startedAt - 1,
		"after return": startedAt + int64(time.Hour),
	} {
		t.Run(name, func(t *testing.T) {
			providerBatch, batchErr := newTimedEvidenceBatchAt(observations, completedAt)
			if batchErr != nil {
				t.Fatalf("newTimedEvidenceBatchAt() = %v", batchErr)
			}
			provider := &fixedTimedBatchProvider{batch: providerBatch}
			if _, observeErr := ObserveFreshBatch(context.Background(), provider); !errors.Is(observeErr, ErrInvalidFreshBatch) {
				t.Fatalf("ObserveFreshBatch() error = %v, want ErrInvalidFreshBatch", observeErr)
			}
		})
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
