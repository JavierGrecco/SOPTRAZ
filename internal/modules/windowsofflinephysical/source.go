// Package windowsofflinephysical composes offline installation discovery with
// physical Volume GUID extent evidence without introducing a dependency cycle.
package windowsofflinephysical

import (
	"context"
	"encoding/json"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsoffline"
)

type BackingInspector func(context.Context, []string) []diskinventory.WindowsVolumeBackingReport

type source struct {
	base    windowsoffline.Source
	inspect BackingInspector
}

// NewNativeSource returns a discovery source decorated with physical backing
// evidence. The base windowsoffline package remains independent of diskinventory.
func NewNativeSource() windowsoffline.Source {
	return NewSource(windowsoffline.NewNativeSource(), diskinventory.InspectWindowsVolumeBackings)
}

// NewSource allows the topology inspection step to be injected in tests and
// higher-level rescue workflows.
func NewSource(base windowsoffline.Source, inspect BackingInspector) windowsoffline.Source {
	return &source{base: base, inspect: inspect}
}

func (s *source) Snapshot(ctx context.Context) (windowsoffline.Snapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if s == nil || s.base == nil {
		return windowsoffline.Snapshot{}, windowsoffline.ErrSourceUnavailable
	}
	snapshot, err := s.base.Snapshot(ctx)
	if err != nil {
		return snapshot, err
	}
	if len(snapshot.Volumes) == 0 {
		return snapshot, nil
	}
	// Never carry a caller-supplied or stale topology through this decorator.
	for index := range snapshot.Volumes {
		snapshot.Volumes[index].PhysicalBacking = nil
	}
	if s.inspect == nil {
		markPartial(&snapshot, "windows_volume_backing_inspector_unavailable",
			"No está disponible el resolvedor físico de extents; los volúmenes se conservan sin relación física.")
		return snapshot, nil
	}

	volumeRefs := make([]string, 0, len(snapshot.Volumes))
	for _, volume := range snapshot.Volumes {
		volumeRefs = append(volumeRefs, volume.Ref)
	}
	reports := s.inspect(ctx, volumeRefs)
	byVolume := make(map[string]diskinventory.WindowsVolumeBackingReport, len(reports))
	duplicates := make(map[string]struct{})
	for _, report := range reports {
		if _, exists := byVolume[report.VolumeRef]; exists {
			duplicates[report.VolumeRef] = struct{}{}
			continue
		}
		byVolume[report.VolumeRef] = report
	}

	for index := range snapshot.Volumes {
		volume := &snapshot.Volumes[index]
		report, exists := byVolume[volume.Ref]
		if !exists {
			markPartial(&snapshot, "windows_volume_backing_report_missing",
				"No se obtuvo una captura de extents físicos para uno de los volúmenes enumerados.")
			continue
		}
		if _, duplicate := duplicates[volume.Ref]; duplicate {
			markPartial(&snapshot, "windows_volume_backing_report_ambiguous",
				"Se recibieron varios informes de topología para el mismo Volume GUID; no se eligió uno automáticamente.")
			continue
		}
		if err := diskinventory.ValidateWindowsVolumeBackingReport(report, volume.Ref); err != nil {
			markPartial(&snapshot, "windows_volume_backing_report_rejected",
				"Se descartó un informe de extents físicos que no satisface el contrato de volumen, identidad y solo lectura.")
			continue
		}
		raw, marshalErr := json.Marshal(report)
		if marshalErr != nil || len(raw) > 1<<20 || !json.Valid(raw) {
			markPartial(&snapshot, "windows_volume_backing_report_encoding_failed",
				"No se pudo conservar de forma segura el informe de extents físicos del volumen.")
			continue
		}
		volume.PhysicalBacking = raw
		if report.Status != diskinventory.WindowsVolumeBackingCorrelated {
			markPartial(&snapshot, "windows_volume_physical_backing_incomplete",
				"Uno o más extents del volumen no pudieron vincularse con una partición física completa; la relación queda parcial.")
		}
	}
	return snapshot, nil
}

func markPartial(snapshot *windowsoffline.Snapshot, code, message string) {
	if snapshot == nil {
		return
	}
	if snapshot.CollectionStatus == windowsoffline.StatusAvailable {
		snapshot.CollectionStatus = windowsoffline.StatusPartial
	}
	if len(snapshot.Warnings) < windowsoffline.MaxWarnings {
		snapshot.Warnings = append(snapshot.Warnings, windowsoffline.Warning{Code: code, Message: message})
	}
}
