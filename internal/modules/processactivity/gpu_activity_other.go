//go:build !linux && !windows

package processactivity

import (
	"context"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/processinventory"
)

type unsupportedGPUActivitySession struct{}

func newGPUActivitySession() gpuActivitySession {
	return unsupportedGPUActivitySession{}
}

func (unsupportedGPUActivitySession) Capture(
	ctx context.Context,
	source processinventory.Source,
	processes map[int32]processSample,
) gpuCapture {
	return captureGPUActivity(ctx, source, processes)
}

func (unsupportedGPUActivitySession) Close() error {
	return nil
}

func captureGPUActivity(_ context.Context, source processinventory.Source, _ map[int32]processSample) gpuCapture {
	if _, ok := source.(interface{ NativeProcessInventory() }); !ok {
		return gpuCapture{}
	}
	return gpuCapture{enabled: true}
}

func compareGPUActivity(previous, current gpuCapture, _ map[int32]processSample) *GPUActivityReport {
	if !previous.enabled && !current.enabled {
		return nil
	}
	return &GPUActivityReport{
		Source:           "unsupported",
		CollectionStatus: "unsupported",
		Activities:       []GPUProcessActivity{},
		Warnings:         []GPUActivityWarning{},
		ScopeNote:        "La actividad GPU por proceso no tiene un adaptador nativo habilitado para esta plataforma. No se estiman ni se sustituyen valores ausentes por cero.",
	}
}
