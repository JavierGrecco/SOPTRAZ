//go:build !windows

package diskinventory

import (
	"context"
	"errors"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/ntfsread"
)

func inspectPhysicalPartitionNTFSNative(
	_ context.Context,
	selection NTFSPartitionSelection,
	_ ntfsread.ScanOptions,
	_ NTFSInspectionEmitter,
) (NTFSPartitionInspection, error) {
	report := newNTFSPartitionInspection(selection)
	report.Status = NTFSInspectionUnsupported
	report.ScanReport.Status = ntfsread.StatusUnsupported
	report.addNTFSInspectionFinding("ntfs_physical_partition_unsupported", "La lectura de particiones NTFS desde un handle físico nativo está implementada inicialmente para Windows/WinPE.")
	report.ScanReport.Warnings = appendBoundedNTFSWarning(report.ScanReport.Warnings,
		"ntfs_physical_partition_unsupported",
		"El proveedor físico NTFS no está disponible en esta plataforma.")
	return report, errors.New("physical NTFS partition inspection is currently supported on Windows only")
}
