//go:build !linux

package processactivity

import (
	"context"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/processinventory"
)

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
		CollectionStatus: "unsupported",
		Activities:       []GPUProcessActivity{},
		Warnings:         []GPUActivityWarning{},
		ScopeNote:        "La actividad GPU por proceso no tiene un adaptador nativo habilitado para esta plataforma. No se estiman ni se sustituyen valores ausentes por cero.",
	}
}
