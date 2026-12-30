#include <stddef.h>
#include <stdio.h>

#include <IOKit/IOReturn.h>
#include <IOKit/storage/ata/ATASMARTLib.h>
#include <IOKit/storage/nvme/NVMeSMARTLibExternal.h>

#if !defined(__LP64__)
#error "SOPTRAZ requires the 64-bit macOS IOKit ABI"
#endif

_Static_assert(sizeof(void *) == 8, "unexpected pointer width");
_Static_assert(sizeof(ATASMARTData) == 512, "ATASMARTData must be exactly 512 bytes");
_Static_assert(sizeof(ATASMARTDataThresholds) == 512,
               "ATASMARTDataThresholds must be exactly 512 bytes");

typedef IOReturn (*soptraz_smart_read_data_fn)(void *, ATASMARTData *);
typedef IOReturn (*soptraz_smart_read_thresholds_fn)(void *, ATASMARTDataThresholds *);
typedef IOReturn (*soptraz_ata_identify_fn)(void *, void *, UInt32, UInt32 *);

typedef IOReturn (*soptraz_nvme_smart_read_data_fn)(void *, NVMeSMARTData *);
typedef IOReturn (*soptraz_nvme_get_identify_data_fn)(void *, void *, uint32_t);

_Static_assert(sizeof(NVMeSMARTData) == 512,
               "NVMeSMARTData must be exactly 512 bytes");
_Static_assert(sizeof(NVMeIdentifyControllerStruct) == 4096,
               "NVMeIdentifyControllerStruct must be exactly 4096 bytes");
_Static_assert(offsetof(NVMeSMARTData, CRITICAL_WARNING) == 0, "unexpected NVMe critical-warning offset");
_Static_assert(offsetof(NVMeSMARTData, TEMPERATURE) == 1, "unexpected NVMe temperature offset");
_Static_assert(offsetof(NVMeSMARTData, AVAILABLE_SPARE) == 3, "unexpected NVMe available-spare offset");
_Static_assert(offsetof(NVMeSMARTData, AVAILABLE_SPARE_THRESHOLD) == 4, "unexpected NVMe spare-threshold offset");
_Static_assert(offsetof(NVMeSMARTData, PERCENTAGE_USED) == 5, "unexpected NVMe percentage-used offset");
_Static_assert(offsetof(NVMeSMARTData, RESERVED1) == 6, "unexpected NVMe first-reserved offset");
_Static_assert(offsetof(NVMeSMARTData, DATA_UNITS_READ) == 32, "unexpected NVMe data-units-read offset");
_Static_assert(offsetof(NVMeSMARTData, DATA_UNITS_WRITTEN) == 48, "unexpected NVMe data-units-written offset");
_Static_assert(offsetof(NVMeSMARTData, HOST_READ_COMMANDS) == 64, "unexpected NVMe host-read-commands offset");
_Static_assert(offsetof(NVMeSMARTData, HOST_WRITE_COMMANDS) == 80, "unexpected NVMe host-write-commands offset");
_Static_assert(offsetof(NVMeSMARTData, CONTROLLER_BUSY_TIME) == 96, "unexpected NVMe controller-busy-time offset");
_Static_assert(offsetof(NVMeSMARTData, POWER_CYCLES) == 112, "unexpected NVMe power-cycles offset");
_Static_assert(offsetof(NVMeSMARTData, POWER_ON_HOURS) == 128, "unexpected NVMe power-on-hours offset");
_Static_assert(offsetof(NVMeSMARTData, UNSAFE_SHUTDOWNS) == 144, "unexpected NVMe unsafe-shutdowns offset");
_Static_assert(offsetof(NVMeSMARTData, MEDIA_ERRORS) == 160, "unexpected NVMe media-errors offset");
_Static_assert(offsetof(NVMeSMARTData, NUM_ERROR_INFO_LOG_ENTRIES) == 176, "unexpected NVMe error-log-entries offset");
_Static_assert(offsetof(NVMeSMARTData, RESERVED2) == 192, "unexpected NVMe second-reserved offset");
_Static_assert(
    __builtin_types_compatible_p(
        __typeof__(((IONVMeSMARTInterface *)0)->SMARTReadData),
        soptraz_nvme_smart_read_data_fn),
    "NVMe SMARTReadData signature differs from the SDK declaration");
