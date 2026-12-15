#ifndef SOPTRAZ_GRAPHICS_DARWIN_H
#define SOPTRAZ_GRAPHICS_DARWIN_H
#include <stdint.h>
typedef struct {
	char name[256];
	int32_t unified_memory;
} soptraz_graphics_device;
int32_t soptraz_graphics_metal_devices(soptraz_graphics_device *devices, uint32_t capacity);
#endif
