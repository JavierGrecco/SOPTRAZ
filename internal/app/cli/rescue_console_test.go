package cli

import (
	"bytes"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
)

func TestRescueConsoleRunsReadOnlyInventoryAndDiscovery(t *testing.T) {
	var stdout, stderr bytes.Buffer
	var calls [][]string
	input := strings.NewReader("1\n2\n0\n")
	run := func(args []string, out, errOut io.Writer) int {
		calls = append(calls, append([]string(nil), args...))
		return 0
	}
	code := runRescueConsoleWithIO([]string{"rescue-console"}, input, &stdout, &stderr, run)
	if code != 0 {
		t.Fatalf("console exit code = %d; stderr=%q", code, stderr.String())
	}
	if len(calls) != 2 || calls[0][0] != "disk-list" || calls[1][0] != "windows-offline-discovery" {
		t.Fatalf("unexpected command sequence: %#v", calls)
	}
	if !strings.Contains(stdout.String(), "SOPTRAZ FIELD RESCUE") || !strings.Contains(stdout.String(), "No se ejecutaron operaciones con escritura") {
		t.Fatalf("console output omits banner or safe exit: %q", stdout.String())
	}
}

func TestRescueConsoleRequiresValidPhysicalDiskFingerprint(t *testing.T) {
	var stdout, stderr bytes.Buffer
	var calls [][]string
	input := strings.NewReader("3\ninvalid\n0\n")
	run := func(args []string, out, errOut io.Writer) int {
		calls = append(calls, append([]string(nil), args...))
		return 0
	}
	if code := runRescueConsoleWithIO([]string{"rescue-console"}, input, &stdout, &stderr, run); code != 0 {
		t.Fatalf("console exit code = %d", code)
	}
	if len(calls) != 0 {
		t.Fatalf("invalid identity reached a command handler: %#v", calls)
	}
	if !strings.Contains(stderr.String(), "Huella inválida") {
		t.Fatalf("invalid fingerprint was not explained: %q", stderr.String())
	}
}

func TestRescueConsoleBuildsFieldRescueCommandWithStableIdentity(t *testing.T) {
	const fingerprint = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	var stdout, stderr bytes.Buffer
	var calls [][]string
	input := strings.NewReader("3\n" + fingerprint + "\n0\n")
	run := func(args []string, out, errOut io.Writer) int {
		calls = append(calls, append([]string(nil), args...))
		return 0
	}
	runRescueConsoleWithIO([]string{"rescue-console"}, input, &stdout, &stderr, run)
	if len(calls) != 1 || len(calls[0]) != 3 ||
		calls[0][0] != "field-rescue-case" || calls[0][1] != "--select" || calls[0][2] != fingerprint {
		t.Fatalf("field rescue did not receive the stable disk identity: %#v", calls)
	}
}

func TestRescueConsoleRejectsUnsupportedEVTXChannel(t *testing.T) {
	var stdout, stderr bytes.Buffer
	var calls [][]string
	input := strings.NewReader("4\nwin-abc\nSecurity\n0\n")
	run := func(args []string, out, errOut io.Writer) int {
		calls = append(calls, append([]string(nil), args...))
		return 0
	}
	runRescueConsoleWithIO([]string{"rescue-console"}, input, &stdout, &stderr, run)
	if len(calls) != 0 || !strings.Contains(stderr.String(), "Solo se admiten System y Application") {
		t.Fatalf("unsupported EVTX channel reached a handler: calls=%#v stderr=%q", calls, stderr.String())
	}
}

func TestRescueConsoleRequiresTypedRestoreApproval(t *testing.T) {
	var stdout, stderr bytes.Buffer
	var calls [][]string
	input := strings.NewReader("5\nwin-abc\nE:\\backup\\drivers\nE:\\backup\\drivers\\oem1.inf\nNO\n0\n")
	run := func(args []string, out, errOut io.Writer) int {
		calls = append(calls, append([]string(nil), args...))
		return 0
	}
	runRescueConsoleWithIO([]string{"rescue-console"}, input, &stdout, &stderr, run)
	if len(calls) != 0 || !strings.Contains(stdout.String(), "Restauración cancelada") {
		t.Fatalf("restore was not cancelled without exact approval: calls=%#v stdout=%q", calls, stdout.String())
	}
}

func TestRescueConsoleCallsExistingSingleINFRestoreOnlyAfterApproval(t *testing.T) {
	var stdout, stderr bytes.Buffer
	var calls [][]string
	input := strings.NewReader("5\nwin-abc\nE:\\backup\\drivers\nE:\\backup\\drivers\\oem1.inf\nRESTAURAR INF\n0\n")
	run := func(args []string, out, errOut io.Writer) int {
		calls = append(calls, append([]string(nil), args...))
		return 0
	}
	runRescueConsoleWithIO([]string{"rescue-console"}, input, &stdout, &stderr, run)
	want := []string{
		"windows-driver-restore-offline",
		"--select", "win-abc",
		"--bundle", "E:\\backup\\drivers",
		"--package", "E:\\backup\\drivers\\oem1.inf",
		"--bundle-scope", "other-disk",
		"--confirm",
	}
	if len(calls) != 1 || strings.Join(calls[0], "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("approved restore args = %#v, want %#v", calls, want)
	}
}

