package catalog

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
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

func newOfflinePrivateArtifactResolver(t *testing.T) (*artifact.Resolver, string) {
	t.Helper()
	parent := t.TempDir()
	if err := os.Chmod(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	resolver, err := artifact.NewPrivateResolver(parent, "managed-artifacts")
	if err != nil {
		t.Fatalf("NewPrivateResolver() = %v", err)
	}
	t.Cleanup(func() {
		if err := resolver.Close(); err != nil {
			t.Errorf("cerrar resolver privado: %v", err)
		}
	})
	return resolver, filepath.Join(parent, "managed-artifacts")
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

func TestOfflineCatalogVerifierRejectsReadOnlyResolverBeforeConsumingFreshBatch(t *testing.T) {
	fixture := createPersistedDelegatedFixture(t)
	closeOfflineFixtureOnlineClient(t, fixture)
	resolver, err := artifact.NewResolver(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer resolver.Close()
	policy, freshBatch := newOfflineInstalledArtifactFreshBatch(t)
	verifier := newOfflineFixtureVerifier(t, fixture, policy)

	result, err := verifier.MaterializeVerifiedArtifact(
		context.Background(),
		fixture.repository.descriptor,
		freshBatch,
		resolver,
		bytes.NewReader([]byte("signed delegated osquery fixture payload")),
	)
	if !errors.Is(err, artifact.ErrArtifactMaterializerUnavailable) {
		t.Fatalf("MaterializeVerifiedArtifact() error = %v, want materializer unavailable", err)
	}
	if result.Metadata().RepositoryID != "" || result.InstalledArtifact().Path != "" {
		t.Fatalf("read-only resolver returned partial evidence: %#v", result)
	}
	state, err := fixture.store.LoadLastAcceptedTrustedTime(context.Background(), "offline-test-repository")
	if err != nil {
		t.Fatal(err)
	}
	if state != nil {
		t.Fatalf("unavailable materializer consumed fresh batch before rejecting: %#v", state)
	}
}

func TestArtifactResolverChecksAdditionalTUFHashesDuringResolveAndRevalidate(t *testing.T) {
	requireLinuxAMD64ArtifactResolver(t)
	fixture := makeDelegatedRepositoryFixture(t)
	payload := []byte("signed delegated osquery fixture payload")
	sha512Digest := sha512.Sum512(payload)
	resolver := newOfflineInstalledArtifactResolver(t, fixture.descriptor, payload, true)

	expected := []artifact.ContentHash{{
		Algorithm: "sha512",
		Digest:    append([]byte(nil), sha512Digest[:]...),
	}}
	resolved, err := resolver.ResolveWithHashes(fixture.descriptor, expected)
	if err != nil {
		t.Fatalf("ResolveWithHashes() with matching SHA-512 = %v", err)
	}
	if _, err := resolver.RevalidateWithHashes(resolved, expected); err != nil {
		t.Fatalf("RevalidateWithHashes() with matching SHA-512 = %v", err)
	}

	badDigest := append([]byte(nil), sha512Digest[:]...)
	badDigest[0] ^= 0xff
	mismatched := []artifact.ContentHash{{Algorithm: "sha512", Digest: badDigest}}
	if _, err := resolver.ResolveWithHashes(fixture.descriptor, mismatched); !errors.Is(err, artifact.ErrArtifactIntegrity) {
		t.Fatalf("ResolveWithHashes() with mismatched SHA-512 = %v, want ErrArtifactIntegrity", err)
	}
	if _, err := resolver.RevalidateWithHashes(resolved, mismatched); !errors.Is(err, artifact.ErrArtifactIntegrity) {
		t.Fatalf("RevalidateWithHashes() with mismatched SHA-512 = %v, want ErrArtifactIntegrity", err)
	}
}

func TestPrivateMaterializerRejectsSecondaryTUFHashMismatchBeforePublication(t *testing.T) {
	requireLinuxAMD64ArtifactResolver(t)
	fixture := makeDelegatedRepositoryFixture(t)
	payload := []byte("signed delegated osquery fixture payload")
	sha256Digest := sha256.Sum256(payload)
	if got := hex.EncodeToString(sha256Digest[:]); got != fixture.descriptor.SHA256 {
		t.Fatalf("fixture SHA-256 = %s, descriptor says %s", got, fixture.descriptor.SHA256)
	}
	sha512Digest := sha512.Sum512(payload)
	badSHA512 := append([]byte(nil), sha512Digest[:]...)
	badSHA512[0] ^= 0xff
	target := VerifiedTarget{
		Path:   fixture.descriptor.RelativePath,
		Length: fixture.descriptor.SizeBytes,
		SHA256: fixture.descriptor.SHA256,
		hashes: []verifiedTargetHash{
			{algorithm: "sha256", digest: append([]byte(nil), sha256Digest[:]...)},
			{algorithm: "sha512", digest: badSHA512},
		},
	}
	source, err := newVerifiedTargetReader(bytes.NewReader(payload), target)
	if err != nil {
		t.Fatalf("newVerifiedTargetReader() = %v", err)
	}
	resolver, rootPath := newOfflinePrivateArtifactResolver(t)
	if _, err := resolver.Materialize(context.Background(), fixture.descriptor, source); !errors.Is(err, ErrTargetHashMismatch) {
		t.Fatalf("Materialize() error = %v, want secondary TUF hash mismatch", err)
	}
	targetPath := filepath.Join(rootPath, filepath.FromSlash(fixture.descriptor.RelativePath))
	if _, err := os.Lstat(targetPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("secondary TUF hash mismatch published a target: %v", err)
	}
	stageEntries, err := os.ReadDir(filepath.Join(rootPath, ".soptraz-internal", "staging"))
	if err != nil {
		t.Fatalf("read staging directory after hash mismatch: %v", err)
	}
	if len(stageEntries) != 0 {
		t.Fatalf("secondary TUF hash mismatch left %d staging files", len(stageEntries))
	}
}

func TestOfflineCatalogVerifierMaterializesOnlyTUFBoundBytes(t *testing.T) {
	requireLinuxAMD64ArtifactResolver(t)
	fixture := createPersistedDelegatedFixture(t)
	requestsBefore := offlineFixtureRequestCount(fixture)
	closeOfflineFixtureOnlineClient(t, fixture)

	targetBytes := []byte("signed delegated osquery fixture payload")
	resolver, _ := newOfflinePrivateArtifactResolver(t)
	policy, freshBatch := newOfflineInstalledArtifactFreshBatch(t)
	verifier := newOfflineFixtureVerifier(t, fixture, policy)

	result, err := verifier.MaterializeVerifiedArtifact(
		context.Background(),
		fixture.repository.descriptor,
		freshBatch,
		resolver,
		bytes.NewReader(targetBytes),
	)
	if err != nil {
		t.Fatalf("MaterializeVerifiedArtifact() = %v", err)
	}
	if len(result.Metadata().Target.hashes) != 2 {
		t.Fatalf("offline verifier lost the complete TUF hash set before materialization: %#v", result.Metadata().Target.hashes)
	}
	installed := result.InstalledArtifact()
	if result.Metadata().Target.Path != fixture.repository.targetPath ||
		installed.Descriptor != fixture.repository.descriptor ||
		installed.Size != int64(len(targetBytes)) {
		t.Fatalf("materialized TUF evidence mismatch: metadata=%#v installed=%#v", result.Metadata(), installed)
	}
	actual, err := os.ReadFile(installed.Path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(actual, targetBytes) {
		t.Fatalf("materialized bytes = %q, want %q", actual, targetBytes)
	}
	state, err := fixture.store.LoadLastAcceptedTrustedTime(context.Background(), "offline-test-repository")
	if err != nil {
		t.Fatal(err)
	}
	if state == nil || state.Revision != result.Metadata().TrustedTimeRevision {
		t.Fatalf("trusted-time state = %#v, want revision %d", state, result.Metadata().TrustedTimeRevision)
	}
	if got := offlineFixtureRequestCount(fixture); got != requestsBefore {
		t.Fatalf("offline materialization contacted TUF server: before=%d after=%d", requestsBefore, got)
	}
	revalidated, err := result.Revalidate()
	if err != nil {
		t.Fatalf("revalidate materialized token: %v", err)
	}
	if revalidated.InstalledArtifact().Path != installed.Path ||
		revalidated.Metadata().Target.SHA256 != fixture.repository.descriptor.SHA256 {
		t.Fatalf("revalidated token lost TUF/artifact binding: %#v", revalidated)
	}
}

func TestOfflineCatalogVerifierMaterializationFailureKeepsTimeHighWaterButPublishesNothing(t *testing.T) {
	requireLinuxAMD64ArtifactResolver(t)
	fixture := createPersistedDelegatedFixture(t)
	closeOfflineFixtureOnlineClient(t, fixture)
	resolver, rootPath := newOfflinePrivateArtifactResolver(t)
	wrongBytes := []byte("signed delegated osquery fixture payload but modified")
	policy, freshBatch := newOfflineInstalledArtifactFreshBatch(t)
	verifier := newOfflineFixtureVerifier(t, fixture, policy)

	result, err := verifier.MaterializeVerifiedArtifact(
		context.Background(),
		fixture.repository.descriptor,
		freshBatch,
		resolver,
		bytes.NewReader(wrongBytes),
	)
	if !errors.Is(err, artifact.ErrArtifactIntegrity) {
		t.Fatalf("MaterializeVerifiedArtifact() error = %v, want artifact integrity failure", err)
	}
	if result.Metadata().RepositoryID != "" || result.InstalledArtifact().Path != "" {
		t.Fatalf("failed materialization returned partial opaque evidence: %#v", result)
	}
	targetPath := filepath.Join(rootPath, filepath.FromSlash(fixture.repository.descriptor.RelativePath))
	if _, err := os.Lstat(targetPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed materialization left a published file: %v", err)
	}
	state, err := fixture.store.LoadLastAcceptedTrustedTime(context.Background(), "offline-test-repository")
	if err != nil {
		t.Fatal(err)
	}
	if state == nil || state.Revision != 1 {
		t.Fatalf("trusted-time high-water after failed materialization = %#v, want committed revision 1", state)
	}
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
	if result.Metadata().Target.Path != fixture.repository.targetPath ||
		result.Metadata().Target.Length != fixture.repository.descriptor.SizeBytes ||
		result.Metadata().Target.SHA256 != fixture.repository.descriptor.SHA256 {
		t.Fatalf("authenticated metadata = %#v, does not match fixture descriptor", result.Metadata().Target)
	}
	if result.InstalledArtifact().Descriptor != fixture.repository.descriptor ||
		result.InstalledArtifact().Size != int64(len(targetBytes)) ||
		result.InstalledArtifact().Path == "" {
		t.Fatalf("resolved installed artifact = %#v", result.InstalledArtifact())
	}
	if got := offlineFixtureRequestCount(fixture); got != requestsBefore {
		t.Fatalf("offline verification contacted TUF server: requests before=%d after=%d", requestsBefore, got)
	}
	state, err := fixture.store.LoadLastAcceptedTrustedTime(context.Background(), "offline-test-repository")
	if err != nil {
		t.Fatalf("LoadLastAcceptedTrustedTime() = %v", err)
	}
	if state == nil || state.Revision != result.Metadata().TrustedTimeRevision {
		t.Fatalf("trusted-time state = %#v, want revision %d", state, result.Metadata().TrustedTimeRevision)
	}

	// The opaque value carries both proof layers and can revalidate them as
	// one unit. Mutating a getter's returned copy does not alter that value.
	installedCopy := result.InstalledArtifact()
	installedCopy.Path = filepath.Join(t.TempDir(), "caller-modified-copy")
	metadataCopy := result.Metadata()
	metadataCopy.Target.Path = "caller-modified-target"
	revalidated, err := result.Revalidate()
	if err != nil {
		t.Fatalf("OfflineVerifiedArtifact.Revalidate() = %v", err)
	}
	if revalidated.Metadata().Target.Path != fixture.repository.targetPath ||
		revalidated.InstalledArtifact().Descriptor != fixture.repository.descriptor ||
		revalidated.InstalledArtifact().Path != result.InstalledArtifact().Path {
		t.Fatalf("revalidated evidence lost its TUF/local binding: metadata=%#v installed=%#v",
			revalidated.Metadata(), revalidated.InstalledArtifact())
	}
	if _, err := revalidated.Revalidate(); err != nil {
		t.Fatalf("RevalidatedOfflineArtifact.Revalidate() = %v", err)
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
			if result.Metadata().Target.Path != "" ||
				result.Metadata().RepositoryID != "" ||
				result.InstalledArtifact().Path != "" ||
				result.InstalledArtifact().Size != 0 {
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
	if result.Metadata().Target.Path != "" || result.InstalledArtifact().Path != "" {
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

func TestValidateOfflineArtifactBindingRejectsMismatchedEvidence(t *testing.T) {
	descriptor := artifact.Descriptor{
		SchemaVersion: artifact.ArtifactDescriptorSchemaVersion,
		ID:            "soptraz.test-tool",
		Version:       "1.2.3",
		OS:            "linux",
		Architecture:  "amd64",
		RelativePath:  "tools/test-tool/1.2.3/linux-amd64/test-tool",
		SHA256:        "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		SizeBytes:     12,
		License:       "Apache-2.0",
		SourceURI:     "https://example.invalid/test-tool",
	}
	metadata := OfflineVerifiedTarget{
		Target:              VerifiedTarget{Path: descriptor.RelativePath, Length: descriptor.SizeBytes, SHA256: descriptor.SHA256},
		RepositoryID:        "test-repository",
		GenerationID:        1,
		Root:                TrustState{Version: 1, SHA256: descriptor.SHA256},
		TrustedTimeRevision: 1,
		ReferenceTime:       time.Now().UTC(),
	}
	installed := artifact.ResolvedArtifact{
		Descriptor: descriptor,
		Path:       filepath.Join(t.TempDir(), "test-tool"),
		Size:       descriptor.SizeBytes,
	}
	if err := validateOfflineArtifactBinding(metadata, descriptor, installed); err != nil {
		t.Fatalf("validateOfflineArtifactBinding() error = %v", err)
	}

	tests := []struct {
		name   string
		mutate func(*OfflineVerifiedTarget, *artifact.Descriptor, *artifact.ResolvedArtifact)
	}{
		{
			name: "TUF path changed",
			mutate: func(metadata *OfflineVerifiedTarget, _ *artifact.Descriptor, _ *artifact.ResolvedArtifact) {
				metadata.Target.Path += ".tampered"
			},
		},
		{
			name: "TUF digest changed",
			mutate: func(metadata *OfflineVerifiedTarget, _ *artifact.Descriptor, _ *artifact.ResolvedArtifact) {
				metadata.Target.SHA256 = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
			},
		},
		{
			name: "installed descriptor changed",
			mutate: func(_ *OfflineVerifiedTarget, _ *artifact.Descriptor, installed *artifact.ResolvedArtifact) {
				installed.Descriptor.Version = "9.9.9"
			},
		},
		{
			name: "installed path missing",
			mutate: func(_ *OfflineVerifiedTarget, _ *artifact.Descriptor, installed *artifact.ResolvedArtifact) {
				installed.Path = ""
			},
		},
		{
			name: "installed size changed",
			mutate: func(_ *OfflineVerifiedTarget, _ *artifact.Descriptor, installed *artifact.ResolvedArtifact) {
				installed.Size--
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			mutatedMetadata := metadata
			mutatedDescriptor := descriptor
			mutatedInstalled := installed
			test.mutate(&mutatedMetadata, &mutatedDescriptor, &mutatedInstalled)
			if err := validateOfflineArtifactBinding(mutatedMetadata, mutatedDescriptor, mutatedInstalled); !errors.Is(err, ErrOfflineInstalledArtifactMismatch) {
				t.Fatalf("validateOfflineArtifactBinding() error = %v, want ErrOfflineInstalledArtifactMismatch", err)
			}
		})
	}
}

func TestOfflineVerifiedArtifactRevalidateRejectsSameByteReplacement(t *testing.T) {
	requireLinuxAMD64ArtifactResolver(t)
	fixture := createPersistedDelegatedFixture(t)
	closeOfflineFixtureOnlineClient(t, fixture)

	targetBytes := []byte("signed delegated osquery fixture payload")
	resolver := newOfflineInstalledArtifactResolver(t, fixture.repository.descriptor, targetBytes, true)
	policy, freshBatch := newOfflineInstalledArtifactFreshBatch(t)
	verifier := newOfflineFixtureVerifier(t, fixture, policy)

	verified, err := verifier.VerifyInstalledArtifact(
		context.Background(),
		fixture.repository.descriptor,
		freshBatch,
		resolver,
	)
	if err != nil {
		t.Fatalf("VerifyInstalledArtifact() = %v", err)
	}
	original := verified.InstalledArtifact()
	path := original.Path
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatalf("make original artifact replaceable in fixture: %v", err)
	}
	if err := os.Rename(path, path+".previous"); err != nil {
		t.Fatalf("move original artifact aside: %v", err)
	}
	if err := os.WriteFile(path, targetBytes, 0o500); err != nil {
		t.Fatalf("write same-byte replacement: %v", err)
	}

	// The replacement still has the authenticated descriptor's exact bytes,
	// size and digest. Identity revalidation must reject the new file object.
	if _, err := resolver.Resolve(fixture.repository.descriptor); err != nil {
		t.Fatalf("Resolve() of same-byte replacement error = %v", err)
	}
	if result, err := verified.Revalidate(); !errors.Is(err, artifact.ErrArtifactIdentityChanged) {
		t.Fatalf("OfflineVerifiedArtifact.Revalidate() = (%#v, %v), want ErrArtifactIdentityChanged", result, err)
	}
}
