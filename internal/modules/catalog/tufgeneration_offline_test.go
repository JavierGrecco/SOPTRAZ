package catalog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/storage/sqlitetuf"
	"github.com/theupdateframework/go-tuf/v2/metadata"
)

type persistedDelegatedFixture struct {
	repository delegatedRepositoryFixture
	server     *httptest.Server
	store      *sqlitetuf.Store
	anchor     *TrustAnchor
	client     *TUFClient
	requests   *[]string
	requestsMu *sync.Mutex
}

func createPersistedDelegatedFixture(t *testing.T) persistedDelegatedFixture {
	return createPersistedDelegatedFixtureVariant(t, false, false)
}

func createPersistedDelegatedFixtureWithRootRotation(t *testing.T) persistedDelegatedFixture {
	return createPersistedDelegatedFixtureVariant(t, true, false)
}

func createPersistedDelegatedFixtureWithLongerRootExpiry(t *testing.T) persistedDelegatedFixture {
	return createPersistedDelegatedFixtureVariant(t, false, true)
}

func createPersistedDelegatedFixtureVariant(t *testing.T, rotateRoot, extendRootExpiry bool) persistedDelegatedFixture {
	t.Helper()
	fixture := makeDelegatedRepositoryFixture(t)
	if extendRootExpiry {
		root, err := metadata.Root().FromBytes(fixture.rootJSON)
		if err != nil {
			t.Fatalf("parse fixture root for longer expiry: %v", err)
		}
		root.Signed.Expires = root.Signed.Expires.Add(24 * time.Hour)
		fixture.rootJSON = signedMetadataBytes(t, root, fixture.rootSigner)
	}
	if rotateRoot {
		fixture.metadata["2.root.json"] = makeRotatedRootMetadata(t, fixture, true)
	}
	server, requests, requestsMu := startDelegatedMetadataServer(t, fixture)
	store, err := sqlitetuf.Open(context.Background(), filepath.Join(t.TempDir(), "offline-tuf.sqlite"))
	if err != nil {
		t.Fatalf("open offline trust store: %v", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("close offline trust store: %v", err)
		}
	})
	anchor, err := NewPinnedTrustAnchor(fixture.rootJSON, rootPin(fixture.rootJSON))
	if err != nil {
		t.Fatalf("create independently pinned bootstrap: %v", err)
	}
	client, err := NewPersistentTUFClient(
		anchor,
		persistentClientConfig(server.URL+"/metadata", t.TempDir()),
		store,
		"offline-test-repository",
	)
	if err != nil {
		t.Fatalf("create persistent online client: %v", err)
	}
	if _, err := client.ResolveDescriptor(fixture.descriptor); err != nil {
		t.Fatalf("persist authenticated delegated target generation: %v", err)
	}
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Errorf("close persisted delegated fixture client: %v", err)
		}
	})
	return persistedDelegatedFixture{
		repository: fixture,
		server:     server,
		store:      store,
		anchor:     anchor,
		client:     client,
		requests:   requests,
		requestsMu: requestsMu,
	}
}

func loadPersistedFixtureSnapshot(t *testing.T, fixture persistedDelegatedFixture) (sqlitetuf.OfflineSnapshot, []byte, TrustState) {
	t.Helper()
	snapshot, err := fixture.store.LoadOfflineSnapshot(context.Background(), "offline-test-repository")
	if err != nil {
		t.Fatalf("LoadOfflineSnapshot(): %v", err)
	}
	rootJSON, rootState, err := fixture.anchor.initialRootSnapshot()
	if err != nil {
		t.Fatalf("read independent bootstrap: %v", err)
	}
	return snapshot, rootJSON, rootState
}

func replaceSnapshotWithSharedDelegationGraph(t *testing.T, snapshot *sqlitetuf.OfflineSnapshot, fixture persistedDelegatedFixture) {
	t.Helper()

	expiry := time.Now().UTC().Add(2 * time.Hour)
	leftSigner := newTestSigningKey(t)
	rightSigner := newTestSigningKey(t)
	sharedSigner := newTestSigningKey(t)

	leftPublicKey, err := metadata.KeyFromPublicKey(leftSigner.private.Public())
	if err != nil {
		t.Fatalf("convert left delegation public key: %v", err)
	}
	rightPublicKey, err := metadata.KeyFromPublicKey(rightSigner.private.Public())
	if err != nil {
		t.Fatalf("convert right delegation public key: %v", err)
	}
	sharedPublicKey, err := metadata.KeyFromPublicKey(sharedSigner.private.Public())
	if err != nil {
		t.Fatalf("convert shared delegation public key: %v", err)
	}
	leftKeyID, err := leftPublicKey.ID()
	if err != nil {
		t.Fatalf("calculate left delegation key ID: %v", err)
	}
	rightKeyID, err := rightPublicKey.ID()
	if err != nil {
		t.Fatalf("calculate right delegation key ID: %v", err)
	}
	sharedKeyID, err := sharedPublicKey.ID()
	if err != nil {
		t.Fatalf("calculate shared delegation key ID: %v", err)
	}

	const matchingPath = "osquery/*/*/*"
	topTargets := metadata.Targets(expiry)
	topTargets.Signed.Delegations = &metadata.Delegations{
		Keys: map[string]*metadata.Key{
			leftKeyID:  leftPublicKey,
			rightKeyID: rightPublicKey,
		},
		Roles: []metadata.DelegatedRole{
			{Name: "left", KeyIDs: []string{leftKeyID}, Threshold: 1, Paths: []string{matchingPath}},
			{Name: "right", KeyIDs: []string{rightKeyID}, Threshold: 1, Paths: []string{matchingPath}},
		},
	}
	topTargetsJSON := signedMetadataBytes(t, topTargets, fixture.repository.topTargetsSigner)

	leftTargets := metadata.Targets(expiry)
	leftTargets.Signed.Delegations = &metadata.Delegations{
		Keys: map[string]*metadata.Key{sharedKeyID: sharedPublicKey},
		Roles: []metadata.DelegatedRole{{
			Name: "shared", KeyIDs: []string{sharedKeyID}, Threshold: 1, Paths: []string{matchingPath},
		}},
	}
	leftTargetsJSON := signedMetadataBytes(t, leftTargets, leftSigner)

	rightTargets := metadata.Targets(expiry)
	rightTargets.Signed.Delegations = &metadata.Delegations{
		Keys: map[string]*metadata.Key{sharedKeyID: sharedPublicKey},
		Roles: []metadata.DelegatedRole{{
			Name: "shared", KeyIDs: []string{sharedKeyID}, Threshold: 1, Paths: []string{matchingPath},
		}},
	}
	rightTargetsJSON := signedMetadataBytes(t, rightTargets, rightSigner)

	// The shared role intentionally contains no target. The offline resolver
	// must authenticate the same metadata through both parents before it can
	// conclude that this path is absent.
	sharedTargets := metadata.Targets(expiry)
	sharedTargetsJSON := signedMetadataBytes(t, sharedTargets, sharedSigner)

	snapshotMetadata := metadata.Snapshot(expiry)
	setMetaFile(t, snapshotMetadata.Signed.Meta, "targets.json", topTargetsJSON)
	setMetaFile(t, snapshotMetadata.Signed.Meta, "left.json", leftTargetsJSON)
	setMetaFile(t, snapshotMetadata.Signed.Meta, "right.json", rightTargetsJSON)
	setMetaFile(t, snapshotMetadata.Signed.Meta, "shared.json", sharedTargetsJSON)
	snapshotJSON := signedMetadataBytes(t, snapshotMetadata, fixture.repository.snapshotSigner)

	timestampMetadata := metadata.Timestamp(expiry)
	setMetaFile(t, timestampMetadata.Signed.Meta, "snapshot.json", snapshotJSON)
	timestampJSON := signedMetadataBytes(t, timestampMetadata, fixture.repository.timestampSigner)

	snapshot.Generation.Roles = []sqlitetuf.VerifiedRoleMetadata{
		{Role: metadata.TIMESTAMP, Version: timestampMetadata.Signed.Version, ExpiresAt: timestampMetadata.Signed.Expires, Metadata: timestampJSON},
		{Role: metadata.SNAPSHOT, Version: snapshotMetadata.Signed.Version, ExpiresAt: snapshotMetadata.Signed.Expires, Metadata: snapshotJSON},
		{Role: metadata.TARGETS, Version: topTargets.Signed.Version, ExpiresAt: topTargets.Signed.Expires, Metadata: topTargetsJSON},
		{Role: "left", Parents: []string{metadata.TARGETS}, Version: leftTargets.Signed.Version, ExpiresAt: leftTargets.Signed.Expires, Metadata: leftTargetsJSON},
		{Role: "right", Parents: []string{metadata.TARGETS}, Version: rightTargets.Signed.Version, ExpiresAt: rightTargets.Signed.Expires, Metadata: rightTargetsJSON},
		{Role: "shared", Parents: []string{"left", "right"}, Version: sharedTargets.Signed.Version, ExpiresAt: sharedTargets.Signed.Expires, Metadata: sharedTargetsJSON},
	}
}

