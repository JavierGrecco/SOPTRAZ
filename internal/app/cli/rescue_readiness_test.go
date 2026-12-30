package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/rescuereadiness"
)

func TestRescueReadinessWindowsGuidanceAndOfflineAutoruns(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run([]string{"rescue-readiness", "--scenario", "no-boot", "--os", "windows", "--arch", "x64", "--data", "preserve", "--encryption", "bitlocker"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("Run() = %d, stderr=%q", code, stderr.String())
	}
	for _, value := range []string{"Windows Recovery Environment", "Hiren's BootCD PE", "Autoruns", "BitLocker", "Cambios aplicados: false"} {
		if !strings.Contains(stdout.String(), value) {
			t.Errorf("missing %q: %s", value, stdout.String())
		}
	}
}

func TestRescueReadinessStopsPhysicalHazard(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run([]string{"rescue-readiness", "--scenario", "no-power", "--battery-swollen"}, &stdout, &stderr)
	if code != 0 || !strings.Contains(stdout.String(), "detener y derivar") || !strings.Contains(stdout.String(), "Batería hinchada") {
		t.Fatalf("physical hazard not handled: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
}

func TestRescueReadinessJSONKeepsAllActionsDisabled(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run([]string{"rescue-readiness", "--scenario", "storage-failure", "--data", "preserve", "--json"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("Run() = %d, stderr=%q", code, stderr.String())
	}
	var report rescuereadiness.Report
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if report.Status != rescuereadiness.StatusPreservationFirst || report.USBWriteEnabled || report.ExternalToolsInvoked || report.DiskWritesEnabled || report.MutationsApplied {
		t.Fatalf("unexpected mutating state: %#v", report)
	}
}

func TestRescueReadinessRejectsInvalidOptions(t *testing.T) {
	for _, args := range [][]string{
		{"rescue-readiness", "--scenario", "no-boot", "--unknown"},
		{"rescue-readiness", "--scenario", "no-boot", "--scenario", "no-power"},
		{"rescue-readiness", "--scenario", "no-boot", "--json", "--json"},
		{"rescue-readiness", "--scenario", "no-boot", "--os"},
	} {
		var stdout, stderr bytes.Buffer
		if code := Run(args, &stdout, &stderr); code != 2 {
			t.Errorf("Run(%v) = %d, want 2", args, code)
		}
	}
}

func TestRescueReadinessRejectsEncryptionPlatformMismatch(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run([]string{"rescue-readiness", "--scenario", "no-boot", "--os", "linux", "--encryption", "bitlocker"}, &stdout, &stderr)
	if code != 2 || !strings.Contains(stderr.String(), "BitLocker solo corresponde") {
		t.Fatalf("mismatch accepted: code=%d stderr=%q", code, stderr.String())
	}
}

func TestRescueReadinessBootLoopWindowsGuidance(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run([]string{"rescue-readiness", "--scenario", "boot-loop", "--os", "windows", "--arch", "x64", "--data", "preserve", "--encryption", "bitlocker"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("Run() = %d, stderr=%q", code, stderr.String())
	}
	for _, value := range []string{"Windows Recovery Environment", "Modo seguro", "actualización", "Cifrado: bitlocker", "Cambios aplicados: false"} {
		if !strings.Contains(stdout.String(), value) {
			t.Errorf("missing %q: %s", value, stdout.String())
		}
	}
	if strings.Contains(stdout.String(), "Hiren's BootCD PE") {
		t.Fatalf("boot-loop route should start with native Windows recovery, got: %s", stdout.String())
	}
}
