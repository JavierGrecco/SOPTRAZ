//go:build windows

package diskinventory

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"golang.org/x/sys/windows"
)

const (
	windowsIOCTLStorageGetDeviceNumber uint32 = 0x002D1080
	windowsMaxDiskInterfaces                  = 4096
)

// GUID_DEVINTERFACE_DISK enumerates enabled disk interfaces independently of
// the legacy or Native NVMe driver setup class.
var windowsGUIDDeviceInterfaceDisk = windows.GUID{
	Data1: 0x53f56307,
	Data2: 0xb6bf,
	Data3: 0x11d0,
	Data4: [8]byte{0x94, 0xf2, 0x00, 0xa0, 0xc9, 0x1e, 0xfb, 0x8b},
}

func enumeratePhysicalDisksNative(ctx context.Context) (PhysicalDiskEnumeration, error) {
	report := newPhysicalDiskEnumeration()
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		report.CollectionStatus = CollectionTimedOut
		report.Findings = append(report.Findings, Finding{
			Code: "windows_disk_enumeration_cancelled", Severity: "blocker",
			Message: "La enumeración se canceló antes de consultar las interfaces de disco.",
		})
		return report, nil
	}

	// CM_GET_DEVICE_INTERFACE_LIST_PRESENT is zero. Configuration Manager
	// returns currently present and enabled interfaces; it does not prove that
	// a device is online or stable against removal after this snapshot.
	paths, err := windows.CM_Get_Device_Interface_List("", &windowsGUIDDeviceInterfaceDisk, 0)
	if err != nil {
		report.CollectionStatus = CollectionUnavailable
		report.Findings = append(report.Findings, Finding{
			Code: "windows_disk_interface_enumeration_failed", Severity: "blocker",
			Message: "Windows no pudo enumerar las interfaces habilitadas de disco; no se asume que el equipo carezca de almacenamiento.",
		})
		return report, nil
	}
	sort.Slice(paths, func(i, j int) bool {
		return strings.ToLower(paths[i]) < strings.ToLower(paths[j])
	})
	if len(paths) > windowsMaxDiskInterfaces {
		paths = paths[:windowsMaxDiskInterfaces]
		report.markPartial(
			"windows_disk_interface_limit_reached",
			"blocker",
			"La enumeración de interfaces superó el máximo de rutas inspeccionables; el inventario queda incompleto.",
		)
	}

	seenPaths := make(map[string]struct{}, len(paths))
	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			report.markPartial(
				"windows_disk_enumeration_interrupted",
				"blocker",
				"La captura se interrumpió antes de inspeccionar todas las interfaces de disco.",
			)
			break
		}
		if path == "" || len(path) > windowsMaxVolumeChars {
			report.markPartial(
				"windows_disk_interface_path_invalid",
				"blocker",
				"Windows devolvió una ruta de interfaz vacía o fuera del límite permitido.",
			)
			continue
		}
		key := strings.ToLower(path)
		if _, exists := seenPaths[key]; exists {
			continue
		}
		seenPaths[key] = struct{}{}

		handle, openErr := openWindowsReadOnlyQueryHandle(path)
		if openErr != nil {
			report.markPartial(
				"windows_disk_interface_open_failed",
				"blocker",
				"Una interfaz desapareció o no permitió abrir un handle compartido de consulta durante la enumeración.",
			)
			continue
		}

		candidate, wholeDisk, inspectErr := inspectWindowsDiskInterface(ctx, handle)
		closeErr := windows.CloseHandle(handle)
		if inspectErr != nil {
			report.markPartial(
				"windows_disk_interface_inspection_failed",
				"blocker",
				"Una interfaz de disco no devolvió metadatos completos y coherentes; su ausencia no se interpreta como segura.",
			)
			continue
		}
		if closeErr != nil {
			report.markPartial(
				"windows_disk_interface_handle_close_failed",
				"warning",
				"Windows informó un error al cerrar un handle de consulta; no se reutiliza ese handle.",
			)
		}
		if !wholeDisk {
			continue
		}
		if !candidate.IdentityVerified {
			report.markPartial(
				"windows_disk_stable_identity_unavailable",
				"blocker",
				"Se detectó un disco, pero no se pudo verificar una identidad física estable y pseudonimizada.",
			)
		}
		if !candidate.PhysicalBusSupported {
			report.markPartial(
				"windows_disk_bus_not_supported_for_selection",
				"blocker",
				"El bus informado no pertenece al conjunto de transporte físico revisado; el disco queda solo como evidencia y no es seleccionable.",
			)
		}
		mergePhysicalDiskCandidate(&report, candidate)
	}
	sortPhysicalDiskCandidates(report.Disks)
	if len(report.Disks) == 0 && len(report.Findings) == 0 {
		report.Findings = append(report.Findings, Finding{
			Code: "windows_no_physical_disk_interfaces", Severity: "warning",
			Message: "La API no devolvió interfaces que pudieran asociarse a un PhysicalDrive completo.",
		})
	}
	return report, nil
}

func windowsDiskEnumerationBusSupported(busType uint32, identitySource string) bool {
	switch busType {
	case windowsStorageBusATA, windowsStorageBusSAS, windowsStorageBusSATA, windowsStorageBusNVMe:
		return true
	case windowsStorageBusSCSI:
		return identitySource == "vpd83"
	default:
		return false
	}
}

func inspectWindowsDiskInterface(ctx context.Context, handle windows.Handle) (PhysicalDiskCandidate, bool, error) {
	deviceNumber := make([]byte, windowsStorageDeviceNumberSize)
	returned, err := windowsDeviceIOControl(ctx, handle, windowsIOCTLStorageGetDeviceNumber, nil, deviceNumber)
	if err != nil {
		return PhysicalDiskCandidate{}, false, err
	}
	if returned != windowsStorageDeviceNumberSize {
		return PhysicalDiskCandidate{}, false, fmt.Errorf("STORAGE_DEVICE_NUMBER size %d", returned)
	}
	diskNumber, wholeDisk, err := parseWindowsStorageDeviceNumber(deviceNumber)
	if err != nil || !wholeDisk {
		return PhysicalDiskCandidate{}, wholeDisk, err
	}

	capacity, err := queryWindowsDiskLength(ctx, handle)
	if err != nil {
		return PhysicalDiskCandidate{}, false, err
	}
	descriptorData, err := queryWindowsStorageProperty(ctx, handle, windowsStorageDeviceProperty)
	if err != nil {
		return PhysicalDiskCandidate{}, false, err
	}
	descriptor, err := parseWindowsStorageDeviceDescriptor(descriptorData)
	if err != nil {
		return PhysicalDiskCandidate{}, false, err
	}
	stableID, identitySource, identityOK, identityErr := windowsIdentityFingerprint(ctx, handle, descriptor)
	if identityErr != nil {
		stableID, identitySource, identityOK = "", "unknown", false
	}
	if !identityOK {
		identitySource = "unknown"
	}

	candidate := PhysicalDiskCandidate{
		DiskNumber: diskNumber,
		Device: PhysicalDevice{
			Name:             fmt.Sprintf("PhysicalDrive%d", diskNumber),
			DeviceInstanceID: fmt.Sprintf("windows:physicaldrive:%d", diskNumber),
			StableID:         stableID,
			IdentitySource:   identitySource,
			CapacityBytes:    capacity,
		},
		Vendor:               descriptor.Vendor,
		Model:                descriptor.Product,
		BusType:              descriptor.BusType,
		IdentityVerified:     identityOK,
		PhysicalBusSupported: windowsDiskEnumerationBusSupported(descriptor.BusType, identitySource),
	}
	return candidate, true, nil
}