func TestReplayOfflineTargetMetadataRevisitsSharedRoleFromEachSignedParent(t *testing.T) {
	fixture := createPersistedDelegatedFixture(t)
	defer fixture.server.Close()
	snapshot, rootJSON, rootState := loadPersistedFixtureSnapshot(t, fixture)
	replaceSnapshotWithSharedDelegationGraph(t, &snapshot, fixture)

	fixture.server.Close()
	fixture.requestsMu.Lock()
	requestCountBefore := len(*fixture.requests)
	fixture.requestsMu.Unlock()

	_, err := replayOfflineTargetMetadata(
		snapshot,
		rootJSON,
		rootState,
		time.Now().UTC(),
		fixture.repository.targetPath,
		8,
	)
	if err == nil || !errors.Is(err, ErrTargetPathNotFound) {
		t.Fatalf("replayOfflineTargetMetadata() error = %v, want ErrTargetPathNotFound after visiting the shared role through both parents", err)
	}

	fixture.requestsMu.Lock()
	requestCountAfter := len(*fixture.requests)
	fixture.requestsMu.Unlock()
	if requestCountAfter != requestCountBefore {
		t.Fatalf("offline multi-parent replay attempted network activity: requests before=%d after=%d", requestCountBefore, requestCountAfter)
	}
}

func replaceSnapshotWithOrderedDelegationGraph(
	t *testing.T,
	snapshot *sqlitetuf.OfflineSnapshot,
	fixture persistedDelegatedFixture,
	firstTerminating bool,
	includeFirst bool,
	includeLater bool,
) {
	t.Helper()

	expiry := time.Now().UTC().Add(2 * time.Hour)
	firstSigner := newTestSigningKey(t)
	laterSigner := newTestSigningKey(t)
	firstPublicKey, err := metadata.KeyFromPublicKey(firstSigner.private.Public())
	if err != nil {
		t.Fatalf("convert first delegated key: %v", err)
	}
	laterPublicKey, err := metadata.KeyFromPublicKey(laterSigner.private.Public())
	if err != nil {
		t.Fatalf("convert later delegated key: %v", err)
	}
	firstKeyID, err := firstPublicKey.ID()
	if err != nil {
		t.Fatalf("calculate first delegated key ID: %v", err)
	}
	laterKeyID, err := laterPublicKey.ID()
	if err != nil {
		t.Fatalf("calculate later delegated key ID: %v", err)
	}

	const matchingPath = "osquery/*/*/*"
	topTargets := metadata.Targets(expiry)
	topTargets.Signed.Delegations = &metadata.Delegations{
		Keys: map[string]*metadata.Key{
			firstKeyID: firstPublicKey,
			laterKeyID: laterPublicKey,
		},
		Roles: []metadata.DelegatedRole{
			{
				Name: "first", KeyIDs: []string{firstKeyID}, Threshold: 1,
				Terminating: firstTerminating, Paths: []string{matchingPath},
			},
			{
				Name: "later", KeyIDs: []string{laterKeyID}, Threshold: 1,
				Paths: []string{matchingPath},
			},
		},
	}
	topTargetsJSON := signedMetadataBytes(t, topTargets, fixture.repository.topTargetsSigner)

	firstTargets := metadata.Targets(expiry)
	firstTargetsJSON := signedMetadataBytes(t, firstTargets, firstSigner)

	laterTargets := metadata.Targets(expiry)
	laterTargets.Signed.Targets[fixture.repository.targetPath] = &metadata.TargetFiles{
		Length: 1,
		Hashes: metadata.Hashes{"sha256": metadata.HexBytes(make([]byte, 32))},
	}
	laterTargetsJSON := signedMetadataBytes(t, laterTargets, laterSigner)

	snapshotMetadata := metadata.Snapshot(expiry)
	setMetaFile(t, snapshotMetadata.Signed.Meta, "targets.json", topTargetsJSON)
	setMetaFile(t, snapshotMetadata.Signed.Meta, "first.json", firstTargetsJSON)
	setMetaFile(t, snapshotMetadata.Signed.Meta, "later.json", laterTargetsJSON)
	snapshotJSON := signedMetadataBytes(t, snapshotMetadata, fixture.repository.snapshotSigner)

	timestampMetadata := metadata.Timestamp(expiry)
	setMetaFile(t, timestampMetadata.Signed.Meta, "snapshot.json", snapshotJSON)
	timestampJSON := signedMetadataBytes(t, timestampMetadata, fixture.repository.timestampSigner)

	roles := []sqlitetuf.VerifiedRoleMetadata{
		{
			Role: metadata.TIMESTAMP, Version: timestampMetadata.Signed.Version,
			ExpiresAt: timestampMetadata.Signed.Expires, Metadata: timestampJSON,
		},
		{
			Role: metadata.SNAPSHOT, Version: snapshotMetadata.Signed.Version,
			ExpiresAt: snapshotMetadata.Signed.Expires, Metadata: snapshotJSON,
		},
		{
			Role: metadata.TARGETS, Version: topTargets.Signed.Version,
			ExpiresAt: topTargets.Signed.Expires, Metadata: topTargetsJSON,
		},
	}
	if includeFirst {
		roles = append(roles, sqlitetuf.VerifiedRoleMetadata{
			Role: "first", Parents: []string{metadata.TARGETS},
			Version: firstTargets.Signed.Version, ExpiresAt: firstTargets.Signed.Expires,
			Metadata: firstTargetsJSON,
		})
	}
	if includeLater {
		roles = append(roles, sqlitetuf.VerifiedRoleMetadata{
			Role: "later", Parents: []string{metadata.TARGETS},
			Version: laterTargets.Signed.Version, ExpiresAt: laterTargets.Signed.Expires,
			Metadata: laterTargetsJSON,
		})
	}
	snapshot.Generation.Roles = roles
}

