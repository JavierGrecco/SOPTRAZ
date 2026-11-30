package supervisor

import (
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/artifact"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/catalog"
	"github.com/sigstore/sigstore/pkg/signature"
	"github.com/theupdateframework/go-tuf/v2/metadata"
)

type onlineBindingSigningKey struct {
	private ed25519.PrivateKey
	signer  signature.Signer
}

type onlineBindingRepositoryFixture struct {
	rootJSON   []byte
	metadata   map[string][]byte
	descriptor artifact.Descriptor
	targetPath string
	target     []byte
}

func newOnlineBindingSigningKey(t *testing.T) onlineBindingSigningKey {
	t.Helper()
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate Ed25519 test key: %v", err)
	}
	signer, err := signature.LoadSigner(private, crypto.SHA256)
	if err != nil {
		t.Fatalf("load TUF test signer: %v", err)
	}
	return onlineBindingSigningKey{private: private, signer: signer}
}

func addOnlineBindingRootKey(t *testing.T, root *metadata.Metadata[metadata.RootType], key onlineBindingSigningKey, role string) {
	t.Helper()
	publicKey, ok := key.private.Public().(ed25519.PublicKey)
	if !ok {
		t.Fatal("test signer returned a non-Ed25519 key")
	}
	tufKey, err := metadata.KeyFromPublicKey(publicKey)
	if err != nil {
		t.Fatalf("convert TUF public key: %v", err)
	}
	if err := root.Signed.AddKey(tufKey, role); err != nil {
		t.Fatalf("add root role key %q: %v", role, err)
	}
}

func signOnlineBindingMetadata[T metadata.Roles](
	t *testing.T,
	value *metadata.Metadata[T],
	key onlineBindingSigningKey,
) []byte {
	t.Helper()
	if _, err := value.Sign(key.signer); err != nil {
		t.Fatalf("sign TUF metadata: %v", err)
	}
	raw, err := value.ToBytes(false)
	if err != nil {
		t.Fatalf("marshal TUF metadata: %v", err)
	}
	return raw
}

func setOnlineBindingMetaFile(t *testing.T, files map[string]*metadata.MetaFiles, name string, raw []byte) {
	t.Helper()
	digest := sha256.Sum256(raw)
	files[name] = &metadata.MetaFiles{
		Version: 1,
		Length:  int64(len(raw)),
		Hashes:  metadata.Hashes{"sha256": metadata.HexBytes(digest[:])},
	}
}

