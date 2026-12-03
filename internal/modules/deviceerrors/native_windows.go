//go:build windows

package deviceerrors

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	deviceErrorSource = "windows-setupapi-pnp"
	digcfPresent      = 0x00000002
	digcfAllClasses   = 0x00000004
	spdrpDeviceDesc   = 0x00000000
	spdrpClass        = 0x00000007
	spdrpFriendlyName = 0x0000000c
	regSZ             = 1
	devpropTypeInt32  = 0x00000006
)

type deviceInfoData struct {
	CbSize    uint32
	ClassGUID windows.GUID
	DevInst   uint32
	Reserved  uintptr
}

type devpropKey struct {
	FmtID windows.GUID
	Pid   uint32
}

var (
	setupAPIDLL                      = windows.NewLazySystemDLL("setupapi.dll")
	setupDiGetClassDevs              = setupAPIDLL.NewProc("SetupDiGetClassDevsW")
	setupDiEnumDeviceInfo            = setupAPIDLL.NewProc("SetupDiEnumDeviceInfo")
	setupDiDestroyDeviceInfoList     = setupAPIDLL.NewProc("SetupDiDestroyDeviceInfoList")
	setupDiGetDeviceProperty         = setupAPIDLL.NewProc("SetupDiGetDevicePropertyW")
	setupDiGetDeviceRegistryProperty = setupAPIDLL.NewProc("SetupDiGetDeviceRegistryPropertyW")
	deviceProblemCodeKey             = devpropKey{
		// DEVPKEY_Device_ProblemCode is the read-only problem-code property.
		FmtID: windows.GUID{
			Data1: 0x4340a6c5, Data2: 0x93fa, Data3: 0x4706,
			Data4: [8]byte{0x97, 0x2c, 0x7b, 0x64, 0x80, 0x08, 0xa5, 0xa7},
		},
		Pid: 3,
	}
)

type nativeSource struct{}

func NewNativeSource() Source { return nativeSource{} }

func (nativeSource) Snapshot(ctx context.Context, maximum int) (Snapshot, error) {
	if ctx == nil {
		return Snapshot{}, ErrSourceUnavailable
	}
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	if maximum < 1 || maximum > MaxDevicesToInspect {
		maximum = MaxDevicesToInspect
	}
	for _, proc := range []*windows.LazyProc{
		setupDiGetClassDevs, setupDiEnumDeviceInfo, setupDiDestroyDeviceInfoList,
		setupDiGetDeviceProperty, setupDiGetDeviceRegistryProperty,
	} {
		if err := proc.Find(); err != nil {
			return Snapshot{}, ErrSourceUnavailable
		}
	}
	handle, _, callErr := setupDiGetClassDevs.Call(0, 0, 0, digcfAllClasses|digcfPresent)
	if handle == ^uintptr(0) {
		if errors.Is(callErr, windows.ERROR_ACCESS_DENIED) {
			return Snapshot{}, ErrSourcePermissionDenied
		}
		return Snapshot{}, fmt.Errorf("%w: SetupDiGetClassDevsW", ErrSourceUnavailable)
	}
	defer func() { _, _, _ = setupDiDestroyDeviceInfoList.Call(handle) }()

	snapshot := Snapshot{Source: deviceErrorSource, CollectionStatus: CollectionOK, Issues: []DeviceIssue{}, Warnings: []Warning{}}
	var propertyFailures int
	var enumerationComplete bool
	var index uint32
	for ; index < uint32(maximum); index++ {
		if err := ctx.Err(); err != nil {
			snapshot.CollectionStatus = CollectionPartial
			snapshot.Warnings = append(snapshot.Warnings, Warning{Code: "device_enumeration_interrupted", Count: 1, Message: "La enumeración PnP se interrumpió; el resultado es parcial."})
			break
		}
		var info deviceInfoData
		info.CbSize = uint32(unsafe.Sizeof(info))
		ok, _, enumErr := setupDiEnumDeviceInfo.Call(handle, uintptr(index), uintptr(unsafe.Pointer(&info)))
		runtime.KeepAlive(&info)
		if ok == 0 {
			if errors.Is(enumErr, windows.ERROR_NO_MORE_ITEMS) {
				enumerationComplete = true
				break
			}
			snapshot.CollectionStatus = CollectionPartial
			snapshot.Warnings = append(snapshot.Warnings, Warning{Code: "device_enumeration_failed", Count: 1, Message: "Windows no pudo completar la enumeración de dispositivos presentes."})
			break
		}
		snapshot.InspectedCount++
		problemCode, found, err := readProblemCode(handle, &info)
		if err != nil {
			propertyFailures++
			snapshot.CollectionStatus = CollectionPartial
			continue
		}
		if !found {
			continue
		}
		name := readDeviceString(handle, &info, spdrpFriendlyName)
		if name == "" {
			name = readDeviceString(handle, &info, spdrpDeviceDesc)
		}
		if name == "" {
			name = "Dispositivo sin nombre disponible"
		}
		snapshot.Issues = append(snapshot.Issues, DeviceIssue{
			Name: name, Class: readDeviceString(handle, &info, spdrpClass), ProblemCode: problemCode,
		})
	}
	if propertyFailures > 0 {
		snapshot.Warnings = append(snapshot.Warnings, Warning{Code: "device_problem_property_unavailable", Count: propertyFailures, Message: "Windows no permitió leer el código de problema de algunos dispositivos; la captura es parcial."})
	}
	if index >= uint32(maximum) && !enumerationComplete {
		var info deviceInfoData
		info.CbSize = uint32(unsafe.Sizeof(info))
		ok, _, enumErr := setupDiEnumDeviceInfo.Call(handle, uintptr(index), uintptr(unsafe.Pointer(&info)))
		runtime.KeepAlive(&info)
		if ok != 0 {
			snapshot.Truncated = true
			snapshot.CollectionStatus = CollectionPartial
			snapshot.Warnings = append(snapshot.Warnings, Warning{Code: "device_inspection_limit", Count: 1, Message: "Se alcanzó el límite de dispositivos inspeccionados; la captura está truncada."})
		} else if !errors.Is(enumErr, windows.ERROR_NO_MORE_ITEMS) {
			snapshot.CollectionStatus = CollectionPartial
			snapshot.Warnings = append(snapshot.Warnings, Warning{Code: "device_enumeration_incomplete", Count: 1, Message: "Windows no pudo confirmar si existían más dispositivos después del límite."})
		}
	}
	return snapshot, nil
}

