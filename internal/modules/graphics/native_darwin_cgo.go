//go:build darwin && cgo

package graphics

/*
#cgo LDFLAGS: -framework Foundation -framework Metal
#include "graphics_darwin.h"
*/
import "C"

import (
	"context"
	"fmt"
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
	var native [MaxAdapters]C.soptraz_graphics_device
	count := int(C.soptraz_graphics_metal_devices(&native[0], C.uint32_t(len(native))))
	if count < 0 {
		if count == -1 {
			return Snapshot{}, ErrSourceUnsupported
		}
		return Snapshot{}, fmt.Errorf("%w: Metal no pudo enumerar dispositivos", ErrSourceUnavailable)
	}
	snapshot := Snapshot{
		Source: "macos-metal-device-list", Adapters: []Adapter{},
		Warnings: []Warning{}, Truncated: count > MaxAdapters,
	}
	available := count
	if available > MaxAdapters {
		available = MaxAdapters
	}
	for index := 0; index < available; index++ {
		if err := ctx.Err(); err != nil {
			return snapshot, err
		}
		adapter := Adapter{
			Name:   C.GoString(&native[index].name[0]),
			Vendor: "Apple",
			APIs:   []string{"Metal"},
		}
		switch int32(native[index].unified_memory) {
		case 0:
			value := false
			adapter.UnifiedMemory = &value
		case 1:
			value := true
			adapter.UnifiedMemory = &value
		}
		snapshot.Adapters = append(snapshot.Adapters, adapter)
	}
	if count == 0 {
		return snapshot, ErrSourceUnsupported
	}
	return snapshot, nil
}
