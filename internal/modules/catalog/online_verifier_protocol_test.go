package catalog

import (
	"context"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/storage/sqlitetuf"
	"github.com/theupdateframework/go-tuf/v2/metadata"
)

type onlineProtocolRepository struct {
	roots    map[int64][]byte
	metadata map[string][]byte
}

func makeOnlineProtocolRoot(
	t *testing.T,
	version int64,
	consistentSnapshot bool,
	rootSigners []testSigningKey,
	fixture delegatedRepositoryFixture,
) []byte {
	t.Helper()
	root := metadata.Root(time.Now().UTC().Add(48 * time.Hour))
	root.Signed.Version = version
	root.Signed.ConsistentSnapshot = consistentSnapshot
	for _, key := range rootSigners {
		addFixtureRootKey(t, root, key, metadata.ROOT)
	}
	for _, entry := range []struct {
		key  testSigningKey
		role string
	}{
		{fixture.timestampSigner, metadata.TIMESTAMP},
		{fixture.snapshotSigner, metadata.SNAPSHOT},
		{fixture.topTargetsSigner, metadata.TARGETS},
	} {
		addFixtureRootKey(t, root, entry.key, entry.role)
	}
	for _, signer := range rootSigners {
		if _, err := root.Sign(signer.signer); err != nil {
			t.Fatalf("sign root v%d: %v", version, err)
		}
	}
	raw, err := root.ToBytes(false)
	if err != nil {
		t.Fatalf("marshal root v%d: %v", version, err)
	}
	return raw
}

func makeOnlineProtocolRepository(t *testing.T, fixture delegatedRepositoryFixture) onlineProtocolRepository {
	t.Helper()
	rotationOne := newTestSigningKey(t)
	rotationTwo := newTestSigningKey(t)
	rootV2 := makeOnlineProtocolRoot(t, 2, true, []testSigningKey{fixture.rootSigner, rotationOne}, fixture)
	rootV3 := makeOnlineProtocolRoot(t, 3, true, []testSigningKey{rotationOne, rotationTwo}, fixture)
	return onlineProtocolRepository{
		roots: map[int64][]byte{
			2: rootV2,
			3: rootV3,
		},
		metadata: map[string][]byte{
			"timestamp.json":  append([]byte(nil), fixture.metadata["timestamp.json"]...),
			"1.snapshot.json": append([]byte(nil), fixture.metadata["snapshot.json"]...),
			"1.targets.json":  append([]byte(nil), fixture.metadata["targets.json"]...),
			"1.osquery.json":  append([]byte(nil), fixture.metadata["osquery.json"]...),
		},
	}
}

func startOnlineProtocolRepository(
	t *testing.T,
	repository onlineProtocolRepository,
) (*httptest.Server, *[]string, *sync.Mutex) {
	t.Helper()
	var requests []string
	var requestsMu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestsMu.Lock()
		requests = append(requests, r.URL.Path)
		requestsMu.Unlock()

		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/metadata/") {
			http.NotFound(w, r)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/metadata/")
		if strings.HasSuffix(name, ".root.json") {
			versionText := strings.TrimSuffix(name, ".root.json")
			version, err := strconv.ParseInt(versionText, 10, 64)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			raw, ok := repository.roots[version]
			if !ok {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(raw)
			return
		}
		raw, ok := repository.metadata[name]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(raw)
	}))
	t.Cleanup(server.Close)
	return server, &requests, &requestsMu
}

