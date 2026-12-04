package supervisor

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/artifact"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/catalog"
	"github.com/JavierGrecco/SOPTRAZ/internal/platform/trustedtime"
	"github.com/JavierGrecco/SOPTRAZ/internal/storage/sqlitetuf"
)

type trustedOnlineBindingTimeProvider struct {
	observations []trustedtime.Evidence
	calls        int
}

func (provider *trustedOnlineBindingTimeProvider) ObserveBatch(ctx context.Context) ([]trustedtime.Evidence, error) {
	provider.calls++
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return append([]trustedtime.Evidence(nil), provider.observations...), nil
}

func (provider *trustedOnlineBindingTimeProvider) ObserveTimedBatch(ctx context.Context) (trustedtime.TimedEvidenceBatch, error) {
	observations, err := provider.ObserveBatch(ctx)
	if err != nil {
		return trustedtime.TimedEvidenceBatch{}, err
	}
	return trustedtime.NewTimedEvidenceBatch(observations)
}

func trustedOnlineBindingTimePolicy(start time.Time) (trustedtime.Policy, []trustedtime.Evidence) {
	ids := []string{"online-witness-a", "online-witness-b", "online-witness-c"}
	operators := []string{"online-operator-a", "online-operator-b", "online-operator-c"}
	policy := trustedtime.Policy{
		MinimumAssurance:            trustedtime.AssuranceAttested,
		MinimumIndependentOperators: 3,
		MaximumUncertainty:          5 * time.Second,
	}
	observations := make([]trustedtime.Evidence, 0, len(ids))
	for index, id := range ids {
		keyID := "key-" + id
		anchorID := "anchor-" + id
		policy.AllowedSources = append(policy.AllowedSources, trustedtime.SourcePolicy{
			ID:            id,
			OperatorID:    operators[index],
			Kind:          trustedtime.SourceRoughtime,
			Assurance:     trustedtime.AssuranceAttested,
			TrustAnchorID: anchorID,
			AllowedKeyIDs: []string{keyID},
		})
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
	return policy, observations
}

func trustedOnlineBindingFreshBatch(t *testing.T) trustedtime.FreshBatch {
	t.Helper()
	_, observations := trustedOnlineBindingTimePolicy(time.Now().UTC())
	provider := &trustedOnlineBindingTimeProvider{observations: observations}
	batch, err := trustedtime.ObserveFreshBatch(context.Background(), provider)
	if err != nil {
		t.Fatalf("ObserveFreshBatch(): %v", err)
	}
	if provider.calls != 1 {
		t.Fatalf("trusted-time provider calls = %d, want one", provider.calls)
	}
	return batch
}

func TestTrustedOnlineProcessArtifactBindingEndToEndRequiresFreshRevalidationAndNeverLaunches(t *testing.T) {
	current := artifact.CurrentPlatform()
	if current.OS != "linux" || current.Architecture != "amd64" {
		t.Skipf("private materializer integration fixture currently runs on linux/amd64; current=%s/%s", current.OS, current.Architecture)
	}
	fixture := makeOnlineBindingRepositoryFixture(t)
	server := startOnlineBindingRepository(t, fixture)
	rootDigest := sha256.Sum256(fixture.rootJSON)
	anchor, err := catalog.NewPinnedTrustAnchor(fixture.rootJSON, hex.EncodeToString(rootDigest[:]))
	if err != nil {
		t.Fatalf("NewPinnedTrustAnchor(): %v", err)
	}
	store, err := sqlitetuf.Open(context.Background(), filepath.Join(t.TempDir(), "trusted-online-binding.sqlite"))
	if err != nil {
		t.Fatalf("open trusted online SQLite store: %v", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("close trusted online SQLite store: %v", err)
		}
	})
	policy, _ := trustedOnlineBindingTimePolicy(time.Now().UTC())
	verifier, err := catalog.NewOnlineCatalogVerifier(catalog.OnlineCatalogVerifierConfig{
		Anchor:       anchor,
		Store:        store,
		RepositoryID: "supervisor-trusted-online-binding",
		TUF: catalog.TUFClientConfig{
			MetadataURL:               server.URL + "/metadata",
			RequestTimeout:            3 * time.Second,
			RetryCount:                1,
			MaxRootRotations:          4,
			MaxDelegations:            4,
			AllowInsecureLoopbackHTTP: true,
		},
		TimePolicy: policy,
	})
	if err != nil {
		t.Fatalf("NewOnlineCatalogVerifier(): %v", err)
	}
	t.Cleanup(func() {
		if err := verifier.Close(); err != nil {
			t.Errorf("close online verifier: %v", err)
		}
	})

	privateParent := filepath.Join(t.TempDir(), "private-parent")
	if err := os.Mkdir(privateParent, 0o700); err != nil {
		t.Fatalf("create private parent: %v", err)
	}
	resolver, err := artifact.NewPrivateResolver(privateParent, "artifacts")
	if err != nil {
		t.Fatalf("NewPrivateResolver(): %v", err)
	}
	t.Cleanup(func() {
		if err := resolver.Close(); err != nil {
			t.Errorf("close artifact resolver: %v", err)
		}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	downloaded, err := verifier.DownloadAndMaterializeTarget(
		ctx,
		fixture.descriptor,
		trustedOnlineBindingFreshBatch(t),
		resolver,
	)
	if err != nil {
		t.Fatalf("OnlineCatalogVerifier.DownloadAndMaterializeTarget(): %v", err)
	}

	binding, err := NewTrustedOnlineProcessArtifactBinding(
		ctx,
		validProcessProfile(),
		downloaded,
		trustedOnlineBindingFreshBatch(t),
	)
	if err != nil {
		t.Fatalf("NewTrustedOnlineProcessArtifactBinding(): %v", err)
	}
	provenance := binding.Provenance()
	if provenance.RepositoryID != "supervisor-trusted-online-binding" ||
		provenance.TrustedTimeRevision != 2 ||
		provenance.GenerationID < 1 ||
		provenance.ReferenceTime.IsZero() {
		t.Fatalf("trusted online supervisor provenance = %#v", provenance)
	}
	if binding.Profile().ArtifactID != fixture.descriptor.ID ||
		binding.Target().Path != fixture.targetPath ||
		binding.InstalledArtifact().Descriptor != fixture.descriptor {
		t.Fatalf("trusted online supervisor binding lost identity: profile=%#v target=%#v artifact=%#v",
			binding.Profile(), binding.Target(), binding.InstalledArtifact())
	}
	if !binding.RequiresFreshTrustedTimeRevalidation() {
		t.Fatal("trusted online supervisor binding must require a new FreshBatch before sensitive use")
	}
	if binding.LaunchAuthorized() {
		t.Fatal("trusted online supervisor binding must never authorize launch without a process preflight")
	}

	revalidated, err := binding.Revalidate(ctx, trustedOnlineBindingFreshBatch(t))
	if err != nil {
		t.Fatalf("TrustedOnlineProcessArtifactBinding.Revalidate(): %v", err)
	}
	if revalidated.Provenance().TrustedTimeRevision != 3 ||
		revalidated.InstalledArtifact().Path != binding.InstalledArtifact().Path ||
		revalidated.LaunchAuthorized() {
		t.Fatalf("trusted online binding revalidation changed identity or launch gate: provenance=%#v artifact=%#v",
			revalidated.Provenance(), revalidated.InstalledArtifact())
	}

	if _, err := NewTrustedOnlineProcessArtifactBinding(
		ctx,
		validProcessProfile(),
		catalog.TrustedOnlineMaterializedArtifact{},
		trustedOnlineBindingFreshBatch(t),
	); !errors.Is(err, ErrProcessPreflightUnavailable) {
		t.Fatalf("trusted online binding accepted missing opaque evidence: %v", err)
	}
}
