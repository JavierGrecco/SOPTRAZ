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
#include <stddef.h>
#include <stdlib.h>
#include <string.h>

#ifndef kIOATABlockStorageDeviceClass
#define kIOATABlockStorageDeviceClass "IOATABlockStorageDevice"
#endif
#ifndef kIOPropertySMARTCapableKey
#define kIOPropertySMARTCapableKey "SMART Capable"
#endif
#ifndef kIOPropertyNVMeSMARTCapableKey
#define kIOPropertyNVMeSMARTCapableKey "NVMe SMART Capable"
#endif

enum {
	SOPTRAZ_SMART_OK = 0,
	SOPTRAZ_SMART_INVALID_NAME = 1,
	SOPTRAZ_SMART_DEVICE_NOT_FOUND = 2,
	SOPTRAZ_SMART_PROVIDER_UNSUPPORTED = 3,
	SOPTRAZ_SMART_PERMISSION_DENIED = 4,
	SOPTRAZ_SMART_INTERFACE_UNAVAILABLE = 5,
	SOPTRAZ_SMART_READ_FAILED = 6,
	SOPTRAZ_SMART_MALFORMED_RESPONSE = 7,
	SOPTRAZ_SMART_PROVIDER_CHANGED = 8
};


// Packed layout copied from Apple's NVMeSMARTLibExternal.h NVMeSMARTData
// declaration. This is the legacy controller SMART structure returned by
// SMARTReadData, not a newer extended NVMe log-page layout.
#pragma pack(push, 1)
typedef struct {
	uint8_t CRITICAL_WARNING;
	uint16_t TEMPERATURE;
	uint8_t AVAILABLE_SPARE;
	uint8_t AVAILABLE_SPARE_THRESHOLD;
	uint8_t PERCENTAGE_USED;
	uint8_t RESERVED1[26];
	uint64_t DATA_UNITS_READ[2];
	uint64_t DATA_UNITS_WRITTEN[2];
	uint64_t HOST_READ_COMMANDS[2];
	uint64_t HOST_WRITE_COMMANDS[2];
	uint64_t CONTROLLER_BUSY_TIME[2];
	uint64_t POWER_CYCLES[2];
	uint64_t POWER_ON_HOURS[2];
	uint64_t UNSAFE_SHUTDOWNS[2];
	uint64_t MEDIA_ERRORS[2];
	uint64_t NUM_ERROR_INFO_LOG_ENTRIES[2];
	uint8_t RESERVED2[320];
} SOPTRAZAppleNVMeSMARTData;
#pragma pack(pop)

_Static_assert(sizeof(SOPTRAZAppleNVMeSMARTData) == 512,
	"Apple NVMeSMARTData must be exactly 512 bytes");
_Static_assert(offsetof(SOPTRAZAppleNVMeSMARTData, CRITICAL_WARNING) == 0,
	"unexpected Apple NVMe critical-warning offset");
_Static_assert(offsetof(SOPTRAZAppleNVMeSMARTData, TEMPERATURE) == 1,
	"unexpected Apple NVMe temperature offset");
_Static_assert(offsetof(SOPTRAZAppleNVMeSMARTData, AVAILABLE_SPARE) == 3,
	"unexpected Apple NVMe available-spare offset");
_Static_assert(offsetof(SOPTRAZAppleNVMeSMARTData, RESERVED1) == 6,
	"unexpected Apple NVMe first-reserved offset");
_Static_assert(offsetof(SOPTRAZAppleNVMeSMARTData, DATA_UNITS_READ) == 32,
	"unexpected Apple NVMe data-units-read offset");
_Static_assert(offsetof(SOPTRAZAppleNVMeSMARTData, DATA_UNITS_WRITTEN) == 48,
	"unexpected Apple NVMe data-units-written offset");
_Static_assert(offsetof(SOPTRAZAppleNVMeSMARTData, HOST_READ_COMMANDS) == 64,
	"unexpected Apple NVMe host-read-commands offset");
