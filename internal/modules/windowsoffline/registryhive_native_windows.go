//go:build windows

package windowsoffline

import (
	"context"
	"errors"
	"os"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

type nativeRegistryHiveSnapshotSource struct{}

const (
	registryHiveDirectoryShare = windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE
	registryHiveFileShare      = windows.FILE_SHARE_READ
	registryHiveOpenOptions    = windows.FILE_OPEN_REPARSE_POINT | windows.FILE_SYNCHRONOUS_IO_NONALERT
)

// CaptureRegistryHiveSnapshot acquires one allowlisted hive under the selected
// installation. Every directory is opened relative to its parent handle, so
// path components are not re-resolved from a mutable absolute path.
func (nativeRegistryHiveSnapshotSource) CaptureRegistryHiveSnapshot(
	ctx context.Context,
	installation Installation,
	hive string,
) (*RegistryHiveSnapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !validVolumeRef(installation.VolumeRef) {
		return nil, errors.New("registry hive capture: volume reference rejected")
	}
	if installation.WindowsDirectory == "" ||
		safeDirectoryName(installation.WindowsDirectory) != installation.WindowsDirectory {
		return nil, errors.New("registry hive capture: Windows directory component rejected")
	}
	hive = strings.ToUpper(strings.TrimSpace(hive))
	if hive != "SOFTWARE" && hive != "SYSTEM" {
		return nil, ErrRegistryHiveSnapshotUnsupported
	}

	root, err := windowsOpenVolumeRoot(installation.VolumeRef)
	if err != nil {
		return nil, errors.New("registry hive capture: selected volume root could not be opened safely")
	}
	defer windows.CloseHandle(root)

	return captureWindowsRegistryHiveAtRoot(ctx, root, installation.WindowsDirectory, hive)
}

// captureWindowsRegistryHiveAtRoot is also exercised by the Windows tests with
// a temporary directory handle instead of a real Volume GUID root.
func captureWindowsRegistryHiveAtRoot(
	ctx context.Context,
	root windows.Handle,
	windowsDirectory string,
	hive string,
) (*RegistryHiveSnapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if windowsDirectory == "" || safeDirectoryName(windowsDirectory) != windowsDirectory {
		return nil, errors.New("registry hive capture: Windows directory component rejected")
	}
	hive = strings.ToUpper(strings.TrimSpace(hive))
	if hive != "SOFTWARE" && hive != "SYSTEM" {
		return nil, ErrRegistryHiveSnapshotUnsupported
	}

	windowsHandle, err := windowsOpenRelativeHandle(root, windowsDirectory, true, registryHiveDirectoryShare)
	if err != nil {
		return nil, errors.New("registry hive capture: Windows directory is missing, unsafe, or unsupported")
	}
	defer windows.CloseHandle(windowsHandle)

	system32Handle, err := windowsOpenRelativeHandle(windowsHandle, "System32", true, registryHiveDirectoryShare)
	if err != nil {
		return nil, errors.New("registry hive capture: System32 directory is missing or unsafe")
	}
	defer windows.CloseHandle(system32Handle)

	configHandle, err := windowsOpenRelativeHandle(system32Handle, "Config", true, registryHiveDirectoryShare)
	if err != nil {
		return nil, errors.New("registry hive capture: Config directory is missing or unsafe")
	}
	defer windows.CloseHandle(configHandle)

	fileHandle, err := windowsOpenRelativeHandle(configHandle, hive, false, registryHiveFileShare)
	if err != nil {
		return nil, errors.New("registry hive capture: allowlisted hive file could not be opened read-only")
	}
	file := os.NewFile(uintptr(fileHandle), "offline-registry-hive")
	if file == nil {
		_ = windows.CloseHandle(fileHandle)
		return nil, errors.New("registry hive capture: file handle could not be wrapped")
	}
	defer file.Close()

	before, err := windowsFileInfoForHandle(windows.Handle(file.Fd()), false)
	if err != nil {
		return nil, errors.New("registry hive capture: initial file identity unavailable")
	}
	size := uint64(before.FileSizeHigh)<<32 | uint64(before.FileSizeLow)
	if size > uint64(^uint64(0)>>1) || !registryHiveSnapshotSizeAllowed(int64(size)) {
		return nil, errors.New("registry hive capture: file size outside supported range")
	}

	snapshot, err := captureRegistryHiveSnapshotContext(ctx, file, int64(size))
	if err != nil {
		return nil, err
	}
	after, err := windowsFileInfoForHandle(windows.Handle(file.Fd()), false)
	if err != nil || !sameWindowsHiveFileInfo(before, after) {
		clear(snapshot.data)
		return nil, errors.New("registry hive capture: source identity or metadata changed during capture")
	}
	return snapshot, nil
}

func windowsOpenVolumeRoot(volumeRef string) (windows.Handle, error) {
	if !validVolumeRef(volumeRef) {
		return windows.InvalidHandle, errors.New("invalid volume GUID reference")
	}
	path, err := windows.UTF16PtrFromString(volumeRef)
	if err != nil {
		return windows.InvalidHandle, err
	}
	handle, err := windows.CreateFile(
		path,
		windows.FILE_LIST_DIRECTORY|windows.FILE_READ_ATTRIBUTES|windows.SYNCHRONIZE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT,
		0,
	)
	runtime.KeepAlive(path)
	if err != nil {
		return windows.InvalidHandle, err
	}
	if _, err := windowsFileInfoForHandle(handle, true); err != nil {
		_ = windows.CloseHandle(handle)
		return windows.InvalidHandle, err
	}
	return handle, nil
}

func windowsOpenRelativeHandle(
	parent windows.Handle,
	component string,
	directory bool,
	shareMode uint32,
) (windows.Handle, error) {
	if parent == 0 || parent == windows.InvalidHandle ||
		component == "" || component == "." || component == ".." ||
		strings.ContainsAny(component, `\\/:`) {
		return windows.InvalidHandle, errors.New("unsafe relative path component")
	}
	name, err := windows.NewNTUnicodeString(component)
	if err != nil {
		return windows.InvalidHandle, err
	}
	attributes := windows.OBJECT_ATTRIBUTES{
		Length:        uint32(unsafe.Sizeof(windows.OBJECT_ATTRIBUTES{})),
		RootDirectory: parent,
		ObjectName:    name,
		Attributes:    windows.OBJ_CASE_INSENSITIVE | windows.OBJ_DONT_REPARSE,
	}
	access := uint32(windows.FILE_READ_ATTRIBUTES | windows.SYNCHRONIZE)
	options := uint32(registryHiveOpenOptions)
	if directory {
		access |= windows.FILE_LIST_DIRECTORY
		options |= windows.FILE_DIRECTORY_FILE
	} else {
		access |= windows.FILE_READ_DATA
		options |= windows.FILE_NON_DIRECTORY_FILE
	}

	var handle windows.Handle
	var statusBlock windows.IO_STATUS_BLOCK
	err = windows.NtCreateFile(
		&handle,
		access,
		&attributes,
		&statusBlock,
		nil,
		windows.FILE_ATTRIBUTE_NORMAL,
		shareMode,
		windows.FILE_OPEN,
		options,
		0,
		0,
	)
	runtime.KeepAlive(name)
	runtime.KeepAlive(&attributes)
	runtime.KeepAlive(&statusBlock)
	if err != nil {
		if handle != 0 && handle != windows.InvalidHandle {
			_ = windows.CloseHandle(handle)
		}
		return windows.InvalidHandle, err
	}
	if _, err := windowsFileInfoForHandle(handle, directory); err != nil {
		_ = windows.CloseHandle(handle)
		return windows.InvalidHandle, err
	}
	return handle, nil
}

func windowsFileInfoForHandle(handle windows.Handle, wantDirectory bool) (windows.ByHandleFileInformation, error) {
	var info windows.ByHandleFileInformation
	if handle == 0 || handle == windows.InvalidHandle {
		return info, errors.New("invalid Windows file handle")
	}
	if err := windows.GetFileInformationByHandle(handle, &info); err != nil {
		return info, err
	}
	if info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 ||
		info.FileAttributes&windows.FILE_ATTRIBUTE_DEVICE != 0 {
		return info, errors.New("reparse point or device handle rejected")
	}
	isDirectory := info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0
	if isDirectory != wantDirectory {
		return info, errors.New("Windows handle type does not match expected object")
	}
	return info, nil
}

func sameWindowsHiveFileInfo(before, after windows.ByHandleFileInformation) bool {
	return before.VolumeSerialNumber == after.VolumeSerialNumber &&
		before.FileIndexHigh == after.FileIndexHigh &&
		before.FileIndexLow == after.FileIndexLow &&
		before.FileSizeHigh == after.FileSizeHigh &&
		before.FileSizeLow == after.FileSizeLow &&
		before.CreationTime == after.CreationTime &&
		before.LastWriteTime == after.LastWriteTime &&
		after.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0 &&
		after.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0
}
