//go:build windows

package artifact

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func openWindowsRenameHandles(t *testing.T, sourcePath, destinationDir string) (windows.Handle, windows.Handle) {
	t.Helper()

	destinationHandle, err := windows.CreateFile(
		windows.StringToUTF16Ptr(destinationDir),
		windows.FILE_TRAVERSE|windows.FILE_READ_ATTRIBUTES|windows.READ_CONTROL|windows.SYNCHRONIZE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT,
		0,
	)
	if err != nil {
		t.Fatalf("open destination directory handle: %v", err)
	}
	t.Cleanup(func() { _ = windows.CloseHandle(destinationHandle) })

	sourceHandle, err := windows.CreateFile(
		windows.StringToUTF16Ptr(sourcePath),
		windows.DELETE|windows.FILE_GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_OPEN_REPARSE_POINT,
		0,
	)
	if err != nil {
		t.Fatalf("open source file handle: %v", err)
	}
	t.Cleanup(func() { _ = windows.CloseHandle(sourceHandle) })
	return sourceHandle, destinationHandle
}

func makeWindowsRenameFixture(t *testing.T, existingDestination bool) (string, string, windows.Handle, windows.Handle) {
	t.Helper()
	root := t.TempDir()
	staging := filepath.Join(root, "staging")
	targets := filepath.Join(root, "targets")
	if err := os.Mkdir(staging, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(targets, 0o700); err != nil {
		t.Fatal(err)
	}
	sourcePath := filepath.Join(staging, "payload.bin")
	destinationPath := filepath.Join(targets, "payload.bin")
	if err := os.WriteFile(sourcePath, []byte("authenticated payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	if existingDestination {
		if err := os.WriteFile(destinationPath, []byte("pre-existing payload"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	sourceHandle, destinationHandle := openWindowsRenameHandles(t, sourcePath, targets)
	return sourcePath, destinationPath, sourceHandle, destinationHandle
}

func TestRenameNoReplaceWindowsRefusesExistingDestination(t *testing.T) {
	sourcePath, destinationPath, sourceHandle, destinationHandle := makeWindowsRenameFixture(t, true)
	err := renameNoReplaceWindows(sourceHandle, destinationHandle, "payload.bin")
	if err == nil {
		t.Fatal("renameNoReplaceWindows() succeeded over a pre-existing destination")
	}

	gotSource, err := os.ReadFile(sourcePath)
	if err != nil {
		t.Fatalf("source disappeared after rejected rename: %v", err)
	}
	if string(gotSource) != "authenticated payload" {
		t.Fatalf("source contents = %q, want authenticated payload", gotSource)
	}
	gotDestination, err := os.ReadFile(destinationPath)
	if err != nil {
		t.Fatalf("read existing destination: %v", err)
	}
	if string(gotDestination) != "pre-existing payload" {
		t.Fatalf("destination contents = %q, want pre-existing payload", gotDestination)
	}
}

func TestRenameNoReplaceWindowsPublishesWhenDestinationIsAbsent(t *testing.T) {
	sourcePath, destinationPath, sourceHandle, destinationHandle := makeWindowsRenameFixture(t, false)
	if err := renameNoReplaceWindows(sourceHandle, destinationHandle, "payload.bin"); err != nil {
		t.Fatalf("renameNoReplaceWindows() failed: %v", err)
	}
	if _, err := os.Lstat(sourcePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("source still exists after rename, Lstat() error = %v", err)
	}
	got, err := os.ReadFile(destinationPath)
	if err != nil {
		t.Fatalf("read published destination: %v", err)
	}
	if string(got) != "authenticated payload" {
		t.Fatalf("published contents = %q, want authenticated payload", got)
	}
}

func TestRenameNoReplaceWindowsFallsBackToLegacyNoReplaceClass(t *testing.T) {
	sourcePath, destinationPath, sourceHandle, destinationHandle := makeWindowsRenameFixture(t, true)
	var classes []uint32
	setter := func(handle windows.Handle, status *windows.IO_STATUS_BLOCK, buffer *byte, size uint32, class uint32) error {
		classes = append(classes, class)
		if class == fileRenameInformationExClass {
			return statusInvalidParameter
		}
		return windows.NtSetInformationFile(handle, status, buffer, size, class)
	}

	err := renameNoReplaceWindowsWithSetter(sourceHandle, destinationHandle, "payload.bin", setter)
	if err == nil {
		t.Fatal("legacy no-replace path overwrote an existing destination")
	}
	if len(classes) != 2 || classes[0] != fileRenameInformationExClass || classes[1] != fileRenameInformationClass {
		t.Fatalf("information classes = %#v, want extended then legacy", classes)
	}
	gotSource, readErr := os.ReadFile(sourcePath)
	if readErr != nil || string(gotSource) != "authenticated payload" {
		t.Fatalf("source changed on collision: contents=%q error=%v", gotSource, readErr)
	}
	gotDestination, readErr := os.ReadFile(destinationPath)
	if readErr != nil || string(gotDestination) != "pre-existing payload" {
		t.Fatalf("destination was replaced: contents=%q error=%v", gotDestination, readErr)
	}
}

func TestRenameNoReplaceWindowsDoesNotFallbackOnOtherErrors(t *testing.T) {
	_, _, sourceHandle, destinationHandle := makeWindowsRenameFixture(t, false)
	calls := 0
	accessDenied := windows.NTStatus(0xC0000022)
	setter := func(windows.Handle, *windows.IO_STATUS_BLOCK, *byte, uint32, uint32) error {
		calls++
		return accessDenied
	}
	err := renameNoReplaceWindowsWithSetter(sourceHandle, destinationHandle, "payload.bin", setter)
	if err == nil || !errors.Is(err, accessDenied) {
		t.Fatalf("error = %v, want access denied status", err)
	}
	if calls != 1 {
		t.Fatalf("setter calls = %d, want 1; fallback must run only for unsupported information class", calls)
	}
}

func TestRenameNoReplaceWindowsRejectsUnsupportedComponents(t *testing.T) {
	_, _, sourceHandle, destinationHandle := makeWindowsRenameFixture(t, false)
	for _, name := range []string{"", ".", "..", "a/b", "a\\b", "stream:name"} {
		if err := renameNoReplaceWindows(sourceHandle, destinationHandle, name); !errors.Is(err, ErrArtifactPath) {
			t.Errorf("name %q error=%v, want ErrArtifactPath", name, err)
		}
	}
}
