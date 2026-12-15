//go:build windows

package graphics

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	windowsGraphicsSource = "windows-setupapi-display-class"
	digcfPresent          = 0x00000002
	spdrpDeviceDesc       = 0x00000000
	spdrpHardwareID       = 0x00000001
	spdrpMfg              = 0x0000000b
	spdrpFriendlyName     = 0x0000000c
	regSZ                 = 1
	regMultiSZ            = 7
	devpropTypeInt32      = 0x00000006
	devpropTypeString     = 0x00000012
)

type displayDeviceInfo struct {
	CbSize    uint32
	ClassGUID windows.GUID
	DevInst   uint32
	Reserved  uintptr
}

type displayDevpropKey struct {
	FmtID windows.GUID
	Pid   uint32
}

var (
	graphicsSetupAPI                 = windows.NewLazySystemDLL("setupapi.dll")
	setupDiGetClassDevs              = graphicsSetupAPI.NewProc("SetupDiGetClassDevsW")
	setupDiEnumDeviceInfo            = graphicsSetupAPI.NewProc("SetupDiEnumDeviceInfo")
	setupDiDestroyDeviceInfoList     = graphicsSetupAPI.NewProc("SetupDiDestroyDeviceInfoList")
	setupDiGetDeviceRegistryProperty = graphicsSetupAPI.NewProc("SetupDiGetDeviceRegistryPropertyW")
	setupDiGetDeviceProperty         = graphicsSetupAPI.NewProc("SetupDiGetDevicePropertyW")
	displayClassGUID                 = windows.GUID{
		Data1: 0x4d36e968, Data2: 0xe325, Data3: 0x11ce,
		Data4: [8]byte{0xbf, 0xc1, 0x08, 0x00, 0x2b, 0xe1, 0x03, 0x18},
	}
	driverVersionKey = displayDevpropKey{
		FmtID: windows.GUID{
			Data1: 0xa8b865dd, Data2: 0x2e3d, Data3: 0x4094,
			Data4: [8]byte{0xad, 0x97, 0xe5, 0x93, 0xa7, 0x0c, 0x75, 0xd6},
		},
		Pid: 3,
	}
	driverProviderKey = displayDevpropKey{
		FmtID: windows.GUID{
			Data1: 0xa8b865dd, Data2: 0x2e3d, Data3: 0x4094,
			Data4: [8]byte{0xad, 0x97, 0xe5, 0x93, 0xa7, 0x0c, 0x75, 0xd6},
		},
		Pid: 9,
	}
	problemCodeKey = displayDevpropKey{
		FmtID: windows.GUID{
			Data1: 0x4340a6c5, Data2: 0x93fa, Data3: 0x4706,
			Data4: [8]byte{0x97, 0x2c, 0x7b, 0x64, 0x80, 0x08, 0xa5, 0xa7},
		},
		Pid: 3,
	}
)

type nativeSource struct{}

func NewNativeSource() Source { return nativeSource{} }

