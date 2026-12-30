//go:build !windows

package bindings

import (
	"context"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
)

func verifyNTFSExportDestinationNative(ctx context.Context, sourceStableID, destinationDirectory string) error {
	return diskinventory.VerifyPhysicalDiskExportDestinationNative(ctx, sourceStableID, destinationDirectory)
}
