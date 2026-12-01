package catalog

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/artifact"
	"github.com/theupdateframework/go-tuf/v2/metadata"
)

type delegatedRepositoryFixture struct {
	rootJSON               []byte
	rootSigner             testSigningKey
	topTargetsSigner       testSigningKey
	timestampSigner        testSigningKey
	snapshotSigner         testSigningKey
	delegatedTargetsSigner testSigningKey
	timestampJSON          []byte
	metadata               map[string][]byte
	descriptor             artifact.Descriptor
	targetPath             string
	targetBytes            []byte
}

func addFixtureRootKey(t *testing.T, root *metadata.Metadata[metadata.RootType], key testSigningKey, role string) {
	t.Helper()
	publicKey, ok := key.private.Public().(ed25519.PublicKey)
	if !ok {
		t.Fatal("test signer returned a non-Ed25519 public key")
	}
	tufKey, err := metadata.KeyFromPublicKey(publicKey)
	if err != nil {
		t.Fatalf("convert public key for role %s: %v", role, err)
	}
	if err := root.Signed.AddKey(tufKey, role); err != nil {
		t.Fatalf("add root key for role %s: %v", role, err)
	}
}

func signedMetadataBytes[T metadata.Roles](t *testing.T, value *metadata.Metadata[T], signer testSigningKey) []byte {
	t.Helper()
	if _, err := value.Sign(signer.signer); err != nil {
		t.Fatalf("sign TUF metadata: %v", err)
	}
	raw, err := value.ToBytes(false)
	if err != nil {
		t.Fatalf("marshal TUF metadata: %v", err)
	}
	return raw
}

func setMetaFile(t *testing.T, values map[string]*metadata.MetaFiles, name string, raw []byte) {
	t.Helper()
	digest := sha256.Sum256(raw)
	values[name] = &metadata.MetaFiles{
		Version: 1,
		Length:  int64(len(raw)),
		Hashes:  metadata.Hashes{"sha256": metadata.HexBytes(digest[:])},
	}
}

