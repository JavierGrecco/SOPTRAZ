package sqlitetuf

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestDatabasePathReturnsCanonicalOpenPath(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "nested", "catalog-trust.sqlite")
	store, err := Open(context.Background(), path)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer store.Close()

	gotInfo, err := os.Stat(store.DatabasePath())
	if err != nil {
		t.Fatalf("stat DatabasePath(): %v", err)
	}
	wantInfo, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat original database path: %v", err)
	}
	if !os.SameFile(gotInfo, wantInfo) {
		t.Fatalf("DatabasePath() = %q, want a path to the same SQLite file as %q", store.DatabasePath(), path)
	}
	if !filepath.IsAbs(store.DatabasePath()) {
		t.Fatalf("DatabasePath() = %q, want an absolute path", store.DatabasePath())
	}
}

func TestNilStoreDatabasePathIsEmpty(t *testing.T) {
	var store *Store
	if got := store.DatabasePath(); got != "" {
		t.Fatalf("nil Store.DatabasePath() = %q, want empty", got)
	}
}
