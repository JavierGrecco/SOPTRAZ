package catalog

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/platform/trustedtime"
	"github.com/JavierGrecco/SOPTRAZ/internal/storage/sqlitetuf"
	"github.com/theupdateframework/go-tuf/v2/metadata"
)

func newOnlineVerifierFixture(
	t *testing.T,
	fixture delegatedRepositoryFixture,
) (*OnlineCatalogVerifier, *sqlitetuf.Store, string) {
	t.Helper()
	server, _, _ := startDelegatedMetadataServer(t, fixture)
	store, err := sqlitetuf.Open(context.Background(), filepath.Join(t.TempDir(), "online-trust.sqlite"))
	if err != nil {
		t.Fatalf("open online trust store: %v", err)
	}
	anchor, err := NewPinnedTrustAnchor(fixture.rootJSON, rootPin(fixture.rootJSON))
	if err != nil {
		_ = store.Close()
		t.Fatalf("NewPinnedTrustAnchor(): %v", err)
	}
	repositoryID := "online-time-verifier-test"
	verifier, err := NewOnlineCatalogVerifier(OnlineCatalogVerifierConfig{
		Anchor:       anchor,
		Store:        store,
		RepositoryID: repositoryID,
		TUF: TUFClientConfig{
			MetadataURL:               server.URL + "/metadata",
			RequestTimeout:            3 * time.Second,
			RetryCount:                1,
			MaxRootRotations:          4,
			MaxDelegations:            4,
			AllowInsecureLoopbackHTTP: true,
		},
		TimePolicy: func() trustedtime.Policy {
			policy, _ := offlineVerifierTimeFixture(time.Now().UTC())
			return policy
		}(),
	})
	if err != nil {
		_ = store.Close()
		server.Close()
		t.Fatalf("NewOnlineCatalogVerifier(): %v", err)
	}
	t.Cleanup(func() {
		if err := verifier.Close(); err != nil {
			t.Errorf("close online catalog verifier: %v", err)
		}
		server.Close()
		if err := store.Close(); err != nil {
			t.Errorf("close online trust store: %v", err)
		}
	})
	return verifier, store, repositoryID
}

func newOnlineVerifierFreshBatch(t *testing.T, start time.Time) trustedtime.FreshBatch {
	t.Helper()
	_, observations := offlineVerifierTimeFixture(start)
	provider := &offlineVerifierBatchProvider{observations: observations}
	batch, err := trustedtime.ObserveFreshBatch(context.Background(), provider)
	if err != nil {
		t.Fatalf("ObserveFreshBatch(): %v", err)
	}
	if provider.calls != 1 {
		t.Fatalf("trusted-time provider calls = %d, want one", provider.calls)
	}
	return batch
}

func TestOnlineCatalogVerifierUsesFreshBatchAndPersistsTrustedProvenance(t *testing.T) {
	fixture := makeDelegatedRepositoryFixture(t)
	verifier, store, repositoryID := newOnlineVerifierFixture(t, fixture)
	batch := newOnlineVerifierFreshBatch(t, time.Now().UTC())

	verified, err := verifier.VerifyDescriptor(context.Background(), fixture.descriptor, batch)
	if err != nil {
		t.Fatalf("VerifyDescriptor(): %v", err)
	}
	if verified.Metadata().Path != fixture.targetPath ||
		verified.Metadata().Length != fixture.descriptor.SizeBytes ||
		verified.Metadata().SHA256 != fixture.descriptor.SHA256 {
		t.Fatalf("online target evidence = %#v, want signed descriptor binding", verified.Metadata())
	}
	provenance := verified.Provenance()
	if provenance.RepositoryID != repositoryID ||
		provenance.GenerationID != 1 ||
		provenance.Root.Version != 1 ||
		provenance.TrustedTimeRevision != 1 ||
		provenance.ReferenceTime.IsZero() {
		t.Fatalf("online trusted provenance = %#v", provenance)
	}

	persistedTime, err := store.LoadLastAcceptedTrustedTime(context.Background(), repositoryID)
	if err != nil {
		t.Fatalf("LoadLastAcceptedTrustedTime(): %v", err)
	}
	if persistedTime == nil ||
		persistedTime.Revision != provenance.TrustedTimeRevision ||
		!persistedTime.Accepted.Interval.Latest.Equal(provenance.ReferenceTime) {
		t.Fatalf("persisted trusted time = %#v, want provenance %#v", persistedTime, provenance)
	}

	generation, err := store.LoadActiveGeneration(context.Background(), repositoryID)
	if err != nil {
		t.Fatalf("LoadActiveGeneration(): %v", err)
	}
	if generation.ID != provenance.GenerationID || len(generation.Roles) != 4 {
		t.Fatalf("online generation = ID %d with %d roles, want ID %d and timestamp/snapshot/targets/osquery",
			generation.ID, len(generation.Roles), provenance.GenerationID)
	}
	roles := make(map[string]bool, len(generation.Roles))
	for _, role := range generation.Roles {
		roles[role.Role] = true
	}
	for _, required := range []string{"timestamp", "snapshot", "targets", "osquery"} {
		if !roles[required] {
			t.Fatalf("online generation is missing required role %q: %#v", required, generation.Roles)
		}
	}

}

