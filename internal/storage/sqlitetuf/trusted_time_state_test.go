package sqlitetuf

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/platform/trustedtime"
)

func trustedTimeTestDigest(sourceID string, start time.Time, index int) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s:%d:%d", sourceID, start.UnixNano(), index)))
	return hex.EncodeToString(sum[:])
}

func trustedTimeTestAccepted(t *testing.T, start time.Time) trustedtime.AcceptedTime {
	t.Helper()
	allowed := make([]trustedtime.SourcePolicy, 0, 3)
	observations := make([]trustedtime.Evidence, 0, 3)
	for index := 0; index < 3; index++ {
		id := []string{"roughtime-a", "roughtime-b", "roughtime-c"}[index]
		operator := []string{"operator-a", "operator-b", "operator-c"}[index]
		keyID := "key-" + id
		anchorID := "anchor-" + id
		rule := trustedtime.SourcePolicy{
			ID: id, OperatorID: operator,
			Kind: trustedtime.SourceRoughtime, Assurance: trustedtime.AssuranceAttested,
			TrustAnchorID: anchorID, AllowedKeyIDs: []string{keyID},
		}
		allowed = append(allowed, rule)
		earliest := start.Add(time.Duration(index) * 100 * time.Millisecond)
		latest := start.Add(2*time.Second + time.Duration(index)*100*time.Millisecond)
		observations = append(observations, trustedtime.Evidence{
			Interval: trustedtime.Interval{Earliest: earliest, Latest: latest},
			Source: trustedtime.Source{
				ID: id, OperatorID: operator,
				Kind: trustedtime.SourceRoughtime, Assurance: trustedtime.AssuranceAttested,
				TrustAnchorID: anchorID, KeyID: keyID,
			},
			EvidenceSHA256: trustedTimeTestDigest(id, start, index),
		})
	}
	policy := trustedtime.Policy{
		AllowedSources:              allowed,
		MinimumAssurance:            trustedtime.AssuranceAttested,
		MinimumIndependentOperators: 3,
		MaximumUncertainty:          5 * time.Second,
	}
	accepted, err := policy.Evaluate(observations, nil)
	if err != nil {
		t.Fatalf("trustedtime.Policy.Evaluate() error = %v", err)
	}
	return accepted
}

func TestCommitAndLoadLastAcceptedTrustedTimeAfterReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "catalog-trust.sqlite")
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	_, _ = registerTestRepository(t, store)
	accepted := trustedTimeTestAccepted(t, time.Date(2026, time.November, 28, 20, 0, 0, 0, time.UTC))

	state, err := store.CommitLastAcceptedTrustedTime(ctx, "soptraz-tools", 0, accepted)
	if err != nil {
		t.Fatalf("CommitLastAcceptedTrustedTime() error = %v", err)
	}
	if state.Revision != 1 {
		t.Fatalf("revision = %d, want 1", state.Revision)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close() before reopen: %v", err)
	}

	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("reopen trust store: %v", err)
	}
	defer reopened.Close()
	loaded, err := reopened.LoadLastAcceptedTrustedTime(ctx, "soptraz-tools")
	if err != nil {
		t.Fatalf("LoadLastAcceptedTrustedTime() error = %v", err)
	}
	if loaded == nil {
		t.Fatal("LoadLastAcceptedTrustedTime() returned nil after a committed value")
	}
	if loaded.Revision != state.Revision {
		t.Fatalf("loaded revision = %d, want %d", loaded.Revision, state.Revision)
	}
	if !reflect.DeepEqual(loaded.Accepted, state.Accepted) {
		t.Fatalf("loaded accepted time = %#v, want %#v", loaded.Accepted, state.Accepted)
	}
}

