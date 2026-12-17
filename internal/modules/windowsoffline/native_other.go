//go:build !windows

package windowsoffline

import "context"

type nativeSource struct{}

func (nativeSource) Snapshot(context.Context) (Snapshot, error) {
	return Snapshot{}, ErrUnsupported
}
