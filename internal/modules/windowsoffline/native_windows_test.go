//go:build windows

package windowsoffline

import (
	"context"
	"testing"
	"time"
)

func TestWindowsNativeDiscoverySmokeReadOnly(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	report := Collect(ctx, NewNativeSource())
	if report.Status != StatusAvailable && report.Status != StatusPartial && report.Status != StatusUnavailable {
		t.Fatalf("unexpected native discovery status: %s", report.Status)
	}
	if report.MutationsApplied || report.DiskWritesEnabled || report.ToolsInvoked {
		t.Fatal("native discovery must remain read-only")
	}
	if report.VolumeCount != len(report.Volumes) || report.InstallationCount != len(report.Installations) {
		t.Fatalf("report counts do not match returned items: %#v", report)
	}
}

func TestParseWindowsDriveLettersOnlyReturnsRootLetters(t *testing.T) {
	input := []uint16{'C', ':', '\\', 0, 'D', ':', '\\', 0, 'M', 'o', 'u', 'n', 't', 0, 0}
	got, err := parseWindowsDriveLetters(input)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "C:" || got[1] != "D:" {
		t.Fatalf("drive letters = %#v, want [C: D:]", got)
	}
}

func TestParseWindowsDriveLettersRejectsUnterminatedData(t *testing.T) {
	if _, err := parseWindowsDriveLetters([]uint16{'C', ':', '\\'}); err == nil {
		t.Fatal("unterminated MULTI_SZ accepted")
	}
}
