//go:build !windows && !darwin && !linux

package eventlogreport

import "context"

type nativeSource struct{}

// NewNativeSource remains explicitly unsupported until the platform has a
// reviewed native event-log provider.
func NewNativeSource() Source { return nativeSource{} }

func (nativeSource) Snapshot(context.Context, int, int) (Snapshot, error) {
	return Snapshot{}, ErrSourceUnsupported
}