func TestReplayOfflineTargetMetadataHonorsSignedTerminatingDelegation(t *testing.T) {
	fixture := createPersistedDelegatedFixture(t)
	defer fixture.server.Close()
	snapshot, rootJSON, rootState := loadPersistedFixtureSnapshot(t, fixture)
	// "later" is present in the signed snapshot and contains the target, but is
	// intentionally absent from the offline generation. A terminating "first"
	// role must prevent the resolver from ever requesting that later candidate.
	replaceSnapshotWithOrderedDelegationGraph(t, &snapshot, fixture, true, true, false)

	fixture.server.Close()
	fixture.requestsMu.Lock()
	requestCountBefore := len(*fixture.requests)
	fixture.requestsMu.Unlock()

	_, err := replayOfflineTargetMetadata(
		snapshot, rootJSON, rootState, time.Now().UTC(), fixture.repository.targetPath, 8,
	)
	if err == nil || !errors.Is(err, ErrTargetPathNotFound) {
		t.Fatalf("replayOfflineTargetMetadata() error = %v, want ErrTargetPathNotFound because terminating delegation stops fallback", err)
	}

	fixture.requestsMu.Lock()
	requestCountAfter := len(*fixture.requests)
	fixture.requestsMu.Unlock()
	if requestCountAfter != requestCountBefore {
		t.Fatalf("offline terminating replay attempted network activity: requests before=%d after=%d", requestCountBefore, requestCountAfter)
	}
}

func TestReplayOfflineTargetMetadataFailsClosedForMissingSignedCandidate(t *testing.T) {
	fixture := createPersistedDelegatedFixture(t)
	defer fixture.server.Close()
	snapshot, rootJSON, rootState := loadPersistedFixtureSnapshot(t, fixture)
	// The first non-terminating candidate is authenticated by the parent and
	// listed in the signed snapshot, but its bytes are absent from the local
	// generation. A later candidate contains the target; offline replay must
	// nevertheless fail closed rather than skip the missing candidate.
	replaceSnapshotWithOrderedDelegationGraph(t, &snapshot, fixture, false, false, true)

	fixture.server.Close()
	fixture.requestsMu.Lock()
	requestCountBefore := len(*fixture.requests)
	fixture.requestsMu.Unlock()

	_, err := replayOfflineTargetMetadata(
		snapshot, rootJSON, rootState, time.Now().UTC(), fixture.repository.targetPath, 8,
	)
	if err == nil || !errors.Is(err, ErrTargetDelegationUnavailable) {
		t.Fatalf("replayOfflineTargetMetadata() error = %v, want ErrTargetDelegationUnavailable for missing signed candidate", err)
	}

	fixture.requestsMu.Lock()
	requestCountAfter := len(*fixture.requests)
	fixture.requestsMu.Unlock()
	if requestCountAfter != requestCountBefore {
		t.Fatalf("offline missing-candidate replay attempted network activity: requests before=%d after=%d", requestCountBefore, requestCountAfter)
	}
}

