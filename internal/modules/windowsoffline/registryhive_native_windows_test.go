//go:build windows

package windowsoffline

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func openWindowsTestDirectoryRoot(t *testing.T, path string) windows.Handle {
	t.Helper()
	encoded, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(
		encoded,
		windows.FILE_LIST_DIRECTORY|windows.FILE_READ_ATTRIBUTES|windows.SYNCHRONIZE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT,
		0,
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := windowsFileInfoForHandle(handle, true); err != nil {
		_ = windows.CloseHandle(handle)
		t.Fatal(err)
	}
	return handle
}

func makeWindowsHiveFixture(t *testing.T) (string, Installation) {
	t.Helper()
	root := t.TempDir()
	config := filepath.Join(root, "Windows", "System32", "Config")
	if err := os.MkdirAll(config, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(config, "SOFTWARE"), buildSoftwareMetadataFixture(), 0o600); err != nil {
		t.Fatal(err)
	}
	return root, Installation{
		VolumeRef:        testVolumeRef,
		WindowsDirectory: "Windows",
	}
}

func TestWindowsRegistryHiveCaptureByRelativeHandles(t *testing.T) {
	rootPath, installation := makeWindowsHiveFixture(t)
	root := openWindowsTestDirectoryRoot(t, rootPath)
	defer windows.CloseHandle(root)

	snapshot, err := captureWindowsRegistryHiveAtRoot(context.Background(), root, installation.WindowsDirectory, "SOFTWARE")
	if err != nil {
		t.Fatalf("captureWindowsRegistryHiveAtRoot: %v", err)
	}
	if snapshot == nil || snapshot.Size() == 0 {
		t.Fatal("capture returned an empty snapshot")
	}
	metadata := ReadRegistryMetadataSnapshot(snapshot, "SOFTWARE")
	if metadata.Status != RegistryMetadataAvailable {
		t.Fatalf("captured hive did not parse: %+v", metadata)
	}
	product, ok := metadataField(metadata, "ProductName")
	if !ok || product.StringValue != "Windows 11 Pro" {
		t.Fatalf("ProductName = %+v (found %t)", product, ok)
	}
}

func TestWindowsRegistryHiveRelativeOpenRejectsTraversal(t *testing.T) {
	rootPath, _ := makeWindowsHiveFixture(t)
	root := openWindowsTestDirectoryRoot(t, rootPath)
	defer windows.CloseHandle(root)

	for _, component := range []string{"..", ".", "System32\\Config", "C:"} {
		if handle, err := windowsOpenRelativeHandle(root, component, true, registryHiveDirectoryShare); err == nil {
			_ = windows.CloseHandle(handle)
			t.Errorf("unsafe component %q was accepted", component)
		}
	}
}

func TestWindowsRegistryHiveRelativeOpenRejectsDirectoryReparsePoint(t *testing.T) {
	rootPath := t.TempDir()
	outside := t.TempDir()
	link := filepath.Join(rootPath, "redirect")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("Windows symlink creation is unavailable in this runner: %v", err)
	}
	root := openWindowsTestDirectoryRoot(t, rootPath)
	defer windows.CloseHandle(root)

	if handle, err := windowsOpenRelativeHandle(root, "redirect", true, registryHiveDirectoryShare); err == nil {
		_ = windows.CloseHandle(handle)
		t.Fatal("directory reparse point was accepted")
	}
}

func TestWindowsRegistryHiveCaptureRejectsReparsePointsAtEveryPathLevel(t *testing.T) {
	tests := []struct {
		name  string
		level string
	}{
		{name: "Windows directory", level: "Windows"},
		{name: "System32 directory", level: "System32"},
		{name: "Config directory", level: "Config"},
		{name: "SOFTWARE hive file", level: "SOFTWARE"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			rootPath := t.TempDir()
			outside := t.TempDir()
			configOutside := filepath.Join(outside, "System32", "Config")
			if err := os.MkdirAll(configOutside, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(configOutside, "SOFTWARE"), buildSoftwareMetadataFixture(), 0o600); err != nil {
				t.Fatal(err)
			}

			realConfig := filepath.Join(rootPath, "Windows", "System32", "Config")
			if err := os.MkdirAll(realConfig, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(realConfig, "SOFTWARE"), buildSoftwareMetadataFixture(), 0o600); err != nil {
				t.Fatal(err)
			}

			var linkPath string
			var target string
			switch test.level {
			case "Windows":
				linkPath = filepath.Join(rootPath, "Windows")
				target = outside
			case "System32":
				linkPath = filepath.Join(rootPath, "Windows", "System32")
				target = filepath.Join(outside, "System32")
				if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
					t.Fatal(err)
				}
			case "Config":
				linkPath = filepath.Join(rootPath, "Windows", "System32", "Config")
				target = configOutside
			case "SOFTWARE":
				linkPath = filepath.Join(rootPath, "Windows", "System32", "Config", "SOFTWARE")
				target = filepath.Join(configOutside, "SOFTWARE")
			}

			if err := os.RemoveAll(linkPath); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, linkPath); err != nil {
				t.Skipf("Windows symlink creation is unavailable in this runner: %v", err)
			}

			root := openWindowsTestDirectoryRoot(t, rootPath)
			defer windows.CloseHandle(root)
			if snapshot, err := captureWindowsRegistryHiveAtRoot(context.Background(), root, "Windows", "SOFTWARE"); err == nil {
				if snapshot != nil {
					clear(snapshot.data)
				}
				t.Fatal("offline hive capture followed a reparse point in the selected path")
			}
		})
	}
}

func TestWindowsRegistryHiveHandleDeniesConcurrentWriter(t *testing.T) {
	rootPath, _ := makeWindowsHiveFixture(t)
	configPath := filepath.Join(rootPath, "Windows", "System32", "Config")
	root := openWindowsTestDirectoryRoot(t, rootPath)
	defer windows.CloseHandle(root)

	windowsHandle, err := windowsOpenRelativeHandle(root, "Windows", true, registryHiveDirectoryShare)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(windowsHandle)
	system32Handle, err := windowsOpenRelativeHandle(windowsHandle, "System32", true, registryHiveDirectoryShare)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(system32Handle)
	configHandle, err := windowsOpenRelativeHandle(system32Handle, "Config", true, registryHiveDirectoryShare)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(configHandle)
	hiveHandle, err := windowsOpenRelativeHandle(configHandle, "SOFTWARE", false, registryHiveFileShare)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(hiveHandle)

	writer, err := os.OpenFile(filepath.Join(configPath, "SOFTWARE"), os.O_WRONLY, 0)
	if err == nil {
		_ = writer.Close()
		t.Fatal("a concurrent writer opened the hive while its read handle was held")
	}
	if !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
		t.Fatalf("writer open error = %v, want ERROR_SHARING_VIOLATION", err)
	}
}
