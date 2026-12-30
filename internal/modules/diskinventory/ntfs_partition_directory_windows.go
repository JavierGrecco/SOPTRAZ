//go:build windows

package diskinventory

import (
	"context"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/ntfsread"
)

func scanPhysicalPartitionNTFSDirectoryNative(
	ctx context.Context,
	selection NTFSPartitionSelection,
	directory ntfsread.FileIdentity,
	options ntfsread.DirectoryScanOptions,
	emit func(ntfsread.Entry) error,
) (ntfsread.DirectoryScanReport, error) {
	var report ntfsread.DirectoryScanReport
	var scanErr error
	validationErr := withVerifiedPhysicalNTFSReader(ctx, selection, func(reader *ntfsread.Reader) error {
		report, scanErr = reader.ScanDirectory(ctx, directory, options, emit)
		return nil
	})
	if validationErr != nil {
		return report, validationErr
	}
	return report, scanErr
}