_Static_assert(offsetof(SOPTRAZAppleNVMeSMARTData, HOST_WRITE_COMMANDS) == 80,
	"unexpected Apple NVMe host-write-commands offset");
_Static_assert(offsetof(SOPTRAZAppleNVMeSMARTData, CONTROLLER_BUSY_TIME) == 96,
	"unexpected Apple NVMe controller-busy-time offset");
_Static_assert(offsetof(SOPTRAZAppleNVMeSMARTData, POWER_CYCLES) == 112,
	"unexpected Apple NVMe power-cycles offset");
_Static_assert(offsetof(SOPTRAZAppleNVMeSMARTData, POWER_ON_HOURS) == 128,
	"unexpected Apple NVMe power-on-hours offset");
_Static_assert(offsetof(SOPTRAZAppleNVMeSMARTData, UNSAFE_SHUTDOWNS) == 144,
	"unexpected Apple NVMe unsafe-shutdowns offset");
_Static_assert(offsetof(SOPTRAZAppleNVMeSMARTData, MEDIA_ERRORS) == 160,
	"unexpected Apple NVMe media-errors offset");
_Static_assert(offsetof(SOPTRAZAppleNVMeSMARTData, NUM_ERROR_INFO_LOG_ENTRIES) == 176,
	"unexpected Apple NVMe error-log-entries offset");
_Static_assert(offsetof(SOPTRAZAppleNVMeSMARTData, RESERVED2) == 192,
	"unexpected Apple NVMe second-reserved offset");

typedef struct {
	void *_reserved;
	SInt32 (*QueryInterface)(void *thisPointer, CFUUIDBytes iid, void **ppv);
	UInt32 (*AddRef)(void *thisPointer);
	UInt32 (*Release)(void *thisPointer);
	UInt16 version;
	UInt16 revision;
	IOReturn (*SMARTReadData)(void *interface, SOPTRAZAppleNVMeSMARTData *data);
} SOPTRAZNVMeSMARTInterface;

#if __LP64__
_Static_assert(offsetof(SOPTRAZNVMeSMARTInterface, SMARTReadData) == 40,
	"unexpected IONVMeSMARTInterface SMARTReadData ABI offset");
#endif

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

