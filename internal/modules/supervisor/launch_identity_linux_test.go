//go:build linux

package supervisor

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLaunchIdentityLinuxExecutesOpenedObjectAfterPathReplacement(t *testing.T) {
	executable := copyLaunchIdentityFixture(t)
	opened, err := os.Open(executable)
	if err != nil {
		t.Fatalf("open authenticated fixture: %v", err)
	}
	defer opened.Close()

	renamed := executable + ".authenticated"
	if err := os.Rename(executable, renamed); err != nil {
		t.Fatalf("rename opened fixture away from its original path: %v", err)
	}
	if err := os.WriteFile(executable, []byte("replacement is not an executable"), 0o600); err != nil {
		t.Fatalf("write replacement at original path: %v", err)
	}

	cmd := launchIdentityFixtureCommand("/proc/self/fd/3")
	cmd.ExtraFiles = []*os.File{opened}
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("execute inherited descriptor after replacing path: %v\noutput: %s", err, output)
	}
	requireLaunchIdentityMarker(t, output)

	replacement, err := os.ReadFile(executable)
	if err != nil {
		t.Fatalf("read replacement fixture: %v", err)
	}
	if string(replacement) != "replacement is not an executable" {
		t.Fatalf("replacement path changed unexpectedly: %q", replacement)
	}
}
