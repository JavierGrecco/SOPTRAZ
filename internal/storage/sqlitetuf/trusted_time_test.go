package sqlitetuf

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/platform/trustedtime"
)

func trustedTimeFixture(offset time.Duration) trustedtime.AcceptedTime {
	base := time.Date(2032, time.January, 2, 3, 4, 5, 123456789, time.UTC).Add(offset)
	interval := trustedtime.Interval{
		Earliest: base.Add(-2 * time.Second),
		Latest:   base.Add(2 * time.Second),
	}
	return trustedtime.AcceptedTime{
		Interval: interval,
		Observations: []trustedtime.Evidence{
			{
				Interval: interval,
				Source: trustedtime.Source{
					ID:            "witness-a",
					OperatorID:    "operator-a",
					Kind:          trustedtime.SourceRoughtime,
					Assurance:     trustedtime.AssuranceAttested,
					TrustAnchorID: "anchor-a",
					KeyID:         "key-a",
				},
				EvidenceSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			},
			{
				Interval: interval,
				Source: trustedtime.Source{
					ID:            "witness-b",
					OperatorID:    "operator-b",
					Kind:          trustedtime.SourceRoughtime,
					Assurance:     trustedtime.AssuranceAttested,
					TrustAnchorID: "anchor-b",
					KeyID:         "key-b",
				},
				EvidenceSHA256: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
			},
		},
	}
}

func TestTrustedTimeStateCommitLoadAndRevision(t *testing.T) {
	ctx := context.Background()
	store, _ := openTestStore(t)
	config, _ := registerTestRepository(t, store)

	empty, err := store.LoadLastAcceptedTrustedTime(ctx, config.ID)
	if err != nil {
		t.Fatalf("LoadLastAcceptedTrustedTime() before commit: %v", err)
	}
	if empty != nil {
		t.Fatalf("initial trusted-time state = %#v, want nil", empty)
	}

	accepted := trustedTimeFixture(0)
	committed, err := store.CommitTrustedTime(ctx, config.ID, 0, accepted)
	if err != nil {
		t.Fatalf("CommitTrustedTime() = %v", err)
	}
	if committed.Revision != 1 {
		t.Fatalf("revision = %d, want 1", committed.Revision)
	}
	if err := committed.Accepted.Validate(); err != nil {
		t.Fatalf("committed accepted time is invalid: %v", err)
	}

	loaded, err := store.LoadLastAcceptedTrustedTime(ctx, config.ID)
	if err != nil {
		t.Fatalf("LoadLastAcceptedTrustedTime() = %v", err)
	}
	if loaded == nil || loaded.Revision != committed.Revision {
		t.Fatalf("loaded state = %#v, want revision %d", loaded, committed.Revision)
	}
	if !loaded.Accepted.Interval.Earliest.Equal(accepted.Interval.Earliest) ||
		!loaded.Accepted.Interval.Latest.Equal(accepted.Interval.Latest) ||
		len(loaded.Accepted.Observations) != len(accepted.Observations) {
		t.Fatalf("loaded accepted time = %#v, want %#v", loaded.Accepted, accepted)
	}

	advanced, err := store.CommitTrustedTime(ctx, config.ID, loaded.Revision, trustedTimeFixture(time.Second))
	if err != nil {
		t.Fatalf("CommitTrustedTime() advancing high-water = %v", err)
	}
	if advanced.Revision != 2 || !advanced.Accepted.Interval.Latest.After(loaded.Accepted.Interval.Latest) {
		t.Fatalf("advanced trusted-time state = %#v", advanced)
	}
}

func TestCommitTrustedTimeRejectsStaleRevisionAndRegression(t *testing.T) {
	ctx := context.Background()
	store, _ := openTestStore(t)
	config, _ := registerTestRepository(t, store)

	first, err := store.CommitTrustedTime(ctx, config.ID, 0, trustedTimeFixture(0))
	if err != nil {
		t.Fatalf("initial CommitTrustedTime() = %v", err)
	}

	if _, err := store.CommitTrustedTime(ctx, config.ID, 0, trustedTimeFixture(time.Second)); !errors.Is(err, ErrTrustedTimeConflict) {
		t.Fatalf("stale CommitTrustedTime() error = %v, want ErrTrustedTimeConflict", err)
	}
	if _, err := store.CommitTrustedTime(ctx, config.ID, first.Revision, trustedTimeFixture(-time.Second)); !errors.Is(err, ErrTrustedTimeRegression) {
		t.Fatalf("regressing CommitTrustedTime() error = %v, want ErrTrustedTimeRegression", err)
	}

	unchanged, err := store.LoadLastAcceptedTrustedTime(ctx, config.ID)
	if err != nil {
		t.Fatalf("LoadLastAcceptedTrustedTime() = %v", err)
	}
	if unchanged == nil || unchanged.Revision != first.Revision ||
		!unchanged.Accepted.Interval.Latest.Equal(first.Accepted.Interval.Latest) {
		t.Fatalf("state changed after rejected commit: got %#v, want %#v", unchanged, first)
	}
}