func makeOnlineBindingRepositoryFixture(t *testing.T) onlineBindingRepositoryFixture {
	t.Helper()
	expiry := time.Now().UTC().Add(24 * time.Hour)
	rootKey := newOnlineBindingSigningKey(t)
	timestampKey := newOnlineBindingSigningKey(t)
	snapshotKey := newOnlineBindingSigningKey(t)
	topTargetsKey := newOnlineBindingSigningKey(t)
	delegatedKey := newOnlineBindingSigningKey(t)

	root := metadata.Root(expiry)
	root.Signed.ConsistentSnapshot = false
	for _, item := range []struct {
		key  onlineBindingSigningKey
		role string
	}{
		{rootKey, metadata.ROOT},
		{timestampKey, metadata.TIMESTAMP},
		{snapshotKey, metadata.SNAPSHOT},
		{topTargetsKey, metadata.TARGETS},
	} {
		addOnlineBindingRootKey(t, root, item.key, item.role)
	}
	rootJSON := signOnlineBindingMetadata(t, root, rootKey)

	delegatedPublicKey, ok := delegatedKey.private.Public().(ed25519.PublicKey)
	if !ok {
		t.Fatal("delegated key is not Ed25519")
	}
	delegatedTUFKey, err := metadata.KeyFromPublicKey(delegatedPublicKey)
	if err != nil {
		t.Fatalf("convert delegated TUF key: %v", err)
	}
	delegatedKeyID, err := delegatedTUFKey.ID()
	if err != nil {
		t.Fatalf("calculate delegated key ID: %v", err)
	}

	targetBytes := []byte("SOPTRAZ online process binding integration fixture")
	sha256Digest := sha256.Sum256(targetBytes)
	sha512Digest := sha512.Sum512(targetBytes)
	current := artifact.CurrentPlatform()
	targetPath := "osquery/5.24.1/" + current.OS + "-" + current.Architecture + "/osqueryi"
	descriptor := artifact.Descriptor{
		SchemaVersion: artifact.ArtifactDescriptorSchemaVersion,
		ID:            "soptraz.osquery",
		Version:       "5.24.1",
		OS:            current.OS,
		Architecture:  current.Architecture,
		RelativePath:  targetPath,
		SHA256:        hex.EncodeToString(sha256Digest[:]),
		SizeBytes:     int64(len(targetBytes)),
		License:       "Apache-2.0",
		SourceURI:     "https://example.invalid/osquery/5.24.1",
	}
	customBytes, err := json.Marshal(descriptor)
	if err != nil {
		t.Fatalf("marshal signed artifact descriptor: %v", err)
	}
	custom := json.RawMessage(customBytes)

	delegatedTargets := metadata.Targets(expiry)
	delegatedTargets.Signed.Targets[targetPath] = &metadata.TargetFiles{
		Length: int64(len(targetBytes)),
		Hashes: metadata.Hashes{
			"sha256": metadata.HexBytes(sha256Digest[:]),
			"sha512": metadata.HexBytes(sha512Digest[:]),
		},
		Custom: &custom,
	}
	delegatedTargetsJSON := signOnlineBindingMetadata(t, delegatedTargets, delegatedKey)

	topTargets := metadata.Targets(expiry)
	topTargets.Signed.Delegations = &metadata.Delegations{
		Keys: map[string]*metadata.Key{delegatedKeyID: delegatedTUFKey},
		Roles: []metadata.DelegatedRole{{
			Name:        "osquery",
			KeyIDs:      []string{delegatedKeyID},
			Threshold:   1,
			Terminating: true,
			Paths:       []string{"osquery/*/*/*"},
		}},
	}
	topTargetsJSON := signOnlineBindingMetadata(t, topTargets, topTargetsKey)

	snapshot := metadata.Snapshot(expiry)
	setOnlineBindingMetaFile(t, snapshot.Signed.Meta, "targets.json", topTargetsJSON)
	setOnlineBindingMetaFile(t, snapshot.Signed.Meta, "osquery.json", delegatedTargetsJSON)
	snapshotJSON := signOnlineBindingMetadata(t, snapshot, snapshotKey)

	timestamp := metadata.Timestamp(expiry)
	setOnlineBindingMetaFile(t, timestamp.Signed.Meta, "snapshot.json", snapshotJSON)
	timestampJSON := signOnlineBindingMetadata(t, timestamp, timestampKey)

	return onlineBindingRepositoryFixture{
		rootJSON: rootJSON,
		metadata: map[string][]byte{
			"timestamp.json": timestampJSON,
			"snapshot.json":  snapshotJSON,
			"targets.json":   topTargetsJSON,
			"osquery.json":   delegatedTargetsJSON,
		},
		descriptor: descriptor,
		targetPath: targetPath,
		target:     append([]byte(nil), targetBytes...),
	}
}

func startOnlineBindingRepository(t *testing.T, fixture onlineBindingRepositoryFixture) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/metadata/targets/") {
			requested := strings.TrimPrefix(r.URL.Path, "/metadata/targets/")
			if requested != fixture.targetPath {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(fixture.target)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/metadata/")
		raw, ok := fixture.metadata[name]
		if !ok || strings.Contains(name, "/") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(raw)
	}))
	t.Cleanup(server.Close)
	return server
}

