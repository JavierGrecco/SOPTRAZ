package cli

import (
	"bytes"
	"runtime"
	"strings"
	"testing"
)

func TestWindowsDriverRestoreOfflineRejectsInvalidArguments(t *testing.T) {
	validBundle := "/tmp/driver-backup"
	validID := "win-" + strings.Repeat("b", 64)
	validINF := "Display/driver.inf"
	cases := [][]string{
		{"windows-driver-restore-offline"},
		{"windows-driver-restore-offline", "--select", validID},
		{"windows-driver-restore-offline", "--select", validID, "--bundle", validBundle},
		{"windows-driver-restore-offline", "--select", validID, "--bundle", validBundle, "--package", validINF},
		{"windows-driver-restore-offline", "--select", validID, "--bundle", "relative", "--package", validINF, "--confirm"},
		{"windows-driver-restore-offline", "--select", validID, "--bundle", validBundle, "--package", validINF, "--confirm", "--confirm"},
		{"windows-driver-restore-offline", "--select", validID, "--bundle", validBundle, "--package", validINF, "--bundle-scope", "unknown", "--confirm"},
		{"windows-driver-restore-offline", "--select", validID, "--bundle", validBundle, "--package", validINF, "--json", "--json"},
		{"windows-driver-restore-offline", "--select", validID, "--bundle", validBundle, "--package", validINF, "--confirm", "--unknown"},
	}
	for _, args := range cases {
		t.Run(strings.Join(args[1:], "_"), func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := runWindowsDriverRestoreOffline(args, &stdout, &stderr); code != 2 {
				t.Fatalf("args %v returned %d, want 2; stdout=%q stderr=%q", args, code, stdout.String(), stderr.String())
			}
		})
	}
}

func TestWindowsDriverRestoreOfflineIsWindowsOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("native DISM offline restore runs only on Windows/WinPE")
	}
	var stdout, stderr bytes.Buffer
	args := []string{
		"windows-driver-restore-offline",
		"--select", "win-" + strings.Repeat("b", 64),
		"--bundle", "/tmp/driver-backup",
		"--package", "Display/driver.inf",
		"--confirm", "--json",
	}
	if code := runWindowsDriverRestoreOffline(args, &stdout, &stderr); code != 1 {
		t.Fatalf("non-Windows code = %d, want 1", code)
	}
	if !strings.Contains(stdout.String(), "blocked") ||
		!strings.Contains(stdout.String(), "device_activation_confirmed") ||
		!strings.Contains(stdout.String(), "operating_system_boot_verified") {
		t.Fatalf("unexpected non-Windows response: %s", stdout.String())
	}
}
