#include <stddef.h>
#include <stdio.h>

#include <IOKit/IOReturn.h>
#include <IOKit/storage/ata/ATASMARTLib.h>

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
#error "Unsupported macOS architecture for the ATA SMART ABI probe"
#endif

int main(void) {
    printf("SOPTRAZ macOS ATA SMART SDK ABI probe\n");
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
    printf("hardware_access: none\n");
    return 0;
}
