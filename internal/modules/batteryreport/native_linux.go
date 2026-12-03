//go:build linux

package batteryreport

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const linuxBatterySource = "linux-sysfs-power-supply"

type linuxSource struct{ root string }

func NewNativeSource() Source {
	return linuxSource{root: "/sys/class/power_supply"}
}

func (source linuxSource) Snapshot(ctx context.Context) (Snapshot, error) {
	if ctx == nil {
		return Snapshot{}, ErrSourceUnavailable
	}
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	root := source.root
	if root == "" {
		root = "/sys/class/power_supply"
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return Snapshot{}, ErrSourcePermissionDenied
		}
		return Snapshot{}, ErrSourceUnavailable
	}
	snapshot := Snapshot{
		Source:      linuxBatterySource,
		PowerSource: PowerSourceUnknown,
		Batteries:   []Battery{},
		Warnings:    []Warning{},
	}
	present := false
	typeCollectionIncomplete := false
	if len(entries) > 128 {
		entries = entries[:128]
		typeCollectionIncomplete = true
		snapshot.Warnings = append(snapshot.Warnings, Warning{Code: "power_supply_entry_limit", Count: 1, Message: "Se alcanzó el límite de fuentes de energía inspeccionadas."})
	}
	externalSeen := false
	externalOnline := false
	upsOnline := false
	batteryIndex := 0

	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return snapshot, err
		}
		name := entry.Name()
		directory := filepath.Join(root, name)
		kind, readErr := readPowerValue(filepath.Join(directory, "type"))
		if readErr != nil {
			typeCollectionIncomplete = true
			snapshot.Warnings = append(snapshot.Warnings, Warning{Code: "power_supply_type_unavailable", Count: 1, Message: "No se pudo identificar el tipo de una fuente de energía."})
			continue
		}
		switch kind {
		case "Battery":
			if batteryIndex >= MaxBatteries {
				snapshot.Warnings = append(snapshot.Warnings, Warning{Code: "battery_limit_reached", Count: 1, Message: "Se alcanzó el límite de baterías inspeccionadas; el resultado está truncado."})
				continue
			}
			batteryIndex++
			present = true
			battery := Battery{Name: fmt.Sprintf("batería %d", batteryIndex), State: StateUnknown}
			status, statusErr := readPowerValue(filepath.Join(directory, "status"))
			if statusErr == nil {
				battery.State = linuxBatteryState(status)
				if battery.State != StateUnknown {
					charging := battery.State == StateCharging
					battery.IsCharging = &charging
				} else {
					snapshot.Warnings = append(snapshot.Warnings, Warning{Code: "battery_state_unknown", Count: 1, Message: "Una batería devolvió un estado que no se pudo normalizar."})
				}
			} else {
				snapshot.Warnings = append(snapshot.Warnings, Warning{Code: "battery_state_unavailable", Count: 1, Message: "Una batería no expuso su estado actual."})
			}
			percent, percentErr := linuxBatteryPercent(directory)
			if percentErr == nil {
				battery.ChargePercent = percent
			} else {
				snapshot.Warnings = append(snapshot.Warnings, Warning{Code: "battery_charge_unavailable", Count: 1, Message: "Una batería no expuso un nivel de carga utilizable."})
			}
			snapshot.Batteries = append(snapshot.Batteries, battery)
		case "Mains", "USB", "USB_C", "USB_PD", "USB_PD_DRP", "Wireless":
			online, onlineErr := readPowerValue(filepath.Join(directory, "online"))
			if onlineErr != nil {
				snapshot.Warnings = append(snapshot.Warnings, Warning{Code: "external_power_state_unavailable", Count: 1, Message: "No se pudo consultar el estado de una entrada de alimentación externa."})
				continue
			}
			if online == "1" {
				externalSeen = true
				externalOnline = true
			} else if online == "0" {
				externalSeen = true
			} else {
				snapshot.Warnings = append(snapshot.Warnings, Warning{Code: "external_power_state_invalid", Count: 1, Message: "Una fuente externa devolvió un estado online no reconocido."})
			}
		case "UPS":
			online, onlineErr := readPowerValue(filepath.Join(directory, "online"))
			if onlineErr != nil {
				snapshot.Warnings = append(snapshot.Warnings, Warning{Code: "ups_power_state_unavailable", Count: 1, Message: "No se pudo consultar el estado de una UPS."})
				continue
			}
			if online == "1" {
				upsOnline = true
			} else if online != "0" {
				snapshot.Warnings = append(snapshot.Warnings, Warning{Code: "ups_power_state_invalid", Count: 1, Message: "Una UPS devolvió un estado online no reconocido."})
			}
		}
	}

	if present {
		snapshot.BatteryPresent = boolPointer(true)
	} else if !typeCollectionIncomplete {
		snapshot.BatteryPresent = boolPointer(false)
	}
	switch {
	case externalOnline:
		snapshot.PowerSource = PowerSourceAC
	case upsOnline:
		snapshot.PowerSource = PowerSourceUPS
	case externalSeen && present:
		snapshot.PowerSource = PowerSourceBattery
	}
	return snapshot, nil
}

func readPowerValue(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 256))
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}

func linuxBatteryPercent(directory string) (*float64, error) {
	capacity, err := readPowerValue(filepath.Join(directory, "capacity"))
	if err == nil {
		value, parseErr := strconv.ParseFloat(capacity, 64)
		if parseErr == nil && !math.IsNaN(value) && !math.IsInf(value, 0) && value >= 0 && value <= 100 {
			return &value, nil
		}
	}
	for _, pair := range [][2]string{{"energy_now", "energy_full"}, {"charge_now", "charge_full"}} {
		currentText, currentErr := readPowerValue(filepath.Join(directory, pair[0]))
		maximumText, maximumErr := readPowerValue(filepath.Join(directory, pair[1]))
		if currentErr != nil || maximumErr != nil {
			continue
		}
		current, currentErr := strconv.ParseUint(currentText, 10, 64)
		maximum, maximumErr := strconv.ParseUint(maximumText, 10, 64)
		if currentErr == nil && maximumErr == nil {
			percentage := PercentFromValues(current, maximum)
			if percentage != nil {
				return percentage, nil
			}
		}
	}
	return nil, errors.New("battery charge is unavailable")
}

func linuxBatteryState(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "charging":
		return StateCharging
	case "discharging":
		return StateDischarging
	case "full":
		return StateFull
	case "not charging", "not_charging":
		return StateNotCharging
	default:
		return StateUnknown
	}
}

func boolPointer(value bool) *bool { return &value }
