package cli

import (
	"bytes"
	"runtime"
	"strings"
	"testing"
)

func TestWindowsDriverBackupRejectsInvalidArguments(t *testing.T) {
	cases := [][]string{
		{"windows-driver-backup"},
		{"windows-driver-backup", "--select", "win-abc"},
		{"windows-driver-backup", "--select", "win-" + strings.Repeat("a", 64)},
		{"windows-driver-backup", "--select", "win-" + strings.Repeat("a", 64), "--destination"},
		{"windows-driver-backup", "--select", "win-" + strings.Repeat("a", 64), "--destination", "relative"},
		{"windows-driver-backup", "--select", "win-" + strings.Repeat("a", 64), "--destination", "/tmp", "--destination-scope", "unknown"},
		{"windows-driver-backup", "--select", "win-" + strings.Repeat("a", 64), "--select", "win-" + strings.Repeat("b", 64), "--destination", "/tmp"},
		{"windows-driver-backup", "--select", "win-" + strings.Repeat("a", 64), "--destination", "/tmp", "--json", "--json"},
		{"windows-driver-backup", "--unknown"},
	}
	for _, args := range cases {
		t.Run(strings.Join(args[1:], "_"), func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := runWindowsDriverBackup(args, &stdout, &stderr); code != 2 {
				t.Fatalf("args %v returned %d, want 2; stdout=%q stderr=%q", args, code, stdout.String(), stderr.String())
			}
		})
	}
}

func TestWindowsDriverBackupIsWindowsOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("native DISM export is exercised by Windows CI")
	}
	var stdout, stderr bytes.Buffer
	args := []string{
		"windows-driver-backup",
		"--select", "win-" + strings.Repeat("a", 64),
		"--destination", "/tmp",
		"--destination-scope", "other-partition",
		"--json",
	}
	if code := runWindowsDriverBackup(args, &stdout, &stderr); code != 1 {
		t.Fatalf("non-Windows code = %d, want 1", code)
	}
	if !strings.Contains(stdout.String(), "blocked") ||
		!strings.Contains(stdout.String(), "driver_installation_enabled") {
		t.Fatalf("unexpected non-Windows JSON response: %s", stdout.String())
	}
}