func readProblemCode(deviceSet uintptr, info *deviceInfoData) (uint32, bool, error) {
	var propertyType uint32
	var requiredSize uint32
	var problemCode int32
	ok, _, callErr := setupDiGetDeviceProperty.Call(
		deviceSet, uintptr(unsafe.Pointer(info)),
		uintptr(unsafe.Pointer(&deviceProblemCodeKey)),
		uintptr(unsafe.Pointer(&propertyType)),
		uintptr(unsafe.Pointer(&problemCode)),
		unsafe.Sizeof(problemCode),
		uintptr(unsafe.Pointer(&requiredSize)), 0,
	)
	runtime.KeepAlive(info)
	runtime.KeepAlive(&deviceProblemCodeKey)
	runtime.KeepAlive(&problemCode)
	runtime.KeepAlive(&requiredSize)
	if ok == 0 {
		if errors.Is(callErr, windows.ERROR_NOT_FOUND) {
			return 0, false, nil
		}
		if errors.Is(callErr, windows.ERROR_ACCESS_DENIED) {
			return 0, false, ErrSourcePermissionDenied
		}
		return 0, false, fmt.Errorf("SetupDiGetDevicePropertyW: %w", callErr)
	}
	if propertyType != devpropTypeInt32 || requiredSize != uint32(unsafe.Sizeof(problemCode)) || problemCode < 0 {
		return 0, false, fmt.Errorf("SetupDiGetDevicePropertyW devolvió un tipo, tamaño o código no válido")
	}
	if problemCode == 0 {
		return 0, false, nil
	}
	return uint32(problemCode), true, nil
}

func readDeviceString(deviceSet uintptr, info *deviceInfoData, property uint32) string {
	buffer := make([]uint16, 512)
	var propertyType uint32
	var requiredSize uint32
	ok, _, _ := setupDiGetDeviceRegistryProperty.Call(
		deviceSet, uintptr(unsafe.Pointer(info)), uintptr(property),
		uintptr(unsafe.Pointer(&propertyType)), uintptr(unsafe.Pointer(&buffer[0])),
		uintptr(len(buffer)*2), uintptr(unsafe.Pointer(&requiredSize)),
	)
	runtime.KeepAlive(info)
	runtime.KeepAlive(buffer)
	if ok == 0 || propertyType != regSZ {
		return ""
	}
	return windows.UTF16ToString(buffer)
}
