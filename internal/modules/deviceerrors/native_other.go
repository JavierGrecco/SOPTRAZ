//go:build !windows

package deviceerrors

import "context"

type nativeSource struct{}

func NewNativeSource() Source { return nativeSource{} }

func (nativeSource) Snapshot(context.Context, int) (Snapshot, error) {
	return Snapshot{}, ErrSourceUnsupported
}
