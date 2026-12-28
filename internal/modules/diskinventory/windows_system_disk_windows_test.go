//go:build windows

package diskinventory

import (
	"errors"
	"testing"
)

func testWindowsVolumeGUIDPath(id string) string {
	separator := string(rune(92))
	return separator + separator + "?" + separator + "Volume{" + id + "}" + separator
}

func TestResolveWindowsSystemVolumeRefUsesWindowsDirectoryAndMountPointAPIs(t *testing.T) {
	volumeRef := testWindowsVolumeGUIDPath("01234567-89ab-cdef-0123-456789abcdef")
	calls := []string{}
	resolved, err := resolveWindowsSystemVolumeRef(windowsSystemVolumeResolverAPI{
		windowsDirectory: func() (string, error) {
			calls = append(calls, "windows_directory")
			return "C:/Windows", nil
		},
		volumePathName: func(path string) (string, error) {
			calls = append(calls, "volume_path_name")
			if path != "C:/Windows" {
				t.Fatalf("GetVolumePathNameW input=%q, want Windows directory", path)
			}
			return "C:/", nil
		},
		volumeName: func(mountPath string) (string, error) {
			calls = append(calls, "volume_name")
			if mountPath != "C:/" {
				t.Fatalf("GetVolumeNameForVolumeMountPointW input=%q, want volume root", mountPath)
			}
			return volumeRef, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resolved != volumeRef {
		t.Fatalf("resolved Volume GUID=%q, want %q", resolved, volumeRef)
	}
	if len(calls) != 3 || calls[0] != "windows_directory" ||
		calls[1] != "volume_path_name" || calls[2] != "volume_name" {
		t.Fatalf("native API calls were not made in order: %#v", calls)
	}
}

func TestResolveWindowsSystemVolumeRefSupportsMountedFolderVolume(t *testing.T) {
	volumeRef := testWindowsVolumeGUIDPath("aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee")
	resolved, err := resolveWindowsSystemVolumeRef(windowsSystemVolumeResolverAPI{
		windowsDirectory: func() (string, error) { return "C:/MountedWindows/Windows", nil },
		volumePathName: func(path string) (string, error) {
			if path != "C:/MountedWindows/Windows" {
				t.Fatalf("unexpected Windows directory: %q", path)
			}
			return "C:/MountedWindows/", nil
		},
		volumeName: func(mountPath string) (string, error) {
			if mountPath != "C:/MountedWindows/" {
				t.Fatalf("unexpected mount path: %q", mountPath)
			}
			return volumeRef, nil
		},
	})
	if err != nil || resolved != volumeRef {
		t.Fatalf("mounted-folder Volume GUID resolution=%q error=%v", resolved, err)
	}
}

func TestResolveWindowsSystemVolumeRefRejectsInvalidNativeValues(t *testing.T) {
	validRef := testWindowsVolumeGUIDPath("01234567-89ab-cdef-0123-456789abcdef")
	cases := []struct {
		name       string
		windowsDir string
		mountPath  string
		volumeRef  string
	}{
		{name: "relative Windows directory", windowsDir: "Windows", mountPath: "C:/", volumeRef: validRef},
		{name: "UNC Windows directory", windowsDir: "//server/share/Windows", mountPath: "//server/share/", volumeRef: validRef},
		{name: "mount point without trailing separator", windowsDir: "C:/Windows", mountPath: "C:/", volumeRef: validRef[:len(validRef)-1]},
		{name: "malformed Volume GUID", windowsDir: "C:/Windows", mountPath: "C:/", volumeRef: testWindowsVolumeGUIDPath("not-a-guid")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := resolveWindowsSystemVolumeRef(windowsSystemVolumeResolverAPI{
				windowsDirectory: func() (string, error) { return tc.windowsDir, nil },
				volumePathName:   func(string) (string, error) { return tc.mountPath, nil },
				volumeName:       func(string) (string, error) { return tc.volumeRef, nil },
			})
			if err == nil {
				t.Fatalf("invalid native result was accepted: %#v", tc)
			}
		})
	}
}

func TestResolveWindowsSystemVolumeRefPropagatesNativeErrors(t *testing.T) {
	boom := errors.New("native call failed")
	_, err := resolveWindowsSystemVolumeRef(windowsSystemVolumeResolverAPI{
		windowsDirectory: func() (string, error) { return "", boom },
		volumePathName:   func(string) (string, error) { return "", nil },
		volumeName:       func(string) (string, error) { return "", nil },
	})
	if !errors.Is(err, boom) {
		t.Fatalf("Windows directory API error = %v, want wrapped sentinel", err)
	}
}

func TestResolveWindowsDestinationVolumeRefUsesMountPointAPIs(t *testing.T) {
	volumeRef := testWindowsVolumeGUIDPath("aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee")
	calls := []string{}
	resolved, err := resolveWindowsDestinationVolumeRef("F:/SOPTRAZ/Drivers", windowsSystemVolumeResolverAPI{
		volumePathName: func(path string) (string, error) {
			calls = append(calls, "volume_path")
			if path != "F:/SOPTRAZ/Drivers" {
				t.Fatalf("GetVolumePathNameW input=%q", path)
			}
			return "F:/", nil
		},
		volumeName: func(mountPath string) (string, error) {
			calls = append(calls, "volume_name")
			if mountPath != "F:/" {
				t.Fatalf("GetVolumeNameForVolumeMountPointW input=%q", mountPath)
			}
			return volumeRef, nil
		},
	})
	if err != nil || resolved != volumeRef {
		t.Fatalf("destination Volume GUID=%q error=%v", resolved, err)
	}
	if len(calls) != 2 || calls[0] != "volume_path" || calls[1] != "volume_name" {
		t.Fatalf("unexpected API sequence: %#v", calls)
	}
}

func TestResolveWindowsDestinationVolumeRefRejectsUnmappedOrUnsafePath(t *testing.T) {
	boom := errors.New("native path resolution failed")
	cases := []struct {
		name string
		path string
		api  windowsSystemVolumeResolverAPI
	}{
		{
			name: "relative path", path: "Drivers",
			api: windowsSystemVolumeResolverAPI{
				volumePathName: func(string) (string, error) { return "F:/", nil },
				volumeName: func(string) (string, error) {
					return testWindowsVolumeGUIDPath("aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"), nil
				},
			},
		},
		{
			name: "unmapped mount point", path: "F:/Drivers",
			api: windowsSystemVolumeResolverAPI{
				volumePathName: func(string) (string, error) { return "", boom },
				volumeName:     func(string) (string, error) { return "", nil },
			},
		},
		{
			name: "malformed volume guid", path: "F:/Drivers",
			api: windowsSystemVolumeResolverAPI{
				volumePathName: func(string) (string, error) { return "F:/", nil },
				volumeName:     func(string) (string, error) { return testWindowsVolumeGUIDPath("not-a-guid"), nil },
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := resolveWindowsDestinationVolumeRef(tc.path, tc.api); err == nil {
				t.Fatal("invalid destination volume resolution was accepted")
			}
		})
	}
}
