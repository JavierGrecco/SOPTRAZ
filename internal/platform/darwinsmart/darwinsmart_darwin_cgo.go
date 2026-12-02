//go:build darwin && cgo

package darwinsmart

/*
#cgo LDFLAGS: -framework IOKit -framework CoreFoundation
#include <CoreFoundation/CoreFoundation.h>
#include <IOKit/IOBSD.h>
#include <IOKit/IOCFPlugIn.h>
#include <IOKit/IOKitLib.h>
#include <IOKit/storage/IOBlockStorageDevice.h>
#include <IOKit/storage/IOStorageDeviceCharacteristics.h>
#include <IOKit/storage/ata/IOATAStorageDefines.h>
#include <IOKit/storage/ata/ATASMARTLib.h>
#include <mach/mach.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

#ifndef kIOATABlockStorageDeviceClass
#define kIOATABlockStorageDeviceClass "IOATABlockStorageDevice"
#endif
#ifndef kIOPropertySMARTCapableKey
#define kIOPropertySMARTCapableKey "SMART Capable"
#endif

enum {
	SOPTRAZ_SMART_OK = 0,
	SOPTRAZ_SMART_INVALID_NAME = 1,
	SOPTRAZ_SMART_DEVICE_NOT_FOUND = 2,
	SOPTRAZ_SMART_PROVIDER_UNSUPPORTED = 3,
	SOPTRAZ_SMART_PERMISSION_DENIED = 4,
	SOPTRAZ_SMART_INTERFACE_UNAVAILABLE = 5,
	SOPTRAZ_SMART_READ_FAILED = 6
};

static int soptraz_valid_bsd_name(const char *name) {
	const char *cursor;
	if (name == NULL || strncmp(name, "disk", 4) != 0) {
		return 0;
	}
	cursor = name + 4;
	if (*cursor == '\0') {
		return 0;
	}
	for (; *cursor != '\0'; ++cursor) {
		if (*cursor < '0' || *cursor > '9') {
			return 0;
		}
	}
	return 1;
}

// Resolve only the explicitly selected whole-disk BSD name, walk to an ATA
// storage provider, and invoke exactly the two public SMART read methods.
// No device enumeration, IDENTIFY command, feature toggle, log write or test
// command is performed here.
static int soptraz_is_ata_smart_candidate(io_service_t service) {
	CFTypeRef capable = IORegistryEntryCreateCFProperty(
		service,
		CFSTR(kIOPropertySMARTCapableKey),
		kCFAllocatorDefault,
		0);
	if (capable != NULL) {
		CFRelease(capable);
		return 1;
	}
	if (!IOObjectConformsTo(service, kIOATABlockStorageDeviceClass)) {
		return 0;
	}

	CFTypeRef characteristics = IORegistryEntryCreateCFProperty(
		service,
		CFSTR(kIOPropertyDeviceCharacteristicsKey),
		kCFAllocatorDefault,
		0);
	if (characteristics == NULL ||
		CFGetTypeID(characteristics) != CFDictionaryGetTypeID()) {
		if (characteristics != NULL) {
			CFRelease(characteristics);
		}
		return 0;
	}

	int smart_capable = 0;
	CFTypeRef feature_value = CFDictionaryGetValue(
		(CFDictionaryRef)characteristics,
		CFSTR("ATA Features"));
	if (feature_value != NULL &&
		CFGetTypeID(feature_value) == CFNumberGetTypeID()) {
		int32_t ata_features = 0;
		if (CFNumberGetValue(
			(CFNumberRef)feature_value,
			kCFNumberSInt32Type,
			&ata_features)) {
			smart_capable =
				(((uint32_t)ata_features & (uint32_t)kIOATAFeatureSMART) != 0);
		}
	}
	CFRelease(characteristics);
	return smart_capable;
}

static int soptraz_read_ata_smart(
	const char *bsd_name,
	uint8_t *data_out,
	uint8_t *thresholds_out,
	int *thresholds_available
) {
	io_service_t current = MACH_PORT_NULL;
	io_service_t provider = MACH_PORT_NULL;
	IOCFPlugInInterface **plugin = NULL;
	IOATASMARTInterface **smart = NULL;
	SInt32 score = 0;
	IOReturn result;
	ATASMARTData data;
	ATASMARTDataThresholds thresholds;

	if (!soptraz_valid_bsd_name(bsd_name) ||
		data_out == NULL || thresholds_out == NULL ||
		thresholds_available == NULL) {
		return SOPTRAZ_SMART_INVALID_NAME;
	}
	*thresholds_available = 0;
	memset(data_out, 0, 512);
	memset(thresholds_out, 0, 512);
	memset(&data, 0, sizeof(data));
	memset(&thresholds, 0, sizeof(thresholds));

	CFMutableDictionaryRef matching =
		IOBSDNameMatching(kIOMainPortDefault, 0, bsd_name);
	if (matching == NULL) {
		return SOPTRAZ_SMART_DEVICE_NOT_FOUND;
	}
	current = IOServiceGetMatchingService(kIOMainPortDefault, matching);
	if (current == MACH_PORT_NULL) {
		return SOPTRAZ_SMART_DEVICE_NOT_FOUND;
	}

	for (unsigned int depth = 0;
		depth < 64 && current != MACH_PORT_NULL;
		++depth) {
		if (soptraz_is_ata_smart_candidate(current)) {
			provider = current;
			current = MACH_PORT_NULL;
			break;
		}

		io_service_t parent = MACH_PORT_NULL;
		IOReturn parent_result =
			IORegistryEntryGetParentEntry(current, kIOServicePlane, &parent);
		IOObjectRelease(current);
		current = MACH_PORT_NULL;
		if (parent_result != kIOReturnSuccess || parent == MACH_PORT_NULL) {
			break;
		}
		current = parent;
	}
	if (current != MACH_PORT_NULL) {
		IOObjectRelease(current);
	}
	if (provider == MACH_PORT_NULL) {
		return SOPTRAZ_SMART_PROVIDER_UNSUPPORTED;
	}

	result = IOCreatePlugInInterfaceForService(
		provider,
		kIOATASMARTUserClientTypeID,
		kIOCFPlugInInterfaceID,
		&plugin,
		&score);
	if (result != kIOReturnSuccess || plugin == NULL) {
		if (plugin != NULL) {
			IODestroyPlugInInterface(plugin);
		}
		IOObjectRelease(provider);
		return result == kIOReturnNotPrivileged
			? SOPTRAZ_SMART_PERMISSION_DENIED
			: SOPTRAZ_SMART_INTERFACE_UNAVAILABLE;
	}

	HRESULT query_result = (*plugin)->QueryInterface(
		plugin,
		CFUUIDGetUUIDBytes(kIOATASMARTInterfaceID),
		(LPVOID *)&smart);
	if (query_result != 0 || smart == NULL || *smart == NULL) {
		// QueryInterface only transfers an interface reference on success.
		IODestroyPlugInInterface(plugin);
		IOObjectRelease(provider);
		return SOPTRAZ_SMART_INTERFACE_UNAVAILABLE;
	}

	if ((*smart)->SMARTReadData == NULL) {
		(*smart)->Release(smart);
		IODestroyPlugInInterface(plugin);
		IOObjectRelease(provider);
		return SOPTRAZ_SMART_INTERFACE_UNAVAILABLE;
	}

	result = (*smart)->SMARTReadData(smart, &data);
	if (result != kIOReturnSuccess) {
		(*smart)->Release(smart);
		IODestroyPlugInInterface(plugin);
		IOObjectRelease(provider);
		return result == kIOReturnNotPrivileged
			? SOPTRAZ_SMART_PERMISSION_DENIED
			: SOPTRAZ_SMART_READ_FAILED;
	}
	memcpy(data_out, &data, sizeof(data));

	// Thresholds are optional; their failure never invalidates the data read.
	if ((*smart)->SMARTReadDataThresholds != NULL &&
		(*smart)->SMARTReadDataThresholds(smart, &thresholds) == kIOReturnSuccess) {
		memcpy(thresholds_out, &thresholds, sizeof(thresholds));
		*thresholds_available = 1;
	}

	(*smart)->Release(smart);
	IODestroyPlugInInterface(plugin);
	IOObjectRelease(provider);
	return SOPTRAZ_SMART_OK;
}
*/
import "C"

