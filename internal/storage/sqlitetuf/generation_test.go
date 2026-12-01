package sqlitetuf

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func generationRoleValuesEqual(left, right []VerifiedRoleMetadata) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		a, b := left[index], right[index]
		if a.Role != b.Role || a.Version != b.Version || !a.ExpiresAt.Equal(b.ExpiresAt) ||
			!bytes.Equal(a.Metadata, b.Metadata) || len(a.Parents) != len(b.Parents) {
			return false
		}
		for parentIndex := range a.Parents {
			if a.Parents[parentIndex] != b.Parents[parentIndex] {
				return false
			}
		}
	}
	return true
}

func FuzzNormalizeGenerationRolesIsCanonicalAndDeterministic(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte{0, 5, 1, 1, 0, 1, 0, 0}) // invalid UTF-8 role name
	f.Add([]byte{0, 0, 1, 1, 0, 1, 1, 4}) // self-delegation
	f.Add([]byte{0, 0, 1, 1, 0, 1, 1, 0}) // valid child delegated by targets
	f.Add([]byte{3, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13})

	f.Fuzz(func(t *testing.T, input []byte) {
		data := input
		if len(data) > 512 {
			data = data[:512]
		}
		cursor := 0
		nextByte := func() byte {
			if cursor >= len(data) {
				return 0
			}
			value := data[cursor]
			cursor++
			return value
		}

		nodeCount := 1 + int(nextByte()%6)
		nodeNames := make([]string, nodeCount)
		for index := range nodeNames {
			switch nextByte() % 9 {
			case 0, 8:
				nodeNames[index] = fmt.Sprintf("delegated-%d", index)
			case 1:
				nodeNames[index] = "targets"
			case 2:
				nodeNames[index] = "root"
			case 3:
				nodeNames[index] = ""
			case 4:
				nodeNames[index] = " delegated "
			case 5:
				nodeNames[index] = string([]byte{0xff, nextByte()})
			case 6:
				nodeNames[index] = strings.Repeat("x", MaxRoleNameLength+1)
			case 7:
				nodeNames[index] = "delegated-\x00"
			}
		}

		roles := generationTestRoles(1, 1, 1)
		expiration := time.Date(2035, time.March, 20, 12, 0, 0, 0, time.UTC)
		candidates := []string{"targets", "timestamp", "snapshot", "missing-parent"}
		candidates = append(candidates, nodeNames...)

		for _, name := range nodeNames {
			version := int64(nextByte() % 4)
			expiresAt := expiration
			switch nextByte() % 4 {
			case 0:
				expiresAt = time.Time{}
			case 1:
				expiresAt = expiration.In(time.FixedZone("fuzz-zone", -3*60*60))
			}

			metadataLength := 1 + int(nextByte()%16)
			metadata := make([]byte, metadataLength)
			for byteIndex := range metadata {
				metadata[byteIndex] = nextByte()
			}

			edgeCount := int(nextByte() % byte(nodeCount+3))
			parents := make([]string, 0, edgeCount)
			for edgeIndex := 0; edgeIndex < edgeCount; edgeIndex++ {
				parentIndex := int(nextByte()) % len(candidates)
				parents = append(parents, candidates[parentIndex])
			}

			roles = append(roles, VerifiedRoleMetadata{
				Role:      name,
				Parents:   parents,
				Version:   version,
				ExpiresAt: expiresAt,
				Metadata:  metadata,
			})
		}

		for index := 0; index < 3; index++ {
			if nextByte()&0x0f == 0 {
				roles[index].Parents = []string{nodeNames[int(nextByte())%len(nodeNames)]}
			}
		}
		if nextByte()&0x1f == 0 {
			missingIndex := int(nextByte() % 3)
			roles = append(roles[:missingIndex], roles[missingIndex+1:]...)
		}

		original := cloneGenerationRoles(roles)
		normalized, totalBytes, err := normalizeGenerationRoles(roles)
		if !generationRoleValuesEqual(roles, original) {
			t.Fatal("normalizeGenerationRoles mutated its input")
		}
		if err != nil {
			if !errors.Is(err, ErrInvalidGeneration) && !errors.Is(err, ErrGenerationIncomplete) {
				t.Fatalf("normalizeGenerationRoles returned an unexpected error class: %v", err)
			}
			if normalized != nil || totalBytes != 0 {
				t.Fatalf("failed normalization returned partial output: roles=%d bytes=%d", len(normalized), totalBytes)
			}
			return
		}

		if len(normalized) < 3 || len(normalized) > MaxGenerationRoles {
			t.Fatalf("successful normalization returned invalid role count %d", len(normalized))
		}
		indexes := make(map[string]struct{}, len(normalized))
		var measuredBytes int64
		for index, role := range normalized {
			if !utf8.ValidString(role.Role) {
				t.Fatalf("normalized role name is not valid UTF-8: %q", role.Role)
			}
			if index > 0 && normalized[index-1].Role >= role.Role {
				t.Fatalf("roles are not in strict canonical order: %q before %q",
					normalized[index-1].Role, role.Role)
			}
			if _, exists := indexes[role.Role]; exists {
				t.Fatalf("normalized role %q is duplicated", role.Role)
			}
			indexes[role.Role] = struct{}{}
			measuredBytes += int64(len(role.Metadata))
		}
		for _, role := range normalized {
			for parentIndex, parent := range role.Parents {
				if !utf8.ValidString(parent) {
					t.Fatalf("normalized parent name is not valid UTF-8: %q", parent)
				}
				if parentIndex > 0 && role.Parents[parentIndex-1] >= parent {
					t.Fatalf("parents of %q are not strictly sorted and unique: %#v", role.Role, role.Parents)
				}
				if _, exists := indexes[parent]; !exists {
					t.Fatalf("normalized role %q references missing parent %q", role.Role, parent)
				}
			}
		}
		if measuredBytes != totalBytes {
			t.Fatalf("total metadata bytes = %d, measured %d", totalBytes, measuredBytes)
		}
		if err := validateDelegationGraph(normalized); err != nil {
			t.Fatalf("normalizer returned a cyclic graph: %v", err)
		}

		normalizedAgain, secondTotal, err := normalizeGenerationRoles(normalized)
		if err != nil {
			t.Fatalf("normalizing canonical output a second time: %v", err)
		}
		if secondTotal != totalBytes || !reflect.DeepEqual(normalizedAgain, normalized) {
			t.Fatalf("normalization is not idempotent: first bytes=%d second bytes=%d", totalBytes, secondTotal)
		}
	})
}

