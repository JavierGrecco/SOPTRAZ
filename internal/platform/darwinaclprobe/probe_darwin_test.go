//go:build darwin && cgo

package darwinaclprobe

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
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

func removeACLOrSkip(t *testing.T, file *os.File) {
	t.Helper()
	if err := removeACLForTest(file); err != nil {
		if errors.Is(err, syscall.EOPNOTSUPP) || errors.Is(err, syscall.ENOTSUP) {
			t.Skipf("filesystem cannot create a no-ACL fixture using filesec: %v", err)
		}
		t.Fatalf("remove inherited ACL from temporary fixture %s: %v", file.Name(), err)
	}
}

func compareDescriptorWithRawFilesec(t *testing.T, file *os.File, state State) {
	t.Helper()
	found, count, err := rawACLCountForTest(file)
	if err != nil {
		t.Logf("raw filesec xattr is not readable on this filesystem: %v", err)
		return
	}
	rawHasACL := found && count != ^uint32(0) // KAUTH_FILESEC_NOACL
	if rawHasACL != (state == StatePresent) {
		t.Fatalf("descriptor ACL state=%s disagrees with raw filesec found=%t entryCount=%d", state, found, count)
	}
	t.Logf("raw filesec: found=%t entryCount=%d descriptorState=%s", found, count, state)
}

func TestDescriptorProbeDistinguishesAbsentFromPresentACL(t *testing.T) {
	dirPath := t.TempDir()
	dir, err := os.Open(dirPath)
	if err != nil {
		t.Fatalf("open temporary directory: %v", err)
	}
	defer dir.Close()
	removeACLOrSkip(t, dir)
	requireACLState(t, dir, StateAbsent)

	path := filepath.Join(dirPath, "acl-fixture")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatalf("create fresh ACL fixture: %v", err)
	}
	defer file.Close()
	removeACLOrSkip(t, file)
	requireACLState(t, file, StateAbsent)
	compareDescriptorWithRawFilesec(t, file, StateAbsent)

	// An explicit zero-entry ACL may be canonicalized to no ACL by a
	// filesystem. Compare the descriptor result with the raw security
	// attribute rather than assuming every filesystem persists this state.
	if err := setEmptyExtendedACLForTest(file); err != nil {
		t.Fatalf("attach explicit zero-entry ACL to fixture: %v", err)
	}
	emptyState, err := Inspect(file)
	if err != nil {
		t.Fatalf("inspect ACL after setting zero-entry ACL: %v", err)
	}
	compareDescriptorWithRawFilesec(t, file, emptyState)
	t.Logf("zero-entry ACL state after filesystem update: %s", emptyState)

	// A non-empty owner ACE is the positive control: it must be visible
	// through the same descriptor-bound filesec property query.
	if err := setOwnerReadACLForTest(file); err != nil {
		t.Fatalf("attach owner read-data ACL to fixture: %v", err)
	}
	requireACLState(t, file, StatePresent)
	compareDescriptorWithRawFilesec(t, file, StatePresent)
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
