package sqlitetuf

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestLoadOfflineSnapshotReturnsPinnedRootChainAndActiveGeneration(t *testing.T) {
	ctx := context.Background()
	store, _, anchor := openGenerationTestStore(t)
	config := testRepositoryConfig([]byte("independently-pinned-root-v1"))

	rootV2 := []byte("verified-root-v2")
	latest, err := store.CommitVerifiedRoots(ctx, config.ID, anchor, []VerifiedRoot{
		{Version: 2, PreviousSHA256: anchor.SHA256, Metadata: rootV2},
	})
	if err != nil {
		t.Fatalf("CommitVerifiedRoots() error = %v", err)
	}

	committed, err := store.CommitGeneration(ctx, config.ID, 0, latest, generationTestRoles(4, 7, 9))
	if err != nil {
		t.Fatalf("CommitGeneration() error = %v", err)
	}

	snapshot, err := store.LoadOfflineSnapshot(ctx, config.ID)
	if err != nil {
		t.Fatalf("LoadOfflineSnapshot() error = %v", err)
	}
	if snapshot.Repository != config {
		t.Fatalf("repository config = %#v, want %#v", snapshot.Repository, config)
	}
	if snapshot.LatestRoot != latest {
		t.Fatalf("latest root = %#v, want %#v", snapshot.LatestRoot, latest)
	}
	if len(snapshot.RootChain) != 1 ||
		snapshot.RootChain[0].Version != 2 ||
		snapshot.RootChain[0].PreviousSHA256 != anchor.SHA256 ||
		snapshot.RootChain[0].SHA256 != latest.SHA256 ||
		string(snapshot.RootChain[0].Metadata) != string(rootV2) {
		t.Fatalf("root chain = %#v", snapshot.RootChain)
	}
	accepted := trustedTimeTestAccepted(t, time.Date(2026, time.November, 28, 20, 0, 0, 0, time.UTC))
	expectedTime, err := store.CommitLastAcceptedTrustedTime(ctx, config.ID, 0, accepted)
	if err != nil {
		t.Fatalf("CommitLastAcceptedTrustedTime() error = %v", err)
	}

	snapshot, err = store.LoadOfflineSnapshot(ctx, config.ID)
	if err != nil {
		t.Fatalf("LoadOfflineSnapshot() after trusted-time commit error = %v", err)
	}
	if snapshot.LastAcceptedTrustedTime == nil ||
		snapshot.LastAcceptedTrustedTime.Revision != expectedTime.Revision ||
		!snapshot.LastAcceptedTrustedTime.Accepted.Interval.Latest.Equal(expectedTime.Accepted.Interval.Latest) {
		t.Fatalf("trusted-time state in offline snapshot = %#v, want %#v", snapshot.LastAcceptedTrustedTime, expectedTime)
	}
	if snapshot.Generation.ID != committed.ID ||
		snapshot.Generation.Root != latest ||
		snapshot.Generation.ManifestSHA256 != committed.ManifestSHA256 ||
		len(snapshot.Generation.Roles) != 3 {
		t.Fatalf("active generation = %#v, want %#v", snapshot.Generation, committed)
	}
}

func TestLoadOfflineSnapshotFailsClosedWithoutActiveGeneration(t *testing.T) {
	ctx := context.Background()
	store, _, anchor := openGenerationTestStore(t)
	config := testRepositoryConfig([]byte("independently-pinned-root-v1"))

	rootV2 := []byte("verified-root-v2")
	_, err := store.CommitVerifiedRoots(ctx, config.ID, anchor, []VerifiedRoot{
		{Version: 2, PreviousSHA256: anchor.SHA256, Metadata: rootV2},
	})
	if err != nil {
		t.Fatalf("CommitVerifiedRoots() error = %v", err)
	}

	if _, err := store.LoadOfflineSnapshot(ctx, config.ID); !errors.Is(err, ErrGenerationNotFound) {
		t.Fatalf("LoadOfflineSnapshot() error = %v, want ErrGenerationNotFound", err)
	}
}

func TestLoadOfflineSnapshotRejectsGenerationFromPreviousRoot(t *testing.T) {
	ctx := context.Background()
	store, _, anchor := openGenerationTestStore(t)
	config := testRepositoryConfig([]byte("independently-pinned-root-v1"))

	if _, err := store.CommitGeneration(ctx, config.ID, 0, anchor, generationTestRoles(2, 3, 4)); err != nil {
		t.Fatalf("CommitGeneration() error = %v", err)
	}
	rootV2 := []byte("verified-root-v2")
	if _, err := store.CommitVerifiedRoots(ctx, config.ID, anchor, []VerifiedRoot{
		{Version: 2, PreviousSHA256: anchor.SHA256, Metadata: rootV2},
	}); err != nil {
		t.Fatalf("CommitVerifiedRoots() error = %v", err)
	}

	if _, err := store.LoadOfflineSnapshot(ctx, config.ID); !errors.Is(err, ErrGenerationRootMismatch) {
		t.Fatalf("LoadOfflineSnapshot() error = %v, want ErrGenerationRootMismatch", err)
	}
}

