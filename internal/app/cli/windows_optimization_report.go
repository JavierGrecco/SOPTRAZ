package cli

import (
	"context"
	"fmt"
	"io"
	"runtime"
	"strings"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/servicereport"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsoptimize"
)

const windowsOptimizationReportTimeout = 12 * time.Second

func runWindowsOptimizationReport(args []string, stdout, stderr io.Writer) int {
	jsonOutput := false
	for _, argument := range args[1:] {
		if argument != "--json" || jsonOutput {
			fmt.Fprintf(stderr, "opción no válida para windows-optimization-report: %s\n", argument)
			fmt.Fprintln(stderr, "uso: soptraz windows-optimization-report [--json]")
			return 2
		}
		jsonOutput = true
	}
	if runtime.GOOS != "windows" {
		fmt.Fprintln(stderr, "windows-optimization-report solo está disponible en Windows")
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), windowsOptimizationReportTimeout)
	defer cancel()

	version, err := windowsoptimize.CurrentWindowsVersion()
	if err != nil {
		fmt.Fprintf(stderr, "no se pudo identificar la versión de Windows: %v\n", err)
		return 1
	}

	serviceReport := servicereport.Collect(ctx, servicereport.NewNativeSource(), servicereport.MaxLimit)
	states := make(map[string]string, len(serviceReport.Services))
	for _, service := range serviceReport.Services {
		states[service.Name] = service.State
	}

	configs, configWarnings, configErr := windowsoptimize.QueryCandidateServiceConfigs(ctx)
	if configErr != nil {
		configWarnings = append(configWarnings, "La consulta de configuración de inicio se interrumpió; los datos ausentes permanecen desconocidos.")
	}
	for _, warning := range serviceReport.Warnings {
		configWarnings = append(configWarnings, warning.Message)
	}

	report := windowsoptimize.BuildReport(
		version,
		states,
		configs,
		serviceReport.CollectionStatus,
		configWarnings,
	)
	if jsonOutput {
		return writeJSON(stdout, report)
	}
	writeWindowsOptimizationReportText(stdout, report)
	return 0
}

func writeWindowsOptimizationReportText(w io.Writer, report windowsoptimize.Report) {
	fmt.Fprintln(w, "INFORME DE OPTIMIZACIÓN WINDOWS")
	fmt.Fprintf(w, "Sistema: %s %s | build %d.%d | edición %s | arquitectura %s\n",
		valueOrUnknown(report.Windows.Family),
		valueOrUnknown(report.Windows.Release),
		report.Windows.Build,
		report.Windows.Revision,
		valueOrUnknown(report.Windows.Edition),
		valueOrUnknown(report.Windows.Architecture),
	)
	fmt.Fprintf(w, "Estado del catálogo: %s | inventario de servicios: %s\n",
		report.Status, report.ServiceCollection)
	fmt.Fprintln(w, "Soporte: "+report.Windows.SupportNote)
	fmt.Fprintln(w, "")
	if report.Status == "unsupported_build" {
		fmt.Fprintln(w, "Este build no tiene una matriz de recomendaciones revisada. No se sugieren cambios.")
	}
	fmt.Fprintln(w, "SERVICIOS ANALIZADOS")
	for _, item := range report.Recommendations {
		fmt.Fprintf(w, "\n%s (%s)\n", item.DisplayName, item.ServiceName)
		fmt.Fprintf(w, "  Presencia: %s | estado: %s | inicio: %s | consulta: %s\n",
			servicePresenceText(item.Presence),
			serviceInventoryStateText(item.CurrentState),
			startModeText(item.CurrentStartMode),
			item.ConfigurationStatus,
		)
		dependencies := "desconocidas"
		if item.DependenciesKnown {
			dependencies = "ninguna declarada"
			if len(item.Dependencies) > 0 {
				dependencies = strings.Join(item.Dependencies, ", ")
			}
		}
		dependentServices := "desconocidos"
		if item.DependentServicesKnown {
			dependentServices = fmt.Sprintf("%d", item.DependentServiceCount)
		}
		fmt.Fprintf(w, "  Dependencias declaradas: %s | servicios que dependen de este: %s\n", dependencies, dependentServices)
		fmt.Fprintf(w, "  Qué hace: %s\n", item.WhatItDoes)
		fmt.Fprintf(w, "  Recomendación: %s\n", item.RecommendedDecision)
		fmt.Fprintf(w, "  Mejora esperable: %s\n", item.ExpectedPerformance)
		fmt.Fprintf(w, "  Qué implica cambiarlo: %s\n", item.Consequences)
		fmt.Fprintf(w, "  Cuándo revisarlo: %s\n", item.WhenToReview)
		fmt.Fprintf(w, "  Prioridad de revisión: %s | riesgo: %s\n", reviewStatusText(item.ReviewStatus), item.Risk)
	}
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "SERVICIOS QUE NO SE DEBEN DESHABILITAR COMO OPTIMIZACIÓN")
	for _, item := range report.DoNotDisable {
		fmt.Fprintf(w, "  %s: %s\n", item.ServiceName, item.Reason)
	}
	if len(report.ServiceConfigWarnings) > 0 {
		fmt.Fprintln(w, "")
		fmt.Fprintln(w, "COBERTURA Y ADVERTENCIAS")
		for _, warning := range report.ServiceConfigWarnings {
			fmt.Fprintf(w, "  %s\n", warning)
		}
	}
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "ORIENTACIÓN DE PERFILES")
	for _, item := range report.ProfileGuidance {
		fmt.Fprintf(w, "  - %s\n", item)
	}
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, report.PerformanceNote)
	fmt.Fprintln(w, report.ScopeNote)
	fmt.Fprintln(w, "Cambios aplicados: no | ejecución habilitada: no")
}

func servicePresenceText(value string) string {
	switch value {
	case "present":
		return "presente"
	case "not_present":
		return "no instalado"
	default:
		return "no confirmada"
	}
}

func reviewStatusText(value string) string {
	switch value {
	case "conditional_review":
		return "revisión condicional"
	case "measure_before_change":
		return "medir antes de cambiar"
	case "tune_before_service_change":
		return "ajustar indexación primero"
	case "not_applicable":
		return "no aplica"
	case "insufficient_evidence":
		return "evidencia insuficiente"
	default:
		return "solo observación"
	}
}

func startModeText(value string) string {
	switch value {
	case "automatic":
		return "automático"
	case "automatic_delayed":
		return "automático (retrasado)"
	case "manual":
		return "manual / bajo demanda"
	case "disabled":
		return "deshabilitado"
	case "system":
		return "sistema"
	case "boot":
		return "arranque"
	default:
		return "desconocido"
	}
}
