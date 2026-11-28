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

	want, err := filepath.Abs(path)
	if err != nil {
		t.Fatalf("filepath.Abs(): %v", err)
	}
	if got := store.DatabasePath(); got != filepath.Clean(want) {
		t.Fatalf("DatabasePath() = %q, want %q", got, filepath.Clean(want))
	}
}

func TestNilStoreDatabasePathIsEmpty(t *testing.T) {
	var store *Store
	if got := store.DatabasePath(); got != "" {
		t.Fatalf("nil Store.DatabasePath() = %q, want empty", got)
	}
}