func TestNormalizeGenerationRolesRejectsInvalidUTF8Names(t *testing.T) {
	invalidUTF8 := string([]byte{0xff, 0xfe})
	expiration := time.Date(2035, time.March, 20, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name  string
		roles []VerifiedRoleMetadata
	}{
		{
			name: "role name",
			roles: append(generationTestRoles(1, 1, 1), VerifiedRoleMetadata{
				Role: invalidUTF8, Parents: []string{"targets"}, Version: 1,
				ExpiresAt: expiration, Metadata: []byte("delegated"),
			}),
		},
		{
			name: "parent name",
			roles: append(generationTestRoles(1, 1, 1), VerifiedRoleMetadata{
				Role: "delegated", Parents: []string{invalidUTF8}, Version: 1,
				ExpiresAt: expiration, Metadata: []byte("delegated"),
			}),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, _, err := normalizeGenerationRoles(test.roles)
			if !errors.Is(err, ErrInvalidGeneration) {
				t.Fatalf("normalizeGenerationRoles() error = %v, want ErrInvalidGeneration", err)
			}
		})
	}
}

func FuzzGenerationManifestDigestBindsCanonicalFields(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte{1, 2, 3, 4, 5, 6, 7, 8, 9})
	f.Add([]byte{0xff, 0, 0x7f, 0x80, 0x01, 0x02})

	f.Fuzz(func(t *testing.T, input []byte) {
		data := input
		if len(data) > 256 {
			data = data[:256]
		}
		cursor := 0
		nextByte := func() byte {
			if cursor >= len(data) {
				return 0
			}
			value := data[cursor]
			cursor++
			return value
		}
		nextMetadata := func() []byte {
			metadata := make([]byte, 1+int(nextByte()%16))
			for index := range metadata {
				metadata[index] = nextByte()
			}
			return metadata
		}

		expiration := time.Date(2035, time.March, 20, 12, 0, 0, 0, time.UTC)
		offset := (int(nextByte()%25) - 12) * 60 * 60
		zone := time.FixedZone("manifest-fuzz-zone", offset)
		roles := generationTestRoles(
			1+int64(nextByte()%8),
			1+int64(nextByte()%8),
			1+int64(nextByte()%8),
		)
		for index := range roles {
			roles[index].Metadata = nextMetadata()
			roles[index].ExpiresAt = expiration.In(zone)
		}
		roles = append(roles,
			VerifiedRoleMetadata{
				Role: "parent", Parents: []string{"targets"},
				Version: 1 + int64(nextByte()%8), ExpiresAt: expiration.In(zone),
				Metadata: nextMetadata(),
			},
			VerifiedRoleMetadata{
				Role: "child", Parents: []string{"targets", "parent"},
				Version: 1 + int64(nextByte()%8), ExpiresAt: expiration.In(zone),
				Metadata: nextMetadata(),
			},
		)

		normalized, _, err := normalizeGenerationRoles(roles)
		if err != nil {
			t.Fatalf("valid manifest fuzz fixture rejected by normalization: %v", err)
		}
		repositoryID := fmt.Sprintf("repo-%02x", nextByte())
		generationID := 1 + int64(nextByte())
		parentGenerationID := int64(nextByte())
		root := RootState{Version: 1 + int64(nextByte()), SHA256: strings.Repeat("a", 64)}
		digest := generationManifestDigest(repositoryID, generationID, parentGenerationID, root, normalized)

		reordered := cloneGenerationRoles(roles)
		for left, right := 0, len(reordered)-1; left < right; left, right = left+1, right-1 {
			reordered[left], reordered[right] = reordered[right], reordered[left]
		}
		for index := range reordered {
			parents := reordered[index].Parents
			for left, right := 0, len(parents)-1; left < right; left, right = left+1, right-1 {
				parents[left], parents[right] = parents[right], parents[left]
			}
		}
		canonicalReordered, _, err := normalizeGenerationRoles(reordered)
		if err != nil {
			t.Fatalf("normalizing reordered manifest fixture: %v", err)
		}
		if reorderedDigest := generationManifestDigest(repositoryID, generationID, parentGenerationID, root, canonicalReordered); reorderedDigest != digest {
			t.Fatalf("canonical manifest digest depends on input ordering: got %s, want %s", reorderedDigest, digest)
		}

		assertChanged := func(field string, repository string, generation, parentGeneration int64, changedRoot RootState, changedRoles []VerifiedRoleMetadata) {
			t.Helper()
			if changed := generationManifestDigest(repository, generation, parentGeneration, changedRoot, changedRoles); changed == digest {
				t.Fatalf("manifest digest did not change after modifying %s", field)
			}
		}
		assertChanged("repository identity", repositoryID+"-other", generationID, parentGenerationID, root, normalized)
		assertChanged("generation ID", repositoryID, generationID+1, parentGenerationID, root, normalized)
		assertChanged("parent generation ID", repositoryID, generationID, parentGenerationID+1, root, normalized)

		changedRoot := root
		changedRoot.Version++
		assertChanged("root version", repositoryID, generationID, parentGenerationID, changedRoot, normalized)
		changedRoot = root
		changedRoot.SHA256 = strings.Repeat("b", 64)
		assertChanged("root SHA-256", repositoryID, generationID, parentGenerationID, changedRoot, normalized)

		childIndex := -1
		for index := range normalized {
			if normalized[index].Role == "child" {
				childIndex = index
				break
			}
		}
		if childIndex < 0 {
			t.Fatal("normalized manifest fixture lost its child role")
		}
		mutateChild := func() []VerifiedRoleMetadata {
			changed := cloneGenerationRoles(normalized)
			return changed
		}

		changedRoles := mutateChild()
		changedRoles[childIndex].Role += "-other"
		assertChanged("role identity", repositoryID, generationID, parentGenerationID, root, changedRoles)

		changedRoles = mutateChild()
		changedRoles[childIndex].Version++
		assertChanged("role version", repositoryID, generationID, parentGenerationID, root, changedRoles)

		changedRoles = mutateChild()
		changedRoles[childIndex].ExpiresAt = changedRoles[childIndex].ExpiresAt.Add(time.Second)
		assertChanged("role expiry", repositoryID, generationID, parentGenerationID, root, changedRoles)

		changedRoles = mutateChild()
		changedRoles[childIndex].Metadata[0] ^= 0xff
		assertChanged("role metadata bytes", repositoryID, generationID, parentGenerationID, root, changedRoles)

		changedRoles = mutateChild()
		changedRoles[childIndex].Parents = []string{"parent"}
		assertChanged("delegation parent set", repositoryID, generationID, parentGenerationID, root, changedRoles)

		changedRoles = append(mutateChild(), VerifiedRoleMetadata{
			Role: "another-role", Parents: []string{"targets"}, Version: 1,
			ExpiresAt: expiration, Metadata: []byte("extra"),
		})
		assertChanged("role set membership", repositoryID, generationID, parentGenerationID, root, changedRoles)
	})
}

