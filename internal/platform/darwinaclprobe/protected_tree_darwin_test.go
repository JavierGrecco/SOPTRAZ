//go:build darwin && cgo

package darwinaclprobe

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func openStatFixture(t *testing.T, directory bool, mode os.FileMode) (unix.Stat_t, func()) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "stat-fixture")
	if directory {
		if err := os.Mkdir(path, mode); err != nil {
			t.Fatal(err)
		}
		fd, err := unix.Open(path, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
		if err != nil {
			t.Fatal(err)
		}
		var stat unix.Stat_t
		if err := unix.Fstat(fd, &stat); err != nil {
			_ = unix.Close(fd)
			t.Fatal(err)
		}
		return stat, func() { _ = unix.Close(fd) }
	}

	if err := os.WriteFile(path, []byte("fixture"), mode); err != nil {
		t.Fatal(err)
	}
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		t.Fatal(err)
	}
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		_ = unix.Close(fd)
		t.Fatal(err)
	}
	return stat, func() { _ = unix.Close(fd) }
}

func TestValidateProtectedTreeStatAcceptsPrivateDirectoryAndExecutable(t *testing.T) {
	dirStat, closeDir := openStatFixture(t, true, 0o700)
	defer closeDir()
	if err := validateProtectedTreeStat(&dirStat, true); err != nil {
		t.Fatalf("private directory rejected: %v", err)
	}

	fileStat, closeFile := openStatFixture(t, false, 0o700)
	defer closeFile()
	if err := validateProtectedTreeStat(&fileStat, false); err != nil {
		t.Fatalf("private executable rejected: %v", err)
	}
}

func TestValidateProtectedTreeStatAcceptsRootOwnedStickyAncestor(t *testing.T) {
	stat, closeDir := openStatFixture(t, true, 0o700)
	defer closeDir()
	stat.Uid = 0
	stat.Mode |= 0o1077
	if err := validateProtectedTreeStat(&stat, true); err != nil {
		t.Fatalf("root-owned sticky ancestor rejected: %v", err)
	}
}

func TestValidateProtectedTreeStatRejectsRootOwnedWritableDirectoryWithoutStickyBit(t *testing.T) {
	stat, closeDir := openStatFixture(t, true, 0o700)
	defer closeDir()
	stat.Uid = 0
	stat.Mode |= 0o0077
	if err := validateProtectedTreeStat(&stat, true); !errors.Is(err, ErrProtectedTreeUnsafe) {
		t.Fatalf("root-owned writable directory without sticky bit error = %v, want unsafe", err)
	}
}

func TestValidateProtectedTreeStatRejectsGroupWritableDirectory(t *testing.T) {
	stat, closeFile := openStatFixture(t, true, 0o700)
	defer closeFile()
	stat.Mode |= 0o020
	if err := validateProtectedTreeStat(&stat, true); !errors.Is(err, ErrProtectedTreeUnsafe) {
		t.Fatalf("group-writable directory error = %v, want unsafe", err)
	}
}

func TestValidateProtectedTreeStatRejectsHardLinkedExecutable(t *testing.T) {
	stat, closeFile := openStatFixture(t, false, 0o700)
	defer closeFile()
	stat.Nlink = 2
	if err := validateProtectedTreeStat(&stat, false); !errors.Is(err, ErrProtectedTreeUnsafe) {
		t.Fatalf("hard-linked executable error = %v, want unsafe", err)
	}
}

func TestValidateProtectedTreeStatRejectsSetIDExecutable(t *testing.T) {
	stat, closeFile := openStatFixture(t, false, 0o700)
	defer closeFile()
	stat.Mode |= 0o4000
	if err := validateProtectedTreeStat(&stat, false); !errors.Is(err, ErrProtectedTreeUnsafe) {
		t.Fatalf("setuid executable error = %v, want unsafe", err)
	}
}

func TestValidateProtectedTreeStatRejectsUntrustedOwner(t *testing.T) {
	stat, closeFile := openStatFixture(t, false, 0o700)
	defer closeFile()
	stat.Uid = ^uint32(0)
	if err := validateProtectedTreeStat(&stat, false); !errors.Is(err, ErrProtectedTreeUnsafe) {
		t.Fatalf("untrusted owner error = %v, want unsafe", err)
	}
}

func TestValidateProtectedTreeStatRejectsNonExecutableFile(t *testing.T) {
	stat, closeFile := openStatFixture(t, false, 0o600)
	defer closeFile()
	if err := validateProtectedTreeStat(&stat, false); !errors.Is(err, ErrProtectedTreeUnsafe) {
		t.Fatalf("non-executable file error = %v, want unsafe", err)
	}
}

func TestInspectProtectedDirectoryTreeAcceptsPrivateTemporaryRoot(t *testing.T) {
	root := t.TempDir()
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	got, err := InspectProtectedDirectoryTree(root)
	if err != nil {
		t.Fatalf("InspectProtectedDirectoryTree rejected a private root: %v", err)
	}
	want, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("InspectProtectedDirectoryTree() = %q, want %q", got, want)
	}
}

