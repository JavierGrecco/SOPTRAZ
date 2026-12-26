#import <Foundation/Foundation.h>
#import <Metal/Metal.h>
#include "graphics_darwin.h"
#include <limits.h>
#include <stdio.h>
#include <string.h>

int32_t soptraz_graphics_metal_devices(soptraz_graphics_device *output, uint32_t capacity) {
	if (output == NULL || capacity == 0) return -2;
	@autoreleasepool {
		NSArray<id<MTLDevice>> *devices = MTLCopyAllDevices();
		if (devices == nil) return -1;
		NSUInteger total = [devices count];
		NSUInteger count = total < capacity ? total : capacity;
		for (NSUInteger index = 0; index < count; ++index) {
			id<MTLDevice> device = [devices objectAtIndex:index];
			memset(&output[index], 0, sizeof(output[index]));
			const char *name = [[device name] UTF8String];
			if (name != NULL) snprintf(output[index].name, sizeof(output[index].name), "%s", name);
			output[index].unified_memory = -1;
			if (@available(macOS 10.15, *)) {
				output[index].unified_memory = [device hasUnifiedMemory] ? 1 : 0;
			}
		}
		[devices release];
		if (total > INT_MAX) return -2;
		return (int32_t)total;
	}
}