func newOnlineProtocolVerifier(
	t *testing.T,
	fixture delegatedRepositoryFixture,
	metadataURL string,
) (*OnlineCatalogVerifier, *sqlitetuf.Store, string) {
	t.Helper()
	store, err := sqlitetuf.Open(context.Background(), filepath.Join(t.TempDir(), "online-protocol.sqlite"))
	if err != nil {
		t.Fatalf("open online protocol trust store: %v", err)
	}
	anchor, err := NewPinnedTrustAnchor(fixture.rootJSON, rootPin(fixture.rootJSON))
	if err != nil {
		_ = store.Close()
		t.Fatalf("NewPinnedTrustAnchor(): %v", err)
	}
	const repositoryID = "online-protocol-test"
	policy, _ := offlineVerifierTimeFixture(time.Now().UTC())
	verifier, err := NewOnlineCatalogVerifier(OnlineCatalogVerifierConfig{
		Anchor:       anchor,
		Store:        store,
		RepositoryID: repositoryID,
		TUF: TUFClientConfig{
			MetadataURL:               metadataURL,
			RequestTimeout:            3 * time.Second,
			RetryCount:                1,
			MaxRootRotations:          4,
			MaxDelegations:            4,
			AllowInsecureLoopbackHTTP: true,
		},
		TimePolicy: policy,
	})
	if err != nil {
		_ = store.Close()
		t.Fatalf("NewOnlineCatalogVerifier(): %v", err)
	}
	t.Cleanup(func() {
		if err := verifier.Close(); err != nil {
			t.Errorf("close online protocol verifier: %v", err)
		}
		if err := store.Close(); err != nil {
			t.Errorf("close online protocol trust store: %v", err)
		}
	})
	return verifier, store, repositoryID
}

func makeSharedDelegationOnlineRepository(
	t *testing.T,
	fixture delegatedRepositoryFixture,
) onlineProtocolRepository {
	t.Helper()

	originalDelegated, err := metadata.Targets().FromBytes(fixture.metadata["osquery.json"])
	if err != nil {
		t.Fatalf("parse original delegated fixture: %v", err)
	}
	topOriginal, err := metadata.Targets().FromBytes(fixture.metadata["targets.json"])
	if err != nil {
		t.Fatalf("parse original top-level targets fixture: %v", err)
	}
	if topOriginal.Signed.Delegations == nil || len(topOriginal.Signed.Delegations.Keys) != 1 {
		t.Fatal("original fixture must contain exactly one delegated signing key")
	}
	var delegatedKeyID string
	var delegatedKey *metadata.Key
	for id, key := range topOriginal.Signed.Delegations.Keys {
		delegatedKeyID, delegatedKey = id, key
	}
	if delegatedKeyID == "" || delegatedKey == nil {
		t.Fatal("original delegated signing key is unavailable")
	}

	expiry := originalDelegated.Signed.Expires
	delegations := func(names ...string) *metadata.Delegations {
		roles := make([]metadata.DelegatedRole, 0, len(names))
		for _, name := range names {
			roles = append(roles, metadata.DelegatedRole{
				Name:      name,
				KeyIDs:    []string{delegatedKeyID},
				Threshold: 1,
				Paths:     []string{"osquery/*/*/*"},
			})
		}
		return &metadata.Delegations{
			Keys:  map[string]*metadata.Key{delegatedKeyID: delegatedKey},
			Roles: roles,
		}
	}

	topTargets := metadata.Targets(expiry)
	topTargets.Signed.Delegations = delegations("left", "right")
	topTargetsJSON := signedMetadataBytes(t, topTargets, fixture.topTargetsSigner)

	left := metadata.Targets(expiry)
	left.Signed.Delegations = delegations("shared")
	leftJSON := signedMetadataBytes(t, left, fixture.delegatedTargetsSigner)

	right := metadata.Targets(expiry)
	right.Signed.Delegations = delegations("shared", "final")
	rightJSON := signedMetadataBytes(t, right, fixture.delegatedTargetsSigner)

	shared := metadata.Targets(expiry)
	sharedJSON := signedMetadataBytes(t, shared, fixture.delegatedTargetsSigner)

	final := metadata.Targets(expiry)
	final.Signed.Targets[fixture.targetPath] = originalDelegated.Signed.Targets[fixture.targetPath]
	finalJSON := signedMetadataBytes(t, final, fixture.delegatedTargetsSigner)

	snapshot, err := metadata.Snapshot().FromBytes(fixture.metadata["snapshot.json"])
	if err != nil {
		t.Fatalf("parse snapshot fixture: %v", err)
	}
	snapshot.Signed.Meta = make(map[string]*metadata.MetaFiles)
	setMetaFile(t, snapshot.Signed.Meta, "targets.json", topTargetsJSON)
	setMetaFile(t, snapshot.Signed.Meta, "left.json", leftJSON)
	setMetaFile(t, snapshot.Signed.Meta, "right.json", rightJSON)
	setMetaFile(t, snapshot.Signed.Meta, "shared.json", sharedJSON)
	setMetaFile(t, snapshot.Signed.Meta, "final.json", finalJSON)
	snapshotJSON := signedMetadataBytes(t, snapshot, fixture.snapshotSigner)

	timestamp, err := metadata.Timestamp().FromBytes(fixture.timestampJSON)
	if err != nil {
		t.Fatalf("parse timestamp fixture: %v", err)
	}
	setMetaFile(t, timestamp.Signed.Meta, "snapshot.json", snapshotJSON)
	timestampJSON := signedMetadataBytes(t, timestamp, fixture.timestampSigner)

	repository := makeOnlineProtocolRepository(t, fixture)
	repository.metadata = map[string][]byte{
		"timestamp.json":  timestampJSON,
		"1.snapshot.json": snapshotJSON,
		"1.targets.json":  topTargetsJSON,
		"1.left.json":     leftJSON,
		"1.right.json":    rightJSON,
		"1.shared.json":   sharedJSON,
		"1.final.json":    finalJSON,
	}
	return repository
}

