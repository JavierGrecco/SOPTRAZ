//go:build !windows

package windowssoftware

import "context"

type nativeSource struct{}

func (nativeSource) Snapshot(context.Context) (Snapshot, error) {
	return Snapshot{}, ErrWindowsOnly
}
