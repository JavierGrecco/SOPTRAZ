package supervisor

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const (
	launchIdentityChildEnv = "SOPTRAZ_LAUNCH_IDENTITY_CHILD"
	launchIdentityMarker   = "SOPTRAZ_LAUNCH_IDENTITY_MARKER"
)

// TestLaunchIdentityFixtureHelper is both an ordinary no-op test in the
// parent process and a tiny marker-producing child when explicitly enabled.
// Platform probes execute a private copy of the test binary so the observed
// marker proves which image was launched.
func TestLaunchIdentityFixtureHelper(t *testing.T) {
	if os.Getenv(launchIdentityChildEnv) != "1" {
		return
	}
	fmt.Fprintln(os.Stdout, launchIdentityMarker)
}

func copyLaunchIdentityFixture(t *testing.T) string {
	t.Helper()

	source, err := os.Executable()
	if err != nil {
		t.Fatalf("locate current test executable: %v", err)
	}
	data, err := os.ReadFile(source)
	if err != nil {
		t.Fatalf("read current test executable: %v", err)
	}

	name := "launch-identity-fixture"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	target := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(target, data, 0o700); err != nil {
		t.Fatalf("write private executable fixture: %v", err)
	}
	return target
}

func launchIdentityFixtureCommand(path string) *exec.Cmd {
	cmd := exec.Command(path, "-test.run=^TestLaunchIdentityFixtureHelper$")
	env := make([]string, 0, len(os.Environ())+1)
	for _, item := range os.Environ() {
		if !strings.HasPrefix(item, launchIdentityChildEnv+"=") {
			env = append(env, item)
		}
	}
	cmd.Env = append(env, launchIdentityChildEnv+"=1")
	return cmd
}

func requireLaunchIdentityMarker(t *testing.T, output []byte) {
	t.Helper()
	if !strings.Contains(string(output), launchIdentityMarker) {
		t.Fatalf("child output %q does not contain launch identity marker", output)
	}
}
