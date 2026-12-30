//go:build windows

package windowsdrivers

import (
	"context"
	"errors"
	"io"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

type nativeDISMOfflinePackageInstaller struct {
	resolvePath func() (string, error)
}

func NewNativeOfflinePackageInstaller() OfflinePackageInstaller {
	return nativeDISMOfflinePackageInstaller{resolvePath: resolveNativeDISMPath}
}

func (installer nativeDISMOfflinePackageInstaller) AddDriver(ctx context.Context, imageRoot, infPath string) (int, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return -1, err
	}
	if installer.resolvePath == nil || !validVolumeGUIDRef(imageRoot) || !filepath.IsAbs(infPath) {
		return -1, ErrRestoreInstallerUnavailable
	}
	dismPath, err := installer.resolvePath()
	if err != nil {
		return -1, ErrRestoreInstallerUnavailable
	}
	cmd := exec.CommandContext(ctx, dismPath,
		"/Image:"+imageRoot,
		"/Add-Driver",
		"/Driver:"+infPath,
	)
	cmd.Dir = filepath.Dir(dismPath)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	err = cmd.Run()
	if err == nil {
		return 0, nil
	}
	if ctx.Err() != nil {
		return -1, ctx.Err()
	}
	var exitError *exec.ExitError
	if errors.As(err, &exitError) {
		return exitError.ExitCode(), nil
	}
	return -1, err
}

var (
	kernel32OfflineTarget        = windows.NewLazySystemDLL("kernel32.dll")
	getWindowsDirectoryOffline   = kernel32OfflineTarget.NewProc("GetWindowsDirectoryW")
	getVolumePathNameOffline     = kernel32OfflineTarget.NewProc("GetVolumePathNameW")
	getVolumeNameForMountOffline = kernel32OfflineTarget.NewProc("GetVolumeNameForVolumeMountPointW")
)

// VerifyNativeOfflineTarget fails closed when the selected image is the
// running Windows/WinPE volume or the current environment's volume identity
// cannot be resolved.
func VerifyNativeOfflineTarget(ctx context.Context, imageRoot string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !validVolumeGUIDRef(imageRoot) {
		return ErrRestoreTargetUnverified
	}
	for _, procedure := range []*windows.LazyProc{
		getWindowsDirectoryOffline, getVolumePathNameOffline, getVolumeNameForMountOffline,
	} {
		if err := procedure.Find(); err != nil {
			return ErrRestoreTargetUnverified
		}
	}
	windowsDirectory := make([]uint16, 32768)
	n, _, _ := getWindowsDirectoryOffline.Call(
		uintptr(unsafe.Pointer(&windowsDirectory[0])),
		uintptr(len(windowsDirectory)),
	)
	runtime.KeepAlive(windowsDirectory)
	if n == 0 || n >= uintptr(len(windowsDirectory)) {
		return ErrRestoreTargetUnverified
	}
	directory := windows.UTF16ToString(windowsDirectory[:n])
	directoryPtr, err := syscall.UTF16PtrFromString(directory)
	if err != nil {
		return ErrRestoreTargetUnverified
	}
	mountPoint := make([]uint16, 32768)
	ok, _, _ := getVolumePathNameOffline.Call(
		uintptr(unsafe.Pointer(directoryPtr)),
		uintptr(unsafe.Pointer(&mountPoint[0])),
		uintptr(len(mountPoint)),
	)
	runtime.KeepAlive(directoryPtr)
	runtime.KeepAlive(mountPoint)
	if ok == 0 {
		return ErrRestoreTargetUnverified
	}
	mount := windows.UTF16ToString(mountPoint)
	if !strings.HasSuffix(mount, string(filepath.Separator)) {
		mount += string(filepath.Separator)
	}
	mountPtr, err := syscall.UTF16PtrFromString(mount)
	if err != nil {
		return ErrRestoreTargetUnverified
	}
	volumeName := make([]uint16, 32768)
	ok, _, _ = getVolumeNameForMountOffline.Call(
		uintptr(unsafe.Pointer(mountPtr)),
		uintptr(unsafe.Pointer(&volumeName[0])),
		uintptr(len(volumeName)),
	)
	runtime.KeepAlive(mountPtr)
	runtime.KeepAlive(volumeName)
	if ok == 0 {
		return ErrRestoreTargetUnverified
	}
	runningVolume := windows.UTF16ToString(volumeName)
	if !validVolumeGUIDRef(runningVolume) {
		return ErrRestoreTargetUnverified
	}
	if strings.EqualFold(runningVolume, imageRoot) {
		return ErrRestoreTargetIsRunning
	}
	return ctx.Err()
}
