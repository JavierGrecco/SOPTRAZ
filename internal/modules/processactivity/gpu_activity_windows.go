//go:build windows

package processactivity

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/gpuactivity"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/processinventory"
)

type windowsGPUActivitySession struct {
	initialized bool
	sampler     *gpuactivity.WindowsGPUCounterSampler
	firstStarts map[int32]time.Time
	openErr     error
}

type windowsGPUCaptureData struct {
	baseline      bool
	processStarts map[int32]time.Time
	sample        gpuactivity.WindowsGPUCounterSample
	err           error
}

func newGPUActivitySession() gpuActivitySession {
	return &windowsGPUActivitySession{}
}

func (session *windowsGPUActivitySession) Capture(
	ctx context.Context,
	source processinventory.Source,
	processes map[int32]processSample,
) gpuCapture {
	if _, ok := source.(interface{ NativeProcessInventory() }); !ok {
		return gpuCapture{}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return gpuCapture{
			enabled: true,
			data: windowsGPUCaptureData{
				baseline:      true,
				processStarts: map[int32]time.Time{},
				err:           err,
			},
		}
	}

	currentStarts := windowsGPUProcessStarts(processes)
	if !session.initialized {
		session.initialized = true
		session.firstStarts = currentStarts

		pids := windowsGPUProcessIDs(currentStarts)
		if len(pids) == 0 {
			session.openErr = gpuactivity.ErrWindowsGPUCounterInvalidTargets
		} else {
			session.sampler, session.openErr = gpuactivity.OpenWindowsGPUCounterSampler(ctx, pids)
		}

		return gpuCapture{
			enabled:    true,
			capturedAt: time.Now().UTC(),
			data: windowsGPUCaptureData{
				baseline:      true,
				processStarts: cloneWindowsGPUProcessStarts(currentStarts),
				err:           session.openErr,
			},
		}
	}

	stableStarts := stableWindowsGPUProcessStarts(session.firstStarts, currentStarts)
	pids := windowsGPUProcessIDs(stableStarts)
	if session.openErr != nil {
		return gpuCapture{
			enabled:    true,
			capturedAt: time.Now().UTC(),
			data: windowsGPUCaptureData{
				processStarts: stableStarts,
				err:           session.openErr,
			},
		}
	}
	if len(pids) == 0 {
		return gpuCapture{
			enabled:    true,
			capturedAt: time.Now().UTC(),
			data: windowsGPUCaptureData{
				processStarts: stableStarts,
				err: fmt.Errorf(
					"no process retained the same PID and start time across both snapshots",
				),
			},
		}
	}
	if session.sampler == nil {
		return gpuCapture{
			enabled:    true,
			capturedAt: time.Now().UTC(),
			data: windowsGPUCaptureData{
				processStarts: stableStarts,
				err:           gpuactivity.ErrWindowsGPUCounterSamplerClosed,
			},
		}
	}
	if err := session.sampler.SetTargetPIDs(pids); err != nil {
		return gpuCapture{
			enabled:    true,
			capturedAt: time.Now().UTC(),
			data: windowsGPUCaptureData{
				processStarts: stableStarts,
				err:           err,
			},
		}
	}

	sample, err := session.sampler.Sample(ctx)
	return gpuCapture{
		enabled:    true,
		capturedAt: sample.CapturedAt,
		data: windowsGPUCaptureData{
			processStarts: stableStarts,
			sample:        sample,
			err:           err,
		},
	}
}

func (session *windowsGPUActivitySession) Close() error {
	if session == nil || session.sampler == nil {
		return nil
	}
	return session.sampler.Close()
}

func windowsGPUProcessStarts(processes map[int32]processSample) map[int32]time.Time {
	result := make(map[int32]time.Time, len(processes))
	for pid, process := range processes {
		if pid > 0 && !process.startedAt.IsZero() {
			result[pid] = process.startedAt
		}
	}
	return result
}

func cloneWindowsGPUProcessStarts(input map[int32]time.Time) map[int32]time.Time {
	result := make(map[int32]time.Time, len(input))
	for pid, startedAt := range input {
		result[pid] = startedAt
	}
	return result
}

func stableWindowsGPUProcessStarts(previous, current map[int32]time.Time) map[int32]time.Time {
	result := make(map[int32]time.Time)
	for pid, startedAt := range previous {
		if currentStartedAt, exists := current[pid]; exists && currentStartedAt.Equal(startedAt) {
			result[pid] = startedAt
		}
	}
	return result
}

func windowsGPUProcessIDs(starts map[int32]time.Time) []int32 {
	result := make([]int32, 0, len(starts))
	for pid := range starts {
		result = append(result, pid)
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i] < result[j]
	})
	return result
}

