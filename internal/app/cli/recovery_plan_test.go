package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/recoveryplan"
)

func writeRecoveryRequest(t *testing.T, request recoveryplan.Request) string {
	t.Helper()
	raw, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "recovery-plan.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func validCLIRecoveryRequest(t *testing.T) recoveryplan.Request {
	t.Helper()
	root := t.TempDir()
	caseDir := filepath.Join(root, "case")
	if err := os.Mkdir(caseDir, 0o700); err != nil {
		t.Fatal(err)
	}
	return recoveryplan.Request{
		SchemaVersion: recoveryplan.SchemaVersion,
		Mode:          recoveryplan.ModeNew,
		Source: recoveryplan.Source{
			StableID:      "wwn:source",
			DevicePath:    filepath.Join(os.TempDir(), "source-device"),
			CapacityBytes: 1 << 30,
		},
		Destination: recoveryplan.Destination{
			StableID:       "filesystem:destination",
			RootPath:       root,
			AvailableBytes: (1 << 30) + recoveryplan.MinimumFreeReserve,
		},
		ImagePath:   filepath.Join(caseDir, "disk.img"),
		MapfilePath: filepath.Join(caseDir, "disk.map"),
	}
}

func TestRecoveryPlanCommandIsReviewOnlyAndNeverInvokesTool(t *testing.T) {
	path := writeRecoveryRequest(t, validCLIRecoveryRequest(t))
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"recovery-plan", "--input", path, "--json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("Run() code = %d; stderr=%q", code, stderr.String())
	}
	var plan recoveryplan.Plan
	if err := json.Unmarshal(stdout.Bytes(), &plan); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if plan.Status != recoveryplan.StatusReviewOnly || plan.ExecutionEnabled || plan.ToolInvoked || plan.MutationsApplied {
		t.Fatalf("unsafe recovery plan response: %#v", plan)
	}
	if plan.NativeIdentityVerified || plan.FreeSpaceVerified {
		t.Fatalf("operator declarations were misrepresented as native evidence: %#v", plan)
	}
}

func TestRecoveryPlanCommandBlocksSameDeviceAndShowsTextGuidance(t *testing.T) {
	request := validCLIRecoveryRequest(t)
	request.Destination.StableID = request.Source.StableID
	path := writeRecoveryRequest(t, request)
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"recovery-plan", "--input", path}, &stdout, &stderr); code != 1 {
		t.Fatalf("Run() code = %d, want 1; stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	for _, expected := range []string{"BLOQUEADO", "misma identidad", "Ejecución GNU ddrescue: deshabilitada", "Cambios aplicados: no"} {
		if !strings.Contains(stdout.String(), expected) {
			t.Fatalf("text output missing %q: %s", expected, stdout.String())
		}
	}
}

func TestRecoveryPlanCommandRejectsSymlinkAndMalformedJSON(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.json")
	if err := os.WriteFile(target, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.json")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"recovery-plan", "--input", link}, &stdout, &stderr); code != 1 {
		t.Fatalf("symlink plan code = %d, want 1", code)
	}
	stderr.Reset()
	if code := Run([]string{"recovery-plan", "--input", target}, &stdout, &stderr); code != 1 {
		t.Fatalf("malformed JSON code = %d, want 1", code)
	}
}

func TestRecoveryPlanCommandRejectsUnknownAndDuplicateOptions(t *testing.T) {
	for _, args := range [][]string{
		{"recovery-plan"},
		{"recovery-plan", "--input", "plan.json", "--input", "other.json"},
		{"recovery-plan", "--input", "plan.json", "--unknown"},
		{"recovery-plan", "--input", "plan.json", "--json", "--json"},
	} {
		var stdout, stderr bytes.Buffer
		if code := Run(args, &stdout, &stderr); code != 2 {
			t.Errorf("Run(%v) code = %d, want 2; stderr=%q", args, code, stderr.String())
		}
	}
}
