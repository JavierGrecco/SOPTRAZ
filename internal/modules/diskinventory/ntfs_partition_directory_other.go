//go:build !windows

package diskinventory

import (
	"context"
	"errors"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/ntfsread"
)

func scanPhysicalPartitionNTFSDirectoryNative(
	_ context.Context,
	_ NTFSPartitionSelection,
	_ ntfsread.FileIdentity,
	_ ntfsread.DirectoryScanOptions,
	_ func(ntfsread.Entry) error,
) (ntfsread.DirectoryScanReport, error) {
	return ntfsread.DirectoryScanReport{}, errors.New("physical NTFS directory browsing is currently supported on Windows/WinPE only")
}
