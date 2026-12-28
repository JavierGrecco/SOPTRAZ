//go:build windows

package windowsdrivers

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const dismOutputLimit = 64 << 10

type nativeDISMExporter struct {
	resolvePath func() (string, error)
}

var (
	kernel32DISM         = windows.NewLazySystemDLL("kernel32.dll")
	getSystemDirectoryW = kernel32DISM.NewProc("GetSystemDirectoryW")
)

func NewNativeExporter() Exporter {
	return nativeDISMExporter{resolvePath: resolveNativeDISMPath}
}

func resolveNativeDISMPath() (string, error) {
	if err := getSystemDirectoryW.Find(); err != nil {
		return "", ErrExporterUnavailable
	}
	buffer := make([]uint16, 32768)
	returned, _, callErr := getSystemDirectoryW.Call(
		uintptr(unsafe.Pointer(&buffer[0])),
		uintptr(len(buffer)),
	)
	runtime.KeepAlive(buffer)
	if returned == 0 || returned >= uintptr(len(buffer)) {
		_ = callErr
		return "", ErrExporterUnavailable
	}
	systemDirectory := windows.UTF16ToString(buffer[:returned])
	if systemDirectory == "" || !filepath.IsAbs(systemDirectory) {
		return "", ErrExporterUnavailable
	}
	path := filepath.Join(systemDirectory, "dism.exe")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return "", ErrExporterUnavailable
	}
	return path, nil
}

func (exporter nativeDISMExporter) Export(ctx context.Context, imageRoot, destination string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if exporter.resolvePath == nil || !validVolumeGUIDRef(imageRoot) ||
		!filepath.IsAbs(destination) || strings.TrimSpace(destination) == "" {
		return ErrExporterUnavailable
	}
	dismPath, err := exporter.resolvePath()
	if err != nil {
		return ErrExporterUnavailable
	}
	output := &boundedOutput{}
	cmd := exec.CommandContext(ctx, dismPath,
		"/Image:"+imageRoot,
		"/Export-Driver",
		"/Destination:"+destination,
	)
	cmd.Stdout = output
	cmd.Stderr = output
	cmd.Dir = filepath.Dir(dismPath)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return ErrExportFailed
	}
	return nil
}

type boundedOutput struct {
	mu      sync.Mutex
	written int
}

func (output *boundedOutput) Write(data []byte) (int, error) {
	output.mu.Lock()
	defer output.mu.Unlock()
	remaining := dismOutputLimit - output.written
	if remaining > 0 {
		if len(data) < remaining {
			output.written += len(data)
		} else {
			output.written = dismOutputLimit
		}
	}
	// DISM output is intentionally discarded. The count cap prevents a tool
	// output flood from causing unbounded memory use.
	return len(data), nil
}

