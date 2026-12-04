//go:build !linux && !windows && !darwin

package thermalreport

import "context"

type nativeSource struct{}

func NewNativeSource() Source { return nativeSource{} }

func (nativeSource) Snapshot(context.Context) (Snapshot, error) {
	return Snapshot{}, ErrSourceUnsupported
}