func replaceSnapshotWithPathHashPriorityGraph(
	t *testing.T,
	snapshot *sqlitetuf.OfflineSnapshot,
	fixture *persistedDelegatedFixture,
	hashPrefixFirst bool,
) string {
	t.Helper()

	expiry := time.Now().UTC().Add(2 * time.Hour)
	hashSigner := newTestSigningKey(t)
	globSigner := newTestSigningKey(t)
	wrongPrefixSigner := newTestSigningKey(t)

	hashPublicKey, err := metadata.KeyFromPublicKey(hashSigner.private.Public())
	if err != nil {
		t.Fatalf("convert hash-prefix key: %v", err)
	}
	globPublicKey, err := metadata.KeyFromPublicKey(globSigner.private.Public())
	if err != nil {
		t.Fatalf("convert glob key: %v", err)
	}
	wrongPrefixPublicKey, err := metadata.KeyFromPublicKey(wrongPrefixSigner.private.Public())
	if err != nil {
		t.Fatalf("convert wrong-prefix key: %v", err)
	}
	hashKeyID, err := hashPublicKey.ID()
	if err != nil {
		t.Fatalf("calculate hash-prefix key ID: %v", err)
	}
	globKeyID, err := globPublicKey.ID()
	if err != nil {
		t.Fatalf("calculate glob key ID: %v", err)
	}
	wrongPrefixKeyID, err := wrongPrefixPublicKey.ID()
	if err != nil {
		t.Fatalf("calculate wrong-prefix key ID: %v", err)
	}

	targetDigest := sha256.Sum256([]byte(fixture.repository.targetPath))
	targetHashPrefix := hex.EncodeToString(targetDigest[:])[:16]
	wrongHashPrefix := strings.Repeat("0", len(targetHashPrefix))
	if wrongHashPrefix == targetHashPrefix {
		wrongHashPrefix = strings.Repeat("f", len(targetHashPrefix))
	}

	topTargets := metadata.Targets(expiry)
	topTargets.Signed.Delegations = &metadata.Delegations{
		Keys: map[string]*metadata.Key{
			hashKeyID:        hashPublicKey,
			globKeyID:        globPublicKey,
			wrongPrefixKeyID: wrongPrefixPublicKey,
		},
		Roles: []metadata.DelegatedRole{
			{
				Name: "wrong-prefix", KeyIDs: []string{wrongPrefixKeyID}, Threshold: 1,
				Terminating: true, PathHashPrefixes: []string{wrongHashPrefix},
			},
		},
	}
	hashRole := metadata.DelegatedRole{
		Name: "hash-prefix", KeyIDs: []string{hashKeyID}, Threshold: 1,
		PathHashPrefixes: []string{targetHashPrefix},
	}
	globRole := metadata.DelegatedRole{
		Name: "glob-path", KeyIDs: []string{globKeyID}, Threshold: 1,
		Paths: []string{"osquery/*/*/*"},
	}
	if hashPrefixFirst {
		topTargets.Signed.Delegations.Roles = append(topTargets.Signed.Delegations.Roles, hashRole, globRole)
	} else {
		topTargets.Signed.Delegations.Roles = append(topTargets.Signed.Delegations.Roles, globRole, hashRole)
	}
	topTargetsJSON := signedMetadataBytes(t, topTargets, fixture.repository.topTargetsSigner)

	customBytes, err := json.Marshal(fixture.repository.descriptor)
	if err != nil {
		t.Fatalf("marshal artifact descriptor for delegated targets: %v", err)
	}
	custom := json.RawMessage(customBytes)
	targetFiles := &metadata.TargetFiles{
		Length: fixture.repository.descriptor.SizeBytes,
		Hashes: metadata.Hashes{"sha256": metadata.HexBytes(targetDigest[:])},
		Custom: &custom,
	}
	hashTargets := metadata.Targets(expiry)
	hashTargets.Signed.Targets[fixture.repository.targetPath] = targetFiles
	hashTargetsJSON := signedMetadataBytes(t, hashTargets, hashSigner)

	globTargets := metadata.Targets(expiry)
	globTargets.Signed.Targets[fixture.repository.targetPath] = targetFiles
	globTargetsJSON := signedMetadataBytes(t, globTargets, globSigner)

	snapshotMetadata := metadata.Snapshot(expiry)
	setMetaFile(t, snapshotMetadata.Signed.Meta, "targets.json", topTargetsJSON)
	setMetaFile(t, snapshotMetadata.Signed.Meta, "hash-prefix.json", hashTargetsJSON)
	setMetaFile(t, snapshotMetadata.Signed.Meta, "glob-path.json", globTargetsJSON)
	snapshotJSON := signedMetadataBytes(t, snapshotMetadata, fixture.repository.snapshotSigner)

	timestampMetadata := metadata.Timestamp(expiry)
	setMetaFile(t, timestampMetadata.Signed.Meta, "snapshot.json", snapshotJSON)
	timestampJSON := signedMetadataBytes(t, timestampMetadata, fixture.repository.timestampSigner)

	snapshot.Generation.Roles = []sqlitetuf.VerifiedRoleMetadata{
		{
			Role: metadata.TIMESTAMP, Version: timestampMetadata.Signed.Version,
			ExpiresAt: timestampMetadata.Signed.Expires, Metadata: timestampJSON,
		},
		{
			Role: metadata.SNAPSHOT, Version: snapshotMetadata.Signed.Version,
			ExpiresAt: snapshotMetadata.Signed.Expires, Metadata: snapshotJSON,
		},
		{
			Role: metadata.TARGETS, Version: topTargets.Signed.Version,
			ExpiresAt: topTargets.Signed.Expires, Metadata: topTargetsJSON,
		},
		{
			Role: "hash-prefix", Parents: []string{metadata.TARGETS},
			Version: hashTargets.Signed.Version, ExpiresAt: hashTargets.Signed.Expires,
			Metadata: hashTargetsJSON,
		},
		{
			Role: "glob-path", Parents: []string{metadata.TARGETS},
			Version: globTargets.Signed.Version, ExpiresAt: globTargets.Signed.Expires,
			Metadata: globTargetsJSON,
		},
	}

	// Keep the offline generation and the independent online test server on
	// exactly the same signed metadata bytes.
	fixture.repository.metadata = map[string][]byte{
		"timestamp.json":   timestampJSON,
		"snapshot.json":    snapshotJSON,
		"targets.json":     topTargetsJSON,
		"hash-prefix.json": hashTargetsJSON,
		"glob-path.json":   globTargetsJSON,
	}
	if hashPrefixFirst {
		return "hash-prefix"
	}
	return "glob-path"
}

