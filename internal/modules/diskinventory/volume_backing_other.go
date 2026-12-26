//go:build !windows

package diskinventory

import "context"

func InspectWindowsVolumeBackings(_ context.Context, volumeRefs []string) []WindowsVolumeBackingReport {
	reports := make([]WindowsVolumeBackingReport, 0, len(volumeRefs))
	for _, volumeRef := range volumeRefs {
		report := newWindowsVolumeBackingReport(volumeRef)
		report.Status = WindowsVolumeBackingUnsupported
		report.addFinding("windows_volume_backing_unsupported_platform", "info", "La relación nativa Volume GUID/extents solo está disponible en Windows o WinPE.")
		reports = append(reports, report)
	}
	return reports
}