func TestInspectProtectedDirectoryTreeRejectsGroupWritableRoot(t *testing.T) {
	root := t.TempDir()
	if err := os.Chmod(root, 0o770); err != nil {
		t.Fatal(err)
	}
	if _, err := InspectProtectedDirectoryTree(root); !errors.Is(err, ErrProtectedTreeUnsafe) {
		t.Fatalf("InspectProtectedDirectoryTree() error = %v, want unsafe", err)
	}
}

func TestInspectProtectedDirectoryTreeRejectsExtendedACL(t *testing.T) {
	root := t.TempDir()
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	dir, err := os.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	if err := removeACLForTest(dir); err != nil {
		t.Fatalf("remove inherited ACL: %v", err)
	}
	if err := setOwnerReadACLForTest(dir); err != nil {
		t.Fatalf("set extended ACL: %v", err)
	}
	if _, err := InspectProtectedDirectoryTree(root); !errors.Is(err, ErrProtectedTreeUnsafe) {
		t.Fatalf("InspectProtectedDirectoryTree() error = %v, want unsafe", err)
	}
}

func TestInspectProtectedTreeAcceptsPrivateTemporaryExecutable(t *testing.T) {
	root := t.TempDir()
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	executable := filepath.Join(root, "tool")
	if err := os.WriteFile(executable, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	got, err := InspectProtectedTree(executable)
	if err != nil {
		t.Fatalf("InspectProtectedTree rejected private temporary executable: %v", err)
	}
	want, err := filepath.EvalSymlinks(executable)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("InspectProtectedTree path = %q, want canonical %q", got, want)
	}
}

func TestInspectProtectedTreeRejectsGroupWritableAncestor(t *testing.T) {
	root := t.TempDir()
	if err := os.Chmod(root, 0o770); err != nil {
		t.Fatal(err)
	}
	executable := filepath.Join(root, "tool")
	if err := os.WriteFile(executable, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}

	_, err := InspectProtectedTree(executable)
	if !errors.Is(err, ErrProtectedTreeUnsafe) {
		t.Fatalf("InspectProtectedTree error = %v, want unsafe for a group-writable ancestor", err)
	}
}

func TestInspectProtectedTreeRejectsExtendedACLOnAncestor(t *testing.T) {
	root := t.TempDir()
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	dir, err := os.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	if err := removeACLForTest(dir); err != nil {
		t.Fatalf("remove fixture directory ACL: %v", err)
	}
	if err := setOwnerReadACLForTest(dir); err != nil {
		t.Fatalf("set fixture directory ACL: %v", err)
	}

	executable := filepath.Join(root, "tool")
	if err := os.WriteFile(executable, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	_, err = InspectProtectedTree(executable)
	if !errors.Is(err, ErrProtectedTreeUnsafe) {
		t.Fatalf("InspectProtectedTree error = %v, want unsafe for an ancestor ACL", err)
	}
}

func TestInspectProtectedTreeRejectsHardLinkedExecutable(t *testing.T) {
	root := t.TempDir()
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	executable := filepath.Join(root, "tool")
	if err := os.WriteFile(executable, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(executable, filepath.Join(root, "tool-alias")); err != nil {
		t.Fatal(err)
	}

	_, err := InspectProtectedTree(executable)
	if !errors.Is(err, ErrProtectedTreeUnsafe) {
		t.Fatalf("InspectProtectedTree error = %v, want unsafe for a hard-linked executable", err)
	}
}

func TestInspectProtectedTreeRejectsExtendedACLOnExecutable(t *testing.T) {
	root := t.TempDir()
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	dir, err := os.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	if err := removeACLForTest(dir); err != nil {
		t.Fatalf("remove fixture directory ACL: %v", err)
	}

	executable := filepath.Join(root, "tool")
	if err := os.WriteFile(executable, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(executable, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := removeACLForTest(file); err != nil {
		t.Fatalf("remove fixture executable ACL: %v", err)
	}
	if err := setOwnerReadACLForTest(file); err != nil {
		t.Fatalf("set fixture executable ACL: %v", err)
	}

	_, err = InspectProtectedTree(executable)
	if !errors.Is(err, ErrProtectedTreeUnsafe) {
		t.Fatalf("InspectProtectedTree error = %v, want unsafe for an extended ACL", err)
	}
}

func TestInspectProtectedTreeRejectsRelativeAndRootPaths(t *testing.T) {
	for _, path := range []string{"relative/tool", string(filepath.Separator)} {
		if _, err := InspectProtectedTree(path); !errors.Is(err, ErrProtectedTreeUnsafe) {
			t.Fatalf("InspectProtectedTree(%q) error = %v, want unsafe", path, err)
		}
	}
}