static int soptraz_read_ata_identify_for_provider(
	const char *bsd_name,
	uint64_t expected_provider_registry_id,
	uint8_t *data_out
) {
	io_service_t current = MACH_PORT_NULL;
	io_service_t provider = MACH_PORT_NULL;
	IOCFPlugInInterface **plugin = NULL;
	IOATASMARTInterface **smart = NULL;
	SInt32 score = 0;
	HRESULT query_result;
	IOReturn result;
	UInt32 output_size = 0;

	if (!soptraz_valid_bsd_name(bsd_name) || data_out == NULL) {
		return SOPTRAZ_SMART_INVALID_NAME;
	}
	memset(data_out, 0, 512);

	CFMutableDictionaryRef matching =
		IOBSDNameMatching(kIOMainPortDefault, 0, bsd_name);
	if (matching == NULL) {
		return expected_provider_registry_id != 0
			? SOPTRAZ_SMART_PROVIDER_CHANGED
			: SOPTRAZ_SMART_DEVICE_NOT_FOUND;
	}
	current = IOServiceGetMatchingService(kIOMainPortDefault, matching);
	if (current == MACH_PORT_NULL) {
		return expected_provider_registry_id != 0
			? SOPTRAZ_SMART_PROVIDER_CHANGED
			: SOPTRAZ_SMART_DEVICE_NOT_FOUND;
	}

	for (unsigned int depth = 0; depth < 64 && current != MACH_PORT_NULL; ++depth) {
		if (expected_provider_registry_id != 0) {
			uint64_t current_registry_id = 0;
			kern_return_t id_result =
				IORegistryEntryGetRegistryEntryID(current, &current_registry_id);
			if (id_result != KERN_SUCCESS || current_registry_id == 0) {
				IOObjectRelease(current);
				current = MACH_PORT_NULL;
				return SOPTRAZ_SMART_PROVIDER_CHANGED;
			}
			if (current_registry_id == expected_provider_registry_id) {
				if (soptraz_is_ata_smart_candidate(current)) {
					provider = current;
					current = MACH_PORT_NULL;
				} else {
					IOObjectRelease(current);
					current = MACH_PORT_NULL;
				}
				break;
			}
		} else if (soptraz_is_ata_smart_candidate(current)) {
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
		return expected_provider_registry_id != 0
			? SOPTRAZ_SMART_PROVIDER_CHANGED
			: SOPTRAZ_SMART_PROVIDER_UNSUPPORTED;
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
	if ((*plugin)->QueryInterface == NULL) {
		IODestroyPlugInInterface(plugin);
		IOObjectRelease(provider);
		return SOPTRAZ_SMART_INTERFACE_UNAVAILABLE;
	}

	query_result = (*plugin)->QueryInterface(
		plugin,
		CFUUIDGetUUIDBytes(kIOATASMARTInterfaceID),
		(LPVOID *)&smart);
	if (query_result != 0 || smart == NULL || *smart == NULL) {
		IODestroyPlugInInterface(plugin);
		IOObjectRelease(provider);
		return SOPTRAZ_SMART_INTERFACE_UNAVAILABLE;
	}
	if ((*smart)->GetATAIdentifyData == NULL || (*smart)->Release == NULL) {
		if ((*smart)->Release != NULL) {
			(*smart)->Release(smart);
		}
		IODestroyPlugInInterface(plugin);
		IOObjectRelease(provider);
		return SOPTRAZ_SMART_INTERFACE_UNAVAILABLE;
	}

	result = (*smart)->GetATAIdentifyData(smart, data_out, 512, &output_size);
	(*smart)->Release(smart);
	IODestroyPlugInInterface(plugin);
	IOObjectRelease(provider);

	if (result != kIOReturnSuccess) {
		return result == kIOReturnNotPrivileged
			? SOPTRAZ_SMART_PERMISSION_DENIED
			: SOPTRAZ_SMART_READ_FAILED;
	}
	if (output_size != 512) {
		memset(data_out, 0, 512);
		return SOPTRAZ_SMART_MALFORMED_RESPONSE;
	}
	return SOPTRAZ_SMART_OK;
}

static int soptraz_read_ata_identify(const char *bsd_name, uint8_t *data_out) {
	return soptraz_read_ata_identify_for_provider(bsd_name, 0, data_out);
}

static int soptraz_is_nvme_smart_candidate(io_service_t service) {
	CFTypeRef capable = IORegistryEntryCreateCFProperty(
		service, CFSTR(kIOPropertyNVMeSMARTCapableKey), kCFAllocatorDefault, 0);
	if (capable == NULL) {
		return 0;
	}
	CFRelease(capable);
	return 1;
}

// Resolve only the explicitly selected BSD disk and invoke the controller
// SMARTReadData method. No Identify, namespace enumeration, GetLogPage,
// self-test or write operation is performed.
static int soptraz_read_nvme_smart(const char *bsd_name, uint8_t *data_out) {
	io_service_t current = MACH_PORT_NULL;
	io_service_t provider = MACH_PORT_NULL;
	IOCFPlugInInterface **plugin = NULL;
	SOPTRAZNVMeSMARTInterface **smart = NULL;
	SInt32 score = 0;
	IOReturn result;

	if (!soptraz_valid_bsd_name(bsd_name) || data_out == NULL) {
		return SOPTRAZ_SMART_INVALID_NAME;
	}
	memset(data_out, 0, 512);
	CFMutableDictionaryRef matching = IOBSDNameMatching(kIOMainPortDefault, 0, bsd_name);
	if (matching == NULL) {
		return SOPTRAZ_SMART_DEVICE_NOT_FOUND;
	}
	current = IOServiceGetMatchingService(kIOMainPortDefault, matching);
	if (current == MACH_PORT_NULL) {
		return SOPTRAZ_SMART_DEVICE_NOT_FOUND;
	}

	for (unsigned int depth = 0; depth < 64 && current != MACH_PORT_NULL; ++depth) {
		if (soptraz_is_nvme_smart_candidate(current)) {
			provider = current;
			current = MACH_PORT_NULL;
			break;
		}
		io_service_t parent = MACH_PORT_NULL;
		IOReturn parent_result = IORegistryEntryGetParentEntry(current, kIOServicePlane, &parent);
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

	CFUUIDRef user_client_type = CFUUIDGetConstantUUIDWithBytes(
		NULL, 0xAA, 0x0F, 0xA6, 0xF9, 0xC2, 0xD6, 0x45, 0x7F,
		0xB1, 0x0B, 0x59, 0xA1, 0x32, 0x53, 0x29, 0x2F);
	CFUUIDRef smart_interface_id = CFUUIDGetConstantUUIDWithBytes(
		NULL, 0xCC, 0xD1, 0xDB, 0x19, 0xFD, 0x9A, 0x4D, 0xAF,
		0xBF, 0x95, 0x12, 0x45, 0x4B, 0x23, 0x0A, 0xB6);

	result = IOCreatePlugInInterfaceForService(
		provider, user_client_type, kIOCFPlugInInterfaceID, &plugin, &score);
	if (result != kIOReturnSuccess || plugin == NULL) {
		if (plugin != NULL) {
			IODestroyPlugInInterface(plugin);
		}
		IOObjectRelease(provider);
		return result == kIOReturnNotPrivileged
			? SOPTRAZ_SMART_PERMISSION_DENIED
			: SOPTRAZ_SMART_INTERFACE_UNAVAILABLE;
	}
	if ((*plugin)->QueryInterface == NULL) {
		IODestroyPlugInInterface(plugin);
		IOObjectRelease(provider);
		return SOPTRAZ_SMART_INTERFACE_UNAVAILABLE;
	}
	SInt32 query_result = (*plugin)->QueryInterface(
		plugin, CFUUIDGetUUIDBytes(smart_interface_id), (LPVOID *)&smart);
	if (query_result != 0 || smart == NULL || *smart == NULL) {
		IODestroyPlugInInterface(plugin);
		IOObjectRelease(provider);
		return SOPTRAZ_SMART_INTERFACE_UNAVAILABLE;
	}
	if ((*smart)->SMARTReadData == NULL || (*smart)->Release == NULL) {
		if ((*smart)->Release != NULL) {
			(*smart)->Release(smart);
		}
		IODestroyPlugInInterface(plugin);
		IOObjectRelease(provider);
		return SOPTRAZ_SMART_INTERFACE_UNAVAILABLE;
	}

	result = (*smart)->SMARTReadData(smart, (SOPTRAZAppleNVMeSMARTData *)data_out);
	(*smart)->Release(smart);
	IODestroyPlugInInterface(plugin);
	IOObjectRelease(provider);
	if (result == kIOReturnSuccess) {
		return SOPTRAZ_SMART_OK;
	}
	return result == kIOReturnNotPrivileged
		? SOPTRAZ_SMART_PERMISSION_DENIED
		: SOPTRAZ_SMART_READ_FAILED;
}

*/
import "C"

import (
	"context"
	"errors"
	"runtime"
	"unsafe"
)

func ReadNVMe(ctx context.Context, device string) (NVMeCapture, error) {
	var capture NVMeCapture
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

	result := C.soptraz_read_nvme_smart(cName, (*C.uint8_t)(unsafe.Pointer(&capture.Data[0])))
	runtime.KeepAlive(cName)
	runtime.KeepAlive(&capture)
	if err := ctx.Err(); err != nil {
		return NVMeCapture{}, err
	}
	switch result {
	case C.SOPTRAZ_SMART_OK:
		return capture, nil
	case C.SOPTRAZ_SMART_INVALID_NAME:
		return NVMeCapture{}, ErrInvalidDevice
	case C.SOPTRAZ_SMART_DEVICE_NOT_FOUND:
		return NVMeCapture{}, ErrDeviceNotFound
	case C.SOPTRAZ_SMART_PROVIDER_UNSUPPORTED:
		return NVMeCapture{}, ErrProviderUnsupported
	case C.SOPTRAZ_SMART_PERMISSION_DENIED:
		return NVMeCapture{}, ErrPermissionDenied
	case C.SOPTRAZ_SMART_INTERFACE_UNAVAILABLE:
		return NVMeCapture{}, errors.New("la interfaz SMART NVMe de macOS no está disponible para este provider")
	case C.SOPTRAZ_SMART_READ_FAILED:
		return NVMeCapture{}, ErrReadFailed
	default:
		return NVMeCapture{}, errors.New("IOKit devolvió un resultado no reconocido durante la lectura NVMe SMART")
	}
}

func ReadATAIdentify(ctx context.Context, device string) (ATAIdentifyCapture, error) {
	return readATAIdentify(ctx, device, 0)
}

// ReadATAIdentifyForProvider reads ATA IDENTIFY only from the exact IOKit
// provider previously selected by a caller. It re-resolves the BSD name,
// checks the expected RegistryEntryID during the same parent walk, and keeps
// that service reference pinned through GetATAIdentifyData. It never falls
// back to a different SMART-capable provider.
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
	return readATAIdentify(ctx, device, expectedProviderRegistryID)
}

func readATAIdentify(
	ctx context.Context,
	device string,
	expectedProviderRegistryID uint64,
) (ATAIdentifyCapture, error) {
	var capture ATAIdentifyCapture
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

	var result C.int
	if expectedProviderRegistryID == 0 {
		result = C.soptraz_read_ata_identify(
			cName,
			(*C.uint8_t)(unsafe.Pointer(&capture.Data[0])),
		)
	} else {
		result = C.soptraz_read_ata_identify_for_provider(
			cName,
			C.uint64_t(expectedProviderRegistryID),
			(*C.uint8_t)(unsafe.Pointer(&capture.Data[0])),
		)
	}
	runtime.KeepAlive(cName)
	runtime.KeepAlive(&capture)
	if err := ctx.Err(); err != nil {
		return ATAIdentifyCapture{}, err
	}
	switch result {
	case C.SOPTRAZ_SMART_OK:
		return capture, nil
	case C.SOPTRAZ_SMART_INVALID_NAME:
		return ATAIdentifyCapture{}, ErrInvalidDevice
	case C.SOPTRAZ_SMART_DEVICE_NOT_FOUND:
		return ATAIdentifyCapture{}, ErrDeviceNotFound
	case C.SOPTRAZ_SMART_PROVIDER_UNSUPPORTED:
		return ATAIdentifyCapture{}, ErrProviderUnsupported
	case C.SOPTRAZ_SMART_PERMISSION_DENIED:
		return ATAIdentifyCapture{}, ErrPermissionDenied
	case C.SOPTRAZ_SMART_INTERFACE_UNAVAILABLE:
		return ATAIdentifyCapture{}, errors.New("la interfaz ATA IDENTIFY de macOS no está disponible para este provider")
	case C.SOPTRAZ_SMART_READ_FAILED:
		return ATAIdentifyCapture{}, ErrReadFailed
	case C.SOPTRAZ_SMART_MALFORMED_RESPONSE:
		return ATAIdentifyCapture{}, errors.New("IOKit devolvió una respuesta ATA IDENTIFY cuyo tamaño no es 512 bytes")
	case C.SOPTRAZ_SMART_PROVIDER_CHANGED:
		return ATAIdentifyCapture{}, ErrProviderChanged
	default:
		return ATAIdentifyCapture{}, errors.New("IOKit devolvió un resultado no reconocido durante la lectura ATA IDENTIFY")
	}
}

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
	if err := ctx.Err(); err != nil {
		return Capture{}, err
	}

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
