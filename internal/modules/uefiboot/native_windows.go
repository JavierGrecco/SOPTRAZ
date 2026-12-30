//go:build windows

package uefiboot

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"syscall"
	"unsafe"
)

const (
	efiGlobalVariableGUID    = "{8BE4DF61-93CA-11D2-AA0D-00E098032B8C}"
	firmwareTypeBIOS         = 1
	firmwareTypeUEFI         = 2
	windowsErrorEnvVarAbsent = syscall.Errno(203)
	windowsErrorAccessDenied = syscall.Errno(5)
	windowsErrorPrivilege    = syscall.Errno(1314)
)

var (
	kernel32                         = syscall.NewLazyDLL("kernel32.dll")
	getFirmwareTypeProc              = kernel32.NewProc("GetFirmwareType")
	getFirmwareEnvironmentVariableEx = kernel32.NewProc("GetFirmwareEnvironmentVariableExW")
)

type nativeSource struct{}

func NewNativeSource() Source { return nativeSource{} }

func (nativeSource) FirmwareType(ctx context.Context) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return FirmwareUnknown, err
	}
	if err := getFirmwareTypeProc.Find(); err != nil {
		return FirmwareUnknown, ErrUnsupported
	}
	var firmwareType uint32
	result, _, callErr := getFirmwareTypeProc.Call(uintptr(unsafe.Pointer(&firmwareType)))
	runtime.KeepAlive(&firmwareType)
	if result == 0 {
		if callErr != nil {
			return FirmwareUnknown, fmt.Errorf("GetFirmwareType failed: %w", callErr)
		}
		return FirmwareUnknown, errors.New("GetFirmwareType returned no firmware type")
	}
	switch firmwareType {
	case firmwareTypeUEFI:
		return FirmwareUEFI, nil
	case firmwareTypeBIOS:
		return FirmwareBIOS, nil
	default:
		return FirmwareUnknown, nil
	}
}

func (nativeSource) ReadVariable(ctx context.Context, name string) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !validVariableName(name) {
		return nil, errors.New("UEFI variable name rejected")
	}
	if err := getFirmwareEnvironmentVariableEx.Find(); err != nil {
		return nil, ErrUnsupported
	}
	namePointer, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	guidPointer, err := syscall.UTF16PtrFromString(efiGlobalVariableGUID)
	if err != nil {
		return nil, err
	}
	buffer := make([]byte, MaxVariableBytes)
	var attributes uint32
	read, _, callErr := getFirmwareEnvironmentVariableEx.Call(
		uintptr(unsafe.Pointer(namePointer)),
		uintptr(unsafe.Pointer(guidPointer)),
		uintptr(unsafe.Pointer(&buffer[0])),
		uintptr(len(buffer)),
		uintptr(unsafe.Pointer(&attributes)),
	)
	runtime.KeepAlive(namePointer)
	runtime.KeepAlive(guidPointer)
	runtime.KeepAlive(buffer)
	runtime.KeepAlive(&attributes)
	if read == 0 {
		if code, ok := callErr.(syscall.Errno); ok {
			switch code {
			case 0:
				return nil, errors.New("UEFI variable API returned an empty result")
			case windowsErrorEnvVarAbsent:
				return nil, ErrVariableNotFound
			case windowsErrorAccessDenied, windowsErrorPrivilege:
				return nil, ErrVariableAccessDenied
			}
		}
		if callErr != nil {
			return nil, fmt.Errorf("UEFI variable read failed: %w", callErr)
		}
		return nil, errors.New("UEFI variable read failed")
	}
	if read > uintptr(len(buffer)) {
		return nil, errors.New("UEFI variable result exceeds the fixed buffer")
	}
	return append([]byte(nil), buffer[:int(read)]...), nil
}

func validVariableName(name string) bool {
	switch name {
	case "BootOrder", "BootCurrent", "BootNext":
		return true
	}
	if len(name) != 8 || name[:4] != "Boot" {
		return false
	}
	for _, value := range name[4:] {
		if (value < '0' || value > '9') && (value < 'A' || value > 'F') {
			return false
		}
	}
	return true
}