func TestRescueConsoleHelpDoesNotReadInput(t *testing.T) {
	var stdout, stderr bytes.Buffer
	called := false
	if code := runRescueConsoleWithIO([]string{"rescue-console", "--help"}, nil, &stdout, &stderr, func([]string, io.Writer, io.Writer) int {
		called = true
		return 0
	}); code != 0 || called || !strings.Contains(stdout.String(), "uso: soptraz rescue-console [--help]") {
		t.Fatalf("help result code=%d called=%t stdout=%q", code, called, stdout.String())
	}
}

func TestRescueConsoleUsesSharedDiskFingerprintValidator(t *testing.T) {
	fingerprint := "sha256:" + strings.Repeat("b", 64)
	if !diskinventory.ValidPhysicalDiskFingerprint(fingerprint) {
		t.Fatal("fixture fingerprint rejected by shared validator")
	}
}

func TestRescueConsoleRunsReadOnlyMigrationPlanForAbsoluteBundle(t *testing.T) {
	root := filepath.Join(t.TempDir(), "migration-bundle")
	var stdout, stderr bytes.Buffer
	var calls [][]string
	input := strings.NewReader("6\n" + root + "\n0\n")
	run := func(args []string, out, errOut io.Writer) int {
		calls = append(calls, append([]string(nil), args...))
		return 0
	}
	if code := runRescueConsoleWithIO([]string{"rescue-console"}, input, &stdout, &stderr, run); code != 0 {
		t.Fatalf("console exit code=%d stderr=%q", code, stderr.String())
	}
	want := []string{"windows-migration-plan", "--bundle", root}
	if len(calls) != 1 || strings.Join(calls[0], "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("migration plan command=%#v, want %#v", calls, want)
	}
}


func TestRescueConsoleMigrationCaptureRequiresExactApproval(t *testing.T) {
	var stdout, stderr bytes.Buffer
	var calls [][]string
	driverBundle := filepath.Join(t.TempDir(), "drivers")
	dataRoot := filepath.Join(t.TempDir(), "Users", "Technician")
	destination := filepath.Join(t.TempDir(), "external", "SOPTRAZ")
	input := strings.NewReader("7\n" + driverBundle + "\n" + dataRoot + "\nDocuments/report.txt\n\n" + destination + "\nNO\n0\n")
	run := func(args []string, out, errOut io.Writer) int {
		calls = append(calls, append([]string(nil), args...))
		return 0
	}
	runRescueConsoleWithIO([]string{"rescue-console"}, input, &stdout, &stderr, run)
	if len(calls) != 0 || !strings.Contains(stdout.String(), "Captura cancelada") {
		t.Fatalf("capture was not cancelled without exact approval: calls=%#v stdout=%q", calls, stdout.String())
	}
}

func TestRescueConsoleCapturesOnlyExplicitlySelectedMigrationFiles(t *testing.T) {
	var stdout, stderr bytes.Buffer
	var calls [][]string
	driverBundle := filepath.Join(t.TempDir(), "drivers")
	dataRoot := filepath.Join(t.TempDir(), "Users", "Technician")
	destination := filepath.Join(t.TempDir(), "external", "SOPTRAZ")
	input := strings.NewReader(
		"7\n" + driverBundle + "\n" + dataRoot + "\n" +
			"Documents/report.txt\nDesktop/quote.xlsx\n\n" +
			destination + "\nCAPTURAR DATOS\n0\n",
	)
	run := func(args []string, out, errOut io.Writer) int {
		calls = append(calls, append([]string(nil), args...))
		return 0
	}
	if code := runRescueConsoleWithIO([]string{"rescue-console"}, input, &stdout, &stderr, run); code != 0 {
		t.Fatalf("console exit code=%d stderr=%q", code, stderr.String())
	}
	want := []string{
		"windows-migration-capture",
		"--driver-bundle", driverBundle,
		"--data-directory", dataRoot,
		"--select-data-file", "Documents/report.txt",
		"--select-data-file", "Desktop/quote.xlsx",
		"--destination", destination,
		"--confirm",
	}
	if len(calls) != 1 || strings.Join(calls[0], "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("capture command=%#v, want %#v", calls, want)
	}
	if !strings.Contains(stdout.String(), "Se solicitaron operaciones con escritura") ||
		!strings.Contains(stdout.String(), "Documents/report.txt") ||
		!strings.Contains(stdout.String(), "Desktop/quote.xlsx") {
		t.Fatalf("console did not disclose write operation on exit: %q", stdout.String())
	}
}

func TestRescueConsoleRejectsTraversalInMigrationDataSelection(t *testing.T) {
	var stdout, stderr bytes.Buffer
	var calls [][]string
	driverBundle := filepath.Join(t.TempDir(), "drivers")
	dataRoot := filepath.Join(t.TempDir(), "Users", "Technician")
	input := strings.NewReader("7\n" + driverBundle + "\n" + dataRoot + "\n../secrets.txt\n0\n")
	run := func(args []string, out, errOut io.Writer) int {
		calls = append(calls, append([]string(nil), args...))
		return 0
	}
	runRescueConsoleWithIO([]string{"rescue-console"}, input, &stdout, &stderr, run)
	if len(calls) != 0 || !strings.Contains(stderr.String(), "Ruta relativa inválida") {
		t.Fatalf("unsafe path reached capture handler: calls=%#v stderr=%q", calls, stderr.String())
	}
}
