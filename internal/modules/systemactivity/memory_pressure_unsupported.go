//go:build !linux

package systemactivity

import "context"

func captureMemoryPressure(context.Context) (*MemoryPressureCounters, string, error) {
	return nil, MemoryPressureUnsupported, nil
}
