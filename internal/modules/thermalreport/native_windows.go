//go:build windows

package thermalreport

import "context"

type nativeSource struct{}

func NewNativeSource() Source { return nativeSource{} }

func (nativeSource) Snapshot(context.Context) (Snapshot, error) {
	// Windows temperature telemetry is intentionally unsupported until a
	// stable native provider can report trustworthy per-sensor values.
	return Snapshot{}, ErrSourceUnsupported
}
