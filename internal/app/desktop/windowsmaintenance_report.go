package desktop

import (
	"context"
	"errors"
	"runtime"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/servicereport"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsoptimize"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsstartup"
)

const WindowsMaintenanceCollectionTimeout = 22 * time.Second

var ErrWindowsMaintenanceRunnerRequired = errors.New("se requiere una fuente de mantenimiento de Windows")

// WindowsMaintenanceReport is a single, read-only snapshot of Windows service
// configuration and startup entries. It deliberately contains no executable
// command lines, registry value data or actions that can modify the host.
type WindowsMaintenanceReport struct {
	SchemaVersion    string                   "json:\"schema_version\""
	GeneratedAt      time.Time                "json:\"generated_at\""
	Platform         string                   "json:\"platform\""
	Status           string                   "json:\"status\""
	Optimization     *windowsoptimize.Report   "json:\"optimization,omitempty\""
	Startup          *windowsstartup.Report   "json:\"startup,omitempty\""
	Warnings         []string                 "json:\"warnings\""
	ExecutionEnabled bool                     "json:\"execution_enabled\""
	MutationsApplied bool                     "json:\"mutations_applied\""
	ScopeNote        string                   "json:\"scope_note\""
}

// WindowsMaintenanceRunner collects both reports using native, read-only
// operating-system APIs. It is injectable so Desktop bindings can be tested.
type WindowsMaintenanceRunner interface {
	Collect(context.Context) WindowsMaintenanceReport
}

type nativeWindowsMaintenanceRunner struct{}

func NewNativeWindowsMaintenanceRunner() WindowsMaintenanceRunner {
	return nativeWindowsMaintenanceRunner{}
}

func (nativeWindowsMaintenanceRunner) Collect(parent context.Context) WindowsMaintenanceReport {
	if parent == nil {
		parent = context.Background()
	}
	now := time.Now().UTC()
	if runtime.GOOS != "windows" {
		return buildWindowsMaintenanceReport(now, runtime.GOOS, nil, nil, []string{
			"La consulta de servicios e inicio de Windows solo está soportada en Windows.",
		})
	}

	ctx, cancel := context.WithTimeout(parent, WindowsMaintenanceCollectionTimeout)
	defer cancel()

	var optimization *windowsoptimize.Report
	warnings := []string{}
	version, versionErr := windowsoptimize.CurrentWindowsVersion()
	if versionErr != nil {
		warnings = append(warnings, "No se pudo identificar el build de Windows; no se generaron recomendaciones específicas de servicios.")
	} else {
		serviceCtx, cancelServices := context.WithTimeout(ctx, 12*time.Second)
		serviceSnapshot := servicereport.Collect(
			serviceCtx,
			servicereport.NewNativeSource(),
			servicereport.MaxLimit,
		)
		states := make(map[string]string, len(serviceSnapshot.Services))
		for _, service := range serviceSnapshot.Services {
			states[service.Name] = service.State
		}
		configs, configWarnings, configErr := windowsoptimize.QueryCandidateServiceConfigs(serviceCtx)
		cancelServices()
		if configErr != nil {
			configWarnings = append(configWarnings, "La consulta de configuración se interrumpió; los datos ausentes permanecen desconocidos.")
		}
		for _, warning := range serviceSnapshot.Warnings {
			configWarnings = append(configWarnings, warning.Message)
		}
		report := windowsoptimize.BuildReport(
			version,
			states,
			configs,
			serviceSnapshot.CollectionStatus,
			configWarnings,
		)
		optimization = &report
	}

	startupCtx, cancelStartup := context.WithTimeout(ctx, 10*time.Second)
	startupReport := windowsstartup.Collect(startupCtx, windowsstartup.NewNativeSource())
	cancelStartup()

	if ctx.Err() != nil {
		warnings = append(warnings, "La consulta alcanzó el límite de tiempo; la cobertura se conserva como parcial.")
	}
	return buildWindowsMaintenanceReport(now, runtime.GOOS, optimization, &startupReport, warnings)
}

func buildWindowsMaintenanceReport(
	generatedAt time.Time,
	platform string,
	optimization *windowsoptimize.Report,
	startup *windowsstartup.Report,
	warnings []string,
) WindowsMaintenanceReport {
	report := WindowsMaintenanceReport{
		SchemaVersion:    "1.0.0",
		GeneratedAt:      generatedAt.UTC(),
		Platform:         platform,
		Status:           "available",
		Optimization:     optimization,
		Startup:          startup,
		Warnings:         append([]string{}, warnings...),
		ExecutionEnabled: false,
		MutationsApplied: false,
		ScopeNote:        "Consulta local de solo lectura. No inicia, detiene ni modifica servicios; no deshabilita aplicaciones ni tareas; no escribe en el registro. El informe de inicio no lee comandos, argumentos, rutas ejecutables ni datos de valores Run/RunOnce. Los nombres de entradas y tareas pueden contener información personal: revisar antes de compartir.",
	}
	if platform != "windows" {
		report.Status = "unsupported"
		return report
	}
	if optimization == nil || startup == nil {
		report.Status = "partial"
		return report
	}
	if optimization.Status != "available" || optimization.ServiceCollection != servicereport.CollectionOK {
		report.Status = "partial"
	}
	if startup.Status != "available" {
		report.Status = "partial"
	}
	if len(report.Warnings) > 0 {
		report.Status = "partial"
	}
	return report
}
