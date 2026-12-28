//go:build !windows

package diskinventory

import "context"

func VerifyPhysicalDiskExportDestinationNative(context.Context, string, string) error {
	return ErrSourceUnsupported
}

func VerifyPhysicalDiskPartitionExportDestinationNative(context.Context, string, string, string) error {
	return ErrSourceUnsupported
}