import (
	"context"
	"errors"
	"runtime"
	"unsafe"
)

// ReadATA reads SMART values from one user-selected whole ATA disk. The
// synchronous IOKit call cannot be interrupted once it has entered the driver.
func ReadATA(ctx context.Context, device string) (Capture, error) {
	var capture Capture
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return capture, err
	}
	bsdName, err := normalizeBSDName(device)
	if err != nil {
		return capture, err
	}
	cName := C.CString(bsdName)
	defer C.free(unsafe.Pointer(cName))

	var thresholdsAvailable C.int
	result := C.soptraz_read_ata_smart(
		cName,
		(*C.uint8_t)(unsafe.Pointer(&capture.Data[0])),
		(*C.uint8_t)(unsafe.Pointer(&capture.Thresholds[0])),
		&thresholdsAvailable,
	)
	runtime.KeepAlive(cName)
	runtime.KeepAlive(&capture)

	switch result {
	case C.SOPTRAZ_SMART_OK:
		capture.ThresholdsAvailable = thresholdsAvailable != 0
		return capture, nil
	case C.SOPTRAZ_SMART_INVALID_NAME:
		return Capture{}, ErrInvalidDevice
	case C.SOPTRAZ_SMART_DEVICE_NOT_FOUND:
		return Capture{}, ErrDeviceNotFound
	case C.SOPTRAZ_SMART_PROVIDER_UNSUPPORTED:
		return Capture{}, ErrProviderUnsupported
	case C.SOPTRAZ_SMART_PERMISSION_DENIED:
		return Capture{}, ErrPermissionDenied
	case C.SOPTRAZ_SMART_INTERFACE_UNAVAILABLE:
		return Capture{}, errors.New("la interfaz ATA SMART de macOS no está disponible para este provider")
	case C.SOPTRAZ_SMART_READ_FAILED:
		return Capture{}, ErrReadFailed
	default:
		return Capture{}, errors.New("IOKit devolvió un resultado no reconocido durante la lectura ATA SMART")
	}
}