func TestReplayOfflineTargetMetadataMatchesGoTUFPathHashPrefixesAndSignedOrder(t *testing.T) {
	for _, test := range []struct {
		name            string
		hashPrefixFirst bool
	}{
		{name: "path hash prefix precedes matching glob", hashPrefixFirst: true},
		{name: "matching glob precedes path hash prefix", hashPrefixFirst: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := createPersistedDelegatedFixture(t)
			snapshot, rootJSON, rootState := loadPersistedFixtureSnapshot(t, fixture)
			expectedRole := replaceSnapshotWithPathHashPriorityGraph(t, &snapshot, &fixture, test.hashPrefixFirst)

			onlineServer, onlineRequests, onlineRequestsMu := startDelegatedMetadataServer(t, fixture.repository)
			onlineClient := newFixtureTUFClient(t, fixture.repository, onlineServer.URL+"/metadata", 8)
			defer func() {
				if err := onlineClient.Close(); err != nil {
					t.Errorf("close online reference TUF client: %v", err)
				}
			}()

			officialTarget, err := onlineClient.updater.GetTargetInfo(fixture.repository.targetPath)
			if err != nil {
				t.Fatalf("official go-tuf GetTargetInfo(): %v", err)
			}
			officialTrusted := onlineClient.updater.GetTrustedMetadataSet()
			if officialTrusted.Targets[expectedRole] == nil {
				t.Fatalf("official updater did not select signed first matching role %q; trusted roles: %v",
					expectedRole, delegatedTrustedRoleNames(officialTrusted.Targets))
			}
			if officialTrusted.Targets["wrong-prefix"] != nil {
				t.Fatal("official updater selected a delegation whose path hash prefix does not match")
			}

			onlineServer.Close()
			fixture.server.Close()
			onlineRequestsMu.Lock()
			requestCountBefore := len(*onlineRequests)
			onlineRequestsMu.Unlock()

			result, err := replayOfflineTargetMetadata(
				snapshot,
				rootJSON,
				rootState,
				time.Now().UTC(),
				fixture.repository.targetPath,
				8,
			)
			if err != nil {
				t.Fatalf("offline signed replay: %v", err)
			}
			if result.resolution.role != expectedRole {
				t.Fatalf("offline role = %q, want first signed matching role %q", result.resolution.role, expectedRole)
			}
			if !reflect.DeepEqual(result.resolution.target, officialTarget) {
				t.Fatalf("offline target differs from official updater: got %#v, want %#v",
					result.resolution.target, officialTarget)
			}
			if result.trusted.Targets["wrong-prefix"] != nil {
				t.Fatal("offline replay authenticated a role with a non-matching path hash prefix")
			}

			onlineRequestsMu.Lock()
			requestCountAfter := len(*onlineRequests)
			onlineRequestsMu.Unlock()
			if requestCountAfter != requestCountBefore {
				t.Fatalf("offline replay performed network activity: requests before=%d after=%d",
					requestCountBefore, requestCountAfter)
			}
		})
	}
}

func delegatedTrustedRoleNames(roles map[string]*metadata.Metadata[metadata.TargetsType]) []string {
	names := make([]string, 0, len(roles))
	for name := range roles {
		names = append(names, name)
	}
	return names
}

func replaceSnapshotWithNestedDelegationGraph(
	t *testing.T,
	snapshot *sqlitetuf.OfflineSnapshot,
	fixture *persistedDelegatedFixture,
) {
	t.Helper()

	expiry := time.Now().UTC().Add(2 * time.Hour)
	teamSigner := newTestSigningKey(t)
	leafSigner := newTestSigningKey(t)

	teamPublicKey, err := metadata.KeyFromPublicKey(teamSigner.private.Public())
	if err != nil {
		t.Fatalf("convert team delegation key: %v", err)
	}
	leafPublicKey, err := metadata.KeyFromPublicKey(leafSigner.private.Public())
	if err != nil {
		t.Fatalf("convert leaf delegation key: %v", err)
	}
	teamKeyID, err := teamPublicKey.ID()
	if err != nil {
		t.Fatalf("calculate team delegation key ID: %v", err)
	}
	leafKeyID, err := leafPublicKey.ID()
	if err != nil {
		t.Fatalf("calculate leaf delegation key ID: %v", err)
	}

	const matchingPath = "osquery/*/*/*"
	topTargets := metadata.Targets(expiry)
	topTargets.Signed.Delegations = &metadata.Delegations{
		Keys: map[string]*metadata.Key{
			teamKeyID: teamPublicKey,
		},
		Roles: []metadata.DelegatedRole{{
			Name: "team", KeyIDs: []string{teamKeyID}, Threshold: 1,
			Paths: []string{matchingPath},
		}},
	}
	topTargetsJSON := signedMetadataBytes(t, topTargets, fixture.repository.topTargetsSigner)

	teamTargets := metadata.Targets(expiry)
	teamTargets.Signed.Delegations = &metadata.Delegations{
		Keys: map[string]*metadata.Key{
			leafKeyID: leafPublicKey,
		},
		Roles: []metadata.DelegatedRole{{
			Name: "osquery", KeyIDs: []string{leafKeyID}, Threshold: 1,
			Paths: []string{matchingPath},
		}},
	}
	teamTargetsJSON := signedMetadataBytes(t, teamTargets, teamSigner)

	digest, err := hex.DecodeString(fixture.repository.descriptor.SHA256)
	if err != nil {
		t.Fatalf("decode fixture descriptor SHA-256: %v", err)
	}
	customBytes, err := json.Marshal(fixture.repository.descriptor)
	if err != nil {
		t.Fatalf("marshal nested target descriptor: %v", err)
	}
	custom := json.RawMessage(customBytes)
	leafTargets := metadata.Targets(expiry)
	leafTargets.Signed.Targets[fixture.repository.targetPath] = &metadata.TargetFiles{
		Length: fixture.repository.descriptor.SizeBytes,
		Hashes: metadata.Hashes{"sha256": metadata.HexBytes(digest)},
		Custom: &custom,
	}
	leafTargetsJSON := signedMetadataBytes(t, leafTargets, leafSigner)

	snapshotMetadata := metadata.Snapshot(expiry)
	setMetaFile(t, snapshotMetadata.Signed.Meta, "targets.json", topTargetsJSON)
	setMetaFile(t, snapshotMetadata.Signed.Meta, "team.json", teamTargetsJSON)
	setMetaFile(t, snapshotMetadata.Signed.Meta, "osquery.json", leafTargetsJSON)
	snapshotJSON := signedMetadataBytes(t, snapshotMetadata, fixture.repository.snapshotSigner)

	timestampMetadata := metadata.Timestamp(expiry)
	setMetaFile(t, timestampMetadata.Signed.Meta, "snapshot.json", snapshotJSON)
	timestampJSON := signedMetadataBytes(t, timestampMetadata, fixture.repository.timestampSigner)

	snapshot.Generation.Roles = []sqlitetuf.VerifiedRoleMetadata{
		{
			Role: metadata.TIMESTAMP, Version: timestampMetadata.Signed.Version,
			ExpiresAt: timestampMetadata.Signed.Expires, Metadata: timestampJSON,
		},
		{
			Role: metadata.SNAPSHOT, Version: snapshotMetadata.Signed.Version,
			ExpiresAt: snapshotMetadata.Signed.Expires, Metadata: snapshotJSON,
		},
		{
			Role: metadata.TARGETS, Version: topTargets.Signed.Version,
			ExpiresAt: topTargets.Signed.Expires, Metadata: topTargetsJSON,
		},
		{
			Role: "team", Parents: []string{metadata.TARGETS},
			Version: teamTargets.Signed.Version, ExpiresAt: teamTargets.Signed.Expires,
			Metadata: teamTargetsJSON,
		},
		{
			Role: "osquery", Parents: []string{"team"},
			Version: leafTargets.Signed.Version, ExpiresAt: leafTargets.Signed.Expires,
			Metadata: leafTargetsJSON,
		},
	}

	fixture.repository.metadata = map[string][]byte{
		"timestamp.json": timestampJSON,
		"snapshot.json":  snapshotJSON,
		"targets.json":   topTargetsJSON,
		"team.json":      teamTargetsJSON,
		"osquery.json":   leafTargetsJSON,
	}
}

