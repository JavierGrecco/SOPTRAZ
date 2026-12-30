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
#include <IOKit/storage/nvme/NVMeSMARTLibExternal.h>
#include <mach/mach.h>
#include <stdint.h>
#include <stddef.h>
#include <stdlib.h>
#include <string.h>
#include <strings.h>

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
	SOPTRAZ_SMART_READ_FAILED = 6,
	SOPTRAZ_SMART_MALFORMED_RESPONSE = 7,
	SOPTRAZ_SMART_PROVIDER_CHANGED = 8
};


// The implementation consumes Apple's SDK types directly. The standalone
// ABI probe checks every documented field offset and the method signature.
typedef IOReturn (*soptraz_nvme_get_identify_data_fn)(void *, void *, uint32_t);

_Static_assert(sizeof(NVMeSMARTData) == 512,
	"Apple NVMeSMARTData must be exactly 512 bytes");
_Static_assert(sizeof(NVMeIdentifyControllerStruct) == 4096,
	"Apple NVMeIdentifyControllerStruct must be exactly 4096 bytes");
_Static_assert(offsetof(IONVMeSMARTInterface, SMARTReadData) == 40,
	"unexpected Apple IONVMeSMARTInterface SMARTReadData offset on 64-bit macOS");
_Static_assert(offsetof(IONVMeSMARTInterface, GetIdentifyData) == 48,
	"unexpected Apple IONVMeSMARTInterface GetIdentifyData offset on 64-bit macOS");
_Static_assert(
	__builtin_types_compatible_p(
		__typeof__(((IONVMeSMARTInterface *)0)->GetIdentifyData),
		soptraz_nvme_get_identify_data_fn),
	"Apple NVMe GetIdentifyData signature differs from the SDK declaration");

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

	int smart_capable = 0;
	const CFTypeID type_id = CFGetTypeID(capable);
	if (type_id == CFBooleanGetTypeID()) {
		smart_capable = CFBooleanGetValue((CFBooleanRef)capable) ? 1 : 0;
	} else if (type_id == CFNumberGetTypeID()) {
		int64_t number = 0;
		if (CFNumberGetValue((CFNumberRef)capable, kCFNumberSInt64Type, &number)) {
			smart_capable = number != 0;
		}
	} else if (type_id == CFStringGetTypeID()) {
		char value[16] = {0};
		if (CFStringGetCString((CFStringRef)capable, value, sizeof(value), kCFStringEncodingUTF8)) {
			smart_capable = !strcasecmp(value, "true") || !strcasecmp(value, "yes") ||
				!strcmp(value, "1");
		}
	}
	CFRelease(capable);
	return smart_capable;
}