func generationTestRoles(timestampVersion, snapshotVersion, targetsVersion int64) []VerifiedRoleMetadata {
	expiration := time.Date(2035, time.March, 20, 12, 0, 0, 0, time.UTC)
	return []VerifiedRoleMetadata{
		{
			Role:      "timestamp",
			Version:   timestampVersion,
			ExpiresAt: expiration,
			Metadata:  []byte(fmt.Sprintf("timestamp-v%d", timestampVersion)),
		},
		{
			Role:      "snapshot",
			Version:   snapshotVersion,
			ExpiresAt: expiration,
			Metadata:  []byte(fmt.Sprintf("snapshot-v%d", snapshotVersion)),
		},
		{
			Role:      "targets",
			Version:   targetsVersion,
			ExpiresAt: expiration,
			Metadata:  []byte(fmt.Sprintf("targets-v%d", targetsVersion)),
		},
	}
}

func openGenerationTestStore(t *testing.T) (*Store, string, RootState) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "catalog-trust.sqlite")
	store, err := Open(context.Background(), path)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	_, anchor := registerTestRepository(t, store)
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("Close() error = %v", err)
		}
	})
	return store, path, anchor
}

func TestCommitAndLoadActiveGenerationAfterReopen(t *testing.T) {
	ctx := context.Background()
	store, path, anchor := openGenerationTestStore(t)

	roles := append(generationTestRoles(4, 7, 9),
		VerifiedRoleMetadata{
			Role:      "z-parent",
			Parents:   []string{"targets"},
			Version:   2,
			ExpiresAt: time.Date(2035, time.March, 20, 12, 0, 0, 0, time.UTC),
			Metadata:  []byte("delegated-parent-v2"),
		},
		VerifiedRoleMetadata{
			Role:      "a-child",
			Parents:   []string{"z-parent"},
			Version:   3,
			ExpiresAt: time.Date(2035, time.March, 20, 12, 0, 0, 0, time.UTC),
			Metadata:  []byte("delegated-child-v3"),
		},
	)

	generation, err := store.CommitGeneration(ctx, "soptraz-tools", 0, anchor, roles)
	if err != nil {
		t.Fatalf("CommitGeneration() error = %v", err)
	}
	if generation.ID != 1 || generation.ParentID != 0 || generation.Root != anchor || len(generation.Roles) != 5 {
		t.Fatalf("committed generation = %#v", generation)
	}
	if generation.ManifestSHA256 == "" {
		t.Fatal("CommitGeneration() returned empty manifest digest")
	}
	activeID, err := store.ActiveGenerationID(ctx, "soptraz-tools")
	if err != nil {
		t.Fatalf("ActiveGenerationID() error = %v", err)
	}
	if activeID != generation.ID {
		t.Fatalf("active generation ID = %d, want %d", activeID, generation.ID)
	}

	if err := store.Close(); err != nil {
		t.Fatalf("Close() before reopen error = %v", err)
	}
	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("Open() after restart error = %v", err)
	}
	t.Cleanup(func() {
		if err := reopened.Close(); err != nil {
			t.Errorf("reopened Close() error = %v", err)
		}
	})

	loaded, err := reopened.LoadActiveGeneration(ctx, "soptraz-tools")
	if err != nil {
		t.Fatalf("LoadActiveGeneration() after reopen error = %v", err)
	}
	if loaded.ID != generation.ID ||
		loaded.ParentID != generation.ParentID ||
		loaded.Root != anchor ||
		loaded.ManifestSHA256 != generation.ManifestSHA256 ||
		len(loaded.Roles) != len(roles) {
		t.Fatalf("loaded generation = %#v, want committed generation %#v", loaded, generation)
	}
	parents := make(map[string][]string)
	for _, role := range loaded.Roles {
		parents[role.Role] = role.Parents
	}
	if len(parents["a-child"]) != 1 || parents["a-child"][0] != "z-parent" ||
		len(parents["z-parent"]) != 1 || parents["z-parent"][0] != "targets" {
		t.Fatalf("delegation relationships after reopen = %#v", parents)
	}
}

