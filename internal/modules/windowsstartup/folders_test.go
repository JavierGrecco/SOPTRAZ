package windowsstartup

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestScanStartupFolderListsOnlyTopLevelRegularFiles(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"Browser.lnk", "cleanup.PS1", "monitor.exe", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("contents must not be read"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	nested := filepath.Join(root, "nested")
	if err := os.Mkdir(nested, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nested, "hidden.exe"), []byte("not enumerated"), 0o600); err != nil {
		t.Fatal(err)
	}
	entries, inspected, missing, truncated, warnings := scanStartupFolder(context.Background(), root, "current_user", MaxStartupFolderEntries)
	if !inspected || missing || truncated || len(warnings) != 0 {
		t.Fatalf("unexpected scan state: inspected=%v missing=%v truncated=%v warnings=%#v", inspected, missing, truncated, warnings)
	}
	if len(entries) != 4 {
		t.Fatalf("got %d top-level files, want 4: %#v", len(entries), entries)
	}
	kinds := map[string]string{}
	for _, entry := range entries {
		kinds[entry.Name] = entry.Kind
		if entry.Source != "startup_folder" || entry.Scope != "current_user" || entry.RegistryView != "not_applicable" {
			t.Errorf("unexpected startup folder entry metadata: %#v", entry)
		}
	}
	for name, want := range map[string]string{
		"Browser.lnk": "startup_shortcut",
		"cleanup.PS1": "startup_script",
		"monitor.exe": "startup_executable",
		"notes.txt":   "startup_file",
	} {
		if got := kinds[name]; got != want {
			t.Errorf("%s kind = %q, want %q", name, got, want)
		}
	}
	if _, exists := kinds["hidden.exe"]; exists {
		t.Fatal("scanner descended into a subdirectory")
	}
}

func TestScanStartupFolderDoesNotFollowSymbolicLinks(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	target := filepath.Join(outside, "payload.exe")
	if err := os.WriteFile(target, []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(root, "linked.exe")); err != nil {
		t.Skipf("symbolic links unavailable in this test environment: %v", err)
	}
	entries, inspected, _, _, warnings := scanStartupFolder(context.Background(), root, "machine", MaxStartupFolderEntries)
	if !inspected || len(warnings) != 0 {
		t.Fatalf("unexpected scan state: inspected=%v warnings=%#v", inspected, warnings)
	}
	if len(entries) != 0 {
		t.Fatalf("scanner followed or included a symbolic link: %#v", entries)
	}
}

func TestScanStartupFolderMissingAndBounded(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	entries, inspected, wasMissing, truncated, warnings := scanStartupFolder(context.Background(), missing, "current_user", 10)
	if inspected || !wasMissing || truncated || len(entries) != 0 || len(warnings) != 0 {
		t.Fatal("missing folder not represented correctly")
	}
	root := t.TempDir()
	for _, name := range []string{"a.lnk", "b.exe", "c.ps1"} {
		if err := os.WriteFile(filepath.Join(root, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	entries, inspected, wasMissing, truncated, warnings = scanStartupFolder(context.Background(), root, "machine", 2)
	if !inspected || wasMissing || !truncated || len(entries) != 2 || len(warnings) == 0 {
		t.Fatalf("bounded scan mismatch: inspected=%v missing=%v truncated=%v entries=%d warnings=%#v", inspected, wasMissing, truncated, len(entries), warnings)
	}
}

func TestScanStartupFolderRejectsInvalidScopeAndZeroLimit(t *testing.T) {
	root := t.TempDir()
	entries, inspected, missing, truncated, warnings := scanStartupFolder(context.Background(), root, "all_users", 10)
	if inspected || missing || truncated || len(entries) != 0 || len(warnings) == 0 {
		t.Fatal("invalid scope should fail closed")
	}
	_, _, _, truncated, warnings = scanStartupFolder(context.Background(), root, "machine", 0)
	if !truncated || len(warnings) == 0 {
		t.Fatal("zero remaining capacity should be disclosed")
	}
}
