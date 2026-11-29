package catalog

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/artifact"
	"github.com/JavierGrecco/SOPTRAZ/internal/platform/trustedtime"
)

func requireLinuxAMD64ArtifactResolver(t *testing.T) {
	t.Helper()
	if current := artifact.CurrentPlatform(); current != (artifact.Platform{OS: "linux", Architecture: "amd64"}) {
		t.Skipf("fixture de metadata firmado fija linux/amd64; resolver de integración omitido en %s/%s", current.OS, current.Architecture)
	}
}

func newOfflineInstalledArtifactResolver(
	t *testing.T,
	descriptor artifact.Descriptor,
	contents []byte,
	createFile bool,
) *artifact.Resolver {
	t.Helper()
	root := t.TempDir()
	targetPath := filepath.Join(root, filepath.FromSlash(descriptor.RelativePath))
	if createFile {
		if err := os.MkdirAll(filepath.Dir(targetPath), 0o700); err != nil {
			t.Fatalf("crear directorios locales del artefacto: %v", err)
		}
		if err := os.WriteFile(targetPath, contents, 0o600); err != nil {
			t.Fatalf("escribir fixture del artefacto: %v", err)
		}
	}
	resolver, err := artifact.NewResolver(root)
	if err != nil {
		t.Fatalf("crear resolver local confinado: %v", err)
	}
	t.Cleanup(func() {
		if err := resolver.Close(); err != nil {
			t.Errorf("cerrar resolver local: %v", err)
		}
	})
	return resolver
}

func newOfflineInstalledArtifactFreshBatch(t *testing.T) (trustedtime.Policy, trustedtime.FreshBatch) {
	t.Helper()
	policy, observations := offlineVerifierTimeFixture(time.Now().UTC())
	provider := &offlineVerifierBatchProvider{observations: observations}
	batch, err := trustedtime.ObserveFreshBatch(context.Background(), provider)
	if err != nil {
		t.Fatalf("obtener lote temporal fresco de fixture: %v", err)
	}
	if provider.calls != 1 {
		t.Fatalf("llamadas al proveedor temporal = %d, want 1", provider.calls)
	}
	return policy, batch
}

func TestOfflineCatalogVerifierVerifiesInstalledArtifactBytes(t *testing.T) {
	requireLinuxAMD64ArtifactResolver(t)
	fixture := createPersistedDelegatedFixture(t)
	requestsBefore := offlineFixtureRequestCount(fixture)
	closeOfflineFixtureOnlineClient(t, fixture)

	targetBytes := []byte("signed delegated osquery fixture payload")
	resolver := newOfflineInstalledArtifactResolver(t, fixture.repository.descriptor, targetBytes, true)
	policy, freshBatch := newOfflineInstalledArtifactFreshBatch(t)
	verifier := newOfflineFixtureVerifier(t, fixture, policy)

	result, err := verifier.VerifyInstalledArtifact(
		context.Background(),
		fixture.repository.descriptor,
		freshBatch,
		resolver,
	)
	if err != nil {
		t.Fatalf("VerifyInstalledArtifact() = %v", err)
	}
	if result.Metadata.Target.Path != fixture.repository.targetPath ||
		result.Metadata.Target.Length != fixture.repository.descriptor.SizeBytes ||
		result.Metadata.Target.SHA256 != fixture.repository.descriptor.SHA256 {
		t.Fatalf("authenticated metadata = %#v, does not match fixture descriptor", result.Metadata.Target)
	}
	if result.Installed.Descriptor != fixture.repository.descriptor ||
		result.Installed.Size != int64(len(targetBytes)) ||
		result.Installed.Path == "" {
		t.Fatalf("resolved installed artifact = %#v", result.Installed)
	}
	if got := offlineFixtureRequestCount(fixture); got != requestsBefore {
		t.Fatalf("offline verification contacted TUF server: requests before=%d after=%d", requestsBefore, got)
	}
	state, err := fixture.store.LoadLastAcceptedTrustedTime(context.Background(), "offline-test-repository")
	if err != nil {
		t.Fatalf("LoadLastAcceptedTrustedTime() = %v", err)
	}
	if state == nil || state.Revision != result.Metadata.TrustedTimeRevision {
		t.Fatalf("trusted-time state = %#v, want revision %d", state, result.Metadata.TrustedTimeRevision)
	}
}