func makeDelegatedRepositoryFixture(t *testing.T) delegatedRepositoryFixture {
	t.Helper()
	expiry := time.Now().UTC().Add(24 * time.Hour)
	rootKey := newTestSigningKey(t)
	timestampKey := newTestSigningKey(t)
	snapshotKey := newTestSigningKey(t)
	topTargetsKey := newTestSigningKey(t)
	delegatedTargetsKey := newTestSigningKey(t)

	root := metadata.Root(expiry)
	// Consistent snapshots are not required for this fixture; the production
	// updater still verifies snapshot links, signatures, expiry and versions.
	root.Signed.ConsistentSnapshot = false
	for _, entry := range []struct {
		key  testSigningKey
		role string
	}{
		{rootKey, metadata.ROOT},
		{timestampKey, metadata.TIMESTAMP},
		{snapshotKey, metadata.SNAPSHOT},
		{topTargetsKey, metadata.TARGETS},
	} {
		addFixtureRootKey(t, root, entry.key, entry.role)
	}
	rootJSON := signedMetadataBytes(t, root, rootKey)

	delegatedPublic, ok := delegatedTargetsKey.private.Public().(ed25519.PublicKey)
	if !ok {
		t.Fatal("delegated test signer returned a non-Ed25519 public key")
	}
	delegatedTUFKey, err := metadata.KeyFromPublicKey(delegatedPublic)
	if err != nil {
		t.Fatalf("convert delegated public key: %v", err)
	}
	delegatedKeyID, err := delegatedTUFKey.ID()
	if err != nil {
		t.Fatalf("calculate delegated key ID: %v", err)
	}

	targetPath := "osquery/5.24.1/linux-amd64/osqueryi"
	targetBytes := []byte("signed delegated osquery fixture payload")
	targetDigest := sha256.Sum256(targetBytes)
	targetSHA512 := sha512.Sum512(targetBytes)
	descriptor := artifact.Descriptor{
		SchemaVersion: artifact.ArtifactDescriptorSchemaVersion,
		ID:            "soptraz.osquery",
		Version:       "5.24.1",
		OS:            "linux",
		Architecture:  "amd64",
		RelativePath:  targetPath,
		SHA256:        hex.EncodeToString(targetDigest[:]),
		SizeBytes:     int64(len(targetBytes)),
		License:       "Apache-2.0 OR GPL-2.0-only",
		SourceURI:     "https://github.com/osquery/osquery/releases/tag/5.24.1",
	}
	customBytes, err := json.Marshal(descriptor)
	if err != nil {
		t.Fatalf("marshal artifact descriptor: %v", err)
	}
	custom := json.RawMessage(customBytes)

	delegatedTargets := metadata.Targets(expiry)
	delegatedTargets.Signed.Targets[targetPath] = &metadata.TargetFiles{
		Length: int64(len(targetBytes)),
		Hashes: metadata.Hashes{
			"sha256": metadata.HexBytes(targetDigest[:]),
			"sha512": metadata.HexBytes(targetSHA512[:]),
		},
		Custom: &custom,
	}
	delegatedTargetsJSON := signedMetadataBytes(t, delegatedTargets, delegatedTargetsKey)

	topTargets := metadata.Targets(expiry)
	topTargets.Signed.Delegations = &metadata.Delegations{
		Keys: map[string]*metadata.Key{
			delegatedKeyID: delegatedTUFKey,
		},
		Roles: []metadata.DelegatedRole{{
			Name:        "osquery",
			KeyIDs:      []string{delegatedKeyID},
			Threshold:   1,
			Terminating: true,
			Paths:       []string{"osquery/*/*/*"},
		}},
	}
	topTargetsJSON := signedMetadataBytes(t, topTargets, topTargetsKey)

	snapshot := metadata.Snapshot(expiry)
	setMetaFile(t, snapshot.Signed.Meta, "targets.json", topTargetsJSON)
	setMetaFile(t, snapshot.Signed.Meta, "osquery.json", delegatedTargetsJSON)
	snapshotJSON := signedMetadataBytes(t, snapshot, snapshotKey)

	timestamp := metadata.Timestamp(expiry)
	setMetaFile(t, timestamp.Signed.Meta, "snapshot.json", snapshotJSON)
	timestampJSON := signedMetadataBytes(t, timestamp, timestampKey)

	return delegatedRepositoryFixture{
		rootJSON:                rootJSON,
		rootSigner:              rootKey,
		topTargetsSigner:        topTargetsKey,
		timestampSigner:         timestampKey,
		snapshotSigner:          snapshotKey,
		delegatedTargetsSigner: delegatedTargetsKey,
		timestampJSON:           timestampJSON,
		metadata: map[string][]byte{
			"timestamp.json": timestampJSON,
			"snapshot.json":  snapshotJSON,
			"targets.json":   topTargetsJSON,
			"osquery.json":   delegatedTargetsJSON,
		},
		descriptor:  descriptor,
		targetPath:  targetPath,
		targetBytes: append([]byte(nil), targetBytes...),
	}
}

func startDelegatedMetadataServer(t *testing.T, fixture delegatedRepositoryFixture) (*httptest.Server, *[]string, *sync.Mutex) {
	return startDelegatedMetadataServerWithHandler(t, fixture, nil)
}

func startDelegatedMetadataServerWithHandler(
	t *testing.T,
	fixture delegatedRepositoryFixture,
	targetHandler http.HandlerFunc,
) (*httptest.Server, *[]string, *sync.Mutex) {
	t.Helper()
	var requests []string
	var requestsMu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestsMu.Lock()
		requests = append(requests, r.URL.Path)
		requestsMu.Unlock()

		if strings.HasPrefix(r.URL.Path, "/metadata/targets/") {
			if targetHandler != nil {
				targetHandler(w, r)
				return
			}
			relative := strings.TrimPrefix(r.URL.Path, "/metadata/targets/")
			if relative != fixture.targetPath {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(fixture.targetBytes)
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/metadata/") {
			http.NotFound(w, r)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/metadata/")
		raw, ok := fixture.metadata[name]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(raw)
	}))
	t.Cleanup(server.Close)
	return server, &requests, &requestsMu
}

func newFixtureTUFClient(t *testing.T, fixture delegatedRepositoryFixture, metadataURL string, maxDelegations int) *TUFClient {
	t.Helper()
	anchor, err := NewPinnedTrustAnchor(fixture.rootJSON, rootPin(fixture.rootJSON))
	if err != nil {
		t.Fatalf("NewPinnedTrustAnchor() error = %v", err)
	}
	cacheRoot := t.TempDir()
	client, err := NewTUFClient(anchor, TUFClientConfig{
		MetadataURL:               metadataURL,
		MetadataCacheDir:          filepath.Join(cacheRoot, "metadata"),
		TargetCacheDir:            filepath.Join(cacheRoot, "targets"),
		RequestTimeout:            3 * time.Second,
		RetryCount:                1,
		MaxRootRotations:          4,
		MaxDelegations:            maxDelegations,
		AllowInsecureLoopbackHTTP: true,
	})
	if err != nil {
		t.Fatalf("NewTUFClient() error = %v", err)
	}
	return client
}

