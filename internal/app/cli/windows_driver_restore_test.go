package cli

import (
	"bytes"
	"runtime"
	"strings"
	"testing"
)

func TestWindowsDriverRestoreRejectsInvalidArguments(t *testing.T) {
	validBundle := "/tmp/driver-backup"
	validINF := "Display/driver.inf"
	cases := [][]string{
		{"windows-driver-restore"},
		{"windows-driver-restore", "--bundle", validBundle},
		{"windows-driver-restore", "--bundle", validBundle, "--package", validINF},
		{"windows-driver-restore", "--bundle", "relative", "--package", validINF, "--confirm"},
		{"windows-driver-restore", "--bundle", validBundle, "--package"},
		{"windows-driver-restore", "--bundle", validBundle, "--package", validINF, "--confirm", "--confirm"},
		{"windows-driver-restore", "--bundle", validBundle, "--package", validINF, "--json", "--json"},
		{"windows-driver-restore", "--bundle", validBundle, "--package", validINF, "--unknown"},
	}
	for _, args := range cases {
		t.Run(strings.Join(args[1:], "_"), func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := runWindowsDriverRestore(args, &stdout, &stderr); code != 2 {
				t.Fatalf("args %v returned %d, want 2; stdout=%q stderr=%q", args, code, stdout.String(), stderr.String())
			}
		})
	}
}

func TestWindowsDriverRestoreIsWindowsOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("native PnPUtil restore runs only on Windows")
	}
	var stdout, stderr bytes.Buffer
	args := []string{
		"windows-driver-restore",
		"--bundle", "/tmp/driver-backup",
		"--package", "Display/driver.inf",
		"--confirm", "--json",
	}
	if code := runWindowsDriverRestore(args, &stdout, &stderr); code != 1 {
		t.Fatalf("non-Windows code = %d, want 1", code)
	}
	if !strings.Contains(stdout.String(), "blocked") ||
		!strings.Contains(stdout.String(), "device_installation_confirmed") {
		t.Fatalf("unexpected non-Windows response: %s", stdout.String())
	}
}