func TestLoadOfflineSnapshotRejectsCorruptRootChain(t *testing.T) {
	ctx := context.Background()
	store, _, anchor := openGenerationTestStore(t)
	config := testRepositoryConfig([]byte("independently-pinned-root-v1"))

	rootV2 := []byte("verified-root-v2")
	latest, err := store.CommitVerifiedRoots(ctx, config.ID, anchor, []VerifiedRoot{
		{Version: 2, PreviousSHA256: anchor.SHA256, Metadata: rootV2},
	})
	if err != nil {
		t.Fatalf("CommitVerifiedRoots() error = %v", err)
	}
	if _, err := store.CommitGeneration(ctx, config.ID, 0, latest, generationTestRoles(2, 3, 4)); err != nil {
		t.Fatalf("CommitGeneration() error = %v", err)
	}
	if _, err := store.db.ExecContext(ctx, "DROP TRIGGER root_chain_no_update"); err != nil {
		t.Fatalf("drop immutable trigger for corruption fixture: %v", err)
	}
	if _, err := store.db.ExecContext(ctx,
		"UPDATE root_chain SET root_json = ? WHERE repository_id = ? AND version = 2",
		[]byte("tampered-root-v2"),
		config.ID,
	); err != nil {
		t.Fatalf("tamper root fixture: %v", err)
	}
	if _, err := store.LoadOfflineSnapshot(ctx, config.ID); !errors.Is(err, ErrCorruptTrustStore) {
		t.Fatalf("LoadOfflineSnapshot() error = %v, want ErrCorruptTrustStore", err)
	}
}

func TestLoadOfflineSnapshotRejectsTamperedPersistedDelegationEdges(t *testing.T) {
	expiration := time.Date(2035, time.March, 20, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name          string
		delegated     []VerifiedRoleMetadata
		trigger       string
		mutation      string
	}{
		{
			name: "changed parent is detected by the generation manifest",
			delegated: []VerifiedRoleMetadata{
				{
					Role: "osquery", Parents: []string{"targets"}, Version: 1,
					ExpiresAt: expiration, Metadata: []byte("delegated-osquery-v1"),
				},
				{
					Role: "first", Parents: []string{"targets"}, Version: 1,
					ExpiresAt: expiration, Metadata: []byte("delegated-first-v1"),
				},
			},
			trigger:  "generation_parents_no_update",
			mutation: "UPDATE generation_role_parents SET parent_role = 'first' WHERE repository_id = ? AND generation_id = ? AND child_role = 'osquery'",
		},
		{
			name: "deleted parent is detected as an incomplete delegation graph",
			delegated: []VerifiedRoleMetadata{{
				Role: "osquery", Parents: []string{"targets"}, Version: 1,
				ExpiresAt: expiration, Metadata: []byte("delegated-osquery-v1"),
			}},
			trigger:  "generation_parents_no_delete",
			mutation: "DELETE FROM generation_role_parents WHERE repository_id = ? AND generation_id = ? AND child_role = 'osquery'",
		},
		{
			name: "cycle introduced through persisted parents is rejected",
			delegated: []VerifiedRoleMetadata{
				{
					Role: "first", Parents: []string{"targets"}, Version: 1,
					ExpiresAt: expiration, Metadata: []byte("delegated-first-v1"),
				},
				{
					Role: "second", Parents: []string{"first"}, Version: 1,
					ExpiresAt: expiration, Metadata: []byte("delegated-second-v1"),
				},
			},
			trigger:  "generation_parents_no_update",
			mutation: "UPDATE generation_role_parents SET parent_role = 'second' WHERE repository_id = ? AND generation_id = ? AND child_role = 'first'",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx := context.Background()
			store, _, anchor := openGenerationTestStore(t)
			roles := append(generationTestRoles(4, 7, 9), test.delegated...)
			generation, err := store.CommitGeneration(ctx, "soptraz-tools", 0, anchor, roles)
			if err != nil {
				t.Fatalf("CommitGeneration() fixture error = %v", err)
			}
			if _, err := store.LoadOfflineSnapshot(ctx, "soptraz-tools"); err != nil {
				t.Fatalf("LoadOfflineSnapshot() rejected valid fixture: %v", err)
			}

			if _, err := store.db.ExecContext(ctx, "DROP TRIGGER "+test.trigger); err != nil {
				t.Fatalf("drop immutability trigger for corruption fixture: %v", err)
			}
			result, err := store.db.ExecContext(ctx, test.mutation, "soptraz-tools", generation.ID)
			if err != nil {
				t.Fatalf("tamper persisted delegation edge: %v", err)
			}
			if affected, err := result.RowsAffected(); err != nil || affected != 1 {
				t.Fatalf("tampered delegation rows = %d, error = %v; want exactly one row", affected, err)
			}

			if _, err := store.LoadOfflineSnapshot(ctx, "soptraz-tools"); !errors.Is(err, ErrGenerationCorrupt) {
				t.Fatalf("LoadOfflineSnapshot() after persisted delegation tampering = %v, want ErrGenerationCorrupt", err)
			}
		})
	}
}