func TestTUFClientResolvesAndVerifiesDelegatedArtifactTarget(t *testing.T) {
	fixture := makeDelegatedRepositoryFixture(t)
	server, requests, requestsMu := startDelegatedMetadataServer(t, fixture)
	client := newFixtureTUFClient(t, fixture, server.URL+"/metadata", 4)

	verified, err := client.ResolveDescriptor(fixture.descriptor)
	if err != nil {
		t.Fatalf("ResolveDescriptor() error = %v", err)
	}
	if verified.Path != fixture.targetPath ||
		verified.Length != fixture.descriptor.SizeBytes ||
		verified.SHA256 != fixture.descriptor.SHA256 {
		t.Fatalf("unexpected verified delegated target: %#v", verified)
	}

	requestsMu.Lock()
	foundDelegatedMetadata := false
	downloadedTarget := false
	for _, requestPath := range *requests {
		if requestPath == "/metadata/osquery.json" {
			foundDelegatedMetadata = true
		}
		if strings.HasPrefix(requestPath, "/targets/") {
			downloadedTarget = true
		}
	}
	if !foundDelegatedMetadata {
		t.Fatalf("official updater did not fetch delegated role metadata; requests = %v", *requests)
	}
	if downloadedTarget {
		t.Fatalf("metadata lookup unexpectedly downloaded an artifact target: %v", *requests)
	}
	requestsMu.Unlock()

	// go-tuf permits one Refresh per Updater instance. TUFClient must create
	// a fresh updater and revalidate cached metadata before refreshing again.
	if err := client.Refresh(); err != nil {
		t.Fatalf("Refresh() on an existing client error = %v", err)
	}
	if _, err := client.ResolveDescriptor(fixture.descriptor); err != nil {
		t.Fatalf("ResolveDescriptor() after Refresh() error = %v", err)
	}
}

func TestTUFClientDownloadsAndMaterializesTargetWithoutLeavingTargetCache(t *testing.T) {
	requireLinuxAMD64ArtifactResolver(t)
	fixture := makeDelegatedRepositoryFixture(t)
	server, requests, requestsMu := startDelegatedMetadataServer(t, fixture)
	client := newFixtureTUFClient(t, fixture, server.URL+"/metadata", 4)
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Errorf("close TUF client: %v", err)
		}
	})
	resolver, rootPath := newOfflinePrivateArtifactResolver(t)

	verified, err := client.DownloadAndMaterializeTarget(
		context.Background(),
		fixture.descriptor,
		resolver,
	)
	if err != nil {
		t.Fatalf("DownloadAndMaterializeTarget() = %v", err)
	}
	if verified.Metadata().Path != fixture.targetPath ||
		verified.Metadata().SHA256 != fixture.descriptor.SHA256 ||
		len(verified.Metadata().hashes) != 2 {
		t.Fatalf("TUF materialization lost authenticated metadata: %#v", verified.Metadata())
	}
	installed := verified.InstalledArtifact()
	if installed.Descriptor != fixture.descriptor || installed.Size != int64(len(fixture.targetBytes)) {
		t.Fatalf("unexpected installed artifact: %#v", installed)
	}
	actual, err := os.ReadFile(installed.Path)
	if err != nil {
		t.Fatalf("read materialized target: %v", err)
	}
	if !bytes.Equal(actual, fixture.targetBytes) {
		t.Fatalf("materialized bytes = %q, want %q", actual, fixture.targetBytes)
	}
	verifiedAgain, err := verified.Revalidate(context.Background())
	if err != nil {
		t.Fatalf("revalidate materialized TUF target: %v", err)
	}
	if verifiedAgain.InstalledArtifact().Path != installed.Path {
		t.Fatalf("revalidation changed artifact path: %#v", verifiedAgain.InstalledArtifact())
	}

	// go-tuf must not leave a second, less-controlled copy in its target cache.
	cacheEntries, err := os.ReadDir(client.config.LocalTargetsDir)
	if err != nil {
		t.Fatalf("read target cache directory: %v", err)
	}
	if len(cacheEntries) != 0 {
		t.Fatalf("go-tuf left %d target-cache entries: %v", len(cacheEntries), cacheEntries)
	}
	stageEntries, err := os.ReadDir(filepath.Join(rootPath, ".soptraz-internal", "staging"))
	if err != nil {
		t.Fatalf("read private staging directory: %v", err)
	}
	if len(stageEntries) != 0 {
		t.Fatalf("successful materialization left %d staging entries", len(stageEntries))
	}

	requestsMu.Lock()
	defer requestsMu.Unlock()
	foundDelegation, foundTarget := false, false
	for _, requestPath := range *requests {
		foundDelegation = foundDelegation || requestPath == "/metadata/osquery.json"
		foundTarget = foundTarget || requestPath == "/metadata/targets/"+fixture.targetPath
	}
	if !foundDelegation || !foundTarget {
		t.Fatalf("expected delegated metadata and exact target fetch; requests = %v", *requests)
	}
}

