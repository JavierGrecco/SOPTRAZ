//go:build darwin && cgo

package batteryreport

/*
#cgo LDFLAGS: -framework IOKit -framework CoreFoundation
#include <CoreFoundation/CoreFoundation.h>
#include <IOKit/ps/IOPowerSources.h>
#include <IOKit/ps/IOPSKeys.h>
#include <stdint.h>
#include <string.h>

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
	CFIndex total = CFArrayGetCount(sources);
	CFIndex count = total < maximum ? total : maximum;
	for (CFIndex index = 0; index < count; index++) {
		items[index].current_capacity = -1;
		items[index].maximum_capacity = -1;
		items[index].is_charging = -1;
		CFTypeRef source = CFArrayGetValueAtIndex(sources, index);
		CFDictionaryRef description = IOPSGetPowerSourceDescription(info, source);
		if (description == NULL) continue;

		CFTypeRef current = CFDictionaryGetValue(description, CFSTR(kIOPSCurrentCapacityKey));
		CFTypeRef maximum_value = CFDictionaryGetValue(description, CFSTR(kIOPSMaxCapacityKey));
		if (current != NULL && CFGetTypeID(current) == CFNumberGetTypeID()) {
			int32_t value = -1;
			if (CFNumberGetValue((CFNumberRef)current, kCFNumberSInt32Type, &value)) items[index].current_capacity = value;
		}
		if (maximum_value != NULL && CFGetTypeID(maximum_value) == CFNumberGetTypeID()) {
			int32_t value = -1;
			if (CFNumberGetValue((CFNumberRef)maximum_value, kCFNumberSInt32Type, &value)) items[index].maximum_capacity = value;
		}
		CFTypeRef charging = CFDictionaryGetValue(description, CFSTR(kIOPSIsChargingKey));
		if (charging != NULL && CFGetTypeID(charging) == CFBooleanGetTypeID()) {
			items[index].is_charging = CFBooleanGetValue((CFBooleanRef)charging) ? 1 : 0;
		}
	}
	CFRelease(sources);
	CFRelease(info);
	return (int)total;
}
*/
import "C"

import (
	"context"
	"fmt"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/batteryreport"
)

const darwinBatterySource = "macos-iopowersources"

type nativeSource struct{}

func NewNativeSource() batteryreport.Source { return nativeSource{} }

func (nativeSource) Snapshot(ctx context.Context) (batteryreport.Snapshot, error) {
	if ctx == nil {
		return batteryreport.Snapshot{}, batteryreport.ErrSourceUnavailable
	}
	if err := ctx.Err(); err != nil {
		return batteryreport.Snapshot{}, err
	}
	var items [batteryreport.MaxBatteries]C.SOPTRAZBatterySnapshot
	var powerSource C.int
	count := int(C.soptraz_battery_snapshot(&items[0], C.int(len(items)), &powerSource))
	if count < 0 {
		return batteryreport.Snapshot{}, batteryreport.ErrSourceUnavailable
	}
	snapshot := batteryreport.Snapshot{
		Source: darwinBatterySource,
		PowerSource: darwinPowerSource(int(powerSource)),
		BatteryPresent: boolPointer(count > 0),
		Batteries: []batteryreport.Battery{},
		Warnings: []batteryreport.Warning{},
	}
	limit := count
	if limit > batteryreport.MaxBatteries {
		limit = batteryreport.MaxBatteries
		snapshot.Warnings = append(snapshot.Warnings, batteryreport.Warning{Code: "battery_limit_reached", Count: 1, Message: "Se alcanzó el límite de fuentes de energía inspeccionadas."})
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
		snapshot.Batteries = append(snapshot.Batteries, batteryreport.Battery{
			Name: fmt.Sprintf("batería %d", index+1),
			State: darwinBatteryState(charging, snapshot.PowerSource, percent),
			ChargePercent: percent,
			IsCharging: charging,
		})
	}
	return snapshot, nil
}

func darwinPowerSource(value int) string {
	switch value {
	case 1:
		return batteryreport.PowerSourceAC
	case 2:
		return batteryreport.PowerSourceBattery
	case 3:
		return batteryreport.PowerSourceUPS
	default:
		return batteryreport.PowerSourceUnknown
	}
}

func darwinBatteryState(charging *bool, powerSource string, percent *float64) string {
	if charging != nil && *charging {
		return batteryreport.StateCharging
	}
	if powerSource == batteryreport.PowerSourceBattery {
		return batteryreport.StateDischarging
	}
	if percent != nil && *percent >= 100 {
		return batteryreport.StateFull
	}
	if charging != nil {
		return batteryreport.StateNotCharging
	}
	return batteryreport.StateUnknown
}

func boolPointer(value bool) *bool { return &value }
