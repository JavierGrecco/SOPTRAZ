//go:build windows

package servicereport

import (
	"context"
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	windowsServiceBufferBytes = 256 * 1024
	windowsServiceSource      = "windows-service-control-manager"
)

type nativeSource struct{}

// NewNativeSource returns the native service inventory adapter.
func NewNativeSource() Source { return nativeSource{} }

func (nativeSource) Snapshot(ctx context.Context, maximum int) (Snapshot, error) {
	if ctx == nil {
		return Snapshot{}, ErrSourceUnavailable
	}
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	manager, err := windows.OpenSCManager(
		nil,
		nil,
		windows.SC_MANAGER_ENUMERATE_SERVICE,
	)
	if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return Snapshot{}, ErrSourcePermissionDenied
	}
	if err != nil {
		return Snapshot{}, ErrSourceUnavailable
	}
	defer func() { _ = windows.CloseServiceHandle(manager) }()

	snapshot := Snapshot{
		Source:           windowsServiceSource,
		CollectionStatus: CollectionPartial,
		Services:         []ServiceInfo{},
		Warnings: []Warning{{
			Code: "scm_query_visibility", Count: 1,
			Message: "Windows puede omitir silenciosamente servicios que el usuario no tiene permiso para consultar; este resultado contiene solo servicios visibles.",
		}},
	}
	if maximum < 1 || maximum > MaxServicesToInspect {
		maximum = MaxServicesToInspect
	}

	buffer := make([]byte, windowsServiceBufferBytes)
	entrySize := int(unsafe.Sizeof(windows.ENUM_SERVICE_STATUS_PROCESS{}))
	if entrySize == 0 || len(buffer) < entrySize {
		return Snapshot{}, ErrSourceUnavailable
	}

	var resumeHandle uint32
	for {
		if err := ctx.Err(); err != nil {
			if len(snapshot.Services) == 0 {
				return Snapshot{}, err
			}
			snapshot.CollectionStatus = CollectionPartial
			snapshot.Warnings = append(snapshot.Warnings, Warning{
				Code: "service_enumeration_interrupted", Count: 1,
				Message: "La enumeración de servicios se interrumpió; los resultados son parciales.",
			})
			break
		}

		var bytesNeeded uint32
		var returned uint32
		err = windows.EnumServicesStatusEx(
			manager,
			windows.SC_ENUM_PROCESS_INFO,
			windows.SERVICE_WIN32,
			windows.SERVICE_STATE_ALL,
			&buffer[0],
			uint32(len(buffer)),
			&bytesNeeded,
			&returned,
			&resumeHandle,
			nil,
		)
		moreData := errors.Is(err, windows.ERROR_MORE_DATA)
		if err != nil && !moreData {
			if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
				if len(snapshot.Services) == 0 {
					return Snapshot{}, ErrSourcePermissionDenied
				}
				snapshot.CollectionStatus = CollectionPartial
				snapshot.Warnings = append(snapshot.Warnings, Warning{
					Code: "service_enumeration_permission_denied", Count: 1,
					Message: "Windows omitió o bloqueó parte de la enumeración por permisos.",
				})
				break
			}
			if len(snapshot.Services) == 0 {
				return Snapshot{}, ErrSourceUnavailable
			}
			snapshot.CollectionStatus = CollectionPartial
			snapshot.Warnings = append(snapshot.Warnings, Warning{
				Code: "service_enumeration_failed", Count: 1,
				Message: "La enumeración de servicios terminó antes de completarse.",
			})
			break
		}
		if returned > uint32(len(buffer)/entrySize) {
			if len(snapshot.Services) == 0 {
				return Snapshot{}, ErrSourceUnavailable
			}
			snapshot.CollectionStatus = CollectionPartial
			snapshot.Truncated = true
			snapshot.Warnings = append(snapshot.Warnings, Warning{
				Code: "service_buffer_invalid", Count: 1,
				Message: "Windows devolvió un tamaño de enumeración no válido.",
			})
			break
		}

		entries := unsafe.Slice(
			(*windows.ENUM_SERVICE_STATUS_PROCESS)(unsafe.Pointer(&buffer[0])),
			int(returned),
		)
		for index := range entries {
			entry := &entries[index]
			name := windows.UTF16PtrToString(entry.ServiceName)
			displayName := windows.UTF16PtrToString(entry.DisplayName)
			serviceType := windowsServiceType(entry.ServiceStatusProcess.ServiceType)
			var processID *uint32
			if entry.ServiceStatusProcess.ProcessId > 0 {
				value := entry.ServiceStatusProcess.ProcessId
				processID = &value
			}
			snapshot.Services = append(snapshot.Services, ServiceInfo{
				Name:        name,
				DisplayName: displayName,
				State:       windowsServiceState(entry.ServiceStatusProcess.CurrentState),
				ServiceType: serviceType,
				ProcessID:   processID,
			})
			if len(snapshot.Services) >= maximum {
				snapshot.InspectedCount = len(snapshot.Services)
				remainingInBuffer := index < len(entries)-1
				snapshot.Truncated = remainingInBuffer || moreData || resumeHandle != 0
				if snapshot.Truncated {
					snapshot.CollectionStatus = CollectionPartial
				}
				break
			}
		}

		if len(snapshot.Services) >= maximum {
			if snapshot.Truncated {
				snapshot.Warnings = append(snapshot.Warnings, Warning{
					Code: "service_inspection_limit", Count: 1,
					Message: "Se alcanzó el límite de servicios inspeccionados; el resultado está truncado.",
				})
			}
			break
		}
		if !moreData {
			break
		}
		if returned == 0 || resumeHandle == 0 {
			snapshot.CollectionStatus = CollectionPartial
			snapshot.Truncated = true
			snapshot.Warnings = append(snapshot.Warnings, Warning{
				Code: "service_enumeration_incomplete", Count: 1,
				Message: "Windows indicó más servicios, pero no permitió continuar la enumeración.",
			})
			break
		}
	}

	snapshot.InspectedCount = len(snapshot.Services)
	if snapshot.Truncated && snapshot.CollectionStatus == CollectionOK {
		snapshot.CollectionStatus = CollectionPartial
	}
	return snapshot, nil
}

func windowsServiceState(value uint32) string {
	switch value {
	case windows.SERVICE_RUNNING:
		return "running"
	case windows.SERVICE_STOPPED:
		return "stopped"
	case windows.SERVICE_PAUSED:
		return "paused"
	case windows.SERVICE_START_PENDING:
		return "start_pending"
	case windows.SERVICE_STOP_PENDING:
		return "stop_pending"
	case windows.SERVICE_CONTINUE_PENDING:
		return "continue_pending"
	case windows.SERVICE_PAUSE_PENDING:
		return "pause_pending"
	default:
		return "unknown"
	}
}

func windowsServiceType(value uint32) string {
	if value&windows.SERVICE_WIN32_OWN_PROCESS != 0 {
		return "win32_own_process"
	}
	if value&windows.SERVICE_WIN32_SHARE_PROCESS != 0 {
		return "win32_shared_process"
	}
	return "unknown"
}