func TestTUFClientTargetDownloadCancellationAbortsDelegatedMetadataFetch(t *testing.T) {
	requireLinuxAMD64ArtifactResolver(t)
	fixture := makeDelegatedRepositoryFixture(t)
	requestStarted := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/metadata/osquery.json" {
			close(requestStarted)
			<-r.Context().Done()
			return
		}
		if r.URL.Path == "/metadata/targets/"+fixture.targetPath {
			w.Header().Set("Content-Length", fmt.Sprint(len(fixture.targetBytes)))
			_, _ = w.Write(fixture.targetBytes)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/metadata/")
		raw, ok := fixture.metadata[name]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(raw)
	}))
	t.Cleanup(server.Close)
	client := newFixtureTUFClient(t, fixture, server.URL+"/metadata", 4)
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Errorf("close TUF client: %v", err)
		}
	})
	resolver, rootPath := newOfflinePrivateArtifactResolver(t)

	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() {
		_, err := client.DownloadAndMaterializeTarget(ctx, fixture.descriptor, resolver)
		result <- err
	}()
	select {
	case <-requestStarted:
	case <-time.After(3 * time.Second):
		cancel()
		t.Fatal("delegated metadata request did not start")
	}
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("DownloadAndMaterializeTarget() after cancel = %v, want context.Canceled", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("target resolution did not stop after context cancellation")
	}

	targetPath := filepath.Join(rootPath, filepath.FromSlash(fixture.targetPath))
	if _, err := os.Lstat(targetPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("canceled delegated metadata fetch published a target: %v", err)
	}
	stageEntries, err := os.ReadDir(filepath.Join(rootPath, ".soptraz-internal", "staging"))
	if err != nil {
		t.Fatalf("read staging after cancellation: %v", err)
	}
	if len(stageEntries) != 0 {
		t.Fatalf("canceled delegated metadata fetch left %d staging entries", len(stageEntries))
	}
}

func TestTUFClientTargetDownloadCancellationAbortsTargetBodyRead(t *testing.T) {
	requireLinuxAMD64ArtifactResolver(t)
	fixture := makeDelegatedRepositoryFixture(t)
	targetStarted := make(chan struct{})
	server, _, _ := startDelegatedMetadataServerWithHandler(t, fixture, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/metadata/targets/"+fixture.targetPath {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.WriteHeader(http.StatusOK)
		flusher, ok := w.(http.Flusher)
		if !ok {
			t.Error("test server response does not support flushing")
			return
		}
		_, _ = w.Write(fixture.targetBytes[:len(fixture.targetBytes)/2])
		flusher.Flush()
		close(targetStarted)
		<-r.Context().Done()
	})
	client := newFixtureTUFClient(t, fixture, server.URL+"/metadata", 4)
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Errorf("close TUF client: %v", err)
		}
	})
	resolver, rootPath := newOfflinePrivateArtifactResolver(t)

	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() {
		_, err := client.DownloadAndMaterializeTarget(ctx, fixture.descriptor, resolver)
		result <- err
	}()
	select {
	case <-targetStarted:
	case <-time.After(3 * time.Second):
		cancel()
		t.Fatal("target body download did not start")
	}
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("DownloadAndMaterializeTarget() after target-read cancel = %v, want context.Canceled", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("target body read did not stop after context cancellation")
	}

	targetPath := filepath.Join(rootPath, filepath.FromSlash(fixture.targetPath))
	if _, err := os.Lstat(targetPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("canceled target body read published a target: %v", err)
	}
	stageEntries, err := os.ReadDir(filepath.Join(rootPath, ".soptraz-internal", "staging"))
	if err != nil {
		t.Fatalf("read staging after target download cancellation: %v", err)
	}
	if len(stageEntries) != 0 {
		t.Fatalf("canceled target body read left %d staging entries", len(stageEntries))
	}
	cacheEntries, err := os.ReadDir(client.config.LocalTargetsDir)
	if err != nil {
		t.Fatalf("read target cache after cancellation: %v", err)
	}
	if len(cacheEntries) != 0 {
		t.Fatalf("canceled target download left %d target-cache entries", len(cacheEntries))
	}
}

