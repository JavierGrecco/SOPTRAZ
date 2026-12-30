//go:build !windows

package windowsdrivers

import "context"

type unsupportedOfflinePackageInstaller struct{}

func NewNativeOfflinePackageInstaller() OfflinePackageInstaller {
	return unsupportedOfflinePackageInstaller{}
}

func (unsupportedOfflinePackageInstaller) AddDriver(context.Context, string, string) (int, error) {
	return -1, ErrRestoreInstallerUnavailable
}

func VerifyNativeOfflineTarget(context.Context, string) error {
	return ErrRestoreTargetUnverified
}
