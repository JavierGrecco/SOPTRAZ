package cli

import (
	"bytes"
	"strings"
	"testing"
)

func TestWindowsMigrationPlanHelpIsAvailableOnEveryPlatform(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := runWindowsMigrationPlan([]string{"windows-migration-plan", "--help"}, &stdout, &stderr); code != 0 {
		t.Fatalf("help exit code=%d stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "--bundle") ||
		!strings.Contains(stdout.String(), "Solo lectura") {
		t.Fatalf("help output omits the read-only contract: %q", stdout.String())
	}
}

func TestWindowsMigrationPlanRejectsRelativeBundlePath(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := runWindowsMigrationPlan([]string{"windows-migration-plan", "--bundle", "relative"}, &stdout, &stderr); code != 2 {
		t.Fatalf("relative bundle exit code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
}

func TestWindowsMigrationPlanRejectsDuplicateAndUnknownOptions(t *testing.T) {
	for _, args := range [][]string{
		{"windows-migration-plan", "--bundle", "C:\\bundle", "--bundle", "C:\\other"},
		{"windows-migration-plan", "--bundle", "C:\\bundle", "--unknown"},
		{"windows-migration-plan", "--json"},
	} {
		var stdout, stderr bytes.Buffer
		if code := runWindowsMigrationPlan(args, &stdout, &stderr); code != 2 {
			t.Errorf("args=%q exit code=%d stdout=%q stderr=%q", args, code, stdout.String(), stderr.String())
		}
	}
}
