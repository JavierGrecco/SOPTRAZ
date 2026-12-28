//go:build windows

package windowsdrivers

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

type nativePnPUtilInstaller struct {
	resolvePath func() (string, error)
}

var (
	kernel32PnPUtil        = windows.NewLazySystemDLL("kernel32.dll")
	getSystemDirectoryPnP = kernel32PnPUtil.NewProc("GetSystemDirectoryW")
)

func NewNativePackageInstaller() PackageInstaller {
	return nativePnPUtilInstaller{resolvePath: resolveNativePnPUtilPath}
}

func resolveNativePnPUtilPath() (string, error) {
	if err := getSystemDirectoryPnP.Find(); err != nil {
		return "", ErrRestoreInstallerUnavailable
	}
	buffer := make([]uint16, 32768)
	returned, _, _ := getSystemDirectoryPnP.Call(
		uintptr(unsafe.Pointer(&buffer[0])),
		uintptr(len(buffer)),
	)
	runtime.KeepAlive(buffer)
	if returned == 0 || returned >= uintptr(len(buffer)) {
		return "", ErrRestoreInstallerUnavailable
	}
	systemDirectory := windows.UTF16ToString(buffer[:returned])
	if systemDirectory == "" || !filepath.IsAbs(systemDirectory) {
		return "", ErrRestoreInstallerUnavailable
	}
	path := filepath.Join(systemDirectory, "pnputil.exe")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return "", ErrRestoreInstallerUnavailable
	}
	return path, nil
}

func (installer nativePnPUtilInstaller) Install(ctx context.Context, infPath string) (int, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return -1, err
	}
	if installer.resolvePath == nil || !filepath.IsAbs(infPath) {
		return -1, ErrRestoreInstallerUnavailable
	}
	pnputilPath, err := installer.resolvePath()
	if err != nil {
		return -1, ErrRestoreInstallerUnavailable
	}
	cmd := exec.CommandContext(ctx, pnputilPath, "/add-driver", infPath, "/install")
	cmd.Dir = filepath.Dir(pnputilPath)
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
