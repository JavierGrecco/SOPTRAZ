//go:build !windows

package windowsoffline

import "context"

type nativeSource struct{}

type nativeRegistryHiveSnapshotSource struct{}
type nativeEVTXProbeSource struct{}

type nativeEVTXStagingSource struct{}

func (nativeRegistryHiveSnapshotSource) CaptureRegistryHiveSnapshot(context.Context, Installation, string) (*RegistryHiveSnapshot, error) {
	return nil, ErrRegistryHiveSnapshotUnsupported
}

func (nativeSource) Snapshot(context.Context) (Snapshot, error) {
	return Snapshot{}, ErrUnsupported
}

func (nativeEVTXProbeSource) Probe(context.Context, string) EVTXProbeReport {
	report := newEVTXProbeReport()
	report.Status = EVTXProbeUnsupported
	report.ErrorStage = "platform"
	report.addProbeWarning("evtx_probe_unsupported_platform", "EvtQueryFilePath solo se puede comprobar en un entorno Windows o WinPE.")
	return report
}

func (nativeEVTXStagingSource) Stage(context.Context, Installation, string) (*EVTXStagedFile, error) {
	return nil, ErrEVTXStagingUnsupported
}

func (nativeEVTXProbeSource) ProbeStaged(context.Context, *EVTXStagedFile) EVTXProbeReport {
	report := newEVTXProbeReport()
	report.Status = EVTXProbeUnsupported
	report.ErrorStage = "platform"
	report.addProbeWarning("evtx_probe_unsupported_platform", "La consulta de EVTX desde una instalación seleccionada solo está disponible en Windows o WinPE.")
	return report
}
