//go:build windows

package supervisor

import (
	"errors"
	"os"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func openLaunchIdentityWindowsHandle(path string) (windows.Handle, error) {
	widePath, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return windows.InvalidHandle, err
	}
	return windows.CreateFile(
		widePath,
		windows.GENERIC_READ,
		windows.FILE_SHARE_READ,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_ATTRIBUTE_NORMAL,
		0,
	)
}

func isWindowsLaunchSharingConflict(err error) bool {
	if err == nil {
		return false
	}
	return errors.Is(err, windows.ERROR_SHARING_VIOLATION) ||
		errors.Is(err, windows.ERROR_ACCESS_DENIED) ||
		strings.Contains(strings.ToLower(err.Error()), "sharing violation") ||
		strings.Contains(strings.ToLower(err.Error()), "access is denied")
}

func TestLaunchIdentityWindowsRestrictiveShareModeBlocksReplacement(t *testing.T) {
	executable := copyLaunchIdentityFixture(t)
	handle, err := openLaunchIdentityWindowsHandle(executable)
	if err != nil {
		t.Fatalf("open fixture without write/delete sharing: %v", err)
	}
	defer windows.CloseHandle(handle)

	if _, err := os.OpenFile(executable, os.O_WRONLY, 0); err == nil {
		t.Fatal("write-open succeeded while the restrictive read handle was held")
	}

	if err := os.Rename(executable, executable+".renamed"); err == nil {
		t.Fatal("rename succeeded while the restrictive read handle was held")
	}

	cmd := launchIdentityFixtureCommand(executable)
	output, err := cmd.CombinedOutput()
	if err != nil {
		if isWindowsLaunchSharingConflict(err) {
			t.Skipf("CreateProcess could not launch while the restrictive file handle was held: %v", err)
		}
		t.Fatalf("launch fixture while holding restrictive file handle: %v\noutput: %s", err, output)
	}
	requireLaunchIdentityMarker(t, output)
}

func TestLaunchIdentityWindowsRejectsRestrictiveOpenWhenWriterAlreadyExists(t *testing.T) {
	executable := copyLaunchIdentityFixture(t)
	writer, err := os.OpenFile(executable, os.O_RDWR, 0)
	if err != nil {
		t.Fatalf("open fixture with write access before probe: %v", err)
	}
	defer writer.Close()

	handle, err := openLaunchIdentityWindowsHandle(executable)
	if err == nil {
		_ = windows.CloseHandle(handle)
		t.Fatal("restrictive read handle unexpectedly coexisted with a pre-existing writer")
	}
	if !errors.Is(err, windows.ERROR_SHARING_VIOLATION) &&
		!strings.Contains(strings.ToLower(err.Error()), "sharing violation") {
		t.Fatalf("restrictive open error = %v, want sharing violation", err)
	}
}
