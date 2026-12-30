//go:build !windows

package diskinventory

import (
	"context"
	"errors"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/ntfsread"
)

func scanPhysicalPartitionNTFSUSNNative(
	_ context.Context,
	_ NTFSPartitionSelection,
	_ ntfsread.USNScanOptions,
	_ func(ntfsread.USNEvent) error,
) (ntfsread.USNScanReport, error) {
	return ntfsread.USNScanReport{}, errors.New("physical NTFS USN scanning is currently supported on Windows/WinPE only")
}

func scanPhysicalPartitionNTFSLogFileNative(
	_ context.Context,
	_ NTFSPartitionSelection,
	_ ntfsread.LogFileScanOptions,
	_ func(ntfsread.LogFileEvent) error,
	_ func(ntfsread.LogFileTransaction) error,
) (ntfsread.LogFileScanReport, error) {
	return ntfsread.LogFileScanReport{}, errors.New("physical NTFS $LogFile scanning is currently supported on Windows/WinPE only")
}