_Static_assert(
    __builtin_types_compatible_p(
        __typeof__(((IONVMeSMARTInterface *)0)->GetIdentifyData),
        soptraz_nvme_get_identify_data_fn),
    "NVMe GetIdentifyData signature differs from the SDK declaration");
_Static_assert(offsetof(IONVMeSMARTInterface, version) == 32, "unexpected NVMe interface version offset");
_Static_assert(offsetof(IONVMeSMARTInterface, revision) == 34, "unexpected NVMe interface revision offset");
_Static_assert(offsetof(IONVMeSMARTInterface, SMARTReadData) == 40, "unexpected NVMe SMARTReadData vtable offset");
_Static_assert(offsetof(IONVMeSMARTInterface, GetIdentifyData) == 48, "unexpected NVMe GetIdentifyData vtable offset");
_Static_assert(offsetof(IONVMeSMARTInterface, GetLogPage) == 72, "unexpected NVMe GetLogPage vtable offset");


_Static_assert(
    __builtin_types_compatible_p(
        __typeof__(((IOATASMARTInterface *)0)->SMARTReadData),
        soptraz_smart_read_data_fn),
    "SMARTReadData signature differs from the SDK declaration");
_Static_assert(
    __builtin_types_compatible_p(
        __typeof__(((IOATASMARTInterface *)0)->SMARTReadDataThresholds),
        soptraz_smart_read_thresholds_fn),
    "SMARTReadDataThresholds signature differs from the SDK declaration");

_Static_assert(
    __builtin_types_compatible_p(
        __typeof__(((IOATASMARTInterface *)0)->GetATAIdentifyData),
        soptraz_ata_identify_fn),
    "GetATAIdentifyData signature differs from the SDK declaration");

_Static_assert(
    offsetof(IOATASMARTInterface, SMARTReadData) <
        offsetof(IOATASMARTInterface, SMARTReadDataThresholds),
    "ATA SMART read methods have an unexpected interface order");
_Static_assert(
    offsetof(IOATASMARTInterface, SMARTReadDataThresholds) <
        offsetof(IOATASMARTInterface, SMARTWriteLogAtAddress),
    "read methods unexpectedly follow the write method");

#if defined(__arm64__) || defined(__aarch64__)
#define SOPTRAZ_TARGET_ARCH "arm64"
#elif defined(__x86_64__)
#define SOPTRAZ_TARGET_ARCH "x86_64"
#else
#error "Unsupported macOS architecture for the ATA/NVMe SMART ABI probe"
#endif

int main(void) {
    printf("SOPTRAZ macOS ATA/NVMe SMART SDK ABI probe\n");
    printf("architecture: %s\n", SOPTRAZ_TARGET_ARCH);
    printf("pointer_size: %zu\n", sizeof(void *));
    printf("interface_size: %zu\n", sizeof(IOATASMARTInterface));
    printf("interface_version_offset: %zu\n",
           offsetof(IOATASMARTInterface, version));
    printf("interface_revision_offset: %zu\n",
           offsetof(IOATASMARTInterface, revision));
    printf("smart_read_data_offset: %zu\n",
           offsetof(IOATASMARTInterface, SMARTReadData));
    printf("smart_read_thresholds_offset: %zu\n",
           offsetof(IOATASMARTInterface, SMARTReadDataThresholds));
    printf("ata_identify_offset: %zu\n",
           offsetof(IOATASMARTInterface, GetATAIdentifyData));
    printf("smart_write_log_offset: %zu\n",
           offsetof(IOATASMARTInterface, SMARTWriteLogAtAddress));
    printf("ata_smart_data_size: %zu\n", sizeof(ATASMARTData));
    printf("ata_smart_thresholds_size: %zu\n", sizeof(ATASMARTDataThresholds));
    printf("nvme_interface_size: %zu\n", sizeof(IONVMeSMARTInterface));
    printf("nvme_smart_read_data_offset: %zu\n", offsetof(IONVMeSMARTInterface, SMARTReadData));
    printf("nvme_smart_data_size: %zu\n", sizeof(NVMeSMARTData));
    printf("nvme_data_units_read_offset: %zu\n", offsetof(NVMeSMARTData, DATA_UNITS_READ));
    printf("nvme_media_errors_offset: %zu\n", offsetof(NVMeSMARTData, MEDIA_ERRORS));
    printf("hardware_access: none\n");
    return 0;
}
