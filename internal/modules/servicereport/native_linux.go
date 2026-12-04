//go:build linux

package servicereport

import (
	"context"
	"errors"
	"path/filepath"
	"sort"
	"strings"

	systemdbus "github.com/coreos/go-systemd/v22/dbus"
)

const linuxServiceSource = "linux-systemd-dbus"

type nativeSource struct{}

// NewNativeSource returns the Linux systemd D-Bus adapter. Distros using
// another init system report unsupported instead of invoking systemctl.
func NewNativeSource() Source { return nativeSource{} }

func (nativeSource) Snapshot(ctx context.Context, maximum int) (Snapshot, error) {
	if ctx == nil {
		return Snapshot{}, ErrSourceUnavailable
	}
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	if maximum < 1 || maximum > MaxServicesToInspect {
		maximum = MaxServicesToInspect
	}

	connection, err := systemdbus.NewSystemConnectionContext(ctx)
	if err != nil {
		return Snapshot{}, ErrSourceUnavailable
	}
	defer connection.Close()

	units, unitsErr := connection.ListUnitsContext(ctx)
	unitFiles, filesErr := connection.ListUnitFilesContext(ctx)
	if unitsErr != nil && filesErr != nil {
		if errors.Is(unitsErr, context.DeadlineExceeded) || errors.Is(filesErr, context.DeadlineExceeded) {
			return Snapshot{}, context.DeadlineExceeded
		}
		return Snapshot{}, ErrSourceUnavailable
	}

	snapshot := Snapshot{
		Source:           linuxServiceSource,
		CollectionStatus: CollectionOK,
		Services:         []ServiceInfo{},
		Warnings:         []Warning{},
	}
	if unitsErr != nil || filesErr != nil {
		snapshot.CollectionStatus = CollectionPartial
		snapshot.Warnings = append(snapshot.Warnings, Warning{
			Code: "systemd_partial_enumeration", Count: 1,
			Message: "systemd permitió consultar solo una de las fuentes de unidades.",
		})
	}

	statusByName := make(map[string]systemdbus.UnitStatus, len(units))
	names := make(map[string]struct{}, len(units)+len(unitFiles))
	for _, unit := range units {
		if !strings.HasSuffix(unit.Name, ".service") {
			continue
		}
		name := sanitizeText(unit.Name, 256)
		if name == "" {
			continue
		}
		statusByName[name] = unit
		names[name] = struct{}{}
	}
	for _, unitFile := range unitFiles {
		name := filepath.Base(unitFile.Path)
		if !strings.HasSuffix(name, ".service") {
			continue
		}
		name = sanitizeText(name, 256)
		if name == "" {
			continue
		}
		names[name] = struct{}{}
	}

	orderedNames := make([]string, 0, len(names))
	for name := range names {
		orderedNames = append(orderedNames, name)
	}
	sort.Strings(orderedNames)
	snapshot.InspectedCount = len(orderedNames)
	if len(orderedNames) > maximum {
		orderedNames = orderedNames[:maximum]
		snapshot.Truncated = true
		snapshot.CollectionStatus = CollectionPartial
		snapshot.Warnings = append(snapshot.Warnings, Warning{
			Code: "service_inspection_limit", Count: 1,
			Message: "Se alcanzó el límite de unidades systemd; el resultado está truncado.",
		})
	}

	for _, name := range orderedNames {
		unit, loaded := statusByName[name]
		info := ServiceInfo{
			Name:        name,
			ServiceType: "systemd_service",
			State:       "unknown",
		}
		if loaded {
			info.DisplayName = unit.Description
			info.State = linuxSystemdServiceState(unit.ActiveState)
			nativeParts := []string{}
			for _, part := range []string{unit.LoadState, unit.ActiveState, unit.SubState} {
				if clean := sanitizeText(part, 64); clean != "" {
					nativeParts = append(nativeParts, clean)
				}
			}
			info.NativeState = strings.Join(nativeParts, "/")
		} else {
			info.NativeState = "unit_file_not_loaded"
		}
		snapshot.Services = append(snapshot.Services, info)
	}
	return snapshot, nil
}

func linuxSystemdServiceState(value string) string {
	switch value {
	case "active":
		return "active"
	case "inactive":
		return "stopped"
	case "activating":
		return "start_pending"
	case "deactivating":
		return "stop_pending"
	case "failed":
		return "failed"
	default:
		return "unknown"
	}
}