func TestCommitGenerationRejectsRoleRollbackAndEquivocationAtomically(t *testing.T) {
	ctx := context.Background()
	store, _, anchor := openGenerationTestStore(t)

	firstRoles := generationTestRoles(10, 20, 30)
	first, err := store.CommitGeneration(ctx, "soptraz-tools", 0, anchor, firstRoles)
	if err != nil {
		t.Fatalf("first CommitGeneration() error = %v", err)
	}

	lowerRoles := generationTestRoles(9, 21, 31)
	if _, err := store.CommitGeneration(ctx, "soptraz-tools", first.ID, anchor, lowerRoles); !errors.Is(err, ErrRoleRollback) {
		t.Fatalf("lower-version CommitGeneration() error = %v, want ErrRoleRollback", err)
	}

	equivocating := generationTestRoles(10, 21, 31)
	equivocating[0].Metadata = []byte("timestamp-v10-with-different-bytes")
	if _, err := store.CommitGeneration(ctx, "soptraz-tools", first.ID, anchor, equivocating); !errors.Is(err, ErrRoleEquivocation) {
		t.Fatalf("same-version/different-bytes CommitGeneration() error = %v, want ErrRoleEquivocation", err)
	}

	active, err := store.LoadActiveGeneration(ctx, "soptraz-tools")
	if err != nil {
		t.Fatalf("LoadActiveGeneration() after rejected generations error = %v", err)
	}
	if active.ID != first.ID || active.ManifestSHA256 != first.ManifestSHA256 {
		t.Fatalf("rejected generation changed active state: got ID=%d manifest=%s", active.ID, active.ManifestSHA256)
	}
}

func TestCommitGenerationAllowsSameVersionSameBytesAndAdvancesActiveCAS(t *testing.T) {
	ctx := context.Background()
	store, _, anchor := openGenerationTestStore(t)
	roles := generationTestRoles(2, 3, 4)

	first, err := store.CommitGeneration(ctx, "soptraz-tools", 0, anchor, roles)
	if err != nil {
		t.Fatalf("first CommitGeneration() error = %v", err)
	}
	if _, err := store.CommitGeneration(ctx, "soptraz-tools", 0, anchor, roles); !errors.Is(err, ErrGenerationConflict) {
		t.Fatalf("stale active generation commit error = %v, want ErrGenerationConflict", err)
	}

	second, err := store.CommitGeneration(ctx, "soptraz-tools", first.ID, anchor, roles)
	if err != nil {
		t.Fatalf("same-version/same-bytes CommitGeneration() error = %v", err)
	}
	if second.ID != first.ID+1 || second.ParentID != first.ID {
		t.Fatalf("second generation = %#v, want child of generation %d", second, first.ID)
	}
	active, err := store.LoadActiveGeneration(ctx, "soptraz-tools")
	if err != nil {
		t.Fatalf("LoadActiveGeneration() error = %v", err)
	}
	if active.ID != second.ID {
		t.Fatalf("active ID = %d, want %d", active.ID, second.ID)
	}
}

func TestCommitGenerationRequiresCurrentRootAndBlocksOldActiveGeneration(t *testing.T) {
	ctx := context.Background()
	store, _, anchor := openGenerationTestStore(t)
	first, err := store.CommitGeneration(ctx, "soptraz-tools", 0, anchor, generationTestRoles(2, 2, 2))
	if err != nil {
		t.Fatalf("initial CommitGeneration() error = %v", err)
	}

	rootV2 := []byte("verified-root-v2")
	newRoot, err := store.CommitVerifiedRoots(ctx, "soptraz-tools", anchor, []VerifiedRoot{
		{Version: 2, PreviousSHA256: anchor.SHA256, Metadata: rootV2},
	})
	if err != nil {
		t.Fatalf("CommitVerifiedRoots() error = %v", err)
	}
	if _, err := store.CommitGeneration(ctx, "soptraz-tools", first.ID, anchor, generationTestRoles(3, 3, 3)); !errors.Is(err, ErrGenerationRootMismatch) {
		t.Fatalf("old-root generation commit error = %v, want ErrGenerationRootMismatch", err)
	}
	if _, err := store.LoadActiveGeneration(ctx, "soptraz-tools"); !errors.Is(err, ErrGenerationRootMismatch) {
		t.Fatalf("LoadActiveGeneration() after root advance error = %v, want ErrGenerationRootMismatch", err)
	}

	second, err := store.CommitGeneration(ctx, "soptraz-tools", first.ID, newRoot, generationTestRoles(3, 3, 3))
	if err != nil {
		t.Fatalf("CommitGeneration() under latest root: %v", err)
	}
	if second.Root != newRoot {
		t.Fatalf("new generation root = %#v, want %#v", second.Root, newRoot)
	}
}

