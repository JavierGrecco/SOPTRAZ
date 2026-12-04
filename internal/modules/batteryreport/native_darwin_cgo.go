//go:build darwin && cgo

package batteryreport

/*
#cgo LDFLAGS: -framework IOKit -framework CoreFoundation
#include <CoreFoundation/CoreFoundation.h>
#include <IOKit/ps/IOPowerSources.h>
#include <IOKit/ps/IOPSKeys.h>
#include <stdint.h>

typedef struct {
	int32_t current_capacity;
	int32_t maximum_capacity;
	int32_t is_charging;
} SOPTRAZBatterySnapshot;

static int soptraz_battery_snapshot(SOPTRAZBatterySnapshot *items, int maximum, int *power_source) {
	CFTypeRef info = IOPSCopyPowerSourcesInfo();
	if (info == NULL) return -1;

	CFStringRef provider = IOPSGetProvidingPowerSourceType(info);
	if (provider != NULL) {
		if (CFStringCompare(provider, CFSTR("AC Power"), 0) == kCFCompareEqualTo) *power_source = 1;
		else if (CFStringCompare(provider, CFSTR("Battery Power"), 0) == kCFCompareEqualTo) *power_source = 2;
		else if (CFStringCompare(provider, CFSTR("UPS Power"), 0) == kCFCompareEqualTo) *power_source = 3;
	}

	CFArrayRef sources = IOPSCopyPowerSourcesList(info);
	if (sources == NULL) {
		CFRelease(info);
		return -1;
	}
	CFIndex source_count = CFArrayGetCount(sources);
	int battery_count = 0;
	for (CFIndex index = 0; index < source_count; index++) {
		CFTypeRef source = CFArrayGetValueAtIndex(sources, index);
		CFDictionaryRef description = IOPSGetPowerSourceDescription(info, source);
		if (description == NULL) continue;

		// IOPS exposes both batteries and UPS devices. Only include the
		// explicit internal-battery type in this battery-specific report.
		CFTypeRef type = CFDictionaryGetValue(description, CFSTR(kIOPSTypeKey));
		if (type == NULL || CFGetTypeID(type) != CFStringGetTypeID() ||
			CFStringCompare((CFStringRef)type, CFSTR(kIOPSInternalBatteryType), 0) != kCFCompareEqualTo) continue;
		CFTypeRef ups_id = CFDictionaryGetValue(description, CFSTR(kIOPSPowerSourceIDKey));
		if (ups_id != NULL) continue;
		CFTypeRef is_present = CFDictionaryGetValue(description, CFSTR(kIOPSIsPresentKey));
		if (is_present != NULL && CFGetTypeID(is_present) == CFBooleanGetTypeID() &&
			!CFBooleanGetValue((CFBooleanRef)is_present)) continue;

		if (battery_count < maximum) {
			items[battery_count].current_capacity = -1;
			items[battery_count].maximum_capacity = -1;
			items[battery_count].is_charging = -1;

			CFTypeRef current = CFDictionaryGetValue(description, CFSTR(kIOPSCurrentCapacityKey));
			CFTypeRef maximum_value = CFDictionaryGetValue(description, CFSTR(kIOPSMaxCapacityKey));
			if (current != NULL && CFGetTypeID(current) == CFNumberGetTypeID()) {
				int32_t value = -1;
				if (CFNumberGetValue((CFNumberRef)current, kCFNumberSInt32Type, &value)) items[battery_count].current_capacity = value;
			}
			if (maximum_value != NULL && CFGetTypeID(maximum_value) == CFNumberGetTypeID()) {
				int32_t value = -1;
				if (CFNumberGetValue((CFNumberRef)maximum_value, kCFNumberSInt32Type, &value)) items[battery_count].maximum_capacity = value;
			}
			CFTypeRef charging = CFDictionaryGetValue(description, CFSTR(kIOPSIsChargingKey));
			if (charging != NULL && CFGetTypeID(charging) == CFBooleanGetTypeID()) {
				items[battery_count].is_charging = CFBooleanGetValue((CFBooleanRef)charging) ? 1 : 0;
			}
		}
		battery_count++;
	}
	CFRelease(sources);
	CFRelease(info);
	return battery_count;
}
*/
import "C"

import (
	"context"
	"fmt"
)

const darwinBatterySource = "macos-iopowersources"

type nativeSource struct{}

func NewNativeSource() Source { return nativeSource{} }

func (nativeSource) Snapshot(ctx context.Context) (Snapshot, error) {
	if ctx == nil {
		return Snapshot{}, ErrSourceUnavailable
	}
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	var items [MaxBatteries]C.SOPTRAZBatterySnapshot
	var powerSource C.int
	count := int(C.soptraz_battery_snapshot(&items[0], C.int(len(items)), &powerSource))
	if count < 0 {
		return Snapshot{}, ErrSourceUnavailable
	}
	snapshot := Snapshot{
		Source:         darwinBatterySource,
		PowerSource:    darwinPowerSource(int(powerSource)),
		BatteryPresent: boolPointer(count > 0),
		Batteries:      []Battery{},
		Warnings:       []Warning{},
	}
	limit := count
	if limit > MaxBatteries {
		limit = MaxBatteries
		snapshot.Warnings = append(snapshot.Warnings, Warning{Code: "battery_limit_reached", Count: 1, Message: "Se alcanzó el límite de fuentes de energía inspeccionadas."})
	}
	for index := 0; index < limit; index++ {
		item := items[index]
		var percent *float64
		if item.current_capacity >= 0 && item.maximum_capacity > 0 {
			value := float64(item.current_capacity) / float64(item.maximum_capacity) * 100
			percent = &value
		}
		var charging *bool
		if item.is_charging >= 0 {
			value := item.is_charging == 1
			charging = &value
		}
		snapshot.Batteries = append(snapshot.Batteries, Battery{
			Name:          fmt.Sprintf("batería %d", index+1),
			State:         darwinBatteryState(charging, snapshot.PowerSource, percent),
			ChargePercent: percent,
			IsCharging:    charging,
		})
	}
	return snapshot, nil
}

func darwinPowerSource(value int) string {
	switch value {
	case 1:
		return PowerSourceAC
	case 2:
		return PowerSourceBattery
	case 3:
		return PowerSourceUPS
	default:
		return PowerSourceUnknown
	}
}

func darwinBatteryState(charging *bool, powerSource string, percent *float64) string {
	if charging != nil && *charging {
		return StateCharging
	}
	if powerSource == PowerSourceBattery {
		return StateDischarging
	}
	if percent != nil && *percent >= 100 {
		return StateFull
	}
	if charging != nil {
		return StateNotCharging
	}
	return StateUnknown
}

func boolPointer(value bool) *bool { return &value }
