//go:build darwin && cgo

package darwinaclprobe

import (
	"os"
	"path/filepath"
	"testing"
)

func requireACLState(t *testing.T, file *os.File, want State) {
	t.Helper()
	got, err := Inspect(file)
	if err != nil {
		t.Fatalf("inspect %s ACL property: %v", file.Name(), err)
	}
	if got != want {
		t.Fatalf("%s ACL state = %s, want %s", file.Name(), got, want)
	}
}

func TestDescriptorProbeDistinguishesAbsentFromExplicitEmptyACL(t *testing.T) {
	dirPath := t.TempDir()
	dir, err := os.Open(dirPath)
	if err != nil {
		t.Fatalf("open temporary directory: %v", err)
	}
	defer dir.Close()
	requireACLState(t, dir, StateAbsent)

	path := filepath.Join(dirPath, "acl-fixture")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatalf("create fresh ACL fixture: %v", err)
	}
	defer file.Close()
	requireACLState(t, file, StateAbsent)

	if err := setEmptyExtendedACLForTest(file); err != nil {
		t.Fatalf("attach explicit zero-entry ACL to fixture: %v", err)
	}
	requireACLState(t, file, StatePresent)
}

func TestInspectClosedDescriptorFailsClosed(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "closed-acl-probe-*")
	if err != nil {
		t.Fatalf("create temporary file: %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("close temporary file: %v", err)
	}

	state, err := Inspect(file)
	if err == nil {
		t.Fatal("Inspect on a closed descriptor unexpectedly succeeded")
	}
	if state != StateUnknown {
		t.Fatalf("closed descriptor ACL state = %s, want unknown", state)
	}
}

func TestInspectRejectsNilFile(t *testing.T) {
	if _, err := Inspect(nil); err != ErrInvalidFile {
		t.Fatalf("Inspect(nil) error = %v, want %v", err, ErrInvalidFile)
	}
}