func compareGPUActivity(
	previous, current gpuCapture,
	processes map[int32]processSample,
) *GPUActivityReport {
	if !previous.enabled && !current.enabled {
		return nil
	}

	report := &GPUActivityReport{
		Source:           "windows_pdh_gpu_engine",
		CollectionStatus: gpuactivity.WindowsGPUCounterCollectionUnavailable,
		Activities:       []GPUProcessActivity{},
		Warnings:         []GPUActivityWarning{},
		ScopeNote:        windowsGPUActivityScopeNote(),
	}
	before, beforeOK := previous.data.(windowsGPUCaptureData)
	after, afterOK := current.data.(windowsGPUCaptureData)
	if !beforeOK || !afterOK || !before.baseline {
		report.Warnings = append(report.Warnings, GPUActivityWarning{
			Code:    "gpu_capture_missing",
			Count:   1,
			Message: "Falta la captura base de los contadores GPU; no se infiere utilización.",
		})
		return report
	}

	report.PreviousInspectedProcesses = len(before.processStarts)
	report.CurrentInspectedProcesses = len(after.processStarts)
	if before.err != nil {
		report.Warnings = append(report.Warnings, GPUActivityWarning{
			Code:    "gpu_pdh_unavailable",
			Count:   1,
			Message: "No se pudo iniciar la consulta nativa de GPU Engine en Windows.",
		})
		return report
	}
	if after.err != nil {
		report.Warnings = append(report.Warnings, GPUActivityWarning{
			Code:    "gpu_pdh_sample_failed",
			Count:   1,
			Message: "No se pudo completar la segunda muestra de GPU Engine.",
		})
		return report
	}

	report.CurrentCollectionStatus = after.sample.CollectionStatus
	report.EnumeratedInstances = after.sample.EnumeratedInstances
	report.ReturnedInstances = after.sample.ReturnedInstances
	for _, code := range after.sample.Warnings {
		report.Warnings = append(report.Warnings, GPUActivityWarning{
			Code:    code,
			Count:   1,
			Message: windowsGPUActivityWarningMessage(code),
		})
	}

	matched := make(map[string]struct{})
	for _, item := range after.sample.Activities {
		pid := item.Instance.ProcessID
		previousStart, previousExists := before.processStarts[pid]
		currentStart, currentExists := after.processStarts[pid]
		process, processExists := processes[pid]
		if !previousExists || !currentExists ||
			!previousStart.Equal(currentStart) ||
			!processExists || !process.startedAt.Equal(currentStart) {
			report.Warnings = append(report.Warnings, GPUActivityWarning{
				Code:    "gpu_process_identity_changed",
				Count:   1,
				Message: "El PID no conserva la misma hora de inicio en ambas capturas; se descarta su métrica GPU.",
			})
			continue
		}

		adapterID := fmt.Sprintf(
			"LUID %08X:%08X · GPU %d",
			item.Instance.AdapterLUIDHigh,
			item.Instance.AdapterLUIDLow,
			item.Instance.PhysicalIndex,
		)
		report.Activities = append(report.Activities, GPUProcessActivity{
			PID:                pid,
			Name:               process.name,
			AdapterID:          adapterID,
			Driver:             "Windows PDH",
			Engine:             item.Instance.EngineType,
			UtilizationPercent: item.UtilizationPercent,
			ClientCount:        1,
			ClientScoped:       true,
			BusyTimeAvailable:  false,
		})
		matched[fmt.Sprintf("%d/%s", pid, adapterID)] = struct{}{}
	}

	report.MatchedClients = len(matched)
	report.CollectionStatus = after.sample.CollectionStatus
	if len(report.Activities) == 0 &&
		report.CollectionStatus == gpuactivity.WindowsGPUCounterCollectionOK {
		report.CollectionStatus = gpuactivity.WindowsGPUCounterCollectionPartial
	}
	return report
}

func windowsGPUActivityScopeNote() string {
	return "Windows usa el contador nativo PDH GPU Engine por proceso y motor. " +
		"La utilización corresponde a cada instancia de motor; no se suman motores " +
		"concurrentes ni se calcula un porcentaje global de la GPU. El LUID identifica " +
		"un adaptador dentro de esta sesión del sistema y no es una identidad física " +
		"permanente. Solo se atribuyen filas a procesos con el mismo PID y hora de inicio " +
		"en ambas capturas. La ausencia de instancias, permisos o valores válidos queda " +
		"como desconocida, nunca como 0 %. PDH no proporciona aquí tiempo ocupado " +
		"absoluto comparable con el contador DRM de Linux."
}

func windowsGPUActivityWarningMessage(code string) string {
	switch code {
	case "gpu_counter_value_unavailable":
		return "Windows no entregó un valor válido para una o más instancias GPU."
	case "gpu_counter_value_out_of_range":
		return "Un valor PDH quedó fuera del intervalo de 0 a 100 % y se descartó."
	case "gpu_instance_name_malformed", "gpu_counter_path_malformed":
		return "Windows publicó una instancia GPU con formato no reconocido; se descartó."
	case "gpu_instance_limit_reached":
		return "Se alcanzó el límite de instancias GPU inspeccionadas."
	case "gpu_target_process_limit_reached", "gpu_target_input_limit_reached":
		return "Se alcanzó el límite de procesos incluidos en la captura GPU."
	case "pdh_no_matching_gpu_engine_instances":
		return "PDH no publicó instancias GPU Engine para los procesos seleccionados."
	case "gpu_counter_instance_waiting_for_second_sample":
		return "Una instancia apareció en esta captura y necesita otra muestra antes de calcular utilización."
	default:
		return "La fuente PDH informó una limitación o inconsistencia; el dato afectado permanece desconocido."
	}
}
