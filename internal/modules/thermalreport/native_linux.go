//go:build linux

package thermalreport

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const linuxThermalSource = "linux-sysfs-thermal-zones"

type linuxSource struct {
	root string
}

func NewNativeSource() Source {
	return linuxSource{root: "/sys/class/thermal"}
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
		root = "/sys/class/thermal"
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return Snapshot{}, ErrSourcePermissionDenied
		}
		return Snapshot{}, ErrSourceUnavailable
	}

	snapshot := Snapshot{
		Source:             linuxThermalSource,
		SystemThermalState: StateUnknown,
		Sensors:            []Sensor{},
		Warnings:           []Warning{},
	}
	zones := make([]os.DirEntry, 0)
	for _, entry := range entries {
		if !isThermalZoneName(entry.Name()) {
			continue
		}
		zones = append(zones, entry)
	}
	if len(zones) == 0 {
		return Snapshot{}, ErrSourceUnsupported
	}
	if len(zones) > MaxSensors {
		zones = zones[:MaxSensors]
		snapshot.Warnings = append(snapshot.Warnings, Warning{Code: "thermal_sensor_limit_reached", Count: 1, Message: "Se alcanzó el límite de zonas térmicas inspeccionadas."})
	}

	for _, zone := range zones {
		if err := ctx.Err(); err != nil {
			return snapshot, err
		}
		directory := filepath.Join(root, zone.Name())
		name, nameErr := readThermalValue(filepath.Join(directory, "type"))
		if nameErr != nil {
			snapshot.Warnings = append(snapshot.Warnings, Warning{Code: "thermal_zone_type_unavailable", Count: 1, Message: "No se pudo identificar una zona térmica."})
			continue
		}
		rawTemperature, temperatureErr := readThermalValue(filepath.Join(directory, "temp"))
		if temperatureErr != nil {
			snapshot.Warnings = append(snapshot.Warnings, Warning{Code: "thermal_zone_temperature_unavailable", Count: 1, Message: "Una zona térmica no expuso su temperatura actual."})
			continue
		}
		milliCelsius, parseErr := strconv.ParseInt(rawTemperature, 10, 64)
		if parseErr != nil || milliCelsius < -100000 || milliCelsius > 300000 {
			snapshot.Warnings = append(snapshot.Warnings, Warning{Code: "invalid_thermal_zone_temperature", Count: 1, Message: "Una zona térmica devolvió una lectura inválida o fuera del rango de validación."})
			continue
		}
		snapshot.Sensors = append(snapshot.Sensors, Sensor{
			Name:         name,
			TemperatureC: float64(milliCelsius) / 1000,
		})
	}
	if len(snapshot.Sensors) == 0 && len(snapshot.Warnings) == 0 {
		return Snapshot{}, ErrSourceUnsupported
	}
	return snapshot, nil
}

func isThermalZoneName(value string) bool {
	if !strings.HasPrefix(value, "thermal_zone") {
		return false
	}
	suffix := strings.TrimPrefix(value, "thermal_zone")
	if suffix == "" {
		return false
	}
	for _, character := range suffix {
		if character < '0' || character > '9' {
			return false
		}
	}
	return true
}

func readThermalValue(path string) (string, error) {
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
