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

// ReadNVMeIdentifyControllerForProvider requires the exact, nonzero IOKit
// provider RegistryEntryID. The native implementation fixes NSID=0 and only
// returns controller Identify data, never namespace Identify data.
func ReadNVMeIdentifyControllerForProvider(
	ctx context.Context,
	device string,
	expectedProviderRegistryID uint64,
) (NVMeControllerIdentifyCapture, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return NVMeControllerIdentifyCapture{}, err
		}
	}
	if _, err := normalizeBSDName(device); err != nil {
		return NVMeControllerIdentifyCapture{}, err
	}
	if expectedProviderRegistryID == 0 {
		return NVMeControllerIdentifyCapture{}, ErrInvalidProviderRegistryID
	}
	if runtime.GOOS == "darwin" {
		return NVMeControllerIdentifyCapture{}, ErrCGODisabled
	}
	return NVMeControllerIdentifyCapture{}, ErrUnsupported
}

func ReadATAIdentify(ctx context.Context, device string) (ATAIdentifyCapture, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return ATAIdentifyCapture{}, err
		}
	}
	if _, err := normalizeBSDName(device); err != nil {
		return ATAIdentifyCapture{}, err
	}
	if runtime.GOOS == "darwin" {
		return ATAIdentifyCapture{}, ErrCGODisabled
	}
	return ATAIdentifyCapture{}, ErrUnsupported
}

// ReadATAIdentifyForProvider requires the same nonzero RegistryEntryID as
// the native implementation, even when the current build cannot access IOKit.
func ReadATAIdentifyForProvider(
	ctx context.Context,
	device string,
	expectedProviderRegistryID uint64,
) (ATAIdentifyCapture, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return ATAIdentifyCapture{}, err
		}
	}
	if _, err := normalizeBSDName(device); err != nil {
		return ATAIdentifyCapture{}, err
	}
	if expectedProviderRegistryID == 0 {
		return ATAIdentifyCapture{}, ErrInvalidProviderRegistryID
	}
	if runtime.GOOS == "darwin" {
		return ATAIdentifyCapture{}, ErrCGODisabled
	}
	return ATAIdentifyCapture{}, ErrUnsupported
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
