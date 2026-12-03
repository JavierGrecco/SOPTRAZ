//go:build darwin && !cgo

package eventlogreport

import "context"

type nativeSource struct{}

// NewNativeSource reports unsupported when the native Objective-C bridge
// cannot be built. Cross-compilation never pretends to collect host logs.
func NewNativeSource() Source { return nativeSource{} }

func (nativeSource) Snapshot(context.Context, int, int) (Snapshot, error) {
	return Snapshot{}, ErrSourceUnsupported
}