func TestCommitTrustedTimeRejectsInvalidAcceptedEvidenceWithoutWriting(t *testing.T) {
	ctx := context.Background()
	store, _ := openTestStore(t)
	config, _ := registerTestRepository(t, store)

	invalid := trustedTimeFixture(0)
	invalid.Interval.Latest = invalid.Interval.Latest.Add(time.Second)
	if _, err := store.CommitTrustedTime(ctx, config.ID, 0, invalid); !errors.Is(err, ErrTrustedTimeStateInvalid) {
		t.Fatalf("CommitTrustedTime() error = %v, want ErrTrustedTimeStateInvalid", err)
	}
	state, err := store.LoadLastAcceptedTrustedTime(ctx, config.ID)
	if err != nil {
		t.Fatalf("LoadLastAcceptedTrustedTime() = %v", err)
	}
	if state != nil {
		t.Fatalf("invalid accepted evidence was persisted: %#v", state)
	}
}

func TestLoadLastAcceptedTrustedTimeRejectsTamperedEvidenceDigest(t *testing.T) {
	ctx := context.Background()
	store, _ := openTestStore(t)
	config, _ := registerTestRepository(t, store)
	if _, err := store.CommitTrustedTime(ctx, config.ID, 0, trustedTimeFixture(0)); err != nil {
		t.Fatalf("CommitTrustedTime() = %v", err)
	}

	if _, err := store.db.ExecContext(ctx,
		"UPDATE trusted_time_state SET observations_json = ? WHERE repository_id = ?",
		[]byte("[]"), config.ID,
	); err != nil {
		t.Fatalf("tamper evidence fixture: %v", err)
	}
	if _, err := store.LoadLastAcceptedTrustedTime(ctx, config.ID); !errors.Is(err, ErrCorruptTrustStore) {
		t.Fatalf("LoadLastAcceptedTrustedTime() error = %v, want ErrCorruptTrustStore", err)
	}
}

func TestTrustedTimeHighWaterCannotBeDeleted(t *testing.T) {
	ctx := context.Background()
	store, _ := openTestStore(t)
	config, _ := registerTestRepository(t, store)
	if _, err := store.CommitTrustedTime(ctx, config.ID, 0, trustedTimeFixture(0)); err != nil {
		t.Fatalf("CommitTrustedTime() = %v", err)
	}
	if _, err := store.db.ExecContext(ctx, "DELETE FROM trusted_time_state WHERE repository_id = ?", config.ID); err == nil {
		t.Fatal("trusted-time high-water deletion unexpectedly succeeded")
	}
	state, err := store.LoadLastAcceptedTrustedTime(ctx, config.ID)
	if err != nil {
		t.Fatalf("LoadLastAcceptedTrustedTime() after rejected deletion: %v", err)
	}
	if state == nil || state.Revision != 1 {
		t.Fatalf("trusted-time state after rejected deletion = %#v, want revision 1", state)
	}
}

func TestLoadOfflineSnapshotIncludesLastAcceptedTrustedTime(t *testing.T) {
	ctx := context.Background()
	store, _, anchor := openGenerationTestStore(t)
	config := testRepositoryConfig([]byte("independently-pinned-root-v1"))

	accepted := trustedTimeFixture(0)
	if _, err := store.CommitTrustedTime(ctx, config.ID, 0, accepted); err != nil {
		t.Fatalf("CommitTrustedTime() = %v", err)
	}
	if _, err := store.CommitGeneration(ctx, config.ID, 0, anchor, generationTestRoles(2, 2, 2)); err != nil {
		t.Fatalf("CommitGeneration() = %v", err)
	}

	snapshot, err := store.LoadOfflineSnapshot(ctx, config.ID)
	if err != nil {
		t.Fatalf("LoadOfflineSnapshot() = %v", err)
	}
	if snapshot.LastAcceptedTrustedTime == nil || snapshot.LastAcceptedTrustedTime.Revision != 1 {
		t.Fatalf("snapshot trusted-time state = %#v, want revision 1", snapshot.LastAcceptedTrustedTime)
	}
	if !snapshot.LastAcceptedTrustedTime.Accepted.Interval.Latest.Equal(accepted.Interval.Latest) {
		t.Fatalf("snapshot trusted-time interval = %#v, want %#v", snapshot.LastAcceptedTrustedTime.Accepted.Interval, accepted.Interval)
	}
}

