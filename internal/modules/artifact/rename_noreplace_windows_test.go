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
		windows.FILE_WRITE_DATA|windows.FILE_TRAVERSE|windows.FILE_READ_ATTRIBUTES|windows.READ_CONTROL|windows.SYNCHRONIZE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE,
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
		windows.FILE_SHARE_READ,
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

func TestRenameNoReplaceWindowsRefusesExistingDestination(t *testing.T) {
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
	if err := os.WriteFile(destinationPath, []byte("pre-existing payload"), 0o600); err != nil {
		t.Fatal(err)
	}

	sourceHandle, destinationHandle := openWindowsRenameHandles(t, sourcePath, targets)
	err := renameNoReplaceWindows(sourceHandle, destinationHandle, "payload.bin")
	if err == nil {
		t.Fatal("renameNoReplaceWindows() succeeded over a pre-existing destination")
	}
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		t.Fatalf("FileRenameInfoEx is unavailable on this Windows runner: %v", err)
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

	sourceHandle, destinationHandle := openWindowsRenameHandles(t, sourcePath, targets)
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