func TestReplayOfflineTargetMetadataMatchesGoTUFWithNestedDelegations(t *testing.T) {
	fixture := createPersistedDelegatedFixture(t)
	snapshot, rootJSON, rootState := loadPersistedFixtureSnapshot(t, fixture)
	replaceSnapshotWithNestedDelegationGraph(t, &snapshot, &fixture)

	onlineServer, onlineRequests, onlineRequestsMu := startDelegatedMetadataServer(t, fixture.repository)
	onlineClient := newFixtureTUFClient(t, fixture.repository, onlineServer.URL+"/metadata", 8)
	defer func() {
		if err := onlineClient.Close(); err != nil {
			t.Errorf("close nested online TUF client: %v", err)
		}
	}()

	officialTarget, err := onlineClient.updater.GetTargetInfo(fixture.repository.targetPath)
	if err != nil {
		t.Fatalf("official go-tuf GetTargetInfo() for nested delegation: %v", err)
	}
	officialTrusted := onlineClient.updater.GetTrustedMetadataSet()
	if officialTrusted.Targets["team"] == nil || officialTrusted.Targets["osquery"] == nil {
		t.Fatalf("official updater did not retain the complete nested delegation chain: roles=%v",
			delegatedTrustedRoleNames(officialTrusted.Targets))
	}

	onlineServer.Close()
	fixture.server.Close()
	onlineRequestsMu.Lock()
	requestCountBefore := len(*onlineRequests)
	onlineRequestsMu.Unlock()

	result, err := replayOfflineTargetMetadata(
		snapshot,
		rootJSON,
		rootState,
		time.Now().UTC(),
		fixture.repository.targetPath,
		2,
	)
	if err != nil {
		t.Fatalf("offline replay with exact nested delegation budget: %v", err)
	}
	if result.resolution.role != "osquery" {
		t.Fatalf("offline resolved role = %q, want leaf role osquery", result.resolution.role)
	}
	if !reflect.DeepEqual(result.resolution.target, officialTarget) {
		t.Fatalf("offline nested target differs from official updater: got %#v, want %#v",
			result.resolution.target, officialTarget)
	}
	wantVisited := []string{metadata.TARGETS, "team", "osquery"}
	gotVisited := make([]string, 0, len(result.resolution.visited))
	for _, visit := range result.resolution.visited {
		gotVisited = append(gotVisited, visit.role)
	}
	if !reflect.DeepEqual(gotVisited, wantVisited) {
		t.Fatalf("offline nested delegation walk = %#v, want %#v", gotVisited, wantVisited)
	}

	onlineRequestsMu.Lock()
	requestCountAfter := len(*onlineRequests)
	onlineRequestsMu.Unlock()
	if requestCountAfter != requestCountBefore {
		t.Fatalf("offline nested replay performed network activity: requests before=%d after=%d",
			requestCountBefore, requestCountAfter)
	}
}

func TestReplayOfflineTargetMetadataFailsWhenNestedDelegationBudgetIsTooSmall(t *testing.T) {
	fixture := createPersistedDelegatedFixture(t)
	snapshot, rootJSON, rootState := loadPersistedFixtureSnapshot(t, fixture)
	replaceSnapshotWithNestedDelegationGraph(t, &snapshot, &fixture)

	fixture.server.Close()
	fixture.requestsMu.Lock()
	requestCountBefore := len(*fixture.requests)
	fixture.requestsMu.Unlock()

	_, err := replayOfflineTargetMetadata(
		snapshot,
		rootJSON,
		rootState,
		time.Now().UTC(),
		fixture.repository.targetPath,
		1,
	)
	if !errors.Is(err, ErrTargetDelegationLimitExceeded) {
		t.Fatalf("offline nested replay error = %v, want ErrTargetDelegationLimitExceeded", err)
	}

	fixture.requestsMu.Lock()
	requestCountAfter := len(*fixture.requests)
	fixture.requestsMu.Unlock()
	if requestCountAfter != requestCountBefore {
		t.Fatalf("offline depth-limit check performed network activity: requests before=%d after=%d",
			requestCountBefore, requestCountAfter)
	}
}

func TestReplayOfflineTargetMetadataMatchesGoTUFWithoutNetwork(t *testing.T) {
	fixture := createPersistedDelegatedFixture(t)
	snapshot, rootJSON, rootState := loadPersistedFixtureSnapshot(t, fixture)

	officialTarget, err := fixture.client.updater.GetTargetInfo(fixture.repository.targetPath)
	if err != nil {
		t.Fatalf("official updater GetTargetInfo(): %v", err)
	}

	// The database relation table is not authority. Even a forged relationship
	// must not change the signed path that is independently reconstructed.
	foundDelegatedRole := false
	for index := range snapshot.Generation.Roles {
		if snapshot.Generation.Roles[index].Role == "osquery" {
			snapshot.Generation.Roles[index].Parents = []string{"attacker-controlled-parent"}
			foundDelegatedRole = true
		}
	}
	if !foundDelegatedRole {
		t.Fatal("persisted fixture did not include osquery delegated metadata")
	}

	// Close the only metadata server before replay. A successful result proves
	// this path does not fall back to HTTP or touch the network.
	fixture.server.Close()
	fixture.requestsMu.Lock()
	requestCountBefore := len(*fixture.requests)
	fixture.requestsMu.Unlock()

	result, err := replayOfflineTargetMetadata(
		snapshot,
		rootJSON,
		rootState,
		time.Now().UTC(),
		fixture.repository.targetPath,
		4,
	)
	if err != nil {
		t.Fatalf("replayOfflineTargetMetadata(): %v", err)
	}
	if result.resolution.role != "osquery" ||
		result.resolution.target == nil ||
		result.resolution.target.Path != fixture.repository.targetPath {
		t.Fatalf("unexpected offline target resolution: %#v", result.resolution)
	}
	if !reflect.DeepEqual(result.resolution.target, officialTarget) {
		t.Fatalf("offline target differs from official updater: got %#v, want %#v",
			result.resolution.target, officialTarget)
	}
	if _, err := verifySignedArtifactTarget(
		fixture.repository.targetPath,
		result.resolution.target,
		fixture.repository.descriptor,
	); err != nil {
		t.Fatalf("verify artifact v1 binding from offline target metadata: %v", err)
	}

	fixture.requestsMu.Lock()
	requestCountAfter := len(*fixture.requests)
	fixture.requestsMu.Unlock()
	if requestCountAfter != requestCountBefore {
		t.Fatalf("offline replay attempted network activity: requests before=%d after=%d", requestCountBefore, requestCountAfter)
	}
}