func TestCommitGenerationRejectsIncompleteAndInvalidDelegationSets(t *testing.T) {
	ctx := context.Background()
	store, _, anchor := openGenerationTestStore(t)

	incomplete := generationTestRoles(1, 1, 1)[:2]
	if _, err := store.CommitGeneration(ctx, "soptraz-tools", 0, anchor, incomplete); !errors.Is(err, ErrGenerationIncomplete) {
		t.Fatalf("incomplete generation error = %v, want ErrGenerationIncomplete", err)
	}

	unknownParent := append(generationTestRoles(1, 1, 1), VerifiedRoleMetadata{
		Role:      "child",
		Parents:   []string{"missing-parent"},
		Version:   1,
		ExpiresAt: time.Now().Add(24 * time.Hour),
		Metadata:  []byte("child"),
	})
	if _, err := store.CommitGeneration(ctx, "soptraz-tools", 0, anchor, unknownParent); !errors.Is(err, ErrInvalidGeneration) {
		t.Fatalf("unknown-parent generation error = %v, want ErrInvalidGeneration", err)
	}

	cycle := append(generationTestRoles(1, 1, 1),
		VerifiedRoleMetadata{Role: "role-a", Parents: []string{"role-b"}, Version: 1, ExpiresAt: time.Now().Add(time.Hour), Metadata: []byte("a")},
		VerifiedRoleMetadata{Role: "role-b", Parents: []string{"role-a"}, Version: 1, ExpiresAt: time.Now().Add(time.Hour), Metadata: []byte("b")},
	)
	if _, err := store.CommitGeneration(ctx, "soptraz-tools", 0, anchor, cycle); !errors.Is(err, ErrInvalidGeneration) {
		t.Fatalf("cyclic generation error = %v, want ErrInvalidGeneration", err)
	}

	duplicate := append(generationTestRoles(1, 1, 1), VerifiedRoleMetadata{
		Role:      "targets",
		Version:   1,
		ExpiresAt: time.Now().Add(time.Hour),
		Metadata:  []byte("duplicate"),
	})
	if _, err := store.CommitGeneration(ctx, "soptraz-tools", 0, anchor, duplicate); !errors.Is(err, ErrInvalidGeneration) {
		t.Fatalf("duplicate-role generation error = %v, want ErrInvalidGeneration", err)
	}
}

func TestGenerationCommitRollsBackAllRowsWhenMetadataWriteFails(t *testing.T) {
	ctx := context.Background()
	store, _, anchor := openGenerationTestStore(t)

	if _, err := store.db.ExecContext(ctx,
		"CREATE TRIGGER reject_targets_insert BEFORE INSERT ON generation_metadata "+
			"WHEN NEW.role_name = 'targets' BEGIN SELECT RAISE(ABORT, 'simulated storage failure'); END",
	); err != nil {
		t.Fatalf("create failure trigger: %v", err)
	}
	if _, err := store.CommitGeneration(ctx, "soptraz-tools", 0, anchor, generationTestRoles(2, 2, 2)); err == nil {
		t.Fatal("CommitGeneration() succeeded despite forced metadata write failure")
	}

	activeID, err := store.ActiveGenerationID(ctx, "soptraz-tools")
	if err != nil {
		t.Fatalf("ActiveGenerationID() after failed commit: %v", err)
	}
	if activeID != 0 {
		t.Fatalf("active generation after failed transaction = %d, want 0", activeID)
	}
	var generations, metadataRows, highWaterRows int
	for query, destination := range map[string]*int{
		"SELECT COUNT(*) FROM generations WHERE repository_id = ?":         &generations,
		"SELECT COUNT(*) FROM generation_metadata WHERE repository_id = ?": &metadataRows,
		"SELECT COUNT(*) FROM role_high_water WHERE repository_id = ?":     &highWaterRows,
	} {
		if err := store.db.QueryRowContext(ctx, query, "soptraz-tools").Scan(destination); err != nil {
			t.Fatalf("count rows after failed commit: %v", err)
		}
	}
	if generations != 0 || metadataRows != 0 || highWaterRows != 0 {
		t.Fatalf("partial generation escaped rollback: generations=%d metadata=%d high-water=%d",
			generations, metadataRows, highWaterRows)
	}
}

func TestLoadActiveGenerationDetectsStoredMetadataTampering(t *testing.T) {
	ctx := context.Background()
	store, _, anchor := openGenerationTestStore(t)
	generation, err := store.CommitGeneration(ctx, "soptraz-tools", 0, anchor, generationTestRoles(1, 1, 1))
	if err != nil {
		t.Fatalf("CommitGeneration() error = %v", err)
	}
	if _, err := store.db.ExecContext(ctx, "DROP TRIGGER generation_metadata_no_update"); err != nil {
		t.Fatalf("drop immutable trigger for corruption fixture: %v", err)
	}
	if _, err := store.db.ExecContext(ctx,
		"UPDATE generation_metadata SET metadata_json = ? WHERE repository_id = ? AND generation_id = ? AND role_name = ?",
		[]byte("tampered-timestamp"),
		"soptraz-tools",
		generation.ID,
		"timestamp",
	); err != nil {
		t.Fatalf("tamper generation fixture: %v", err)
	}
	if _, err := store.LoadActiveGeneration(ctx, "soptraz-tools"); !errors.Is(err, ErrGenerationCorrupt) {
		t.Fatalf("LoadActiveGeneration() error = %v, want ErrGenerationCorrupt", err)
	}
}