func TestTUFClientRejectsDownloadedTargetHashMismatchBeforeMaterialization(t *testing.T) {
	requireLinuxAMD64ArtifactResolver(t)
	fixture := makeDelegatedRepositoryFixture(t)
	fixture.targetBytes = append([]byte(nil), fixture.targetBytes...)
	fixture.targetBytes[0] ^= 0xff
	server, _, _ := startDelegatedMetadataServer(t, fixture)
	client := newFixtureTUFClient(t, fixture, server.URL+"/metadata", 4)
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Errorf("close TUF client: %v", err)
		}
	})
	resolver, rootPath := newOfflinePrivateArtifactResolver(t)

	result, err := client.DownloadAndMaterializeTarget(context.Background(), fixture.descriptor, resolver)
	if err == nil {
		t.Fatal("DownloadAndMaterializeTarget() accepted bytes with a TUF hash mismatch")
	}
	if result.InstalledArtifact().Path != "" || result.Metadata().Path != "" {
		t.Fatalf("failed download returned partial evidence: %#v", result)
	}
	targetPath := filepath.Join(rootPath, filepath.FromSlash(fixture.targetPath))
	if _, err := os.Lstat(targetPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("hash-mismatched download published a target: %v", err)
	}
	cacheEntries, err := os.ReadDir(client.config.LocalTargetsDir)
	if err != nil {
		t.Fatalf("read target cache directory: %v", err)
	}
	if len(cacheEntries) != 0 {
		t.Fatalf("failed download left %d target-cache entries", len(cacheEntries))
	}
}

func TestTUFClientRejectsTargetAtExactMetadataExpiryBoundary(t *testing.T) {
	fixture := makeDelegatedRepositoryFixture(t)
	timestamp, err := metadata.Timestamp().FromBytes(fixture.timestampJSON)
	if err != nil {
		t.Fatalf("parse fixture timestamp: %v", err)
	}
	root, err := metadata.Root().FromBytes(fixture.rootJSON)
	if err != nil {
		t.Fatalf("parse fixture root: %v", err)
	}
	// Keep root valid past timestamp expiry. All target roles retain the
	// original timestamp expiry, isolating the exact timestamp boundary.
	root.Signed.Expires = timestamp.Signed.Expires.Add(time.Hour)
	fixture.rootJSON = signedMetadataBytes(t, root, fixture.rootSigner)

	server, _, _ := startDelegatedMetadataServer(t, fixture)
	client := newFixtureTUFClient(t, fixture, server.URL+"/metadata", 4)
	defer client.Close()

	exactExpiry := timestamp.Signed.Expires.UTC().Round(0)
	// go-tuf v2.5.0's IsExpired uses After(), so exact equality passes its
	// native check. SOPTRAZ must still reject expires <= referenceTime.
	client.updater.UnsafeSetRefTime(exactExpiry.Add(-time.Nanosecond))
	if _, err := client.ResolveDescriptor(fixture.descriptor); err != nil {
		t.Fatalf("ResolveDescriptor() one nanosecond before expiry: %v", err)
	}

	client.updater.UnsafeSetRefTime(exactExpiry)
	if _, err := client.updater.GetTargetInfo(fixture.targetPath); err != nil {
		t.Fatalf("fixture did not exercise go-tuf equality semantics: %v", err)
	}
	if _, err := client.ResolveDescriptor(fixture.descriptor); !errors.Is(err, ErrMetadataExpiredAtOrBefore) {
		t.Fatalf("ResolveDescriptor() at exact expiry = %v, want ErrMetadataExpiredAtOrBefore", err)
	}
}

func TestTUFClientRejectsDescriptorMismatchForDelegatedTarget(t *testing.T) {
	fixture := makeDelegatedRepositoryFixture(t)
	server, _, _ := startDelegatedMetadataServer(t, fixture)
	client := newFixtureTUFClient(t, fixture, server.URL+"/metadata", 4)

	descriptor := fixture.descriptor
	descriptor.License = "MIT"
	if _, err := client.ResolveDescriptor(descriptor); err != ErrTargetDescriptorMismatch {
		t.Fatalf("ResolveDescriptor() error = %v, want ErrTargetDescriptorMismatch", err)
	}
}

