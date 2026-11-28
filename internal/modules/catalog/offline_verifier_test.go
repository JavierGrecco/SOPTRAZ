package catalog

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/platform/trustedtime"
)

type offlineVerifierBatchProvider struct {
	observations []trustedtime.Evidence
	err          error
	calls        int
}

func (provider *offlineVerifierBatchProvider) ObserveBatch(ctx context.Context) ([]trustedtime.Evidence, error) {
	provider.calls++
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if provider.err != nil {
		return nil, provider.err
	}
	return append([]trustedtime.Evidence(nil), provider.observations...), nil
}

func (provider *offlineVerifierBatchProvider) ObserveTimedBatch(ctx context.Context) (trustedtime.TimedEvidenceBatch, error) {
	observations, err := provider.ObserveBatch(ctx)
	if err != nil {
		return trustedtime.TimedEvidenceBatch{}, err
	}
	return trustedtime.NewTimedEvidenceBatch(observations)
}

func offlineVerifierTimeFixture(start time.Time) (trustedtime.Policy, []trustedtime.Evidence) {
	ids := []string{"witness-a", "witness-b", "witness-c"}
	operators := []string{"operator-a", "operator-b", "operator-c"}
	observations := make([]trustedtime.Evidence, 0, len(ids))
	allowed := make([]trustedtime.SourcePolicy, 0, len(ids))
	for index, id := range ids {
		keyID := "key-" + id
		anchorID := "anchor-" + id
		rule := trustedtime.SourcePolicy{
			ID:            id,
			OperatorID:    operators[index],
			Kind:          trustedtime.SourceRoughtime,
			Assurance:     trustedtime.AssuranceAttested,
			TrustAnchorID: anchorID,
			AllowedKeyIDs: []string{keyID},
		}
		allowed = append(allowed, rule)
		earliest := start.Add(time.Duration(index) * 100 * time.Millisecond)
		latest := start.Add(3*time.Second + time.Duration(index)*100*time.Millisecond)
		observations = append(observations, trustedtime.Evidence{
			Interval: trustedtime.Interval{Earliest: earliest, Latest: latest},
			Source: trustedtime.Source{
				ID:            id,
				OperatorID:    operators[index],
				Kind:          trustedtime.SourceRoughtime,
				Assurance:     trustedtime.AssuranceAttested,
				TrustAnchorID: anchorID,
				KeyID:         keyID,
			},
			EvidenceSHA256: strings.Repeat(string(rune('a'+index)), 64),
		})
	}
	return trustedtime.Policy{
		AllowedSources:              allowed,
		MinimumAssurance:            trustedtime.AssuranceAttested,
		MinimumIndependentOperators: 3,
		MaximumUncertainty:          5 * time.Second,
	}, observations
}

func closeOfflineFixtureOnlineClient(t *testing.T, fixture persistedDelegatedFixture) {
	t.Helper()
	if err := fixture.client.Close(); err != nil {
		t.Fatalf("close online fixture client: %v", err)
	}
	fixture.server.Close()
}

func offlineFixtureRequestCount(fixture persistedDelegatedFixture) int {
	fixture.requestsMu.Lock()
	defer fixture.requestsMu.Unlock()
	return len(*fixture.requests)
}

func newOfflineFixtureVerifier(
	t *testing.T,
	fixture persistedDelegatedFixture,
	policy trustedtime.Policy,
) *OfflineCatalogVerifier {
	t.Helper()
	verifier, err := NewOfflineCatalogVerifier(OfflineCatalogVerifierConfig{
		Anchor:         fixture.anchor,
		Store:          fixture.store,
		RepositoryID:   "offline-test-repository",
		TimePolicy:     policy,
		MaxDelegations: 4,
	})
	if err != nil {
		t.Fatalf("NewOfflineCatalogVerifier() = %v", err)
	}
	return verifier
}

func TestNewOfflineCatalogVerifierCopiesTrustedTimePolicy(t *testing.T) {
	fixture := createPersistedDelegatedFixture(t)
	policy, _ := offlineVerifierTimeFixture(time.Now().UTC())
	verifier := newOfflineFixtureVerifier(t, fixture, policy)

	originalSourceID := verifier.timePolicy.AllowedSources[0].ID
	originalKeyID := verifier.timePolicy.AllowedSources[0].AllowedKeyIDs[0]
	policy.AllowedSources[0].ID = "mutated-source"
	policy.AllowedSources[0].AllowedKeyIDs[0] = "mutated-key"

	if verifier.timePolicy.AllowedSources[0].ID != originalSourceID ||
		verifier.timePolicy.AllowedSources[0].AllowedKeyIDs[0] != originalKeyID {
		t.Fatal("verifier policy changed after the caller mutated its configuration")
	}
}

