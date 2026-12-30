//go:build windows

package windowsoffline

import "testing"

func TestWindowsEVTXProbeAcceptsLocalAbsolutePaths(t *testing.T) {
	for _, path := range []string{
		`C:\SOPTRAZ\soptraz-probe.evtx`,
		`\\?\Volume{01234567-89AB-CDEF-0123-456789ABCDEF}\SOPTRAZ\soptraz-probe.evtx`,
	} {
		if err := validateEVTXProbeFixturePath(path); err != nil {
			t.Errorf("local absolute fixture path %q rejected: %v", path, err)
		}
	}
}

func TestWindowsEVTXProbeRejectsUNCFixturePath(t *testing.T) {
	path := `\\server\share\soptraz-probe.evtx`
	if err := validateEVTXProbeFixturePath(path); err == nil {
		t.Fatal("network UNC fixture path was accepted")
	}
}