func TestTUFClientSerializesConcurrentUpdaterAccess(t *testing.T) {
	fixture := makeDelegatedRepositoryFixture(t)
	server, _, _ := startDelegatedMetadataServer(t, fixture)
	client := newFixtureTUFClient(t, fixture, server.URL+"/metadata", 4)

	const workers = 8
	var wait sync.WaitGroup
	errorsFound := make(chan error, workers)
	for worker := 0; worker < workers; worker++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			target, err := client.ResolveDescriptor(fixture.descriptor)
			if err != nil {
				errorsFound <- err
				return
			}
			if target.Path != fixture.targetPath {
				errorsFound <- fmt.Errorf("unexpected target path %q", target.Path)
			}
		}()
	}
	wait.Wait()
	close(errorsFound)
	for err := range errorsFound {
		t.Errorf("concurrent ResolveDescriptor() error: %v", err)
	}
}

func TestTUFClientRejectsPlainHTTPOutsideExplicitLoopbackMode(t *testing.T) {
	fixture := makeDelegatedRepositoryFixture(t)
	anchor, err := NewPinnedTrustAnchor(fixture.rootJSON, rootPin(fixture.rootJSON))
	if err != nil {
		t.Fatalf("NewPinnedTrustAnchor() error = %v", err)
	}
	cacheRoot := t.TempDir()
	_, err = NewTUFClient(anchor, TUFClientConfig{
		MetadataURL:      "http://example.com/tuf/metadata",
		MetadataCacheDir: filepath.Join(cacheRoot, "metadata"),
		TargetCacheDir:   filepath.Join(cacheRoot, "targets"),
		RequestTimeout:   3 * time.Second,
	})
	if err == nil {
		t.Fatal("NewTUFClient() accepted non-loopback HTTP")
	}
}
func TestTUFClientDoesNotFollowMetadataRedirects(t *testing.T) {
	fixture := makeDelegatedRepositoryFixture(t)
	var redirectedRequests int
	var redirectedMu sync.Mutex
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		redirectedMu.Lock()
		redirectedRequests++
		redirectedMu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(destination.Close)

	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, destination.URL+"/metadata/"+strings.TrimPrefix(r.URL.Path, "/metadata/"), http.StatusFound)
	}))
	t.Cleanup(source.Close)

	anchor, err := NewPinnedTrustAnchor(fixture.rootJSON, rootPin(fixture.rootJSON))
	if err != nil {
		t.Fatalf("NewPinnedTrustAnchor() error = %v", err)
	}
	cacheRoot := t.TempDir()
	_, err = NewTUFClient(anchor, TUFClientConfig{
		MetadataURL:               source.URL + "/metadata",
		MetadataCacheDir:          filepath.Join(cacheRoot, "metadata"),
		TargetCacheDir:            filepath.Join(cacheRoot, "targets"),
		RequestTimeout:            3 * time.Second,
		RetryCount:                1,
		AllowInsecureLoopbackHTTP: true,
	})
	if err == nil {
		t.Fatal("NewTUFClient() accepted redirected TUF metadata")
	}
	redirectedMu.Lock()
	defer redirectedMu.Unlock()
	if redirectedRequests != 0 {
		t.Fatalf("TUF client followed a metadata redirect %d time(s)", redirectedRequests)
	}
}
func TestTUFClientSerializesRefreshAgainstLookups(t *testing.T) {
	fixture := makeDelegatedRepositoryFixture(t)
	server, _, _ := startDelegatedMetadataServer(t, fixture)
	client := newFixtureTUFClient(t, fixture, server.URL+"/metadata", 4)

	const workers = 8
	var wait sync.WaitGroup
	errorsFound := make(chan error, workers)
	for worker := 0; worker < workers; worker++ {
		wait.Add(1)
		go func(worker int) {
			defer wait.Done()
			if worker%2 == 0 {
				if err := client.Refresh(); err != nil {
					errorsFound <- fmt.Errorf("Refresh(): %w", err)
				}
				return
			}
			if _, err := client.ResolveDescriptor(fixture.descriptor); err != nil {
				errorsFound <- fmt.Errorf("ResolveDescriptor(): %w", err)
			}
		}(worker)
	}
	wait.Wait()
	close(errorsFound)
	for err := range errorsFound {
		t.Errorf("concurrent TUF operation failed: %v", err)
	}
	if _, err := client.ResolveDescriptor(fixture.descriptor); err != nil {
		t.Fatalf("ResolveDescriptor() after concurrent refreshes error = %v", err)
	}
}

