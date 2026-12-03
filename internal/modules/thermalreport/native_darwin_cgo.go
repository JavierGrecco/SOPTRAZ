//go:build darwin && cgo

package thermalreport

/*
#cgo LDFLAGS: -framework Foundation -lobjc
#include <Foundation/Foundation.h>
#include <objc/message.h>
#include <objc/runtime.h>
#include <stdint.h>

static int32_t soptraz_process_thermal_state(void) {
	Class process_info_class = objc_getClass("NSProcessInfo");
	if (process_info_class == Nil) return -1;

	id (*send_id)(id, SEL) = (id (*)(id, SEL))objc_msgSend;
	id process_info = send_id((id)process_info_class, sel_registerName("processInfo"));
	if (process_info == nil) return -1;

	SEL responds_selector = sel_registerName("respondsToSelector:");
	SEL thermal_selector = sel_registerName("thermalState");
	BOOL (*send_bool)(id, SEL, SEL) = (BOOL (*)(id, SEL, SEL))objc_msgSend;
	if (!send_bool(process_info, responds_selector, thermal_selector)) return -1;

	NSInteger (*send_integer)(id, SEL) = (NSInteger (*)(id, SEL))objc_msgSend;
	return (int32_t)send_integer(process_info, thermal_selector);
}
*/
import "C"

import "context"

const darwinThermalSource = "macos-foundation-process-info"

type nativeSource struct{}

func NewNativeSource() Source { return nativeSource{} }

func (nativeSource) Snapshot(ctx context.Context) (Snapshot, error) {
	if ctx == nil {
		return Snapshot{}, ErrSourceUnavailable
	}
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	raw := int32(C.soptraz_process_thermal_state())
	state := darwinThermalState(raw)
	if state == StateUnknown {
		return Snapshot{}, ErrSourceUnsupported
	}
	return Snapshot{
		Source:             darwinThermalSource,
		SystemThermalState: state,
		Sensors:            []Sensor{},
		Warnings:           []Warning{},
	}, nil
}

func darwinThermalState(raw int32) string {
	switch raw {
	case 0:
		return StateNominal
	case 1:
		return StateFair
	case 2:
		return StateSerious
	case 3:
		return StateCritical
	default:
		return StateUnknown
	}
}