func (nativeSource) Snapshot(ctx context.Context) (Snapshot, error) {
	if ctx == nil {
		return Snapshot{}, ErrSourceUnavailable
	}
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	for _, proc := range []*windows.LazyProc{
		setupDiGetClassDevs, setupDiEnumDeviceInfo, setupDiDestroyDeviceInfoList,
		setupDiGetDeviceRegistryProperty, setupDiGetDeviceProperty,
	} {
		if err := proc.Find(); err != nil {
			return Snapshot{}, ErrSourceUnavailable
		}
	}
	handle, _, callErr := setupDiGetClassDevs.Call(
		uintptr(unsafe.Pointer(&displayClassGUID)), 0, 0, digcfPresent,
	)
	runtime.KeepAlive(&displayClassGUID)
	if handle == ^uintptr(0) {
		if errors.Is(callErr, windows.ERROR_ACCESS_DENIED) {
			return Snapshot{}, ErrSourcePermissionDenied
		}
		return Snapshot{}, fmt.Errorf("%w: SetupDiGetClassDevsW", ErrSourceUnavailable)
	}
	defer func() { _, _, _ = setupDiDestroyDeviceInfoList.Call(handle) }()

	snapshot := Snapshot{
		Source:   windowsGraphicsSource,
		Adapters: []Adapter{},
		Warnings: []Warning{},
	}
	var index uint32
	var enumerationComplete bool
	for ; index < MaxAdapters; index++ {
		if err := ctx.Err(); err != nil {
			return snapshot, err
		}
		var info displayDeviceInfo
		info.CbSize = uint32(unsafe.Sizeof(info))
		ok, _, enumErr := setupDiEnumDeviceInfo.Call(
			handle, uintptr(index), uintptr(unsafe.Pointer(&info)),
		)
		runtime.KeepAlive(&info)
		if ok == 0 {
			if errors.Is(enumErr, windows.ERROR_NO_MORE_ITEMS) {
				enumerationComplete = true
				break
			}
			snapshot.Warnings = append(snapshot.Warnings, Warning{
				Code: "windows_gpu_enumeration_incomplete", Count: 1,
				Message: "Windows no pudo completar la enumeración PnP de adaptadores gráficos.",
			})
			break
		}

		name := readWindowsDisplayString(handle, &info, spdrpFriendlyName)
		if name == "" {
			name = readWindowsDisplayString(handle, &info, spdrpDeviceDesc)
		}
		if name == "" {
			name = "Adaptador de pantalla sin nombre"
		}
		ids := readWindowsDisplayMultiString(handle, &info, spdrpHardwareID)
		vendorID, deviceID := parseWindowsGraphicsPCIIDs(ids)
		adapter := Adapter{
			Name:          name,
			Vendor:        readWindowsDisplayString(handle, &info, spdrpMfg),
			VendorID:      vendorID,
			DeviceID:      deviceID,
			DriverName:    readWindowsDisplayDevicePropertyString(handle, &info, driverProviderKey),
			DriverVersion: readWindowsDisplayDevicePropertyString(handle, &info, driverVersionKey),
			DriverLayer:   "package_provider",
			ProblemCode:   readWindowsProblemCode(handle, &info),
			APIs:          []string{},
		}
		snapshot.Adapters = append(snapshot.Adapters, adapter)
		if vendorID == "" || deviceID == "" {
			snapshot.Warnings = append(snapshot.Warnings, Warning{
				Code: "windows_gpu_pci_identity_partial", Count: 1,
				Message: "Un adaptador no expuso identificadores PCI verificables.",
			})
		}
		if adapter.DriverName == "" || adapter.DriverVersion == "" {
			snapshot.Warnings = append(snapshot.Warnings, Warning{
				Code: "windows_gpu_driver_metadata_partial", Count: 1,
				Message: "Windows no expuso proveedor o versión del paquete de controlador para un adaptador.",
			})
		}
		if adapter.ProblemCode == nil {
			snapshot.Warnings = append(snapshot.Warnings, Warning{
				Code: "windows_gpu_problem_state_unknown", Count: 1,
				Message: "Windows no expuso un código de problema PnP legible para un adaptador.",
			})
		}
	}

	if index >= MaxAdapters && !enumerationComplete {
		var info displayDeviceInfo
		info.CbSize = uint32(unsafe.Sizeof(info))
		ok, _, enumErr := setupDiEnumDeviceInfo.Call(
			handle, uintptr(index), uintptr(unsafe.Pointer(&info)),
		)
		runtime.KeepAlive(&info)
		if ok != 0 {
			snapshot.Truncated = true
			snapshot.Warnings = append(snapshot.Warnings, Warning{
				Code: "windows_gpu_adapter_limit_reached", Count: 1,
				Message: "Se alcanzó el límite de adaptadores de pantalla inspeccionados.",
			})
		} else if !errors.Is(enumErr, windows.ERROR_NO_MORE_ITEMS) {
			snapshot.Warnings = append(snapshot.Warnings, Warning{
				Code: "windows_gpu_enumeration_incomplete", Count: 1,
				Message: "Windows no pudo confirmar si existían más adaptadores después del límite.",
			})
		}
	}
	if len(snapshot.Adapters) == 0 && len(snapshot.Warnings) == 0 {
		snapshot.Warnings = append(snapshot.Warnings, Warning{
			Code: "windows_gpu_adapter_not_found", Count: 1,
			Message: "Windows no publicó adaptadores presentes de la clase Display.",
		})
	}
	return snapshot, nil
}

func readWindowsDisplayString(handle uintptr, info *displayDeviceInfo, property uint32) string {
	buffer := make([]uint16, 1024)
	var propertyType uint32
	var requiredSize uint32
	ok, _, _ := setupDiGetDeviceRegistryProperty.Call(
		handle, uintptr(unsafe.Pointer(info)), uintptr(property),
		uintptr(unsafe.Pointer(&propertyType)), uintptr(unsafe.Pointer(&buffer[0])),
		uintptr(len(buffer)*2), uintptr(unsafe.Pointer(&requiredSize)),
	)
	runtime.KeepAlive(info)
	runtime.KeepAlive(buffer)
	if ok == 0 || propertyType != regSZ || requiredSize > uint32(len(buffer)*2) {
		return ""
	}
	return windows.UTF16ToString(buffer)
}

