//go:build windows

package diskinventory

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const windowsSystemPathBufferChars = 32768

type windowsSystemVolumeResolverAPI struct {
	windowsDirectory func() (string, error)
	volumePathName   func(string) (string, error)
	volumeName       func(string) (string, error)
}

var (
	windowsKernel32SystemVolume = windows.NewLazySystemDLL("kernel32.dll")
	windowsGetWindowsDirectoryW = windowsKernel32SystemVolume.NewProc("GetWindowsDirectoryW")
	windowsGetVolumePathNameW   = windowsKernel32SystemVolume.NewProc("GetVolumePathNameW")
	windowsGetVolumeNameW       = windowsKernel32SystemVolume.NewProc("GetVolumeNameForVolumeMountPointW")
)

// DiscoverRunningWindowsSystemVolumeRef resolves the Volume GUID that contains
// the Windows directory of the currently running installation. It deliberately
// uses the native Windows directory API instead of a drive letter or an
// environment variable.
func DiscoverRunningWindowsSystemVolumeRef(ctx context.Context) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	api := windowsSystemVolumeResolverAPI{
		windowsDirectory: windowsRunningSystemDirectory,
		volumePathName:   windowsVolumePathNameForPath,
		volumeName:       windowsVolumeNameForMountPoint,
	}
	volumeRef, err := resolveWindowsSystemVolumeRef(api)
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return volumeRef, nil
}

// InspectRunningWindowsSystemDisk correlates the current Windows directory's
// volume with freshly enumerated physical disks and exact partition tables.
// A ready report exposes one stable physical source fingerprint for a later
// independent-destination check; it never opens a write handle or exports data.
func InspectRunningWindowsSystemDisk(ctx context.Context) WindowsRunningSystemDiskReport {
	if ctx == nil {
		ctx = context.Background()
	}
	volumeRef, err := DiscoverRunningWindowsSystemVolumeRef(ctx)
	if err != nil {
		report := newWindowsRunningSystemDiskBaseReport()
		report.Status = WindowsRunningSystemDiskUnavailable
		report.addFinding("windows_system_volume_resolution_failed", "blocker",
			"Windows no pudo resolver de forma segura el Volume GUID que contiene el directorio Windows en ejecución.")
		return report
	}
	reports := InspectWindowsVolumeBackings(ctx, []string{volumeRef})
	if len(reports) != 1 {
		report := newWindowsRunningSystemDiskBaseReport()
		report.VolumeRef = volumeRef
		report.Status = WindowsRunningSystemDiskUnavailable
		report.addFinding("windows_system_volume_backing_report_missing", "blocker",
			"No se recibió exactamente un informe de extents para el volumen Windows activo.")
		return report
	}
	return EvaluateWindowsRunningSystemDisk(volumeRef, reports[0])
}

func resolveWindowsSystemVolumeRef(api windowsSystemVolumeResolverAPI) (string, error) {
	if api.windowsDirectory == nil || api.volumePathName == nil || api.volumeName == nil {
		return "", errors.New("Windows system volume resolver API unavailable")
	}
	windowsDirectory, err := api.windowsDirectory()
	if err != nil {
		return "", fmt.Errorf("GetWindowsDirectoryW: %w", err)
	}
	if !validWindowsSystemDirectoryPath(windowsDirectory) {
		return "", errors.New("GetWindowsDirectoryW returned an invalid path")
	}
	mountPath, err := api.volumePathName(windowsDirectory)
	if err != nil {
		return "", fmt.Errorf("GetVolumePathNameW: %w", err)
	}
	if !validWindowsVolumeMountPointPath(mountPath) {
		return "", errors.New("GetVolumePathNameW returned an invalid volume mount point")
	}
	volumeRef, err := api.volumeName(mountPath)
	if err != nil {
		return "", fmt.Errorf("GetVolumeNameForVolumeMountPointW: %w", err)
	}
	if !validWindowsVolumeGUIDPath(volumeRef) {
		return "", errors.New("GetVolumeNameForVolumeMountPointW returned an invalid Volume GUID")
	}
	return volumeRef, nil
}

