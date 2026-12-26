//go:build !windows

package diskinventory

import "context"

// CapturePhysicalDiskGPTMetadataBackup is intentionally unsupported outside
// the Windows raw-disk reader in this first delivery.
func CapturePhysicalDiskGPTMetadataBackup(context.Context, PhysicalDiskCandidate) (GPTMetadataBackup, error) {
	return GPTMetadataBackup{}, ErrSourceUnsupported
}
