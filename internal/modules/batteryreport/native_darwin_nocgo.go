//go:build darwin && !cgo

package batteryreport

import (
	"context"
)

type nativeSource struct{}

func NewNativeSource() Source { return nativeSource{} }

func (nativeSource) Snapshot(context.Context) (Snapshot, error) {
	return Snapshot{}, ErrSourceUnsupported
}
