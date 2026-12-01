//go:build darwin

package supervisor

import (
	"errors"
	"os"
	"syscall"
	"testing"
)

func TestLaunchIdentityDarwinDevFDExecutableProbe(t *testing.T) {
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

	cmd := launchIdentityFixtureCommand("/dev/fd/3")
	cmd.ExtraFiles = []*os.File{opened}
	output, err := cmd.CombinedOutput()
	if err != nil {
		if errors.Is(err, syscall.ETXTBSY) || errors.Is(err, syscall.EACCES) {
			t.Skipf("macOS does not support this /dev/fd executable-launch pattern (kernel error: %v)", err)
		}
		t.Fatalf("execute inherited descriptor through /dev/fd: %v\noutput: %s", err, output)
	}
	requireLaunchIdentityMarker(t, output)
}
