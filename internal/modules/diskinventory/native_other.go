//go:build !linux

package diskinventory

import "context"

type nativeSource struct{}

func NewNativeSource() Source { return nativeSource{} }

func (nativeSource) Inspect(context.Context, string, string) (Snapshot, error) {
	return Snapshot{}, ErrSourceUnsupported
}
