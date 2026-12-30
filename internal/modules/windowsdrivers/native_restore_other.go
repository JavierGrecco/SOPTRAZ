//go:build !windows

package windowsdrivers

import "context"

type unsupportedPackageInstaller struct{}

func NewNativePackageInstaller() PackageInstaller { return unsupportedPackageInstaller{} }

func (unsupportedPackageInstaller) Install(context.Context, string) (int, error) {
	return -1, ErrRestoreInstallerUnavailable
}