func TestReplayOfflineTargetMetadataReplaysRootRotationFromIndependentBootstrap(t *testing.T) {
	fixture := createPersistedDelegatedFixtureWithRootRotation(t)
	snapshot, bootstrapRootJSON, bootstrapState := loadPersistedFixtureSnapshot(t, fixture)

	if bootstrapState.Version != 1 {
		t.Fatalf("independent bootstrap version = %d, want 1", bootstrapState.Version)
	}
	if snapshot.Repository.AnchorVersion != 1 {
		t.Fatalf("persisted anchor version = %d, want original bootstrap v1", snapshot.Repository.AnchorVersion)
	}
	if snapshot.LatestRoot.Version != 2 || snapshot.Generation.Root.Version != 2 {
		t.Fatalf("snapshot latest/generation root = %#v/%#v, want v2",
			snapshot.LatestRoot, snapshot.Generation.Root)
	}
	if len(snapshot.RootChain) != 1 || snapshot.RootChain[0].Version != 2 {
		t.Fatalf("persisted root chain = %#v, want one consecutive v2 rotation", snapshot.RootChain)
	}

	officialTarget, err := fixture.client.updater.GetTargetInfo(fixture.repository.targetPath)
	if err != nil {
		t.Fatalf("official updater GetTargetInfo(): %v", err)
	}

	fixture.server.Close()
	fixture.requestsMu.Lock()
	requestCountBefore := len(*fixture.requests)
	fixture.requestsMu.Unlock()

	result, err := replayOfflineTargetMetadata(
		snapshot,
		bootstrapRootJSON,
		bootstrapState,
		time.Now().UTC(),
		fixture.repository.targetPath,
		4,
	)
	if err != nil {
		t.Fatalf("offline replay after root rotation: %v", err)
	}
	if result.trusted.Root == nil || result.trusted.Root.Signed.Version != 2 {
		t.Fatalf("offline replay trusted root = %#v, want rotated root v2", result.trusted.Root)
	}
	if result.resolution.role != "osquery" || !reflect.DeepEqual(result.resolution.target, officialTarget) {
		t.Fatalf("offline delegated target differs from updater: role=%q target=%#v official=%#v",
			result.resolution.role, result.resolution.target, officialTarget)
	}

	fixture.requestsMu.Lock()
	requestCountAfter := len(*fixture.requests)
	fixture.requestsMu.Unlock()
	if requestCountAfter != requestCountBefore {
		t.Fatalf("offline root-chain replay performed network activity: requests before=%d after=%d",
			requestCountBefore, requestCountAfter)
	}
}

func TestReplayOfflineTargetMetadataFailsClosedForMissingDelegatedRole(t *testing.T) {
	fixture := createPersistedDelegatedFixture(t)
	defer fixture.server.Close()
	snapshot, rootJSON, rootState := loadPersistedFixtureSnapshot(t, fixture)

	roles := make([]sqlitetuf.VerifiedRoleMetadata, 0, len(snapshot.Generation.Roles)-1)
	for _, role := range snapshot.Generation.Roles {
		if role.Role != "osquery" {
			roles = append(roles, role)
		}
	}
	snapshot.Generation.Roles = roles

	_, err := replayOfflineTargetMetadata(
		snapshot, rootJSON, rootState, time.Now().UTC(), fixture.repository.targetPath, 4,
	)
	if err == nil || !errors.Is(err, ErrTargetDelegationUnavailable) {
		t.Fatalf("replayOfflineTargetMetadata() error = %v, want missing delegated role rejection", err)
	}
}

func TestReplayOfflineTargetMetadataRejectsDelegatedSignatureFromUnauthorizedKey(t *testing.T) {
	fixture := createPersistedDelegatedFixture(t)
	defer fixture.server.Close()
	snapshot, rootJSON, rootState := loadPersistedFixtureSnapshot(t, fixture)

	var delegatedRole *sqlitetuf.VerifiedRoleMetadata
	var snapshotRole *sqlitetuf.VerifiedRoleMetadata
	var timestampRole *sqlitetuf.VerifiedRoleMetadata
	for index := range snapshot.Generation.Roles {
		switch snapshot.Generation.Roles[index].Role {
		case "osquery":
			delegatedRole = &snapshot.Generation.Roles[index]
		case metadata.SNAPSHOT:
			snapshotRole = &snapshot.Generation.Roles[index]
		case metadata.TIMESTAMP:
			timestampRole = &snapshot.Generation.Roles[index]
		}
	}
	if delegatedRole == nil || snapshotRole == nil || timestampRole == nil {
		t.Fatal("fixture is missing delegated, snapshot or timestamp metadata")
	}

	originalDelegated, err := metadata.Targets().FromBytes(delegatedRole.Metadata)
	if err != nil {
		t.Fatalf("parse original delegated metadata: %v", err)
	}
	originalTarget := originalDelegated.Signed.Targets[fixture.repository.targetPath]
	if originalTarget == nil {
		t.Fatal("original delegated metadata does not contain the fixture target")
	}
	unauthorizedSigner := newTestSigningKey(t)
	unauthorizedRole := metadata.Targets(originalDelegated.Signed.Expires)
	unauthorizedRole.Signed.Targets[fixture.repository.targetPath] = originalTarget
	unauthorizedBytes := signedMetadataBytes(t, unauthorizedRole, unauthorizedSigner)

	// Re-sign snapshot and timestamp with their legitimately authorized keys,
	// updating length/hash links so that only the delegated-role signature
	// should fail when the exact parent authorization is checked by go-tuf.
	snapshotMetadata, err := metadata.Snapshot().FromBytes(snapshotRole.Metadata)
	if err != nil {
		t.Fatalf("parse snapshot metadata: %v", err)
	}
	setMetaFile(t, snapshotMetadata.Signed.Meta, "osquery.json", unauthorizedBytes)
	updatedSnapshotBytes := signedMetadataBytes(t, snapshotMetadata, fixture.repository.snapshotSigner)

	timestampMetadata, err := metadata.Timestamp().FromBytes(timestampRole.Metadata)
	if err != nil {
		t.Fatalf("parse timestamp metadata: %v", err)
	}
	setMetaFile(t, timestampMetadata.Signed.Meta, "snapshot.json", updatedSnapshotBytes)
	updatedTimestampBytes := signedMetadataBytes(t, timestampMetadata, fixture.repository.timestampSigner)

	delegatedRole.Metadata = unauthorizedBytes
	snapshotRole.Metadata = updatedSnapshotBytes
	timestampRole.Metadata = updatedTimestampBytes

	_, err = replayOfflineTargetMetadata(
		snapshot,
		rootJSON,
		rootState,
		time.Now().UTC(),
		fixture.repository.targetPath,
		4,
	)
	if err == nil {
		t.Fatal("offline replay accepted delegated metadata signed by a key not authorized by its parent")
	}
	if !errors.Is(err, ErrOfflineGenerationReplay) {
		t.Fatalf("replay error = %v, want ErrOfflineGenerationReplay", err)
	}
}

