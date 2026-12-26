//go:build !windows

package diskinventory

import (
	"context"
	"errors"
)

var ErrRunningWindowsSystemDiskUnsupported = errors.New("running Windows system disk inspection is only available on Windows or WinPE")

func DiscoverRunningWindowsSystemVolumeRef(context.Context) (string, error) {
	return "", ErrRunningWindowsSystemDiskUnsupported
}

func InspectRunningWindowsSystemDisk(context.Context) WindowsRunningSystemDiskReport {
	report := newWindowsRunningSystemDiskBaseReport()
	report.Status = WindowsRunningSystemDiskUnavailable
	report.addFinding("windows_system_volume_unsupported_platform", "info",
		"El volumen Windows en ejecución solo puede resolverse desde Windows o WinPE.")
	return report
}
