//go:build !windows

package windowsoffline

import "context"

type nativeSource struct{}

type nativeRegistryHiveSnapshotSource struct{}

func (nativeRegistryHiveSnapshotSource) CaptureRegistryHiveSnapshot(context.Context, Installation, string) (*RegistryHiveSnapshot, error) {
	return nil, ErrRegistryHiveSnapshotUnsupported
}

func (nativeSource) Snapshot(context.Context) (Snapshot, error) {
	return Snapshot{}, ErrUnsupported
}
