//go:build linux

package processactivity

import (
	"context"
	"sort"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/gpuactivity"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/processinventory"
)

type linuxGPUActivitySession struct{}

func newGPUActivitySession() gpuActivitySession {
	return linuxGPUActivitySession{}
}

func (linuxGPUActivitySession) Capture(
	ctx context.Context,
	source processinventory.Source,
	processes map[int32]processSample,
) gpuCapture {
	return captureGPUActivity(ctx, source, processes)
}

func (linuxGPUActivitySession) Close() error {
	return nil
}

type linuxGPUCaptureData struct {
	collection gpuactivity.LinuxProcCollection
	err        error
}

func captureGPUActivity(ctx context.Context, source processinventory.Source, processes map[int32]processSample) gpuCapture {
	if _, ok := source.(interface{ NativeProcessInventory() }); !ok {
		return gpuCapture{}
	}
	targets := make([]gpuactivity.LinuxProcessTarget, 0, len(processes))
	for _, process := range processes {
		targets = append(targets, gpuactivity.LinuxProcessTarget{PID: process.pid, StartTime: process.startedAt})
	}
	// Prioritize the largest resident processes within the fixed collector
	// budget. This is a sampling heuristic, not a prediction of GPU activity.
	sort.Slice(targets, func(i, j int) bool {
		left, right := processes[targets[i].PID], processes[targets[j].PID]
		if left.hasRSS != right.hasRSS {
			return left.hasRSS
		}
		if left.hasRSS && left.rss != right.rss {
			return left.rss > right.rss
		}
		return targets[i].PID < targets[j].PID
	})
	scanStartedAt := time.Now()
	collection, err := gpuactivity.CollectLinuxFDInfo(ctx, "/proc", targets, gpuactivity.DefaultLinuxProcLimits())
	scanFinishedAt := time.Now()
	return gpuCapture{
		enabled:    true,
		capturedAt: scanStartedAt.Add(scanFinishedAt.Sub(scanStartedAt) / 2),
		data:       linuxGPUCaptureData{collection: collection, err: err},
	}
}

func compareGPUActivity(previous, current gpuCapture, processes map[int32]processSample) *GPUActivityReport {
	if !previous.enabled && !current.enabled {
		return nil
	}
	report := &GPUActivityReport{
		Source:           "linux_drm_fdinfo",
		CollectionStatus: CollectionUnavailable,
		Activities:       []GPUProcessActivity{},
		Warnings:         []GPUActivityWarning{},
		ScopeNote:        linuxGPUActivityScopeNote(),
	}
	before, beforeOK := previous.data.(linuxGPUCaptureData)
	after, afterOK := current.data.(linuxGPUCaptureData)
	if !beforeOK || !afterOK {
		report.Warnings = append(report.Warnings, GPUActivityWarning{
			Code: "gpu_capture_missing", Count: 1,
			Message: "Falta una captura nativa; no se infiere utilización.",
		})
		return report
	}
	if before.err != nil || after.err != nil {
		report.Warnings = append(report.Warnings, GPUActivityWarning{
			Code: "gpu_capture_failed", Count: 1,
			Message: "No se pudo leer fdinfo del kernel; la actividad GPU queda no disponible.",
		})
		return report
	}
	report.PreviousCollectionStatus = before.collection.CollectionStatus
	report.CurrentCollectionStatus = after.collection.CollectionStatus
	report.PreviousInspectedProcesses = before.collection.InspectedProcesses
	report.CurrentInspectedProcesses = after.collection.InspectedProcesses
	report.PreviousInspectedFDs = before.collection.InspectedFDs
	report.CurrentInspectedFDs = after.collection.InspectedFDs
	if previous.capturedAt.IsZero() || current.capturedAt.IsZero() {
		report.Warnings = append(report.Warnings, GPUActivityWarning{
			Code: "gpu_timestamp_unavailable", Count: 1,
			Message: "No se pudo determinar el intervalo entre capturas GPU.",
		})
		return report
	}
	elapsed := current.capturedAt.Sub(previous.capturedAt)
	if elapsed <= 0 {
		report.Warnings = append(report.Warnings, GPUActivityWarning{
			Code: "gpu_elapsed_invalid", Count: 1,
			Message: "El intervalo entre capturas GPU no es positivo.",
		})
		return report
	}
	comparison := gpuactivity.CompareLinuxProcCollections(before.collection, after.collection, elapsed)
	report.CollectionStatus = comparison.CollectionStatus
	report.MatchedClients = comparison.MatchedClients
	for _, activity := range comparison.ProcessActivity.Activities {
		name := "Nombre no disponible"
		if sample, exists := processes[activity.Process.PID]; exists &&
			sample.startedAt.UTC().UnixMilli() == time.Unix(0, activity.Process.StartTimeUnixNano).UTC().UnixMilli() &&
			sample.name != "" {
			name = sample.name
		}
		report.Activities = append(report.Activities, GPUProcessActivity{
			PID:                  activity.Process.PID,
			Name:                 name,
			PCIAddress:           activity.PCIAddress,
			Driver:               activity.Driver,
			Engine:               activity.Engine,
			BusyNanosecondsDelta: activity.BusyNanosecondsDelta,
			Capacity:             activity.Capacity,
			UtilizationPercent:   activity.UtilizationPercent,
			ClientCount:          activity.ClientCount,
			ClientScoped:         activity.ClientScoped,
			BusyTimeAvailable:    true,
		})
	}
	for _, code := range comparison.Warnings {
		report.Warnings = append(report.Warnings, GPUActivityWarning{
			Code: code, Count: 1, Message: linuxGPUWarningMessage(code),
		})
	}
	return report
}

