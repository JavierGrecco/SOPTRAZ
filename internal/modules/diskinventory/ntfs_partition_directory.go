package diskinventory

import (
	"context"
	"errors"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/ntfsread"
)

var ErrNTFSDirectorySelectionInvalid = errors.New("la selección física NTFS para consultar un directorio no es válida")

// ScanPhysicalPartitionNTFSDirectory reads one paginated active $I30 directory
// from a freshly revalidated physical NTFS partition. It accepts an MFT
// identity, never a caller-supplied path, byte offset or device handle.
func ScanPhysicalPartitionNTFSDirectory(
	ctx context.Context,
	selection NTFSPartitionSelection,
	directory ntfsread.FileIdentity,
	options ntfsread.DirectoryScanOptions,
	emit func(ntfsread.Entry) error,
) (ntfsread.DirectoryScanReport, error) {
	if !validNTFSPartitionSelection(selection) || emit == nil {
		return ntfsread.DirectoryScanReport{}, ErrNTFSDirectorySelectionInvalid
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return scanPhysicalPartitionNTFSDirectoryNative(ctx, selection, directory, options, emit)
}