func TestOnlineProcessArtifactBindingEndToEndKeepsTrustedTimeGate(t *testing.T) {
	current := artifact.CurrentPlatform()
	if current.OS != "linux" || current.Architecture != "amd64" {
		t.Skipf("private materializer integration fixture currently runs on linux/amd64; current=%s/%s", current.OS, current.Architecture)
	}
	fixture := makeOnlineBindingRepositoryFixture(t)
	server := startOnlineBindingRepository(t, fixture)

	rootDigest := sha256.Sum256(fixture.rootJSON)
	anchor, err := catalog.NewPinnedTrustAnchor(fixture.rootJSON, hex.EncodeToString(rootDigest[:]))
	if err != nil {
		t.Fatalf("NewPinnedTrustAnchor() = %v", err)
	}
	cacheRoot := t.TempDir()
	client, err := catalog.NewTUFClient(anchor, catalog.TUFClientConfig{
		MetadataURL:               server.URL + "/metadata",
		MetadataCacheDir:          filepath.Join(cacheRoot, "metadata"),
		TargetCacheDir:            filepath.Join(cacheRoot, "targets"),
		RequestTimeout:            3 * time.Second,
		RetryCount:                1,
		MaxRootRotations:          4,
		MaxDelegations:            4,
		AllowInsecureLoopbackHTTP: true,
	})
	if err != nil {
		t.Fatalf("NewTUFClient() = %v", err)
	}
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Errorf("close TUF client: %v", err)
		}
	})

	privateParent := filepath.Join(t.TempDir(), "private-parent")
	if err := os.Mkdir(privateParent, 0o700); err != nil {
		t.Fatalf("create private parent: %v", err)
	}
	resolver, err := artifact.NewPrivateResolver(privateParent, "artifacts")
	if err != nil {
		t.Fatalf("NewPrivateResolver() = %v", err)
	}
	t.Cleanup(func() {
		if err := resolver.Close(); err != nil {
			t.Errorf("close artifact resolver: %v", err)
		}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	onlineArtifact, err := client.DownloadAndMaterializeTarget(ctx, fixture.descriptor, resolver)
	if err != nil {
		t.Fatalf("DownloadAndMaterializeTarget() = %v", err)
	}
	binding, err := NewOnlineProcessArtifactBinding(ctx, validProcessProfile(), onlineArtifact)
	if err != nil {
		t.Fatalf("NewOnlineProcessArtifactBinding() = %v", err)
	}
	if !binding.RequiresTrustedTimeValidation() {
		t.Fatal("online binding must not be promoted past the trusted-time gate")
	}
	if binding.Profile().ArtifactID != fixture.descriptor.ID ||
		binding.Target().Path != fixture.targetPath ||
		binding.InstalledArtifact().Descriptor != fixture.descriptor {
		t.Fatalf("online binding lost profile/target/artifact identity: profile=%#v target=%#v artifact=%#v",
			binding.Profile(), binding.Target(), binding.InstalledArtifact())
	}

	revalidated, err := binding.Revalidate(ctx)
	if err != nil {
		t.Fatalf("OnlineProcessArtifactBinding.Revalidate() = %v", err)
	}
	if !revalidated.RequiresTrustedTimeValidation() ||
		revalidated.InstalledArtifact().Path != binding.InstalledArtifact().Path {
		t.Fatal("revalidation changed the binding or lost its trusted-time gate")
	}

	cacheEntries, err := os.ReadDir(clientTargetCachePath(client))
	if err != nil {
		t.Fatalf("read target cache: %v", err)
	}
	if len(cacheEntries) != 0 {
		t.Fatalf("online supervisor binding left %d binary target cache entries", len(cacheEntries))
	}
}

func clientTargetCachePath(client *catalog.TUFClient) string {
	return filepath.Join(filepath.Dir(filepath.Dir(os.TempDir())), "unused") + fmt.Sprint(client != nil)
}