// Resolve only the explicitly selected BSD disk and invoke the controller
// SMARTReadData method. No Identify, namespace enumeration, GetLogPage,
// self-test or write operation is performed.
static int soptraz_read_nvme_smart(const char *bsd_name, uint8_t *data_out) {
	io_service_t current = MACH_PORT_NULL;
	io_service_t provider = MACH_PORT_NULL;
	IOCFPlugInInterface **plugin = NULL;
	IONVMeSMARTInterface **smart = NULL;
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

	CFUUIDRef user_client_type = kIONVMeSMARTUserClientTypeID;
	CFUUIDRef smart_interface_id = kIONVMeSMARTInterfaceID;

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

	result = (*smart)->SMARTReadData(smart, (NVMeSMARTData *)data_out);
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

// Read NVMe Identify data from the exact IOKit provider selected by the graph.
// The caller supplies 0 for controller Identify or a previously observed,
// nonzero namespace ID for the experimental namespace Identify path.
static int soptraz_read_nvme_identify_for_provider(
	const char *bsd_name,
	uint64_t expected_provider_registry_id,
	uint32_t namespace_id,
	uint8_t *data_out
) {
	io_service_t current = MACH_PORT_NULL;
	io_service_t provider = MACH_PORT_NULL;
	IOCFPlugInInterface **plugin = NULL;
	IONVMeSMARTInterface **smart = NULL;
	SInt32 score = 0;
	IOReturn result;

	if (!soptraz_valid_bsd_name(bsd_name) ||
		expected_provider_registry_id == 0 || data_out == NULL) {
		return SOPTRAZ_SMART_INVALID_NAME;
	}
	memset(data_out, 0, 4096);

	CFMutableDictionaryRef matching = IOBSDNameMatching(kIOMainPortDefault, 0, bsd_name);
	if (matching == NULL) {
		return SOPTRAZ_SMART_PROVIDER_CHANGED;
	}
	current = IOServiceGetMatchingService(kIOMainPortDefault, matching);
	if (current == MACH_PORT_NULL) {
		return SOPTRAZ_SMART_PROVIDER_CHANGED;
	}

	for (unsigned int depth = 0; depth < 64 && current != MACH_PORT_NULL; ++depth) {
		uint64_t current_registry_id = 0;
		kern_return_t id_result =
			IORegistryEntryGetRegistryEntryID(current, &current_registry_id);
		if (id_result != KERN_SUCCESS || current_registry_id == 0) {
			IOObjectRelease(current);
			current = MACH_PORT_NULL;
			return SOPTRAZ_SMART_PROVIDER_CHANGED;
		}
		if (current_registry_id == expected_provider_registry_id) {
			if (soptraz_is_nvme_smart_candidate(current)) {
				provider = current;
				current = MACH_PORT_NULL;
			} else {
				IOObjectRelease(current);
				current = MACH_PORT_NULL;
			}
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
		return SOPTRAZ_SMART_PROVIDER_CHANGED;
	}

	result = IOCreatePlugInInterfaceForService(
		provider, kIONVMeSMARTUserClientTypeID, kIOCFPlugInInterfaceID, &plugin, &score);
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
	HRESULT query_result = (*plugin)->QueryInterface(
		plugin, CFUUIDGetUUIDBytes(kIONVMeSMARTInterfaceID), (LPVOID *)&smart);
	if (query_result != 0 || smart == NULL || *smart == NULL) {
		IODestroyPlugInInterface(plugin);
		IOObjectRelease(provider);
		return SOPTRAZ_SMART_INTERFACE_UNAVAILABLE;
	}
	if ((*smart)->GetIdentifyData == NULL || (*smart)->Release == NULL) {
		if ((*smart)->Release != NULL) {
			(*smart)->Release(smart);
		}
		IODestroyPlugInInterface(plugin);
		IOObjectRelease(provider);
		return SOPTRAZ_SMART_INTERFACE_UNAVAILABLE;
	}

	result = (*smart)->GetIdentifyData(smart, (void *)data_out, namespace_id);
	(*smart)->Release(smart);
	IODestroyPlugInInterface(plugin);
	IOObjectRelease(provider);
	if (result != kIOReturnSuccess) {
		memset(data_out, 0, 4096);
		return result == kIOReturnNotPrivileged
			? SOPTRAZ_SMART_PERMISSION_DENIED
			: SOPTRAZ_SMART_READ_FAILED;
	}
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

func ReadNVMeIdentifyControllerForProvider(
	ctx context.Context,
	device string,
	expectedProviderRegistryID uint64,
) (NVMeControllerIdentifyCapture, error) {
	var capture NVMeControllerIdentifyCapture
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
	if expectedProviderRegistryID == 0 {
		return capture, ErrInvalidProviderRegistryID
	}
	cName := C.CString(bsdName)
	defer C.free(unsafe.Pointer(cName))

	result := C.soptraz_read_nvme_identify_for_provider(
		cName,
		C.uint64_t(expectedProviderRegistryID),
		C.uint32_t(0),
		(*C.uint8_t)(unsafe.Pointer(&capture.Data[0])),
	)
	runtime.KeepAlive(cName)
	runtime.KeepAlive(&capture)
	if err := ctx.Err(); err != nil {
		clear(capture.Data[:])
		return NVMeControllerIdentifyCapture{}, err
	}
	switch result {
	case C.SOPTRAZ_SMART_OK:
		return capture, nil
	case C.SOPTRAZ_SMART_INVALID_NAME:
		clear(capture.Data[:])
		return NVMeControllerIdentifyCapture{}, ErrInvalidDevice
	case C.SOPTRAZ_SMART_PROVIDER_CHANGED:
		clear(capture.Data[:])
		return NVMeControllerIdentifyCapture{}, ErrProviderChanged
	case C.SOPTRAZ_SMART_PERMISSION_DENIED:
		clear(capture.Data[:])
		return NVMeControllerIdentifyCapture{}, ErrPermissionDenied
	case C.SOPTRAZ_SMART_INTERFACE_UNAVAILABLE:
		clear(capture.Data[:])
		return NVMeControllerIdentifyCapture{}, errors.New("la interfaz NVMe Identify de macOS no está disponible para este provider")
	case C.SOPTRAZ_SMART_READ_FAILED:
		clear(capture.Data[:])
		return NVMeControllerIdentifyCapture{}, ErrReadFailed
	case C.SOPTRAZ_SMART_PROVIDER_UNSUPPORTED:
		clear(capture.Data[:])
		return NVMeControllerIdentifyCapture{}, ErrProviderUnsupported
	default:
		clear(capture.Data[:])
		return NVMeControllerIdentifyCapture{}, errors.New("IOKit devolvió un resultado no reconocido durante NVMe controller Identify")
	}
}

// ReadNVMeIdentifyNamespaceForProvider is experimental. It passes only a
// previously observed nonzero NSID to GetIdentifyData and pins the same exact
// IOKit provider RegistryEntryID. It never scans IDs or promotes namespace
// identifiers to a physical-media stable ID.
func ReadNVMeIdentifyNamespaceForProvider(
	ctx context.Context,
	device string,
	expectedProviderRegistryID uint64,
	namespaceID uint32,
) (NVMeNamespaceIdentifyCapture, error) {
	var capture NVMeNamespaceIdentifyCapture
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
	if expectedProviderRegistryID == 0 {
		return capture, ErrInvalidProviderRegistryID
	}
	if namespaceID == 0 {
		return capture, ErrInvalidNamespaceID
	}
	cName := C.CString(bsdName)
	defer C.free(unsafe.Pointer(cName))

	result := C.soptraz_read_nvme_identify_for_provider(
		cName,
		C.uint64_t(expectedProviderRegistryID),
		C.uint32_t(namespaceID),
		(*C.uint8_t)(unsafe.Pointer(&capture.Data[0])),
	)
	runtime.KeepAlive(cName)
	runtime.KeepAlive(&capture)
	if err := ctx.Err(); err != nil {
		clear(capture.Data[:])
		return NVMeNamespaceIdentifyCapture{}, err
	}
	switch result {
	case C.SOPTRAZ_SMART_OK:
		return capture, nil
	case C.SOPTRAZ_SMART_INVALID_NAME:
		clear(capture.Data[:])
		return NVMeNamespaceIdentifyCapture{}, ErrInvalidDevice
	case C.SOPTRAZ_SMART_PROVIDER_CHANGED:
		clear(capture.Data[:])
		return NVMeNamespaceIdentifyCapture{}, ErrProviderChanged
	case C.SOPTRAZ_SMART_PERMISSION_DENIED:
		clear(capture.Data[:])
		return NVMeNamespaceIdentifyCapture{}, ErrPermissionDenied
	case C.SOPTRAZ_SMART_INTERFACE_UNAVAILABLE:
		clear(capture.Data[:])
		return NVMeNamespaceIdentifyCapture{}, errors.New("la interfaz NVMe Identify de macOS no está disponible para este provider")
	case C.SOPTRAZ_SMART_READ_FAILED:
		clear(capture.Data[:])
		return NVMeNamespaceIdentifyCapture{}, ErrReadFailed
	case C.SOPTRAZ_SMART_PROVIDER_UNSUPPORTED:
		clear(capture.Data[:])
		return NVMeNamespaceIdentifyCapture{}, ErrProviderUnsupported
	default:
		clear(capture.Data[:])
		return NVMeNamespaceIdentifyCapture{}, errors.New("IOKit devolvió un resultado no reconocido durante NVMe namespace Identify")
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