// makeRotatedRootMetadata creates a consecutive v2 root that raises the new
// root role threshold to two. Both the previously trusted key and the new key
// must sign the transition, exercising TUF's old-root and new-root thresholds.
func makeRotatedRootMetadata(t *testing.T, fixture delegatedRepositoryFixture, includeOldSignature bool) []byte {
	t.Helper()
	root, err := metadata.Root().FromBytes(fixture.rootJSON)
	if err != nil {
		t.Fatalf("parse initial root metadata: %v", err)
	}
	root.Signed.Version = 2

	newRootKey := newTestSigningKey(t)
	addFixtureRootKey(t, root, newRootKey, metadata.ROOT)
	root.Signed.Roles[metadata.ROOT].Threshold = 2
	root.Signatures = nil

	if includeOldSignature {
		if _, err := root.Sign(fixture.rootSigner.signer); err != nil {
			t.Fatalf("sign rotated root with previously trusted key: %v", err)
		}
	}
	if _, err := root.Sign(newRootKey.signer); err != nil {
		t.Fatalf("sign rotated root with new root key: %v", err)
	}
	raw, err := root.ToBytes(false)
	if err != nil {
		t.Fatalf("marshal rotated root metadata: %v", err)
	}
	return raw
}

func TestTUFClientAcceptsConsecutiveRootRotationWithBothThresholds(t *testing.T) {
	fixture := makeDelegatedRepositoryFixture(t)
	fixture.metadata["2.root.json"] = makeRotatedRootMetadata(t, fixture, true)

	server, requests, requestsMu := startDelegatedMetadataServer(t, fixture)
	client := newFixtureTUFClient(t, fixture, server.URL+"/metadata", 4)
	if _, err := client.ResolveDescriptor(fixture.descriptor); err != nil {
		t.Fatalf("ResolveDescriptor() after root rotation error = %v", err)
	}

	requestsMu.Lock()
	defer requestsMu.Unlock()
	foundRootV2 := false
	foundRootV3Probe := false
	for _, requestPath := range *requests {
		switch requestPath {
		case "/metadata/2.root.json":
			foundRootV2 = true
		case "/metadata/3.root.json":
			foundRootV3Probe = true
		}
	}
	if !foundRootV2 {
		t.Fatalf("official TUF updater did not request consecutive root metadata; requests = %v", *requests)
	}
	if !foundRootV3Probe {
		t.Fatalf("official TUF updater did not probe the next root version after v2; requests = %v", *requests)
	}
}

func TestTUFClientRejectsRootRotationMissingPreviouslyTrustedSignature(t *testing.T) {
	fixture := makeDelegatedRepositoryFixture(t)
	fixture.metadata["2.root.json"] = makeRotatedRootMetadata(t, fixture, false)

	server, requests, requestsMu := startDelegatedMetadataServer(t, fixture)
	cacheRoot := t.TempDir()
	anchor, err := NewPinnedTrustAnchor(fixture.rootJSON, rootPin(fixture.rootJSON))
	if err != nil {
		t.Fatalf("NewPinnedTrustAnchor() error = %v", err)
	}
	_, err = NewTUFClient(anchor, TUFClientConfig{
		MetadataURL:               server.URL + "/metadata",
		MetadataCacheDir:          filepath.Join(cacheRoot, "metadata"),
		TargetCacheDir:            filepath.Join(cacheRoot, "targets"),
		RequestTimeout:            3 * time.Second,
		RetryCount:                1,
		MaxRootRotations:          4,
		MaxDelegations:            4,
		AllowInsecureLoopbackHTTP: true,
	})
	if err == nil {
		t.Fatal("NewTUFClient() accepted a new root without the previously trusted root signature")
	}

	requestsMu.Lock()
	defer requestsMu.Unlock()
	foundRootV2 := false
	fetchedTimestamp := false
	for _, requestPath := range *requests {
		if requestPath == "/metadata/2.root.json" {
			foundRootV2 = true
		}
		if requestPath == "/metadata/timestamp.json" {
			fetchedTimestamp = true
		}
	}
	if !foundRootV2 {
		t.Fatalf("official TUF updater did not request the invalid root transition; requests = %v", *requests)
	}
	if fetchedTimestamp {
		t.Fatalf("TUF updater continued to timestamp metadata after rejecting root rotation; requests = %v", *requests)
	}
}