func TestOpenMigratesExistingVersionOneTrustDatabase(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "legacy-trust.sqlite")
	db, err := sql.Open("sqlite", sqliteDSN(path))
	if err != nil {
		t.Fatalf("sql.Open() legacy database: %v", err)
	}
	statements := []string{
		"CREATE TABLE repositories (" +
			"id TEXT PRIMARY KEY CHECK(length(id) BETWEEN 1 AND 128), " +
			"metadata_url TEXT NOT NULL CHECK(length(metadata_url) BETWEEN 1 AND 2048), " +
			"anchor_version INTEGER NOT NULL CHECK(anchor_version >= 1), " +
			"anchor_sha256 TEXT NOT NULL CHECK(length(anchor_sha256) = 64), " +
			"latest_root_version INTEGER NOT NULL CHECK(latest_root_version >= anchor_version), " +
			"latest_root_sha256 TEXT NOT NULL CHECK(length(latest_root_sha256) = 64), " +
			"created_at TEXT NOT NULL)",
		"CREATE TABLE root_chain (" +
			"repository_id TEXT NOT NULL, version INTEGER NOT NULL, previous_sha256 TEXT NOT NULL, " +
			"sha256 TEXT NOT NULL, root_json BLOB NOT NULL, committed_at TEXT NOT NULL, " +
			"PRIMARY KEY(repository_id, version), UNIQUE(repository_id, sha256), " +
			"FOREIGN KEY(repository_id) REFERENCES repositories(id))",
		"CREATE TRIGGER root_chain_no_update BEFORE UPDATE ON root_chain " +
			"BEGIN SELECT RAISE(ABORT, 'SOPTRAZ TUF roots are immutable'); END",
		"CREATE TRIGGER root_chain_no_delete BEFORE DELETE ON root_chain " +
			"BEGIN SELECT RAISE(ABORT, 'SOPTRAZ TUF roots are append-only'); END",
		"CREATE INDEX idx_root_chain_digest ON root_chain(repository_id, sha256)",
		"INSERT INTO repositories(id, metadata_url, anchor_version, anchor_sha256, latest_root_version, latest_root_sha256, created_at) " +
			"VALUES('soptraz-tools', 'https://metadata.example.test/repository', 1, ?, 1, ?, '2026-11-28T00:00:00Z')",
		"PRAGMA user_version = 1",
	}
	anchorSHA := digestHex([]byte("legacy-bootstrap"))
	for index, statement := range statements {
		if index == 5 {
			if _, err := db.ExecContext(ctx, statement, anchorSHA, anchorSHA); err != nil {
				_ = db.Close()
				t.Fatalf("insert legacy repository: %v", err)
			}
			continue
		}
		if _, err := db.ExecContext(ctx, statement); err != nil {
			_ = db.Close()
			t.Fatalf("apply legacy schema statement %d: %v", index+1, err)
		}
	}
	legacyRootV2 := []byte("legacy-root-v2")
	legacyRootV2SHA := digestHex(legacyRootV2)
	if _, err := db.ExecContext(ctx,
		"INSERT INTO root_chain(repository_id, version, previous_sha256, sha256, root_json, committed_at) "+
			"VALUES(?, ?, ?, ?, ?, ?)",
		"soptraz-tools", 2, anchorSHA, legacyRootV2SHA, legacyRootV2, "2026-11-28T00:01:00Z",
	); err != nil {
		_ = db.Close()
		t.Fatalf("insert legacy root-chain rotation: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		"UPDATE repositories SET latest_root_version = 2, latest_root_sha256 = ? WHERE id = ?",
		legacyRootV2SHA,
		"soptraz-tools",
	); err != nil {
		_ = db.Close()
		t.Fatalf("advance legacy latest-root: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close legacy database: %v", err)
	}

	store, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("Open() should migrate v1 database: %v", err)
	}
	defer store.Close()

	var schema int
	if err := store.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&schema); err != nil {
		t.Fatalf("read migrated schema version: %v", err)
	}
	if schema != 3 {
		t.Fatalf("schema version = %d, want 3", schema)
	}
	lastAccepted, err := store.LoadLastAcceptedTrustedTime(ctx, "soptraz-tools")
	if err != nil {
		t.Fatalf("LoadLastAcceptedTrustedTime() after v3 migration: %v", err)
	}
	if lastAccepted != nil {
		t.Fatalf("v3 migration converted untrusted v1 timestamps into trusted time: %#v", lastAccepted)
	}
	state, err := store.RootState(ctx, "soptraz-tools")
	if err != nil {
		t.Fatalf("RootState() after v3 migration: %v", err)
	}
	if state.Version != 2 || state.SHA256 != legacyRootV2SHA {
		t.Fatalf("latest root state lost by migration: %#v", state)
	}
	chain, chainState, err := store.LoadRootChain(ctx, "soptraz-tools")
	if err != nil {
		t.Fatalf("LoadRootChain() after v3 migration: %v", err)
	}
	if chainState != state || len(chain) != 1 || chain[0].Version != 2 ||
		chain[0].PreviousSHA256 != anchorSHA || chain[0].SHA256 != legacyRootV2SHA ||
		string(chain[0].Metadata) != string(legacyRootV2) {
		t.Fatalf("legacy root-chain changed during migration: state=%#v chain=%#v", chainState, chain)
	}
	activeID, err := store.ActiveGenerationID(ctx, "soptraz-tools")
	if err != nil {
		t.Fatalf("ActiveGenerationID() after migration: %v", err)
	}
	if activeID != 0 {
		t.Fatalf("legacy repository unexpectedly has active generation %d", activeID)
	}
}