func validWindowsSystemDirectoryPath(path string) bool {
	if path == "" || len(path) > windowsSystemPathBufferChars ||
		strings.ContainsRune(path, 0) || strings.ContainsAny(path, "\r\n\t") {
		return false
	}
	// GetWindowsDirectoryW normally returns a drive-rooted absolute path.
	// Reject relative, device namespace and UNC paths rather than guessing.
	return len(path) >= 3 &&
		((path[0] >= 'A' && path[0] <= 'Z') || (path[0] >= 'a' && path[0] <= 'z')) &&
		path[1] == ':' && (path[2] == '\\' || path[2] == '/')
}

func validWindowsVolumeMountPointPath(path string) bool {
	if path == "" || len(path) > windowsSystemPathBufferChars ||
		strings.ContainsRune(path, 0) || strings.ContainsAny(path, "\r\n\t") {
		return false
	}
	if !strings.HasSuffix(path, "\\") && !strings.HasSuffix(path, "/") {
		return false
	}
	if strings.Contains(path, "..") {
		return false
	}
	return true
}

func windowsRunningSystemDirectory() (string, error) {
	if err := windowsGetWindowsDirectoryW.Find(); err != nil {
		return "", err
	}
	buffer := make([]uint16, windowsSystemPathBufferChars)
	returned, _, callErr := windowsGetWindowsDirectoryW.Call(
		uintptr(unsafe.Pointer(&buffer[0])),
		uintptr(len(buffer)),
	)
	runtime.KeepAlive(buffer)
	if returned == 0 {
		return "", windowsSystemCallError(callErr)
	}
	if returned >= uintptr(len(buffer)) {
		return "", errors.New("GetWindowsDirectoryW path exceeds the bounded buffer")
	}
	return windows.UTF16ToString(buffer[:returned]), nil
}

func windowsVolumePathNameForPath(path string) (string, error) {
	if !validWindowsSystemDirectoryPath(path) {
		return "", errors.New("invalid Windows directory input")
	}
	if err := windowsGetVolumePathNameW.Find(); err != nil {
		return "", err
	}
	input, err := windows.UTF16FromString(path)
	if err != nil {
		return "", err
	}
	buffer := make([]uint16, windowsSystemPathBufferChars)
	returned, _, callErr := windowsGetVolumePathNameW.Call(
		uintptr(unsafe.Pointer(&input[0])),
		uintptr(unsafe.Pointer(&buffer[0])),
		uintptr(len(buffer)),
	)
	runtime.KeepAlive(input)
	runtime.KeepAlive(buffer)
	if returned == 0 {
		return "", windowsSystemCallError(callErr)
	}
	return windows.UTF16ToString(buffer), nil
}

func windowsVolumeNameForMountPoint(mountPath string) (string, error) {
	if !validWindowsVolumeMountPointPath(mountPath) {
		return "", errors.New("invalid Windows volume mount point input")
	}
	if err := windowsGetVolumeNameW.Find(); err != nil {
		return "", err
	}
	input, err := windows.UTF16FromString(mountPath)
	if err != nil {
		return "", err
	}
	buffer := make([]uint16, 128)
	returned, _, callErr := windowsGetVolumeNameW.Call(
		uintptr(unsafe.Pointer(&input[0])),
		uintptr(unsafe.Pointer(&buffer[0])),
		uintptr(len(buffer)),
	)
	runtime.KeepAlive(input)
	runtime.KeepAlive(buffer)
	if returned == 0 {
		return "", windowsSystemCallError(callErr)
	}
	if returned >= uintptr(len(buffer)) {
		return "", errors.New("GetVolumeNameForVolumeMountPointW result exceeds the bounded buffer")
	}
	return windows.UTF16ToString(buffer[:returned]), nil
}

func windowsSystemCallError(callErr error) error {
	lastErr := windows.GetLastError()
	if lastErr != nil && !errors.Is(lastErr, windows.ERROR_SUCCESS) {
		return lastErr
	}
	if callErr != nil && !errors.Is(callErr, windows.ERROR_SUCCESS) {
		return callErr
	}
	return errors.New("Windows API call failed without an extended error")
}