func TestLastAcceptedTrustedTimeStartsEmptyAfterV2ToV3Migration(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "catalog-trust.sqlite")
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	_, _ = registerTestRepository(t, store)
	if _, err := store.db.ExecContext(ctx, "DROP TRIGGER trusted_time_state_initial_revision"); err != nil {
		t.Fatalf("drop v3 initial-revision trigger for v2 fixture: %v", err)
	}
	if _, err := store.db.ExecContext(ctx, "DROP TRIGGER trusted_time_state_no_delete"); err != nil {
		t.Fatalf("drop v3 no-delete trigger for v2 fixture: %v", err)
	}
	if _, err := store.db.ExecContext(ctx, "DROP TRIGGER trusted_time_state_revision_step"); err != nil {
		t.Fatalf("drop v3 revision trigger for v2 fixture: %v", err)
	}
	if _, err := store.db.ExecContext(ctx, "DROP TRIGGER trusted_time_state_no_regression"); err != nil {
		t.Fatalf("drop v3 monotonic trigger for v2 fixture: %v", err)
	}
	if _, err := store.db.ExecContext(ctx, "DROP TABLE trusted_time_state"); err != nil {
		t.Fatalf("remove v3 table for v2 fixture: %v", err)
	}
	if _, err := store.db.ExecContext(ctx, "PRAGMA user_version = 2"); err != nil {
		t.Fatalf("mark fixture as schema v2: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close v2 fixture: %v", err)
	}

	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("Open() must migrate v2 to v3: %v", err)
	}
	defer reopened.Close()
	var version int
	if err := reopened.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatalf("read migrated schema version: %v", err)
	}
	if version != 3 {
		t.Fatalf("schema version = %d, want 3", version)
	}
	state, err := reopened.LoadLastAcceptedTrustedTime(ctx, "soptraz-tools")
	if err != nil {
		t.Fatalf("LoadLastAcceptedTrustedTime() after migration: %v", err)
	}
	if state != nil {
		t.Fatalf("v2 migration fabricated trusted time from local timestamps: %#v", state)
	}
}

func TestCommitLastAcceptedTrustedTimeRejectsStaleWriterAndRegression(t *testing.T) {
	ctx := context.Background()
	store, _ := openTestStore(t)
	registerTestRepository(t, store)
	first := trustedTimeTestAccepted(t, time.Date(2026, time.November, 28, 20, 0, 0, 0, time.UTC))
	state, err := store.CommitLastAcceptedTrustedTime(ctx, "soptraz-tools", 0, first)
	if err != nil {
		t.Fatalf("initial trusted-time commit: %v", err)
	}

	later := trustedTimeTestAccepted(t, time.Date(2026, time.November, 28, 20, 0, 5, 0, time.UTC))
	if _, err := store.CommitLastAcceptedTrustedTime(ctx, "soptraz-tools", 0, later); !errors.Is(err, ErrTrustedTimeStateConflict) {
		t.Fatalf("stale writer error = %v, want ErrTrustedTimeStateConflict", err)
	}
	earlier := trustedTimeTestAccepted(t, time.Date(2026, time.November, 28, 19, 59, 55, 0, time.UTC))
	if _, err := store.CommitLastAcceptedTrustedTime(ctx, "soptraz-tools", state.Revision, earlier); !errors.Is(err, ErrTrustedTimeRegression) {
		t.Fatalf("regressive write error = %v, want ErrTrustedTimeRegression", err)
	}

	loaded, err := store.LoadLastAcceptedTrustedTime(ctx, "soptraz-tools")
	if err != nil {
		t.Fatalf("LoadLastAcceptedTrustedTime() error = %v", err)
	}
	if loaded == nil || loaded.Revision != 1 || !reflect.DeepEqual(loaded.Accepted, first) {
		t.Fatalf("stored state changed after rejected writes: %#v", loaded)
	}
}

func TestCommitLastAcceptedTrustedTimeAllowsEqualUpperBoundWithNewRevision(t *testing.T) {
	ctx := context.Background()
	store, _ := openTestStore(t)
	registerTestRepository(t, store)
	accepted := trustedTimeTestAccepted(t, time.Date(2026, time.November, 28, 20, 0, 0, 0, time.UTC))
	first, err := store.CommitLastAcceptedTrustedTime(ctx, "soptraz-tools", 0, accepted)
	if err != nil {
		t.Fatalf("initial commit: %v", err)
	}
	second, err := store.CommitLastAcceptedTrustedTime(ctx, "soptraz-tools", first.Revision, accepted)
	if err != nil {
		t.Fatalf("equal upper-bound update: %v", err)
	}
	if second.Revision != first.Revision+1 {
		t.Fatalf("revision = %d, want %d", second.Revision, first.Revision+1)
	}
}

