//go:build !windows

package securityposture

import "context"

type nativeProvider struct{}

func NewNativeProvider() Provider { return nativeProvider{} }

func (nativeProvider) Snapshot(context.Context) (Snapshot, error) {
	return Snapshot{}, ErrUnsupported
}
