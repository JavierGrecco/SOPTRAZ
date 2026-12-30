//go:build !windows

package securityevidence

import "context"

type nativeProvider struct{}

func NewNativeProvider() Provider { return nativeProvider{} }

func (nativeProvider) Snapshot(context.Context, int, int, bool) (Snapshot, error) {
	return Snapshot{}, ErrUnsupported
}