func linuxGPUActivityScopeNote() string {
	return "Linux usa estadísticas DRM fdinfo publicadas por el kernel y el controlador. Se inspeccionan hasta 128 procesos por captura, priorizando mayor RSS; el resto queda fuera de la muestra. Los porcentajes corresponden a motores GPU individuales normalizados por su capacidad, no a un porcentaje global de la placa. Sin identidad PCI suficiente se mantienen filas separadas por cliente. Permisos, campos no publicados o clientes compartidos dejan métricas desconocidas; nunca significan 0 %."
}

func linuxGPUWarningMessage(code string) string {
	switch code {
	case "drm_client_new":
		return "El cliente GPU apareció en la segunda captura; no se calcula una tasa sin dos contadores."
	case "drm_client_disappeared":
		return "El cliente GPU desapareció antes de la segunda captura; no se calcula una tasa."
	case "shared_client_not_attributable":
		return "El cliente DRM fue observado desde más de un proceso y no se atribuye a uno solo."
	case "procfs_permission_denied":
		return "El sistema denegó acceso a parte de fdinfo; la cobertura GPU es parcial."
	case "procfs_collection_truncated":
		return "Se alcanzó un límite de procesos o descriptores; no se inspeccionó todo el universo."
	case "drm_engine_metrics_missing", "engine_metrics_unavailable", "engine_counter_missing":
		return "El controlador no publicó todos los contadores de motor necesarios."
	case "engine_counter_regressed":
		return "Un contador de motor retrocedió; esa métrica se conserva como desconocida."
	case "engine_capacity_changed", "engine_capacity_invalid", "process_engine_capacity_conflict":
		return "La capacidad del motor no fue estable o consistente entre las muestras."
	case "engine_counter_exceeds_capacity", "process_engine_counter_exceeds_capacity":
		return "El contador supera el tiempo/capacidad posible del motor y se descarta."
	case "procfs_process_changed":
		return "Un PID cambió o desapareció durante la captura y sus observaciones se descartaron."
	case "procfs_descriptor_race":
		return "Un descriptor cambió o desapareció durante la lectura."
	case "no_comparable_drm_clients":
		return "No hubo clientes DRM comparables en ambas capturas."
	default:
		return "La captura GPU contiene una limitación o inconsistencia identificada por el kernel."
	}
}