func TestTrustedTimeV2MigrationDoesNotInventAcceptedTime(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "catalog-trust.sqlite")
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("Open() initial v3 store: %v", err)
	}
	config, anchor := registerTestRepository(t, store)
	if _, err := store.CommitVerifiedRoots(ctx, config.ID, anchor, []VerifiedRoot{{
		Version: anchor.Version + 1, PreviousSHA256: anchor.SHA256, Metadata: []byte("verified-root-v2"),
	}}); err != nil {
		t.Fatalf("CommitVerifiedRoots() before downgrade fixture: %v", err)
	}
	if _, err := store.db.ExecContext(ctx, "DROP TABLE trusted_time_state"); err != nil {
		t.Fatalf("remove v3 table to create v2 fixture: %v", err)
	}
	if _, err := store.db.ExecContext(ctx, "PRAGMA user_version = 2"); err != nil {
		t.Fatalf("set v2 fixture version: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close v2 fixture: %v", err)
	}

	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("Open() migrate v2 store: %v", err)
	}
	t.Cleanup(func() {
		if err := reopened.Close(); err != nil {
			t.Errorf("Close() migrated store: %v", err)
		}
	})

	var version int
	if err := reopened.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatalf("read migrated schema version: %v", err)
	}
	if version != 3 {
		t.Fatalf("schema version = %d, want 3", version)
	}
	state, err := reopened.LoadLastAcceptedTrustedTime(ctx, config.ID)
	if err != nil {
		t.Fatalf("LoadLastAcceptedTrustedTime() after migration: %v", err)
	}
	if state != nil {
		t.Fatalf("migration invented trusted time from historical data: %#v", state)
	}
	latest, err := reopened.RootState(ctx, config.ID)
	if err != nil {
		t.Fatalf("RootState() after migration: %v", err)
	}
	if latest.Version != anchor.Version+1 {
		t.Fatalf("root state after migration = %#v, root rotation was lost", latest)
	}
}

func TestTrustedTimeDatabaseGuardsInitialRevisionAndMonotonicity(t *testing.T) {
	ctx := context.Background()
	store, _ := openTestStore(t)
	config, _ := registerTestRepository(t, store)
	accepted := trustedTimeFixture(0)
	encoded, err := encodeTrustedTimeState(accepted)
	if err != nil {
		t.Fatalf("encodeTrustedTimeState() = %v", err)
	}

	if _, err := store.db.ExecContext(ctx,
		"INSERT INTO trusted_time_state "+
			"(repository_id, revision, interval_earliest, interval_latest, observations_json, observations_sha256) "+
			"VALUES (?, 2, ?, ?, ?, ?)",
		config.ID, encoded.earliest, encoded.latest, encoded.observations, encoded.digest,
	); err == nil {
		t.Fatal("trusted-time state with initial revision 2 unexpectedly inserted")
	}

	if _, err := store.CommitTrustedTime(ctx, config.ID, 0, accepted); err != nil {
		t.Fatalf("CommitTrustedTime() = %v", err)
	}
	regressedEarliest, err := formatTrustedTimeBound(accepted.Interval.Earliest.Add(-time.Second))
	if err != nil {
		t.Fatalf("format regressed earliest: %v", err)
	}
	regressedLatest, err := formatTrustedTimeBound(accepted.Interval.Latest.Add(-time.Second))
	if err != nil {
		t.Fatalf("format regressed latest: %v", err)
	}
	if _, err := store.db.ExecContext(ctx,
		"UPDATE trusted_time_state SET revision = revision + 1, interval_earliest = ?, interval_latest = ? "+
			"WHERE repository_id = ?",
		regressedEarliest, regressedLatest, config.ID,
	); err == nil {
		t.Fatal("direct SQL update regressed the trusted-time high-water")
	}
}
