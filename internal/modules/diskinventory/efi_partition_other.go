//go:build !windows

package diskinventory

import (
	"context"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/efifs"
)

func inspectPhysicalPartitionEFIPathsNative(
	_ context.Context,
	selection EFIFileSystemSelection,
	_ []string,
) EFIFileSystemInspection {
	report := newEFIFileSystemInspection(selection)
	report.Status = EFIInspectionUnsupported
	report.FilesystemReport.Status = efifs.StatusUnsupported
	report.addEFIInspectionFinding("efi_partition_filesystem_unsupported", "La lectura nativa de particiones EFI mediante handles físicos está implementada inicialmente para Windows.")
	return report
}