func TestReplayOfflineTargetMetadataRejectsTamperedDelegatedBytes(t *testing.T) {
	fixture := createPersistedDelegatedFixture(t)
	defer fixture.server.Close()
	snapshot, rootJSON, rootState := loadPersistedFixtureSnapshot(t, fixture)

	for index := range snapshot.Generation.Roles {
		if snapshot.Generation.Roles[index].Role == "osquery" {
			raw := append([]byte(nil), snapshot.Generation.Roles[index].Metadata...)
			raw[0] = '!'
			snapshot.Generation.Roles[index].Metadata = raw
		}
	}
	_, err := replayOfflineTargetMetadata(
		snapshot, rootJSON, rootState, time.Now().UTC(), fixture.repository.targetPath, 4,
	)
	if err == nil {
		t.Fatal("replayOfflineTargetMetadata() accepted altered delegated metadata bytes")
	}
}

func TestReplayOfflineTargetMetadataRejectsTimestampAtExactExpiryBoundary(t *testing.T) {
	fixture := createPersistedDelegatedFixtureWithLongerRootExpiry(t)
	defer fixture.server.Close()
	snapshot, rootJSON, rootState := loadPersistedFixtureSnapshot(t, fixture)

	var timestampExpiry time.Time
	for _, role := range snapshot.Generation.Roles {
		if role.Role == metadata.TIMESTAMP {
			timestampExpiry = role.ExpiresAt
			break
		}
	}
	if timestampExpiry.IsZero() {
		t.Fatal("persisted generation is missing timestamp expiry")
	}
	root, err := metadata.Root().FromBytes(rootJSON)
	if err != nil {
		t.Fatalf("parse bootstrap root: %v", err)
	}
	if !root.Signed.Expires.After(timestampExpiry) {
		t.Fatalf("fixture root expiry %s must be later than timestamp expiry %s", root.Signed.Expires, timestampExpiry)
	}

	_, err = replayOfflineTargetMetadata(
		snapshot,
		rootJSON,
		rootState,
		timestampExpiry,
		fixture.repository.targetPath,
		4,
	)
	if err == nil || !errors.Is(err, ErrOfflineGenerationReplay) {
		t.Fatalf("replayOfflineTargetMetadata() at timestamp expiry boundary = %v, want ErrOfflineGenerationReplay", err)
	}
}

func TestReplayOfflineTargetMetadataUsesExplicitExpiryReferenceTime(t *testing.T) {
	fixture := createPersistedDelegatedFixture(t)
	defer fixture.server.Close()
	snapshot, rootJSON, rootState := loadPersistedFixtureSnapshot(t, fixture)

	future := time.Now().UTC().Add(48 * time.Hour)
	_, err := replayOfflineTargetMetadata(
		snapshot, rootJSON, rootState, future, fixture.repository.targetPath, 4,
	)
	if err == nil {
		t.Fatal("replayOfflineTargetMetadata() accepted metadata expired at explicit reference time")
	}
	if !errors.Is(err, ErrOfflineGenerationReplay) {
		t.Fatalf("replay error = %v, want ErrOfflineGenerationReplay", err)
	}
}

func TestReplayOfflineTargetMetadataRejectsDatabasePinAsBootstrap(t *testing.T) {
	fixture := createPersistedDelegatedFixture(t)
	defer fixture.server.Close()
	snapshot, rootJSON, rootState := loadPersistedFixtureSnapshot(t, fixture)

	snapshot.Repository.AnchorSHA256 = strings.Repeat("0", 64)
	_, err := replayOfflineTargetMetadata(
		snapshot, rootJSON, rootState, time.Now().UTC(), fixture.repository.targetPath, 4,
	)
	if err == nil {
		t.Fatal("replayOfflineTargetMetadata() trusted a SQLite pin that differs from the independent bootstrap")
	}
}

func TestReplayOfflineTargetMetadataRejectsDuplicateRoleName(t *testing.T) {
	fixture := createPersistedDelegatedFixture(t)
	defer fixture.server.Close()
	snapshot, rootJSON, rootState := loadPersistedFixtureSnapshot(t, fixture)

	// A signed targets role could name a reserved top-level role only if the
	// repository's signed delegation graph says so. The offline callback rejects
	// this namespace collision before it can overwrite trusted top-level state.
	for index := range snapshot.Generation.Roles {
		if snapshot.Generation.Roles[index].Role == "osquery" {
			snapshot.Generation.Roles[index].Role = "timestamp"
		}
	}
	_, err := replayOfflineTargetMetadata(
		snapshot, rootJSON, rootState, time.Now().UTC(), fixture.repository.targetPath, 4,
	)
	if err == nil {
		t.Fatal("replayOfflineTargetMetadata() accepted a reserved role collision")
	}
}
