//go:build !windows

package diskinventory

import "context"

// InspectPhysicalDiskPartitions is not yet implemented outside Windows.
// Returning unsupported is safer than substituting a different inventory model.
func InspectPhysicalDiskPartitions(context.Context, uint32) (PhysicalDiskPartitionInventory, error) {
	return PhysicalDiskPartitionInventory{}, ErrSourceUnsupported
}
