//go:build darwin && !cgo

package darwinaclprobe

import (
	"errors"
	"os"
	"testing"
)

func TestDarwinWithoutCGOACLProbeFailsClosed(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "acl-probe-*")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	state, err := Inspect(file)
	if state != StateUnknown || !errors.Is(err, ErrACLInspectionUnavailable) {
		t.Fatalf("Inspect without cgo = (%s, %v), want (unknown, unavailable)", state, err)
	}
}