func makeSharedDelegationOnlineRepositoryWithInvalidRightParent(
	t *testing.T,
	fixture delegatedRepositoryFixture,
) onlineProtocolRepository {
	t.Helper()
	repository := makeSharedDelegationOnlineRepository(t, fixture)

	right, err := metadata.Targets().FromBytes(repository.metadata["1.right.json"])
	if err != nil {
		t.Fatalf("parse right delegation metadata: %v", err)
	}
	wrongSigner := newTestSigningKey(t)
	wrongPublicKey, err := metadata.KeyFromPublicKey(wrongSigner.private.Public())
	if err != nil {
		t.Fatalf("create unauthorized shared key: %v", err)
	}
	wrongKeyID, err := wrongPublicKey.ID()
	if err != nil {
		t.Fatalf("calculate unauthorized shared key ID: %v", err)
	}
	right.Signed.Delegations.Keys[wrongKeyID] = wrongPublicKey
	foundShared := false
	for index := range right.Signed.Delegations.Roles {
		if right.Signed.Delegations.Roles[index].Name == "shared" {
			right.Signed.Delegations.Roles[index].KeyIDs = []string{wrongKeyID}
			foundShared = true
		}
	}
	if !foundShared {
		t.Fatal("right parent does not delegate shared role")
	}
	rightJSON := signedMetadataBytes(t, right, fixture.delegatedTargetsSigner)

	snapshot, err := metadata.Snapshot().FromBytes(repository.metadata["1.snapshot.json"])
	if err != nil {
		t.Fatalf("parse shared-role snapshot: %v", err)
	}
	setMetaFile(t, snapshot.Signed.Meta, "right.json", rightJSON)
	snapshotJSON := signedMetadataBytes(t, snapshot, fixture.snapshotSigner)

	timestamp, err := metadata.Timestamp().FromBytes(repository.metadata["timestamp.json"])
	if err != nil {
		t.Fatalf("parse shared-role timestamp: %v", err)
	}
	setMetaFile(t, timestamp.Signed.Meta, "snapshot.json", snapshotJSON)
	timestampJSON := signedMetadataBytes(t, timestamp, fixture.timestampSigner)

	repository.metadata["1.right.json"] = rightJSON
	repository.metadata["1.snapshot.json"] = snapshotJSON
	repository.metadata["timestamp.json"] = timestampJSON
	return repository
}

