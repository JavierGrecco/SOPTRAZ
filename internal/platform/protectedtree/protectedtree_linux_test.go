//go:build linux

package protectedtree

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestInspectDirectoryAcceptsPrivateTemporaryDirectory(t *testing.T) {
	root := t.TempDir()
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	got, err := InspectDirectory(root)
	if err != nil {
		t.Fatalf("InspectDirectory() error = %v", err)
	}
	want, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("InspectDirectory() = %q, want %q", got, want)
	}
}

func TestInspectExecutableAcceptsPrivateExecutable(t *testing.T) {
	root := t.TempDir()
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "tool")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := InspectExecutable(path); err != nil {
		t.Fatalf("InspectExecutable() error = %v", err)
	}
}

func TestInspectDirectoryRejectsGroupWritableDirectory(t *testing.T) {
	root := t.TempDir()
	if err := os.Chmod(root, 0o770); err != nil {
		t.Fatal(err)
	}
	if _, err := InspectDirectory(root); !errors.Is(err, ErrUnsafe) {
		t.Fatalf("InspectDirectory() error = %v, want unsafe", err)
	}
}

func TestInspectExecutableRejectsHardLink(t *testing.T) {
	root := t.TempDir()
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "tool")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(path, filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	if _, err := InspectExecutable(path); !errors.Is(err, ErrUnsafe) {
		t.Fatalf("InspectExecutable() error = %v, want unsafe", err)
	}
}

func TestInspectDirectoryRejectsSymlinkAlias(t *testing.T) {
	root := t.TempDir()
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	alias := root + "-alias"
	if err := os.Symlink(root, alias); err != nil {
		t.Fatal(err)
	}
	if _, err := InspectDirectory(alias); !errors.Is(err, ErrUnsafe) {
		t.Fatalf("InspectDirectory() error = %v, want unsafe", err)
	}
}

func TestInspectDirectoryReturnsCanonicalTargetForSymlinkAlias(t *testing.T) {
	root := t.TempDir()
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	alias := root + "-alias"
	if err := os.Symlink(root, alias); err != nil {
		t.Fatal(err)
	}
	got, err := InspectDirectory(alias)
	if err != nil {
		t.Fatalf("InspectDirectory(alias) error = %v", err)
	}
	want, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("InspectDirectory(alias) = %q, want canonical %q", got, want)
	}
}

func TestInspectDirectoryRejectsFilesystemRoot(t *testing.T) {
	if _, err := InspectDirectory(string(filepath.Separator)); !errors.Is(err, ErrUnsafe) {
		t.Fatalf("InspectDirectory(root) error = %v, want unsafe", err)
	}
}
