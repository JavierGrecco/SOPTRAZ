package cli

import (
	"bytes"
	"runtime"
	"strings"
	"testing"
)

func TestWindowsOfflineEVTXRejectsInvalidArguments(t *testing.T) {
	var stdout, stderr bytes.Buffer
	for _, args := range [][]string{
		{"windows-offline-evtx"},
		{"windows-offline-evtx", "--select"},
		{"windows-offline-evtx", "--select", "id"},
		{"windows-offline-evtx", "--select", "id", "--channel"},
		{"windows-offline-evtx", "--select", "id", "--channel", "System", "--select", "other"},
		{"windows-offline-evtx", "--select", "id", "--channel", "System", "--json", "--json"},
		{"windows-offline-evtx", "--unknown"},
	} {
		stdout.Reset()
		stderr.Reset()
		if code := runWindowsOfflineEVTX(args, &stdout, &stderr); code != 2 {
			t.Errorf("args %v code=%d, want 2; stderr=%q", args, code, stderr.String())
		}
	}
}

func TestWindowsOfflineEVTXIsWindowsOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("native selected offline EVTX staging is exercised on Windows CI")
	}
	var stdout, stderr bytes.Buffer
	code := runWindowsOfflineEVTX(
		[]string{"windows-offline-evtx", "--select", "win-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "--channel", "System"},
		&stdout, &stderr,
	)
	if code != 2 || !strings.Contains(stderr.String(), "Windows o WinPE") {
		t.Fatalf("unexpected result code=%d error=%q", code, stderr.String())
	}
}
