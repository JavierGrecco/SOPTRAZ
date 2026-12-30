//go:build windows

package diskinventory

import (
	"context"
	"fmt"
	"reflect"

	"golang.org/x/sys/windows"
)

// CapturePhysicalDiskMBRMetadataBackup captures the MBR sector and validated
// EBR chain from one selected physical disk through a shared read-only handle.
func CapturePhysicalDiskMBRMetadataBackup(
	ctx context.Context,
	candidate PhysicalDiskCandidate,
) (MBRMetadataBackup, error) {
	var empty MBRMetadataBackup
	if ctx == nil {
		ctx = context.Background()
	}
	if candidate.DiskNumber > 4095 || !ValidPhysicalDiskFingerprint(candidate.Device.StableID) ||
		!candidate.IdentityVerified || !candidate.PhysicalBusSupported ||
		candidate.Device.CapacityBytes == 0 {
		return empty, fmt.Errorf("%w: selected physical disk candidate is not verified", ErrMBRMetadataBackupRejected)
	}
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	path := fmt.Sprintf("\\\\.\\PhysicalDrive%d", candidate.DiskNumber)
	handle, err := openWindowsReadOnlyQueryHandle(path)
	if err != nil {
		return empty, fmt.Errorf("open source disk read-only: %w", err)
	}
	defer windows.CloseHandle(handle)

	before, reader, err := inspectWindowsPhysicalDiskMetadataOnHandle(ctx, handle, candidate.DiskNumber)
	if err != nil {
		return empty, err
	}
	if !DiskSelectionMatchesInventory(candidate, before) ||
		before.CollectionStatus != CollectionOK ||
		before.PartitionTable.Scheme != PartitionSchemeMBR ||
		before.PartitionTable.Status != PartitionTableValid {
		return empty, fmt.Errorf("%w: selected disk identity or complete MBR/EBR map is not verified", ErrMBRMetadataBackupRejected)
	}
	backup, err := BuildMBRMetadataBackup(ctx, reader, before)
	if err != nil {
		return empty, err
	}
	after, _, err := inspectWindowsPhysicalDiskMetadataOnHandle(ctx, handle, candidate.DiskNumber)
	if err != nil || !DiskSelectionMatchesInventory(candidate, after) ||
		!reflect.DeepEqual(before.PartitionTable, after.PartitionTable) ||
		before.LogicalSectorSizeBytes != after.LogicalSectorSizeBytes ||
		before.PhysicalSectorSizeBytes != after.PhysicalSectorSizeBytes {
		return empty, fmt.Errorf("%w: disk identity, geometry or MBR/EBR map changed during backup", ErrMBRMetadataBackupRejected)
	}
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	return backup, nil
}