func TestTUFClientRefreshStartsFromLatestVerifiedRoot(t *testing.T) {
	fixture := makeDelegatedRepositoryFixture(t)
	fixture.metadata["2.root.json"] = makeRotatedRootMetadata(t, fixture, true)

	server, requests, requestsMu := startDelegatedMetadataServer(t, fixture)
	client := newFixtureTUFClient(t, fixture, server.URL+"/metadata", 4)

	root, err := metadata.Root().FromBytes(client.config.LocalTrustedRoot)
	if err != nil {
		t.Fatalf("parse client trusted root: %v", err)
	}
	if root.Signed.Version != 2 {
		t.Fatalf("client trusted root version = %d, want 2", root.Signed.Version)
	}

	requestsMu.Lock()
	*requests = nil
	requestsMu.Unlock()

	if err := client.Refresh(); err != nil {
		t.Fatalf("Refresh() after root rotation error = %v", err)
	}

	requestsMu.Lock()
	defer requestsMu.Unlock()
	foundRootV2 := false
	foundRootV3Probe := false
	for _, requestPath := range *requests {
		switch requestPath {
		case "/metadata/2.root.json":
			foundRootV2 = true
		case "/metadata/3.root.json":
			foundRootV3Probe = true
		}
	}
	if foundRootV2 {
		t.Fatalf("Refresh() replayed already trusted root v2 instead of continuing from v2; requests = %v", *requests)
	}
	if !foundRootV3Probe {
		t.Fatalf("Refresh() did not probe the next root version; requests = %v", *requests)
	}
}

func TestTUFClientPreservesVerifiedRootWhenLaterMetadataRefreshFails(t *testing.T) {
	fixture := makeDelegatedRepositoryFixture(t)
	rootV2 := makeRotatedRootMetadata(t, fixture, true)

	server, requests, requestsMu := startDelegatedMetadataServer(t, fixture)
	client := newFixtureTUFClient(t, fixture, server.URL+"/metadata", 4)

	// Publish the next trusted root only after the initial v1 refresh has
	// completed. The following refresh must accept v2 and then fail at timestamp.
	fixture.metadata["2.root.json"] = rootV2
	requestsMu.Lock()
	*requests = nil
	requestsMu.Unlock()
	delete(fixture.metadata, "timestamp.json")

	if err := client.Refresh(); err == nil {
		t.Fatal("Refresh() unexpectedly succeeded without timestamp metadata")
	}
	if _, err := client.ResolveDescriptor(fixture.descriptor); !errors.Is(err, ErrTUFClientUnavailable) {
		t.Fatalf("ResolveDescriptor() after failed Refresh() error = %v, want ErrTUFClientUnavailable", err)
	}

	root, err := metadata.Root().FromBytes(client.config.LocalTrustedRoot)
	if err != nil {
		t.Fatalf("parse trusted root after failed Refresh(): %v", err)
	}
	if root.Signed.Version != 2 {
		t.Fatalf("trusted root version after later metadata failure = %d, want 2", root.Signed.Version)
	}

	requestsMu.Lock()
	foundRootV2DuringFailedRefresh := false
	for _, requestPath := range *requests {
		if requestPath == "/metadata/2.root.json" {
			foundRootV2DuringFailedRefresh = true
			break
		}
	}
	*requests = nil
	requestsMu.Unlock()
	if !foundRootV2DuringFailedRefresh {
		t.Fatal("failed refresh did not fetch the v2 root before timestamp failed")
	}

	// Restore timestamp and retry. The new Updater must now start from v2,
	// not from the original v1 pin, and still resolve delegated metadata.
	fixture.metadata["timestamp.json"] = fixture.timestampJSON
	if err := client.Refresh(); err != nil {
		t.Fatalf("Refresh() after restoring timestamp error = %v", err)
	}

	requestsMu.Lock()
	foundRootV2 := false
	for _, requestPath := range *requests {
		if requestPath == "/metadata/2.root.json" {
			foundRootV2 = true
			break
		}
	}
	requestsMu.Unlock()
	if foundRootV2 {
		t.Fatalf("client re-requested root v2 after a later metadata failure; requests = %v", *requests)
	}

	if _, err := client.ResolveDescriptor(fixture.descriptor); err != nil {
		t.Fatalf("ResolveDescriptor() after recovered refresh error = %v", err)
	}
}
