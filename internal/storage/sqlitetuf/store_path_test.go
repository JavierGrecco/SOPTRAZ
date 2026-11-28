package sqlitetuf

import (
	"context"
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

	canonicalParent, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		t.Fatalf("filepath.EvalSymlinks(parent): %v", err)
	}
	want := filepath.Join(canonicalParent, filepath.Base(path))
	if got := store.DatabasePath(); got != filepath.Clean(want) {
		t.Fatalf("DatabasePath() = %q, want canonical path %q", got, filepath.Clean(want))
	}
}

func TestNilStoreDatabasePathIsEmpty(t *testing.T) {
	var store *Store
	if got := store.DatabasePath(); got != "" {
		t.Fatalf("nil Store.DatabasePath() = %q, want empty", got)
	}
}
