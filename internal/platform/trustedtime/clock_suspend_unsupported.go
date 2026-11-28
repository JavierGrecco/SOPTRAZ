//go:build !darwin && !linux && !windows

package trustedtime

import "errors"

func suspendAwareMonotonicNanos() (int64, error) {
	return 0, errors.New("esta plataforma no tiene un reloj monotónico suspend-aware implementado")
}
