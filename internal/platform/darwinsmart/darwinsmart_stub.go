//go:build !darwin || !cgo

package darwinsmart

import (
	"context"
	"runtime"
)

func ReadNVMe(ctx context.Context, device string) (NVMeCapture, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return NVMeCapture{}, err
		}
	}
	if _, err := normalizeBSDName(device); err != nil {
		return NVMeCapture{}, err
	}
	if runtime.GOOS == "darwin" {
		return NVMeCapture{}, ErrCGODisabled
	}
	return NVMeCapture{}, ErrUnsupported
}

func ReadATA(ctx context.Context, device string) (Capture, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return Capture{}, err
		}
	}
	if _, err := normalizeBSDName(device); err != nil {
		return Capture{}, err
	}
	if runtime.GOOS == "darwin" {
		return Capture{}, ErrCGODisabled
	}
	return Capture{}, ErrUnsupported
}