func TestOfflineCatalogVerifierBindsFreshTimeAndArtifactDescriptorWithoutRepositoryNetwork(t *testing.T) {
	fixture := createPersistedDelegatedFixture(t)
	closeOfflineFixtureOnlineClient(t, fixture)
	requestsBefore := offlineFixtureRequestCount(fixture)

	policy, observations := offlineVerifierTimeFixture(time.Now().UTC())
	provider := &offlineVerifierBatchProvider{observations: observations}
	freshBatch, err := trustedtime.ObserveFreshBatch(context.Background(), provider)
	if err != nil {
		t.Fatalf("ObserveFreshBatch() = %v", err)
	}
	verifier := newOfflineFixtureVerifier(t, fixture, policy)

	result, err := verifier.VerifyDescriptor(context.Background(), fixture.repository.descriptor, freshBatch)
	if err != nil {
		t.Fatalf("VerifyDescriptor() = %v", err)
	}
	if result.Target.Path != fixture.repository.targetPath ||
		result.Target.Length != fixture.repository.descriptor.SizeBytes ||
		result.Target.SHA256 != fixture.repository.descriptor.SHA256 {
		t.Fatalf("verified target = %#v, does not match the signed artifact descriptor", result.Target)
	}
	if result.RepositoryID != "offline-test-repository" || result.GenerationID < 1 ||
		result.Root.Version != 1 || result.TrustedTimeRevision != 1 {
		t.Fatalf("offline verification evidence = %#v", result)
	}
	accepted, err := policy.Evaluate(observations, nil)
	if err != nil {
		t.Fatalf("evaluate test observations: %v", err)
	}
	expectedReferenceTime, err := accepted.ReferenceTime()
	if err != nil {
		t.Fatalf("accepted ReferenceTime(): %v", err)
	}
	if result.ReferenceTime.Before(expectedReferenceTime) {
		t.Fatalf("ReferenceTime = %s, must not precede the provider's accepted upper bound %s",
			result.ReferenceTime, expectedReferenceTime)
	}
	if provider.calls != 1 {
		t.Fatalf("time provider calls = %d, want exactly one fresh batch", provider.calls)
	}

	persisted, err := fixture.store.LoadLastAcceptedTrustedTime(context.Background(), "offline-test-repository")
	if err != nil {
		t.Fatalf("LoadLastAcceptedTrustedTime() = %v", err)
	}
	if persisted == nil || persisted.Revision != result.TrustedTimeRevision {
		t.Fatalf("persisted time state = %#v, want revision %d", persisted, result.TrustedTimeRevision)
	}
	if !persisted.Accepted.Interval.Latest.Equal(result.ReferenceTime) {
		t.Fatalf("returned ReferenceTime = %s, want persisted high-water %s",
			result.ReferenceTime, persisted.Accepted.Interval.Latest)
	}
	if got := offlineFixtureRequestCount(fixture); got != requestsBefore {
		t.Fatalf("offline verification contacted repository metadata server: requests before=%d after=%d", requestsBefore, got)
	}

	// The verifier must release the same inter-process lock used by online
	// refresh, including on a successful return.
	lock, err := acquirePersistentTUFRepositoryLock(fixture.store, "offline-test-repository")
	if err != nil {
		t.Fatalf("repository lock remained held after verification: %v", err)
	}
	if err := lock.Unlock(); err != nil {
		t.Fatalf("release post-verification lock probe: %v", err)
	}
}

func TestOfflineCatalogVerifierFailsClosedWhenFreshTimeIsUnavailable(t *testing.T) {
	fixture := createPersistedDelegatedFixture(t)
	closeOfflineFixtureOnlineClient(t, fixture)
	policy, _ := offlineVerifierTimeFixture(time.Now().UTC())
	provider := &offlineVerifierBatchProvider{err: errors.New("time provider unavailable")}
	if _, providerErr := trustedtime.ObserveFreshBatch(context.Background(), provider); providerErr == nil {
		t.Fatal("ObserveFreshBatch() succeeded despite unavailable time provider")
	}
	verifier := newOfflineFixtureVerifier(t, fixture, policy)

	_, err := verifier.VerifyDescriptor(context.Background(), fixture.repository.descriptor, trustedtime.FreshBatch{})
	if !errors.Is(err, ErrOfflineTrustedTimeUnavailable) {
		t.Fatalf("VerifyDescriptor() error = %v, want ErrOfflineTrustedTimeUnavailable", err)
	}
	state, loadErr := fixture.store.LoadLastAcceptedTrustedTime(context.Background(), "offline-test-repository")
	if loadErr != nil {
		t.Fatalf("LoadLastAcceptedTrustedTime() after unavailable time: %v", loadErr)
	}
	if state != nil {
		t.Fatalf("verifier reused or fabricated time despite no fresh provider evidence: %#v", state)
	}
	if provider.calls != 1 {
		t.Fatalf("time provider calls = %d, want 1", provider.calls)
	}
}

