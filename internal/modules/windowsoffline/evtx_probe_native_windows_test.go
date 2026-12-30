//go:build windows

package windowsoffline

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestWindowsEVTXProbeRejectsFinalReparsePoint(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "target.evtx")
	if err := os.WriteFile(target, make([]byte, 4096), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, EVTXProbeFixtureName)
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("Windows symlink creation is unavailable in this runner: %v", err)
	}

	report := ProbeOfflineEVTX(context.Background(), NewNativeEVTXProbeSource(), link)
	if report.APIAvailable || report.QuerySucceeded {
		t.Fatalf("probe proceeded through final reparse point: %+v", report)
	}
	if report.ErrorStage != "fixture_validation" || report.Status != EVTXProbeUnavailable {
		t.Fatalf("reparse point was not rejected explicitly: %+v", report)
	}
}

func TestWindowsEVTXProbeOptionalWinPEFixtureSmoke(t *testing.T) {
	fixture := os.Getenv("SOPTRAZ_TEST_EVTX_FIXTURE")
	if fixture == "" {
		t.Skip("set SOPTRAZ_TEST_EVTX_FIXTURE to a benign soptraz-probe.evtx fixture for a native API smoke test")
	}
	report := ProbeOfflineEVTX(context.Background(), NewNativeEVTXProbeSource(), fixture)
	if report.Status != EVTXProbeAvailable {
		t.Fatalf("EvtQueryFilePath probe status = %q: %+v", report.Status, report)
	}
}