func TestOfflineCatalogVerifierReturnsNoPartialArtifactWhenLocalResolutionFails(t *testing.T) {
	requireLinuxAMD64ArtifactResolver(t)
	tests := []struct {
		name       string
		contents   []byte
		createFile bool
		wantErr    error
	}{
		{
			name:       "installed file is missing",
			createFile: false,
			wantErr:    os.ErrNotExist,
		},
		{
			name:       "installed bytes have the wrong digest",
			contents:   []byte("signed delegated osquery fixture payloaD"),
			createFile: true,
			wantErr:    artifact.ErrArtifactIntegrity,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fixture := createPersistedDelegatedFixture(t)
			requestsBefore := offlineFixtureRequestCount(fixture)
			closeOfflineFixtureOnlineClient(t, fixture)

			resolver := newOfflineInstalledArtifactResolver(
				t,
				fixture.repository.descriptor,
				test.contents,
				test.createFile,
			)
			policy, freshBatch := newOfflineInstalledArtifactFreshBatch(t)
			verifier := newOfflineFixtureVerifier(t, fixture, policy)

			result, err := verifier.VerifyInstalledArtifact(
				context.Background(),
				fixture.repository.descriptor,
				freshBatch,
				resolver,
			)
			if !errors.Is(err, test.wantErr) {
				t.Fatalf("VerifyInstalledArtifact() error = %v, want %v", err, test.wantErr)
			}
			if result.Metadata.Target.Path != "" ||
				result.Metadata.RepositoryID != "" ||
				result.Installed.Path != "" ||
				result.Installed.Size != 0 {
				t.Fatalf("failed local resolution leaked partial verified result: %#v", result)
			}
			if got := offlineFixtureRequestCount(fixture); got != requestsBefore {
				t.Fatalf("offline verification contacted TUF server: requests before=%d after=%d", requestsBefore, got)
			}

			// The authenticated time decision remains durable even when the local
			// file is missing or corrupt; only the composite artifact result fails.
			state, stateErr := fixture.store.LoadLastAcceptedTrustedTime(context.Background(), "offline-test-repository")
			if stateErr != nil {
				t.Fatalf("LoadLastAcceptedTrustedTime() = %v", stateErr)
			}
			if state == nil || state.Revision != 1 {
				t.Fatalf("trusted-time high-water after local failure = %#v, want revision 1", state)
			}
		})
	}
}

func TestOfflineCatalogVerifierRequiresLocalArtifactResolver(t *testing.T) {
	requireLinuxAMD64ArtifactResolver(t)
	fixture := createPersistedDelegatedFixture(t)
	closeOfflineFixtureOnlineClient(t, fixture)
	policy, freshBatch := newOfflineInstalledArtifactFreshBatch(t)
	verifier := newOfflineFixtureVerifier(t, fixture, policy)

	result, err := verifier.VerifyInstalledArtifact(
		context.Background(),
		fixture.repository.descriptor,
		freshBatch,
		nil,
	)
	if !errors.Is(err, ErrOfflineInstalledArtifactResolverUnavailable) {
		t.Fatalf("VerifyInstalledArtifact() error = %v, want resolver unavailable", err)
	}
	if result.Metadata.Target.Path != "" || result.Installed.Path != "" {
		t.Fatalf("missing resolver returned a partial result: %#v", result)
	}
	state, stateErr := fixture.store.LoadLastAcceptedTrustedTime(context.Background(), "offline-test-repository")
	if stateErr != nil {
		t.Fatalf("LoadLastAcceptedTrustedTime() = %v", stateErr)
	}
	if state != nil {
		t.Fatalf("missing resolver should not consume freshness or commit a time decision: %#v", state)
	}
}


type offlineInstalledArtifactResolverFunc func(artifact.Descriptor) (artifact.ResolvedArtifact, error)

func (resolver offlineInstalledArtifactResolverFunc) Resolve(descriptor artifact.Descriptor) (artifact.ResolvedArtifact, error) {
	return resolver(descriptor)
}

func TestOfflineCatalogVerifierRejectsInconsistentLocalResolverResult(t *testing.T) {
	fixture := createPersistedDelegatedFixture(t)
	closeOfflineFixtureOnlineClient(t, fixture)
	policy, freshBatch := newOfflineInstalledArtifactFreshBatch(t)
	verifier := newOfflineFixtureVerifier(t, fixture, policy)

	calls := 0
	resolver := offlineInstalledArtifactResolverFunc(func(descriptor artifact.Descriptor) (artifact.ResolvedArtifact, error) {
		calls++
		return artifact.ResolvedArtifact{
			Descriptor: descriptor,
			Path:       filepath.Join(t.TempDir(), "reported-but-not-verified"),
			Size:       descriptor.SizeBytes - 1,
		}, nil
	})
	result, err := verifier.VerifyInstalledArtifact(
		context.Background(),
		fixture.repository.descriptor,
		freshBatch,
		resolver,
	)
	if !errors.Is(err, ErrOfflineInstalledArtifactMismatch) {
		t.Fatalf("VerifyInstalledArtifact() error = %v, want ErrOfflineInstalledArtifactMismatch", err)
	}
	if calls != 1 {
		t.Fatalf("local resolver calls = %d, want 1", calls)
	}
	if result.Metadata.Target.Path != "" || result.Installed.Path != "" {
		t.Fatalf("inconsistent local result leaked a partial artifact: %#v", result)
	}
}
