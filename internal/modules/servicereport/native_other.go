//go:build !linux && !windows

package servicereport

import "context"

type nativeSource struct{}

// NewNativeSource returns an explicit unsupported adapter when no reviewed
// public system-wide service inventory API is available for the target.
func NewNativeSource() Source { return nativeSource{} }

func (nativeSource) Snapshot(context.Context, int) (Snapshot, error) {
	return Snapshot{}, ErrSourceUnsupported
}
