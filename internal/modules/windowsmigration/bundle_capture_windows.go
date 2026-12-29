//go:build windows

package windowsmigration

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	bundleFileAttributeOffline            = 0x00001000
	bundleFileAttributeRecallOnOpen       = 0x00040000
	bundleFileAttributeRecallOnDataAccess = 0x00400000
	bundleFileAttributeNormal             = 0x00000080
	bundleFileFlagWriteThrough            = 0x80000000
	bundleMoveFileWriteThrough            = 0x00000008
)

var (
	bundleKernel32         = windows.NewLazySystemDLL("kernel32.dll")
	bundleGetAttributes    = bundleKernel32.NewProc("GetFileAttributesW")
	bundleGetDiskFreeSpace = bundleKernel32.NewProc("GetDiskFreeSpaceExW")
	bundleMoveFile         = bundleKernel32.NewProc("MoveFileExW")
)

type nativeMigrationBundleFileSystem struct{}

func newNativeBundleFileSystem() BundleFileSystem {
	return nativeMigrationBundleFileSystem{}
}

func (nativeMigrationBundleFileSystem) ValidateDirectory(path string) error {
	attributes, err := bundlePathAttributes(path)
	if err != nil || attributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 ||
		attributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 ||
		attributes&(bundleFileAttributeOffline|bundleFileAttributeRecallOnOpen|bundleFileAttributeRecallOnDataAccess) != 0 {
		return errors.New("directory is not an ordinary local directory")
	}
	return nil
}

func (fsys nativeMigrationBundleFileSystem) ValidatePath(root, relativePath string, finalIsDirectory bool) error {
	if err := fsys.ValidateDirectory(root); err != nil || !validBundlePath(relativePath) {
		return errors.New("relative path is unsafe or its root is unavailable")
	}
	parts := strings.Split(relativePath, "/")
	current := root
	for index, part := range parts {
		current = filepath.Join(current, part)
		attributes, err := bundlePathAttributes(current)
		if err != nil || attributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 ||
			attributes&(bundleFileAttributeOffline|bundleFileAttributeRecallOnOpen|bundleFileAttributeRecallOnDataAccess) != 0 {
			return errors.New("path contains a reparse point or unavailable placeholder")
		}
		isDirectory := attributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0
		last := index == len(parts)-1
		if !last && !isDirectory {
			return errors.New("path parent is not a directory")
		}
		if last && isDirectory != finalIsDirectory {
			return errors.New("path has an unexpected file type")
		}
	}
	return nil
}

func (nativeMigrationBundleFileSystem) MkdirTemp(root, prefix string) (string, error) {
	return os.MkdirTemp(root, prefix)
}

func (fsys nativeMigrationBundleFileSystem) Mkdir(path string) error {
	if err := os.Mkdir(path, 0o700); err != nil {
		return err
	}
	return fsys.ValidateDirectory(path)
}

func (nativeMigrationBundleFileSystem) Lstat(path string) (os.FileInfo, error) {
	return os.Lstat(path)
}

func (nativeMigrationBundleFileSystem) OpenSource(path string) (io.ReadCloser, error) {
	return openMigrationBundleFile(path, windows.GENERIC_READ, windows.FILE_SHARE_READ,
		windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_OPEN_NO_RECALL|windows.FILE_FLAG_SEQUENTIAL_SCAN)
}

func (nativeMigrationBundleFileSystem) CreateExclusive(path string) (BundleSyncWriteCloser, error) {
	return openMigrationBundleFile(path, windows.GENERIC_WRITE, 0,
		windows.CREATE_NEW, bundleFileAttributeNormal|windows.FILE_FLAG_OPEN_REPARSE_POINT|bundleFileFlagWriteThrough)
}

func (nativeMigrationBundleFileSystem) OpenDestination(path string) (io.ReadCloser, error) {
	return openMigrationBundleFile(path, windows.GENERIC_READ, windows.FILE_SHARE_READ,
		windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_OPEN_NO_RECALL|windows.FILE_FLAG_SEQUENTIAL_SCAN)
}

func (nativeMigrationBundleFileSystem) AvailableBytes(path string) (uint64, error) {
	if err := bundleGetDiskFreeSpace.Find(); err != nil {
		return 0, err
	}
	pointer, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	var available, total, free uint64
	result, _, callErr := bundleGetDiskFreeSpace.Call(
		uintptr(unsafe.Pointer(pointer)),
		uintptr(unsafe.Pointer(&available)),
		uintptr(unsafe.Pointer(&total)),
		uintptr(unsafe.Pointer(&free)),
	)
	runtime.KeepAlive(pointer)
	runtime.KeepAlive(&available)
	runtime.KeepAlive(&total)
	runtime.KeepAlive(&free)
	if result == 0 {
		return 0, callErr
	}
	return available, nil
}

func (nativeMigrationBundleFileSystem) Rename(oldPath, newPath string) error {
	if err := bundleMoveFile.Find(); err != nil {
		return err
	}
	oldPointer, err := windows.UTF16PtrFromString(oldPath)
	if err != nil {
		return err
	}
	newPointer, err := windows.UTF16PtrFromString(newPath)
	if err != nil {
		return err
	}
	result, _, callErr := bundleMoveFile.Call(
		uintptr(unsafe.Pointer(oldPointer)),
		uintptr(unsafe.Pointer(newPointer)),
		bundleMoveFileWriteThrough,
	)
	runtime.KeepAlive(oldPointer)
	runtime.KeepAlive(newPointer)
	if result == 0 {
		return callErr
	}
	return nil
}

func (nativeMigrationBundleFileSystem) RemoveAll(path string) error {
	return os.RemoveAll(path)
}

func openMigrationBundleFile(path string, access, share, disposition, flags uint32) (*os.File, error) {
	pathPointer, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	handle, err := windows.CreateFile(pathPointer, access, share, nil, disposition, flags, 0)
	runtime.KeepAlive(pathPointer)
	if err != nil {
		return nil, err
	}
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(handle, &info); err != nil {
		_ = windows.CloseHandle(handle)
		return nil, err
	}
	const unavailable = windows.FILE_ATTRIBUTE_REPARSE_POINT |
		bundleFileAttributeOffline |
		bundleFileAttributeRecallOnOpen |
		bundleFileAttributeRecallOnDataAccess
	if info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0 || info.FileAttributes&unavailable != 0 {
		_ = windows.CloseHandle(handle)
		return nil, errors.New("bundle artifact is not an ordinary local file")
	}
	file := os.NewFile(uintptr(handle), path)
	if file == nil {
		_ = windows.CloseHandle(handle)
		return nil, errors.New("could not wrap migration bundle file handle")
	}
	return file, nil
}

func bundlePathAttributes(path string) (uint32, error) {
	if err := bundleGetAttributes.Find(); err != nil {
		return 0, err
	}
	pointer, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	attributes, _, callErr := bundleGetAttributes.Call(uintptr(unsafe.Pointer(pointer)))
	runtime.KeepAlive(pointer)
	if uint32(attributes) == ^uint32(0) {
		return 0, callErr
	}
	return uint32(attributes), nil
}
