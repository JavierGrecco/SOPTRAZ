//go:build windows

package diskinventory

import "context"

// InspectPhysicalDiskPartitions inspects one explicitly selected Windows
// PhysicalDrive. The numeric index is a transient selector, not stable identity.
func InspectPhysicalDiskPartitions(ctx context.Context, diskNumber uint32) (PhysicalDiskPartitionInventory, error) {
	return InspectWindowsPhysicalDiskPartitions(ctx, diskNumber)
}