func readWindowsDisplayMultiString(handle uintptr, info *displayDeviceInfo, property uint32) []string {
	buffer := make([]uint16, 4096)
	var propertyType uint32
	var requiredSize uint32
	ok, _, _ := setupDiGetDeviceRegistryProperty.Call(
		handle, uintptr(unsafe.Pointer(info)), uintptr(property),
		uintptr(unsafe.Pointer(&propertyType)), uintptr(unsafe.Pointer(&buffer[0])),
		uintptr(len(buffer)*2), uintptr(unsafe.Pointer(&requiredSize)),
	)
	runtime.KeepAlive(info)
	runtime.KeepAlive(buffer)
	if ok == 0 || propertyType != regMultiSZ || requiredSize > uint32(len(buffer)*2) {
		return nil
	}
	return splitWindowsMultiSZ(buffer)
}

func splitWindowsMultiSZ(values []uint16) []string {
	result := make([]string, 0, 4)
	for start := 0; start < len(values); {
		end := start
		for end < len(values) && values[end] != 0 {
			end++
		}
		if end == start {
			break
		}
		result = append(result, windows.UTF16ToString(values[start:end]))
		start = end + 1
	}
	return result
}

func readWindowsDisplayDevicePropertyString(handle uintptr, info *displayDeviceInfo, key displayDevpropKey) string {
	buffer := make([]uint16, 512)
	var propertyType uint32
	var requiredSize uint32
	ok, _, _ := setupDiGetDeviceProperty.Call(
		handle, uintptr(unsafe.Pointer(info)), uintptr(unsafe.Pointer(&key)),
		uintptr(unsafe.Pointer(&propertyType)), uintptr(unsafe.Pointer(&buffer[0])),
		uintptr(len(buffer)*2), uintptr(unsafe.Pointer(&requiredSize)), 0,
	)
	runtime.KeepAlive(info)
	runtime.KeepAlive(&key)
	runtime.KeepAlive(buffer)
	if ok == 0 || propertyType != devpropTypeString || requiredSize > uint32(len(buffer)*2) {
		return ""
	}
	return strings.TrimSpace(windows.UTF16ToString(buffer))
}

func readWindowsProblemCode(handle uintptr, info *displayDeviceInfo) *uint32 {
	var propertyType uint32
	var requiredSize uint32
	var value int32
	ok, _, _ := setupDiGetDeviceProperty.Call(
		handle, uintptr(unsafe.Pointer(info)), uintptr(unsafe.Pointer(&problemCodeKey)),
		uintptr(unsafe.Pointer(&propertyType)), uintptr(unsafe.Pointer(&value)),
		unsafe.Sizeof(value), uintptr(unsafe.Pointer(&requiredSize)), 0,
	)
	runtime.KeepAlive(info)
	runtime.KeepAlive(&problemCodeKey)
	runtime.KeepAlive(&value)
	runtime.KeepAlive(&requiredSize)
	return normalizeWindowsProblemCode(propertyType, requiredSize, value)
}

func normalizeWindowsProblemCode(propertyType, requiredSize uint32, value int32) *uint32 {
	if propertyType != devpropTypeInt32 || requiredSize != 4 || value < 0 {
		return nil
	}
	normalized := uint32(value)
	return &normalized
}

func parseWindowsGraphicsPCIIDs(hardwareIDs []string) (string, string) {
	for _, hardwareID := range hardwareIDs {
		upper := strings.ToUpper(hardwareID)
		vendorID := windowsGraphicsIDAfter(upper, "VEN_")
		deviceID := windowsGraphicsIDAfter(upper, "DEV_")
		if vendorID != "" && deviceID != "" {
			return vendorID, deviceID
		}
	}
	return "", ""
}

func windowsGraphicsIDAfter(value, marker string) string {
	index := strings.Index(value, marker)
	if index < 0 {
		return ""
	}
	start := index + len(marker)
	end := start + 4
	if end > len(value) {
		return ""
	}
	// PCI VEN_/DEV_ components are four hexadecimal digits followed by
	// a field delimiter. Do not accept a valid-looking prefix of a longer ID.
	if end < len(value) && value[end] != '&' && value[end] != '\\' {
		return ""
	}
	candidate := strings.ToLower(value[start:end])
	return normalizePCIIdentifier(candidate)
}