func TestLoadLastAcceptedTrustedTimeDetectsTamperedProvenance(t *testing.T) {
	ctx := context.Background()
	store, _ := openTestStore(t)
	registerTestRepository(t, store)
	accepted := trustedTimeTestAccepted(t, time.Date(2026, time.November, 28, 20, 0, 0, 0, time.UTC))
	if _, err := store.CommitLastAcceptedTrustedTime(ctx, "soptraz-tools", 0, accepted); err != nil {
		t.Fatalf("CommitLastAcceptedTrustedTime() error = %v", err)
	}
	if _, err := store.db.ExecContext(ctx, "DROP TRIGGER trusted_time_state_no_delete"); err != nil {
		t.Fatalf("drop no-delete trigger for tampering fixture: %v", err)
	}
	if _, err := store.db.ExecContext(ctx, "DROP TRIGGER trusted_time_state_revision_step"); err != nil {
		t.Fatalf("drop revision trigger for tampering fixture: %v", err)
	}
	if _, err := store.db.ExecContext(ctx, "DROP TRIGGER trusted_time_state_no_regression"); err != nil {
		t.Fatalf("drop monotonic trigger for tampering fixture: %v", err)
	}
	if _, err := store.db.ExecContext(ctx,
		"UPDATE trusted_time_state SET observations_json = ? WHERE repository_id = ?",
		[]byte("[] "), "soptraz-tools",
	); err != nil {
		t.Fatalf("tamper stored provenance: %v", err)
	}
	if _, err := store.LoadLastAcceptedTrustedTime(ctx, "soptraz-tools"); !errors.Is(err, ErrCorruptTrustedTimeState) {
		t.Fatalf("LoadLastAcceptedTrustedTime() error = %v, want ErrCorruptTrustedTimeState", err)
	}
}

func TestLoadLastAcceptedTrustedTimeRejectsUnknownRepository(t *testing.T) {
	store, _ := openTestStore(t)
	_, err := store.LoadLastAcceptedTrustedTime(context.Background(), "missing-repository")
	if !errors.Is(err, ErrRepositoryNotFound) {
		t.Fatalf("LoadLastAcceptedTrustedTime() error = %v, want ErrRepositoryNotFound", err)
	}
}

func TestTrustedTimeStateMustStartAtRevisionOne(t *testing.T) {
	ctx := context.Background()
	store, _ := openTestStore(t)
	config := testRepositoryConfig([]byte("independently-pinned-secondary-root"))
	config.ID = "soptraz-secondary"
	if err := store.RegisterRepository(ctx, config); err != nil {
		t.Fatalf("RegisterRepository() = %v", err)
	}

	earliest := "2026-11-28T20:00:00.000000000Z"
	latest := "2026-11-28T20:00:02.000000000Z"
	if _, err := store.db.ExecContext(ctx,
		"INSERT INTO trusted_time_state "+
			"(repository_id, revision, interval_earliest, interval_latest, observations_json, observations_sha256) "+
			"VALUES (?, 2, ?, ?, ?, ?)",
		config.ID, earliest, latest, []byte("[]"),
		"0000000000000000000000000000000000000000000000000000000000000000",
	); err == nil {
		t.Fatal("trusted-time state with initial revision 2 unexpectedly inserted")
	}
	state, err := store.LoadLastAcceptedTrustedTime(ctx, config.ID)
	if err != nil {
		t.Fatalf("LoadLastAcceptedTrustedTime() = %v", err)
	}
	if state != nil {
		t.Fatalf("state after rejected initial revision = %#v, want nil", state)
	}
}

func TestTrustedTimeStateCannotBeDeletedOrRegressedThroughSQL(t *testing.T) {
	ctx := context.Background()
	store, _ := openTestStore(t)
	registerTestRepository(t, store)
	accepted := trustedTimeTestAccepted(t, time.Date(2026, time.November, 28, 20, 0, 0, 0, time.UTC))
	state, err := store.CommitLastAcceptedTrustedTime(ctx, "soptraz-tools", 0, accepted)
	if err != nil {
		t.Fatalf("CommitLastAcceptedTrustedTime() error = %v", err)
	}
	if _, err := store.db.ExecContext(ctx, "DELETE FROM trusted_time_state WHERE repository_id = ?", "soptraz-tools"); err == nil {
		t.Fatal("trusted-time state deletion unexpectedly succeeded")
	}
	regressed := time.Date(2026, time.November, 28, 19, 0, 0, 0, time.UTC).Format(trustedTimeStorageLayout)
	if _, err := store.db.ExecContext(ctx,
		"UPDATE trusted_time_state SET revision = ?, interval_latest = ? WHERE repository_id = ?",
		state.Revision+1, regressed, "soptraz-tools",
	); err == nil {
		t.Fatal("trusted-time high-water regression unexpectedly succeeded")
	}
}