func TestOfflineCatalogVerifierRejectsTimeRegressionAgainstPersistedFloor(t *testing.T) {
	fixture := createPersistedDelegatedFixture(t)
	closeOfflineFixtureOnlineClient(t, fixture)
	ctx := context.Background()

	policy, futureObservations := offlineVerifierTimeFixture(time.Now().UTC().Add(time.Hour))
	futureAccepted, err := policy.Evaluate(futureObservations, nil)
	if err != nil {
		t.Fatalf("prepare future high-water fixture: %v", err)
	}
	initial, err := fixture.store.CommitLastAcceptedTrustedTime(ctx, "offline-test-repository", 0, futureAccepted)
	if err != nil {
		t.Fatalf("persist initial future high-water: %v", err)
	}

	_, regressingObservations := offlineVerifierTimeFixture(time.Now().UTC())
	provider := &offlineVerifierBatchProvider{observations: regressingObservations}
	freshBatch, batchErr := trustedtime.ObserveFreshBatch(ctx, provider)
	if batchErr != nil {
		t.Fatalf("ObserveFreshBatch() = %v", batchErr)
	}
	verifier := newOfflineFixtureVerifier(t, fixture, policy)
	_, err = verifier.VerifyDescriptor(ctx, fixture.repository.descriptor, freshBatch)
	if !errors.Is(err, ErrOfflineTrustedTimeUnavailable) || !errors.Is(err, trustedtime.ErrTimeRegression) {
		t.Fatalf("VerifyDescriptor() error = %v, want trusted-time regression wrapped as unavailable", err)
	}

	after, err := fixture.store.LoadLastAcceptedTrustedTime(ctx, "offline-test-repository")
	if err != nil {
		t.Fatalf("LoadLastAcceptedTrustedTime() after regression: %v", err)
	}
	if after == nil || after.Revision != initial.Revision ||
		!after.Accepted.Interval.Latest.Equal(initial.Accepted.Interval.Latest) {
		t.Fatalf("trusted-time floor changed after rejected regression: got %#v, want %#v", after, initial)
	}
}

func TestOfflineCatalogVerifierRefusesToRunBesideOnlineWriter(t *testing.T) {
	fixture := createPersistedDelegatedFixture(t)
	policy, observations := offlineVerifierTimeFixture(time.Now().UTC())
	provider := &offlineVerifierBatchProvider{observations: observations}
	freshBatch, batchErr := trustedtime.ObserveFreshBatch(context.Background(), provider)
	if batchErr != nil {
		t.Fatalf("ObserveFreshBatch() = %v", batchErr)
	}
	verifier := newOfflineFixtureVerifier(t, fixture, policy)

	_, err := verifier.VerifyDescriptor(context.Background(), fixture.repository.descriptor, freshBatch)
	if !errors.Is(err, ErrTUFRepositoryInUse) {
		t.Fatalf("VerifyDescriptor() error = %v, want ErrTUFRepositoryInUse while online writer holds lock", err)
	}
	if provider.calls != 1 {
		t.Fatalf("provider calls = %d, want the caller-side single fresh-time acquisition", provider.calls)
	}
}

func TestOfflineCatalogVerifierRejectsDescriptorMismatchAfterMetadataReplay(t *testing.T) {
	fixture := createPersistedDelegatedFixture(t)
	closeOfflineFixtureOnlineClient(t, fixture)
	policy, observations := offlineVerifierTimeFixture(time.Now().UTC())
	provider := &offlineVerifierBatchProvider{observations: observations}
	freshBatch, batchErr := trustedtime.ObserveFreshBatch(context.Background(), provider)
	if batchErr != nil {
		t.Fatalf("ObserveFreshBatch() = %v", batchErr)
	}
	verifier := newOfflineFixtureVerifier(t, fixture, policy)

	mismatched := fixture.repository.descriptor
	mismatched.Version = "99.99.99"
	_, err := verifier.VerifyDescriptor(context.Background(), mismatched, freshBatch)
	if !errors.Is(err, ErrTargetDescriptorMismatch) {
		t.Fatalf("VerifyDescriptor() error = %v, want ErrTargetDescriptorMismatch", err)
	}
	state, loadErr := fixture.store.LoadLastAcceptedTrustedTime(context.Background(), "offline-test-repository")
	if loadErr != nil {
		t.Fatalf("LoadLastAcceptedTrustedTime() after descriptor mismatch: %v", loadErr)
	}
	if state == nil || state.Revision != 1 {
		t.Fatalf("fresh time floor should remain committed even when a target descriptor is rejected: %#v", state)
	}
}