func TestRoleHighWaterSurvivesOmissionWithImmutableSourceGeneration(t *testing.T) {
	ctx := context.Background()
	store, _, anchor := openGenerationTestStore(t)

	firstRoles := append(generationTestRoles(2, 3, 4), VerifiedRoleMetadata{
		Role:      "legacy-maintenance",
		Parents:   []string{"targets"},
		Version:   8,
		ExpiresAt: time.Date(2035, time.March, 20, 12, 0, 0, 0, time.UTC),
		Metadata:  []byte("legacy-maintenance-v8"),
	})
	first, err := store.CommitGeneration(ctx, "soptraz-tools", 0, anchor, firstRoles)
	if err != nil {
		t.Fatalf("first CommitGeneration() error = %v", err)
	}

	second, err := store.CommitGeneration(ctx, "soptraz-tools", first.ID, anchor, generationTestRoles(3, 4, 5))
	if err != nil {
		t.Fatalf("generation omitting delegated role error = %v", err)
	}
	var highWaterVersion, sourceGenerationID int64
	var highWaterSHA, evidenceSHA string
	if err := store.db.QueryRowContext(ctx,
		"SELECT h.version, h.sha256, h.source_generation_id, m.sha256 "+
			"FROM role_high_water h JOIN generation_metadata m "+
			"ON m.repository_id = h.repository_id AND m.generation_id = h.source_generation_id AND m.role_name = h.role_name "+
			"WHERE h.repository_id = ? AND h.role_name = ?",
		"soptraz-tools",
		"legacy-maintenance",
	).Scan(&highWaterVersion, &highWaterSHA, &sourceGenerationID, &evidenceSHA); err != nil {
		t.Fatalf("read omitted role high-water: %v", err)
	}
	if highWaterVersion != 8 || sourceGenerationID != first.ID || highWaterSHA != evidenceSHA {
		t.Fatalf("omitted role high-water lost provenance: version=%d source=%d sha=%s evidence=%s",
			highWaterVersion, sourceGenerationID, highWaterSHA, evidenceSHA)
	}

	loaded, err := store.LoadActiveGeneration(ctx, "soptraz-tools")
	if err != nil {
		t.Fatalf("LoadActiveGeneration() after role omission: %v", err)
	}
	if loaded.ID != second.ID {
		t.Fatalf("active generation = %d, want %d", loaded.ID, second.ID)
	}

	downgraded := append(generationTestRoles(4, 5, 6), VerifiedRoleMetadata{
		Role:      "legacy-maintenance",
		Parents:   []string{"targets"},
		Version:   7,
		ExpiresAt: time.Date(2035, time.March, 20, 12, 0, 0, 0, time.UTC),
		Metadata:  []byte("legacy-maintenance-v7"),
	})
	if _, err := store.CommitGeneration(ctx, "soptraz-tools", second.ID, anchor, downgraded); !errors.Is(err, ErrRoleRollback) {
		t.Fatalf("reintroduced lower delegated role error = %v, want ErrRoleRollback", err)
	}
	afterReject, err := store.LoadActiveGeneration(ctx, "soptraz-tools")
	if err != nil {
		t.Fatalf("LoadActiveGeneration() after rejected reintroduction: %v", err)
	}
	if afterReject.ID != second.ID {
		t.Fatalf("rejected reintroduction changed active generation to %d", afterReject.ID)
	}
}

func TestRoleHighWaterCannotBeDeletedOrDowngradedThroughSQL(t *testing.T) {
	ctx := context.Background()
	store, _, anchor := openGenerationTestStore(t)
	if _, err := store.CommitGeneration(ctx, "soptraz-tools", 0, anchor, generationTestRoles(4, 5, 6)); err != nil {
		t.Fatalf("CommitGeneration() error = %v", err)
	}

	if _, err := store.db.ExecContext(ctx,
		"UPDATE role_high_water SET version = version - 1 WHERE repository_id = ? AND role_name = ?",
		"soptraz-tools",
		"timestamp",
	); err == nil {
		t.Fatal("direct SQL downgrade of role high-water unexpectedly succeeded")
	}
	if _, err := store.db.ExecContext(ctx,
		"DELETE FROM role_high_water WHERE repository_id = ? AND role_name = ?",
		"soptraz-tools",
		"timestamp",
	); err == nil {
		t.Fatal("direct SQL deletion of role high-water unexpectedly succeeded")
	}

	if _, err := store.LoadActiveGeneration(ctx, "soptraz-tools"); err != nil {
		t.Fatalf("LoadActiveGeneration() after rejected SQL mutations: %v", err)
	}
}

func TestLoadActiveGenerationDetectsTamperedHighWaterEvidenceForOmittedRole(t *testing.T) {
	ctx := context.Background()
	store, _, anchor := openGenerationTestStore(t)
	firstRoles := append(generationTestRoles(2, 3, 4), VerifiedRoleMetadata{
		Role:      "legacy-maintenance",
		Parents:   []string{"targets"},
		Version:   8,
		ExpiresAt: time.Date(2035, time.March, 20, 12, 0, 0, 0, time.UTC),
		Metadata:  []byte("legacy-maintenance-v8"),
	})
	first, err := store.CommitGeneration(ctx, "soptraz-tools", 0, anchor, firstRoles)
	if err != nil {
		t.Fatalf("first CommitGeneration() error = %v", err)
	}
	if _, err := store.CommitGeneration(ctx, "soptraz-tools", first.ID, anchor, generationTestRoles(3, 4, 5)); err != nil {
		t.Fatalf("second CommitGeneration() omitting role error = %v", err)
	}
	if _, err := store.db.ExecContext(ctx, "DROP TRIGGER generation_metadata_no_update"); err != nil {
		t.Fatalf("drop immutable trigger for corruption fixture: %v", err)
	}
	if _, err := store.db.ExecContext(ctx,
		"UPDATE generation_metadata SET metadata_json = ? "+
			"WHERE repository_id = ? AND generation_id = ? AND role_name = ?",
		[]byte("tampered-legacy-maintenance-v8"),
		"soptraz-tools",
		first.ID,
		"legacy-maintenance",
	); err != nil {
		t.Fatalf("tamper omitted source-role evidence: %v", err)
	}
	if _, err := store.LoadActiveGeneration(ctx, "soptraz-tools"); !errors.Is(err, ErrGenerationCorrupt) {
		t.Fatalf("LoadActiveGeneration() error = %v, want ErrGenerationCorrupt for omitted-role evidence", err)
	}
}

