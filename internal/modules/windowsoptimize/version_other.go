//go:build !windows

package windowsoptimize

import "errors"

var ErrWindowsOnly = errors.New("este informe solo está disponible en Windows")

func CurrentWindowsVersion() (WindowsVersion, error) {
	return WindowsVersion{}, ErrWindowsOnly
}
