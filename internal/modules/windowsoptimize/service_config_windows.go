//go:build windows

package windowsoptimize

import (
	"context"
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	serviceQueryBufferSize       = 8 * 1024
	maxTriggerEntries            = 128
	maxDependentServiceBuffer    = 64_000
	maxDependentServices         = 512
)

var candidateServiceNames = []string{
	"WSearch", "SysMain", "Spooler", "Fax", "MapsBroker",
	"XblAuthManager", "XblGameSave", "XboxNetApiSvc", "WbioSrvc",
}

type serviceTriggerInfo struct {
	TriggerCount uint32
	Triggers     uintptr
	Reserved     uintptr
}

// QueryCandidateServiceConfigs reads startup configuration for a small,
// explicit allowlist. It never asks for SERVICE_CHANGE_CONFIG, SERVICE_START,
// or SERVICE_STOP rights.
func QueryCandidateServiceConfigs(ctx context.Context) (map[string]ServiceConfig, []string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}

	manager, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return nil, nil, fmt.Errorf("no se pudo consultar el Service Control Manager: %w", err)
	}
	defer windows.CloseServiceHandle(manager)

	result := make(map[string]ServiceConfig, len(candidateServiceNames))
	warnings := []string{}
	for _, name := range candidateServiceNames {
		if err := ctx.Err(); err != nil {
			return result, warnings, err
		}
		namePointer, pointerErr := windows.UTF16PtrFromString(name)
		if pointerErr != nil {
			warnings = append(warnings, "No se pudo codificar el nombre de un servicio de catálogo.")
			continue
		}
		service, openErr := windows.OpenService(manager, namePointer, windows.SERVICE_QUERY_CONFIG)
		if errors.Is(openErr, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
			result[name] = ServiceConfig{Observed: false, QueryStatus: "not_found"}
			continue
		}
		if openErr != nil {
			result[name] = ServiceConfig{Observed: false, QueryStatus: "permission_or_query_error"}
			warnings = append(warnings, "No se pudo consultar la configuración de inicio de uno o más servicios candidatos; se conserva como desconocida.")
			continue
		}

		config, queryErr := queryCandidateServiceConfig(service)
		_ = windows.CloseServiceHandle(service)
		if queryErr != nil {
			result[name] = ServiceConfig{Observed: true, QueryStatus: "config_unavailable"}
			warnings = append(warnings, "Windows no permitió leer toda la configuración de uno o más servicios; no se infiere su tipo de inicio.")
			continue
		}
		if config.TriggerStart == nil {
			warnings = append(warnings, "Windows no permitió confirmar si uno o más servicios usan trigger-start; sus recomendaciones de inicio quedan limitadas.")
		}
		if !config.DependenciesKnown {
			warnings = append(warnings, "Windows no permitió interpretar las dependencias declaradas de uno o más servicios; no se infiere una lista vacía.")
		}
		config.DependentServiceCount, config.DependentServicesKnown = queryDependentServiceCount(manager, name)
		if !config.DependentServicesKnown {
			warnings = append(warnings, "Windows no permitió enumerar todos los servicios que dependen de uno o más candidatos; las revisiones de cambio quedan bloqueadas.")
		}
		result[name] = config
	}
	return result, warnings, nil
}

