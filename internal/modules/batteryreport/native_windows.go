//go:build windows

package batteryreport

import (
	"context"
	"unsafe"

	"golang.org/x/sys/windows"
)

const windowsBatterySource = "windows-get-system-power-status"

type nativeSource struct{}

type systemPowerStatus struct {
	ACLineStatus        byte
	BatteryFlag         byte
	BatteryLifePercent  byte
	SystemStatusFlag    byte
	BatteryLifeTime     uint32
	BatteryFullLifeTime uint32
}

var getSystemPowerStatus = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetSystemPowerStatus")

func NewNativeSource() Source { return nativeSource{} }

func (nativeSource) Snapshot(ctx context.Context) (Snapshot, error) {
	if ctx == nil {
		return Snapshot{}, ErrSourceUnavailable
	}
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	var native systemPowerStatus
	result, _, _ := getSystemPowerStatus.Call(uintptr(unsafe.Pointer(&native)))
	if result == 0 {
		return Snapshot{}, ErrSourceUnavailable
	}
	power := PowerSourceUnknown
	switch native.ACLineStatus {
	case 0:
		power = PowerSourceBattery
	case 1:
		power = PowerSourceAC
	}
	snapshot := Snapshot{
		Source:      windowsBatterySource,
		PowerSource: power,
		Batteries:   []Battery{},
		Warnings:    []Warning{},
	}
	if native.BatteryFlag == 255 {
		snapshot.BatteryPresent = nil
		snapshot.Warnings = append(snapshot.Warnings, Warning{Code: "battery_presence_unknown", Count: 1, Message: "Windows no informó si existe una batería de sistema."})
	} else if native.BatteryFlag&128 != 0 {
		snapshot.BatteryPresent = boolPointer(false)
	} else {
		snapshot.BatteryPresent = boolPointer(true)
		battery := Battery{Name: "batería del sistema", State: StateUnknown}
		if native.BatteryLifePercent != 255 {
			value := float64(native.BatteryLifePercent)
			battery.ChargePercent = &value
		}
		charging := native.BatteryFlag&8 != 0
		battery.IsCharging = &charging
		battery.State = windowsBatteryState(charging, power, battery.ChargePercent)
		snapshot.Batteries = append(snapshot.Batteries, battery)
	}
	return snapshot, nil
}

func windowsBatteryState(charging bool, powerSource string, percent *float64) string {
	if charging {
		return StateCharging
	}
	if powerSource == PowerSourceBattery {
		return StateDischarging
	}
	if percent != nil && *percent >= 100 {
		return StateFull
	}
	if percent != nil {
		return StateNotCharging
	}
	return StateUnknown
}

func boolPointer(value bool) *bool { return &value }
