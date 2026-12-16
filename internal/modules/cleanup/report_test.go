package cleanup

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type sourceFunc func(context.Context) SourceSnapshot

func (source sourceFunc) Snapshot(ctx context.Context) SourceSnapshot {
	return source(ctx)
}

func testSource(root string) Source {
	return sourceFunc(func(context.Context) SourceSnapshot {
		return SourceSnapshot{
			Platform: "test",
			Status:   statusAvailable,
			Roots:    []Root{{ID: "user-temp", Category: "user_temporary", Path: root}},
			Warnings: []Warning{},
		}
	})
}

func writeOldFile(t *testing.T, path string, size int, now time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(path, make([]byte, size), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	old := now.Add(-MinimumAge - time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatalf("Chtimes: %v", err)
	}
}

func TestCollectFindsOnlyOldRegularFilesAndReportsMeasuredSize(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	writeOldFile(t, filepath.Join(root, "nested", "old-cache.tmp"), 1234, now)
	if err := os.WriteFile(filepath.Join(root, "recent.tmp"), []byte("recent"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "empty.tmp"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	futurePath := filepath.Join(root, "future.tmp")
	if err := os.WriteFile(futurePath, []byte("future"), 0o600); err != nil {
		t.Fatal(err)
	}
	future := now.Add(time.Hour)
	if err := os.Chtimes(futurePath, future, future); err != nil {
		t.Fatal(err)
	}

	report := Collect(context.Background(), testSource(root), now)
	if report.Status != statusAvailable {
		t.Fatalf("status = %q, want available; warnings=%+v", report.Status, report.Warnings)
	}
	if report.CandidateCount != 1 || len(report.Candidates) != 1 {
		t.Fatalf("candidate count = %d, candidates=%+v", report.CandidateCount, report.Candidates)
	}
	candidate := report.Candidates[0]
	if candidate.RelativePath != "nested/old-cache.tmp" || candidate.SizeBytes != 1234 {
		t.Fatalf("candidate = %+v", candidate)
	}
	if report.PotentialBytes != 1234 || report.MutationsApplied || report.ExecutionEnabled {
		t.Fatalf("unexpected report totals or permissions: %+v", report)
	}
	if filepath.IsAbs(candidate.RelativePath) || candidate.ID == "" {
		t.Fatalf("candidate exposes an absolute path or no stable ID: %+v", candidate)
	}
}

func TestCollectSkipsSymlinksAndDoesNotFollowOutsideRoot(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	writeOldFile(t, filepath.Join(outside, "outside.tmp"), 999, now)
	link := filepath.Join(root, "external")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlink is not available in this test environment: %v", err)
	}
	report := Collect(context.Background(), testSource(root), now)
	if report.CandidateCount != 0 || report.PotentialBytes != 0 {
		t.Fatalf("scanner followed a symlink: %+v", report)
	}
	if report.ExcludedEntries == 0 {
		t.Fatalf("symlink exclusion was not counted: %+v", report)
	}
}

func TestCollectRejectsSymlinkRoot(t *testing.T) {
	target := t.TempDir()
	parent := t.TempDir()
	link := filepath.Join(parent, "root-link")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink is not available in this test environment: %v", err)
	}
	report := Collect(context.Background(), testSource(link), time.Now().UTC())
	if report.RootsInspected != 0 || report.CandidateCount != 0 {
		t.Fatalf("scanner accepted a symlink root: %+v", report)
	}
	if report.Status != statusPartial {
		t.Fatalf("status = %q, want partial for rejected root", report.Status)
	}
}

func TestCollectMarksEntryLimitPartial(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	for index := 0; index < 4; index++ {
		writeOldFile(t, filepath.Join(root, string(rune('a'+index))+".tmp"), index+1, now)
	}
	report := Report{SchemaVersion: SchemaVersion, GeneratedAt: now, Platform: "test", Status: statusAvailable, Roots: []RootSummary{}, Candidates: []Candidate{}, Warnings: []Warning{}}
	state := scanState{
		report:    &report,
		options:   scanOptions{maxDepth: MaxDepth, maxEntries: 1, maxCandidates: MaxCandidates, minimumAge: MinimumAge},
		now:       now,
		warningBy: map[string]struct{}{},
	}
	rootValue := Root{ID: "user-temp", Category: "user_temporary", Path: root}
	canonical, err := validateRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := state.walk(context.Background(), rootValue, canonical, canonical, 0); err != nil {
		t.Fatalf("walk: %v", err)
	}
	if !report.Truncated || report.Status != statusPartial {
		t.Fatalf("limit did not mark report partial: %+v", report)
	}
}

func TestCollectDoesNotMarkExactEntryLimitAsTruncated(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	writeOldFile(t, filepath.Join(root, "first.tmp"), 11, now)
	writeOldFile(t, filepath.Join(root, "second.tmp"), 13, now)

	options := defaultScanOptions
	options.maxEntries = 2
	report := collectWithOptions(context.Background(), testSource(root), now, options)
	if report.Status != statusAvailable || report.Truncated {
		t.Fatalf("exact entry limit was incorrectly reported as partial: %+v", report)
	}
	if report.InspectedEntries != 2 || report.CandidateCount != 2 || report.PotentialBytes != 24 {
		t.Fatalf("exact-fit totals = %+v", report)
	}
}

func TestCollectReportsPermissionDeniedDirectoryAsPartial(t *testing.T) {
	root := t.TempDir()
	canonicalRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	nested := filepath.Join(canonicalRoot, "restricted")
	writeOldFile(t, filepath.Join(nested, "old.tmp"), 32, now)

	options := defaultScanOptions
	options.openDirectory = func(path string) (*os.File, error) {
		if path == nested {
			return nil, os.ErrPermission
		}
		return os.Open(path)
	}
	report := collectWithOptions(context.Background(), testSource(root), now, options)
	if report.Status != statusPartial || len(report.Roots) != 1 || report.Roots[0].Status != statusPartial {
		t.Fatalf("permission failure was not reported as partial: %+v", report)
	}
	if report.CandidateCount != 0 {
		t.Fatalf("scanner returned candidates from an inaccessible directory: %+v", report.Candidates)
	}
	if !hasWarning(report.Warnings, "cleanup_directory_open_failed") {
		t.Fatalf("missing directory-open warning: %+v", report.Warnings)
	}
	if report.MutationsApplied || report.ExecutionEnabled {
		t.Fatal("permission failure must not enable mutations or execution")
	}
}

func TestCollectReportsPartialRootCoverageAtDepthLimit(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	deep := root
	for index := 0; index <= MaxDepth; index++ {
		deep = filepath.Join(deep, "level-"+string(rune('a'+index)))
		if err := os.Mkdir(deep, 0o700); err != nil {
			t.Fatalf("Mkdir: %v", err)
		}
	}
	writeOldFile(t, filepath.Join(deep, "not-reached.tmp"), 64, now)

	report := Collect(context.Background(), testSource(root), now)
	if !report.Truncated || report.Status != statusPartial {
		t.Fatalf("expected a truncated partial report, got %+v", report)
	}
	if len(report.Roots) != 1 || report.Roots[0].Status != statusPartial {
		t.Fatalf("root coverage status = %+v, want one partial root", report.Roots)
	}
	if report.CandidateCount != 0 {
		t.Fatalf("scanner reached content beyond the configured depth: %+v", report.Candidates)
	}
}

func TestCollectMarksDirectoryUnavailableDuringTraversalPartial(t *testing.T) {
	root := t.TempDir()
	canonicalRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	nested := filepath.Join(canonicalRoot, "vanishing")
	writeOldFile(t, filepath.Join(nested, "old.tmp"), 80, now)

	options := defaultScanOptions
	options.beforeDirectoryOpen = func(path string) {
		if path == nested {
			if err := os.RemoveAll(path); err != nil {
				t.Fatalf("RemoveAll during scan: %v", err)
			}
		}
	}
	report := collectWithOptions(context.Background(), testSource(root), now, options)
	if report.Status != statusPartial || len(report.Roots) != 1 || report.Roots[0].Status != statusPartial {
		t.Fatalf("disappearing directory was not reported as partial: %+v", report)
	}
	if report.CandidateCount != 0 {
		t.Fatalf("scanner returned candidates from an unavailable directory: %+v", report.Candidates)
	}
	if !hasWarning(report.Warnings, "cleanup_directory_open_failed") {
		t.Fatalf("missing directory-open warning: %+v", report.Warnings)
	}
	if report.MutationsApplied || report.ExecutionEnabled {
		t.Fatal("directory failure must not enable mutations or execution")
	}
}

func TestCollectMarksChangedFilePartialAndExcludesIt(t *testing.T) {
	root := t.TempDir()
	canonicalRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	path := filepath.Join(canonicalRoot, "changing.tmp")
	writeOldFile(t, path, 64, now)

	mutated := false
	options := defaultScanOptions
	options.beforeFileRecheck = func(candidatePath string) {
		if candidatePath == path && !mutated {
			mutated = true
			if err := os.WriteFile(candidatePath, make([]byte, 128), 0o600); err != nil {
				t.Fatalf("WriteFile during scan: %v", err)
			}
		}
	}
	report := collectWithOptions(context.Background(), testSource(root), now, options)
	if !mutated {
		t.Fatal("test did not mutate the candidate between metadata checks")
	}
	if report.Status != statusPartial || len(report.Roots) != 1 || report.Roots[0].Status != statusPartial {
		t.Fatalf("changed file was not reported as partial: %+v", report)
	}
	if report.CandidateCount != 0 || report.PotentialBytes != 0 {
		t.Fatalf("changed file was included in candidate totals: %+v", report)
	}
	if !hasWarning(report.Warnings, "cleanup_file_identity_changed") {
		t.Fatalf("missing changed-file warning: %+v", report.Warnings)
	}
	if report.MutationsApplied || report.ExecutionEnabled {
		t.Fatal("changed-file report must remain read-only")
	}
}

func hasWarning(warnings []Warning, code string) bool {
	for _, warning := range warnings {
		if warning.Code == code {
			return true
		}
	}
	return false
}

func TestCollectHonorsCancelledContext(t *testing.T) {
	root := t.TempDir()
	writeOldFile(t, filepath.Join(root, "old.tmp"), 20, time.Now().UTC())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	report := Collect(ctx, testSource(root), time.Now().UTC())
	if report.Status != statusPartial {
		t.Fatalf("status = %q, want partial", report.Status)
	}
	if report.MutationsApplied || report.ExecutionEnabled {
		t.Fatal("cancelled cleanup report must remain read-only")
	}
}

func TestCollectRejectsUnapprovedRootCategory(t *testing.T) {
	root := t.TempDir()
	source := sourceFunc(func(context.Context) SourceSnapshot {
		return SourceSnapshot{Platform: "test", Status: statusAvailable, Roots: []Root{{ID: "user-temp", Category: "user_cache", Path: root}}}
	})
	report := Collect(context.Background(), source, time.Now().UTC())
	if report.RootsInspected != 0 || report.CandidateCount != 0 || report.Status != statusPartial {
		t.Fatalf("unapproved category was not rejected: %+v", report)
	}
}

func TestValidateRootReturnsCanonicalPathForAllowedAncestorAlias(t *testing.T) {
	root := t.TempDir()
	expected, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := validateRoot(root)
	if err != nil {
		t.Fatalf("validateRoot rejected an otherwise safe temporary root: %v", err)
	}
	if canonical != expected {
		t.Fatalf("canonical root = %q, want %q", canonical, expected)
	}
}