func TestOnlineCatalogVerifierRejectsSharedRoleUnauthorizedBySecondParent(t *testing.T) {
	fixture := makeDelegatedRepositoryFixture(t)
	repository := makeSharedDelegationOnlineRepositoryWithInvalidRightParent(t, fixture)
	server, _, _ := startOnlineProtocolRepository(t, repository)
	verifier, store, repositoryID := newOnlineProtocolVerifier(t, fixture, server.URL+"/metadata")
	verifier.maxDelegations = 8

	_, err := verifier.VerifyDescriptor(
		context.Background(),
		fixture.descriptor,
		newOnlineVerifierFreshBatch(t, time.Now().UTC()),
	)
	if err == nil || !errors.Is(err, ErrOnlineCatalogVerification) {
		t.Fatalf("VerifyDescriptor() accepted shared role with an unauthorized second parent: %v", err)
	}

	if _, loadErr := store.LoadActiveGeneration(context.Background(), repositoryID); !errors.Is(loadErr, sqlitetuf.ErrGenerationNotFound) {
		t.Fatalf("LoadActiveGeneration() after invalid shared-parent authorization = %v, want no active generation", loadErr)
	}
}

func TestOnlineCatalogVerifierPersistsSharedDelegationParents(t *testing.T) {
	fixture := makeDelegatedRepositoryFixture(t)
	repository := makeSharedDelegationOnlineRepository(t, fixture)
	server, requests, requestsMu := startOnlineProtocolRepository(t, repository)
	verifier, store, repositoryID := newOnlineProtocolVerifier(t, fixture, server.URL+"/metadata")
	// The graph deliberately visits five non-target roles: targets, left,
	// shared (from left), right, and shared again (from right).
	verifier.maxDelegations = 8

	verified, err := verifier.VerifyDescriptor(
		context.Background(),
		fixture.descriptor,
		newOnlineVerifierFreshBatch(t, time.Now().UTC()),
	)
	if err != nil {
		t.Fatalf("VerifyDescriptor() with a shared delegated role: %v", err)
	}
	if verified.Provenance().GenerationID < 1 {
		t.Fatalf("shared-role verification returned no durable generation: %#v", verified.Provenance())
	}

	generation, err := store.LoadActiveGeneration(context.Background(), repositoryID)
	if err != nil {
		t.Fatalf("LoadActiveGeneration(): %v", err)
	}
	var sharedParents []string
	for _, role := range generation.Roles {
		if role.Role == "shared" {
			sharedParents = append(sharedParents, role.Parents...)
		}
	}
	if len(sharedParents) != 2 || sharedParents[0] != "left" || sharedParents[1] != "right" {
		t.Fatalf("persisted shared-role parents = %#v, want [left right]", sharedParents)
	}

	requestsMu.Lock()
	gotRequests := append([]string(nil), (*requests)...)
	requestsMu.Unlock()
	sharedDownloads := 0
	for _, request := range gotRequests {
		if request == "/metadata/1.shared.json" {
			sharedDownloads++
		}
	}
	if sharedDownloads != 1 {
		t.Fatalf("shared metadata downloads = %d, want one cached download; requests = %v", sharedDownloads, gotRequests)
	}
	for _, required := range []string{
		"/metadata/1.left.json",
		"/metadata/1.right.json",
		"/metadata/1.shared.json",
		"/metadata/1.final.json",
	} {
		found := false
		for _, request := range gotRequests {
			if request == required {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing shared delegation metadata request %q; requests = %v", required, gotRequests)
		}
	}
}

func TestOnlineCatalogVerifierFollowsConsistentSnapshotAndTwoRootRotations(t *testing.T) {
	fixture := makeDelegatedRepositoryFixture(t)
	repository := makeOnlineProtocolRepository(t, fixture)
	server, requests, requestsMu := startOnlineProtocolRepository(t, repository)
	verifier, store, repositoryID := newOnlineProtocolVerifier(t, fixture, server.URL+"/metadata")

	delegated, err := metadata.Targets().FromBytes(repository.metadata["1.osquery.json"])
	if err != nil {
		t.Fatalf("parse delegated target metadata: %v", err)
	}
	targetFiles := delegated.Signed.Targets[fixture.targetPath]
	if targetFiles == nil {
		t.Fatal("signed delegated target fixture is missing")
	}
	targetURL, err := verifier.targetURL(fixture.targetPath, targetFiles, true)
	if err != nil {
		t.Fatalf("build consistent-snapshot target URL: %v", err)
	}
	expectedTargetURL := server.URL + "/metadata/targets/osquery/5.24.1/linux-amd64/" +
		hex.EncodeToString(targetFiles.Hashes["sha256"]) + ".osqueryi"
	if targetURL != expectedTargetURL {
		t.Fatalf("consistent-snapshot target URL = %q, want SHA-256-prefixed %q", targetURL, expectedTargetURL)
	}
	if got := selectOnlineTargetHashAlgorithm(targetFiles.Hashes); got != "sha256" {
		t.Fatalf("consistent-snapshot hash algorithm = %q, want sha256 before sha512", got)
	}

	verified, err := verifier.VerifyDescriptor(
		context.Background(),
		fixture.descriptor,
		newOnlineVerifierFreshBatch(t, time.Now().UTC()),
	)
	if err != nil {
		t.Fatalf("VerifyDescriptor() with consistent snapshot and rotated roots: %v", err)
	}
	if got := verified.Provenance().Root.Version; got != 3 {
		t.Fatalf("trusted root version = %d, want 3", got)
	}

	records, latest, err := store.LoadRootChain(context.Background(), repositoryID)
	if err != nil {
		t.Fatalf("LoadRootChain(): %v", err)
	}
	if len(records) != 2 || records[0].Version != 2 || records[1].Version != 3 || latest.Version != 3 {
		t.Fatalf("persisted root chain = %#v latest=%#v, want consecutive v2/v3", records, latest)
	}

	requestsMu.Lock()
	gotRequests := append([]string(nil), (*requests)...)
	requestsMu.Unlock()
	for _, required := range []string{
		"/metadata/2.root.json",
		"/metadata/3.root.json",
		"/metadata/4.root.json",
		"/metadata/timestamp.json",
		"/metadata/1.snapshot.json",
		"/metadata/1.targets.json",
		"/metadata/1.osquery.json",
	} {
		found := false
		for _, got := range gotRequests {
			if got == required {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing protocol request %q; requests = %v", required, gotRequests)
		}
	}
	for _, forbidden := range []string{
		"/metadata/snapshot.json",
		"/metadata/targets.json",
		"/metadata/osquery.json",
	} {
		for _, got := range gotRequests {
			if got == forbidden {
				t.Fatalf("consistent snapshot unexpectedly requested unversioned metadata %q", forbidden)
			}
		}
	}
}

func TestOnlineCatalogVerifierRejectsConsistentSnapshotParentHashMismatch(t *testing.T) {
	fixture := makeDelegatedRepositoryFixture(t)
	repository := makeOnlineProtocolRepository(t, fixture)
	snapshot, err := metadata.Snapshot().FromBytes(repository.metadata["1.snapshot.json"])
	if err != nil {
		t.Fatalf("parse signed snapshot fixture: %v", err)
	}
	snapshot.Signed.Version = 2
	tamperedSnapshot, err := snapshot.ToBytes(false)
	if err != nil {
		t.Fatalf("marshal same-length altered snapshot: %v", err)
	}
	if len(tamperedSnapshot) != len(repository.metadata["1.snapshot.json"]) {
		t.Fatalf("tampered snapshot changed its byte length: before=%d after=%d",
			len(repository.metadata["1.snapshot.json"]), len(tamperedSnapshot))
	}
	parsedTampered, err := metadata.Snapshot().FromBytes(tamperedSnapshot)
	if err != nil {
		t.Fatalf("tampered snapshot should remain parseable: %v", err)
	}
	if parsedTampered.Signed.Version != 2 ||
		parsedTampered.Signed.Meta["osquery.json"].Version != 1 {
		t.Fatalf("tampered snapshot changed unexpected fields: version=%d delegated=%#v",
			parsedTampered.Signed.Version, parsedTampered.Signed.Meta["osquery.json"])
	}
	repository.metadata["1.snapshot.json"] = tamperedSnapshot

	server, _, _ := startOnlineProtocolRepository(t, repository)
	verifier, store, repositoryID := newOnlineProtocolVerifier(t, fixture, server.URL+"/metadata")
	_, err = verifier.VerifyDescriptor(
		context.Background(),
		fixture.descriptor,
		newOnlineVerifierFreshBatch(t, time.Now().UTC()),
	)
	if err == nil || !errors.Is(err, ErrOnlineCatalogVerification) {
		t.Fatalf("VerifyDescriptor() with same-length parent-hash mismatch = %v, want ErrOnlineCatalogVerification", err)
	}
	if !strings.Contains(err.Error(), "snapshot") {
		t.Fatalf("parent-hash mismatch error does not identify snapshot stage: %v", err)
	}

	persisted, loadErr := store.LoadLastAcceptedTrustedTime(context.Background(), repositoryID)
	if loadErr != nil {
		t.Fatalf("LoadLastAcceptedTrustedTime(): %v", loadErr)
	}
	if persisted == nil || persisted.Revision != 1 {
		t.Fatalf("trusted-time high-water after rejected snapshot = %#v, want revision 1", persisted)
	}
	if _, loadErr = store.LoadActiveGeneration(context.Background(), repositoryID); !errors.Is(loadErr, sqlitetuf.ErrGenerationNotFound) {
		t.Fatalf("LoadActiveGeneration() after rejected snapshot = %v, want no generation", loadErr)
	}
}

func TestOnlineCatalogVerifierPersistsOnlyValidRootRotationPrefix(t *testing.T) {
	fixture := makeDelegatedRepositoryFixture(t)
	repository := makeOnlineProtocolRepository(t, fixture)
	untrustedRootSigner := newTestSigningKey(t)
	repository.roots[3] = makeOnlineProtocolRoot(
		t,
		3,
		true,
		[]testSigningKey{untrustedRootSigner},
		fixture,
	)
	server, requests, requestsMu := startOnlineProtocolRepository(t, repository)
	verifier, store, repositoryID := newOnlineProtocolVerifier(t, fixture, server.URL+"/metadata")

	_, err := verifier.VerifyDescriptor(
		context.Background(),
		fixture.descriptor,
		newOnlineVerifierFreshBatch(t, time.Now().UTC()),
	)
	if err == nil || !errors.Is(err, ErrOnlineCatalogVerification) {
		t.Fatalf("VerifyDescriptor() with invalid root v3 = %v, want ErrOnlineCatalogVerification", err)
	}

	records, latest, loadErr := store.LoadRootChain(context.Background(), repositoryID)
	if loadErr != nil {
		t.Fatalf("LoadRootChain(): %v", loadErr)
	}
	if len(records) != 1 || records[0].Version != 2 || latest.Version != 2 {
		t.Fatalf("persisted roots after invalid v3 = %#v latest=%#v, want only valid v2", records, latest)
	}

	persisted, loadErr := store.LoadLastAcceptedTrustedTime(context.Background(), repositoryID)
	if loadErr != nil {
		t.Fatalf("LoadLastAcceptedTrustedTime(): %v", loadErr)
	}
	if persisted == nil || persisted.Revision != 1 {
		t.Fatalf("trusted-time high-water after invalid root = %#v, want accepted revision 1", persisted)
	}
	if _, loadErr := store.LoadActiveGeneration(context.Background(), repositoryID); !errors.Is(loadErr, sqlitetuf.ErrGenerationNotFound) {
		t.Fatalf("LoadActiveGeneration() after invalid root = %v, want no generation", loadErr)
	}

	requestsMu.Lock()
	gotRequests := append([]string(nil), (*requests)...)
	requestsMu.Unlock()
	for _, required := range []string{"/metadata/2.root.json", "/metadata/3.root.json", "/metadata/4.root.json"} {
		found := false
		for _, got := range gotRequests {
			if got == required {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing sequential root request %q; requests = %v", required, gotRequests)
		}
	}
}