func TestOnlineCatalogVerifierRejectsMetadataExpiredAtFreshBatchReference(t *testing.T) {
	fixture := makeDelegatedRepositoryFixture(t)
	verifier, store, repositoryID := newOnlineVerifierFixture(t, fixture)

	// The repository metadata expires roughly one day from the machine's
	// current time. A valid but future-dated authenticated batch proves that
	// online expiry is decided by FreshBatch, not by time.Now() in go-tuf.
	batch := newOnlineVerifierFreshBatch(t, time.Now().UTC().Add(48*time.Hour))
	_, err := verifier.VerifyDescriptor(context.Background(), fixture.descriptor, batch)
	if !errors.Is(err, ErrMetadataExpiredAtOrBefore) {
		t.Fatalf("VerifyDescriptor() with future FreshBatch = %v, want ErrMetadataExpiredAtOrBefore", err)
	}

	// The accepted high-water is deliberately fail-forward: a later metadata
	// verification failure cannot make the older time usable again.
	persisted, loadErr := store.LoadLastAcceptedTrustedTime(context.Background(), repositoryID)
	if loadErr != nil {
		t.Fatalf("LoadLastAcceptedTrustedTime(): %v", loadErr)
	}
	if persisted == nil || persisted.Revision != 1 {
		t.Fatalf("trusted-time high-water after expiry rejection = %#v, want revision 1", persisted)
	}
	if _, loadErr := store.LoadActiveGeneration(context.Background(), repositoryID); !errors.Is(loadErr, sqlitetuf.ErrGenerationNotFound) {
		t.Fatalf("LoadActiveGeneration() after expiry rejection = %v, want no committed generation", loadErr)
	}
}

func TestOnlineCatalogVerifierRejectsTrustedTimeRegression(t *testing.T) {
	fixture := makeDelegatedRepositoryFixture(t)
	verifier, store, repositoryID := newOnlineVerifierFixture(t, fixture)
	firstBatch := newOnlineVerifierFreshBatch(t, time.Now().UTC())
	if _, err := verifier.VerifyDescriptor(context.Background(), fixture.descriptor, firstBatch); err != nil {
		t.Fatalf("initial VerifyDescriptor(): %v", err)
	}
	before, err := store.LoadLastAcceptedTrustedTime(context.Background(), repositoryID)
	if err != nil || before == nil {
		t.Fatalf("load initial trusted-time high-water: state=%#v err=%v", before, err)
	}

	regressedBatch := newOnlineVerifierFreshBatch(t, time.Now().UTC().Add(-time.Hour))
	if _, err := verifier.VerifyDescriptor(context.Background(), fixture.descriptor, regressedBatch); !errors.Is(err, trustedtime.ErrTimeRegression) {
		t.Fatalf("VerifyDescriptor() with regressed FreshBatch = %v, want ErrTimeRegression", err)
	}
	after, err := store.LoadLastAcceptedTrustedTime(context.Background(), repositoryID)
	if err != nil || after == nil {
		t.Fatalf("load trusted-time high-water after regression: state=%#v err=%v", after, err)
	}
	if after.Revision != before.Revision ||
		!after.Accepted.Interval.Latest.Equal(before.Accepted.Interval.Latest) {
		t.Fatalf("regressed FreshBatch changed trusted-time high-water: before=%#v after=%#v", before, after)
	}
}

func TestOnlineCatalogVerifierRejectsMissingFreshBatch(t *testing.T) {
	fixture := makeDelegatedRepositoryFixture(t)
	verifier, _, _ := newOnlineVerifierFixture(t, fixture)
	if _, err := verifier.VerifyDescriptor(context.Background(), fixture.descriptor, trustedtime.FreshBatch{}); !errors.Is(err, trustedtime.ErrInvalidFreshBatch) {
		t.Fatalf("VerifyDescriptor() without a FreshBatch = %v, want ErrInvalidFreshBatch", err)
	}
}


func TestValidateTopLevelMetadataRoleName(t *testing.T) {
	for _, role := range []string{metadata.SNAPSHOT, metadata.TARGETS} {
		t.Run(role, func(t *testing.T) {
			if err := validateTopLevelMetadataRoleName(role); err != nil {
				t.Fatalf("validateTopLevelMetadataRoleName(%q) error = %v", role, err)
			}
		})
	}
	for _, role := range []string{"", metadata.ROOT, metadata.TIMESTAMP, "snapshot/child", "osquery"} {
		t.Run("reject_"+role, func(t *testing.T) {
			if err := validateTopLevelMetadataRoleName(role); err == nil {
				t.Fatalf("validateTopLevelMetadataRoleName(%q) unexpectedly succeeded", role)
			}
		})
	}
}
