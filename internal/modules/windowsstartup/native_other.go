//go:build !windows

package windowsstartup

import (
	"context"
	"errors"
)

var ErrWindowsOnly = errors.New("windows startup inventory is only available on Windows")

type nativeSource struct{}

func NewNativeSource() Source { return nativeSource{} }

func (nativeSource) Snapshot(context.Context) (Snapshot, error) {
	return Snapshot{}, ErrWindowsOnly
}
