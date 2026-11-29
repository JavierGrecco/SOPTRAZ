//go:build !darwin

package darwinaclprobe

import (
	"os"
	"testing"
)

func TestNonDarwinACLProbeFailsClosed(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "acl-probe-*")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	state, err := Inspect(file)
	if state != StateUnknown || err != ErrACLInspectionUnavailable {
		t.Fatalf("Inspect on non-macOS = (%s, %v), want (unknown, unavailable)", state, err)
	}
}
