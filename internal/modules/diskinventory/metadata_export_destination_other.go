//go:build !windows

package diskinventory

import "context"

type PhysicalDiskExportDestinationIdentity struct {
	PhysicalDiskStableIDs []string
}

func InspectPhysicalDiskExportDestinationNative(context.Context, string, string) (PhysicalDiskExportDestinationIdentity, error) {
	return PhysicalDiskExportDestinationIdentity{}, ErrSourceUnsupported
}

func InspectPhysicalDiskPathBackingNative(context.Context, string, string) (PhysicalDiskExportDestinationIdentity, error) {
	return PhysicalDiskExportDestinationIdentity{}, ErrSourceUnsupported
}

func VerifyPhysicalDiskExportDestinationNative(context.Context, string, string) error {
	return ErrSourceUnsupported
}

func VerifyPhysicalDiskPartitionExportDestinationNative(context.Context, string, string, string) error {
	return ErrSourceUnsupported
}
