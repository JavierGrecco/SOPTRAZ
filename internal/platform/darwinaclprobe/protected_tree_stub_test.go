//go:build !darwin || !cgo

package darwinaclprobe

import (
	"errors"
	"testing"
)

func TestProtectedTreeInspectionUnavailableOutsideDarwinCGO(t *testing.T) {
	path, err := InspectProtectedTree("/tmp/example-tool")
	if path != "" || !errors.Is(err, ErrProtectedTreeUnavailable) {
		t.Fatalf("InspectProtectedTree() = (%q, %v), want empty path and unavailable", path, err)
	}
}

func TestProtectedDirectoryInspectionUnavailableOutsideDarwinCGO(t *testing.T) {
	path, err := InspectProtectedDirectoryTree("/tmp/managed-root")
	if path != "" || !errors.Is(err, ErrProtectedTreeUnavailable) {
		t.Fatalf("InspectProtectedDirectoryTree() = (%q, %v), want empty path and unavailable", path, err)
	}
}