func queryCandidateServiceConfig(service windows.Handle) (ServiceConfig, error) {
	buffer := make([]byte, serviceQueryBufferSize)
	var needed uint32
	err := windows.QueryServiceConfig(
		service,
		(*windows.QUERY_SERVICE_CONFIG)(unsafe.Pointer(&buffer[0])),
		uint32(len(buffer)),
		&needed,
	)
	if err != nil {
		return ServiceConfig{}, err
	}
	config := (*windows.QUERY_SERVICE_CONFIG)(unsafe.Pointer(&buffer[0]))
	result := ServiceConfig{Observed: true, QueryStatus: "available", StartMode: startMode(config.StartType)}
	result.Dependencies, result.DependenciesKnown = readServiceDependencies(buffer, config.Dependencies)

	var delayed windows.SERVICE_DELAYED_AUTO_START_INFO
	var delayedNeeded uint32
	delayedErr := windows.QueryServiceConfig2(
		service,
		windows.SERVICE_CONFIG_DELAYED_AUTO_START_INFO,
		(*byte)(unsafe.Pointer(&delayed)),
		uint32(unsafe.Sizeof(delayed)),
		&delayedNeeded,
	)
	if delayedErr == nil {
		value := delayed.IsDelayedAutoStartUp != 0
		result.DelayedAutoStart = &value
		if value && result.StartMode == "automatic" {
			result.StartMode = "automatic_delayed"
		}
	}

	triggerBuffer := make([]byte, serviceQueryBufferSize)
	var triggerNeeded uint32
	triggerErr := windows.QueryServiceConfig2(
		service,
		windows.SERVICE_CONFIG_TRIGGER_INFO,
		&triggerBuffer[0],
		uint32(len(triggerBuffer)),
		&triggerNeeded,
	)
	if triggerErr == nil && triggerNeeded >= uint32(unsafe.Sizeof(serviceTriggerInfo{})) {
		info := (*serviceTriggerInfo)(unsafe.Pointer(&triggerBuffer[0]))
		if info.TriggerCount <= maxTriggerEntries && (info.TriggerCount == 0 || info.Triggers != 0) {
			value := info.TriggerCount > 0
			result.TriggerStart = &value
		}
	}
	return result, nil
}

func startMode(value uint32) string {
	switch value {
	case windows.SERVICE_BOOT_START:
		return "boot"
	case windows.SERVICE_SYSTEM_START:
		return "system"
	case windows.SERVICE_AUTO_START:
		return "automatic"
	case windows.SERVICE_DEMAND_START:
		return "manual"
	case windows.SERVICE_DISABLED:
		return "disabled"
	default:
		return "unknown"
	}
}

// readServiceDependencies accepts only a pointer returned inside the bounded
// QueryServiceConfig buffer. The MULTI_SZ must contain a final double NUL.
func readServiceDependencies(buffer []byte, pointer *uint16) ([]string, bool) {
	if pointer == nil {
		return []string{}, true
	}
	if len(buffer) == 0 {
		return nil, false
	}
	base := uintptr(unsafe.Pointer(&buffer[0]))
	address := uintptr(unsafe.Pointer(pointer))
	limit := base + uintptr(len(buffer))
	if address < base || address >= limit || (address-base)%2 != 0 {
		return nil, false
	}
	units := int((limit - address) / 2)
	if units < 2 {
		return nil, false
	}
	return parseServiceDependencyMultiSZ(unsafe.Slice(pointer, units))
}

// queryDependentServiceCount returns the number of services that depend on
// name, including stopped services. It never reads dependent service names.
func queryDependentServiceCount(manager windows.Handle, name string) (int, bool) {
	namePointer, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return 0, false
	}
	service, err := windows.OpenService(manager, namePointer, windows.SERVICE_ENUMERATE_DEPENDENTS)
	if err != nil {
		return 0, false
	}
	defer windows.CloseServiceHandle(service)

	var needed uint32
	var returned uint32
	err = windows.EnumDependentServices(service, windows.SERVICE_STATE_ALL, nil, 0, &needed, &returned)
	if err == nil {
		if returned > maxDependentServices {
			return 0, false
		}
		return int(returned), true
	}
	if !errors.Is(err, windows.ERROR_MORE_DATA) || needed == 0 || needed > maxDependentServiceBuffer {
		return 0, false
	}

	buffer := make([]byte, int(needed))
	err = windows.EnumDependentServices(
		service,
		windows.SERVICE_STATE_ALL,
		(*windows.ENUM_SERVICE_STATUS)(unsafe.Pointer(&buffer[0])),
		uint32(len(buffer)),
		&needed,
		&returned,
	)
	if err != nil {
		return 0, false
	}
	entryBytes := uintptr(returned) * unsafe.Sizeof(windows.ENUM_SERVICE_STATUS{})
	if returned > maxDependentServices || entryBytes > uintptr(len(buffer)) {
		return 0, false
	}
	return int(returned), true
}