func TestGenerationCommitRollsBackAllRowsWhenActivationFails(t *testing.T) {
	ctx := context.Background()
	store, _, anchor := openGenerationTestStore(t)

	if _, err := store.db.ExecContext(ctx,
		"CREATE TRIGGER reject_active_generation BEFORE INSERT ON active_generations "+
			"BEGIN SELECT RAISE(ABORT, 'simulated active-generation pointer failure'); END",
	); err != nil {
		t.Fatalf("create activation failure trigger: %v", err)
	}

	if _, err := store.CommitGeneration(ctx, "soptraz-tools", 0, anchor, generationTestRoles(2, 2, 2)); err == nil {
		t.Fatal("CommitGeneration() succeeded despite forced activation failure")
	}

	activeID, err := store.ActiveGenerationID(ctx, "soptraz-tools")
	if err != nil {
		t.Fatalf("ActiveGenerationID() after failed activation: %v", err)
	}
	if activeID != 0 {
		t.Fatalf("active generation after failed activation = %d, want 0", activeID)
	}

	var generations, metadataRows, highWaterRows int
	for query, destination := range map[string]*int{
		"SELECT COUNT(*) FROM generations WHERE repository_id = ?":         &generations,
		"SELECT COUNT(*) FROM generation_metadata WHERE repository_id = ?": &metadataRows,
		"SELECT COUNT(*) FROM role_high_water WHERE repository_id = ?":     &highWaterRows,
	} {
		if err := store.db.QueryRowContext(ctx, query, "soptraz-tools").Scan(destination); err != nil {
			t.Fatalf("count rows after failed activation: %v", err)
		}
	}
	if generations != 0 || metadataRows != 0 || highWaterRows != 0 {
		t.Fatalf("partial generation escaped rollback: generations=%d metadata=%d high-water=%d",
			generations, metadataRows, highWaterRows)
	}
}

func TestGenerationCommitRollsBackWhenDatabasePageLimitReached(t *testing.T) {
	ctx := context.Background()
	store, _, anchor := openGenerationTestStore(t)

	// VACUUM removes reusable free pages so the page limit forces a genuine
	// SQLite SQLITE_FULL response instead of relying on a synthetic trigger.
	if _, err := store.db.ExecContext(ctx, "VACUUM"); err != nil {
		t.Fatalf("vacuum trust store before capacity test: %v", err)
	}
	var pageCount, freePages int
	if err := store.db.QueryRowContext(ctx, "PRAGMA page_count").Scan(&pageCount); err != nil {
		t.Fatalf("read page_count: %v", err)
	}
	if err := store.db.QueryRowContext(ctx, "PRAGMA freelist_count").Scan(&freePages); err != nil {
		t.Fatalf("read freelist_count: %v", err)
	}
	if pageCount < 1 || freePages != 0 {
		t.Fatalf("vacuum left unexpected database pages: page_count=%d freelist_count=%d", pageCount, freePages)
	}

	var appliedLimit int
	if err := store.db.QueryRowContext(ctx, fmt.Sprintf("PRAGMA max_page_count = %d", pageCount)).Scan(&appliedLimit); err != nil {
		t.Fatalf("set maximum database page count: %v", err)
	}
	if appliedLimit != pageCount {
		t.Fatalf("max_page_count = %d, want %d", appliedLimit, pageCount)
	}

	roles := generationTestRoles(2, 2, 2)
	roles[2].Metadata = bytes.Repeat([]byte("x"), MaxTargetsMetadataSize)
	if _, err := store.CommitGeneration(ctx, "soptraz-tools", 0, anchor, roles); err == nil {
		t.Fatal("CommitGeneration() succeeded despite the enforced SQLite page limit")
	} else if !strings.Contains(strings.ToLower(err.Error()), "full") {
		t.Fatalf("CommitGeneration() error = %v, want SQLite SQLITE_FULL", err)
	}

	activeID, err := store.ActiveGenerationID(ctx, "soptraz-tools")
	if err != nil {
		t.Fatalf("ActiveGenerationID() after SQLITE_FULL: %v", err)
	}
	if activeID != 0 {
		t.Fatalf("active generation after SQLITE_FULL = %d, want 0", activeID)
	}

	var generations, metadataRows, highWaterRows int
	for query, destination := range map[string]*int{
		"SELECT COUNT(*) FROM generations WHERE repository_id = ?":         &generations,
		"SELECT COUNT(*) FROM generation_metadata WHERE repository_id = ?": &metadataRows,
		"SELECT COUNT(*) FROM role_high_water WHERE repository_id = ?":     &highWaterRows,
	} {
		if err := store.db.QueryRowContext(ctx, query, "soptraz-tools").Scan(destination); err != nil {
			t.Fatalf("count rows after SQLITE_FULL: %v", err)
		}
	}
	if generations != 0 || metadataRows != 0 || highWaterRows != 0 {
		t.Fatalf("partial generation escaped SQLITE_FULL rollback: generations=%d metadata=%d high-water=%d",
			generations, metadataRows, highWaterRows)
	}
}
