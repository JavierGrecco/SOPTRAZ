//go:build windows

package bindings

import (
	"context"
	"errors"
	"fmt"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
)

func verifyNTFSExportDestinationNative(ctx context.Context, sourceStableID, destinationDirectory string) error {
	err := diskinventory.VerifyPhysicalDiskExportDestinationNative(ctx, sourceStableID, destinationDirectory)
	switch {
	case errors.Is(err, diskinventory.ErrExportDestinationSameDisk):
		return ErrNTFSExportDestinationSamePhysicalDisk
	case err != nil:
		return ErrNTFSExportDestinationUnverified
	default:
		return nil
	}
}
