//go:build darwin && cgo

package darwinaclprobe

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDescriptorProbeDistinguishesAbsentFromExplicitEmptyACL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "acl-fixture")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatalf("create fresh ACL fixture: %v", err)
	}
	defer file.Close()

	state, err := Inspect(file)
	if err != nil {
		t.Fatalf("inspect fresh file ACL property: %v", err)
	}
	if state != StateAbsent {
		t.Fatalf("fresh file ACL state = %s, want absent; runner fixture inherited an ACL or platform semantics differ", state)
	}

	if err := setEmptyExtendedACLForTest(file); err != nil {
		t.Fatalf("attach explicit zero-entry ACL to fixture: %v", err)
	}
	state, err = Inspect(file)
	if err != nil {
		t.Fatalf("inspect explicit empty ACL property: %v", err)
	}
	if state != StatePresent {
		t.Fatalf("explicit zero-entry ACL state = %s, want present", state)
	}
}

func TestInspectRejectsNilFile(t *testing.T) {
	if _, err := Inspect(nil); err != ErrInvalidFile {
		t.Fatalf("Inspect(nil) error = %v, want %v", err, ErrInvalidFile)
	}
}
