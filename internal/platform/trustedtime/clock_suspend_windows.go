//go:build windows

package trustedtime

import (
	"errors"
	"time"
)

var windowsMonotonicOrigin = time.Now()

// suspendAwareMonotonicNanos uses Go's Windows monotonic source. In Go
// 1.27.4, nanotime1 reads KUSER_SHARED_DATA.InterruptTime (the
// _INTERRUPT_TIME field) on amd64 and arm64. Windows interrupt time includes
// time spent in sleep and hibernation and is independent of wall-clock changes.
func suspendAwareMonotonicNanos() (int64, error) {
	elapsed := time.Since(windowsMonotonicOrigin)
	if elapsed < 0 {
		return 0, errors.New("el reloj monotónico de Windows retrocedió")
	}
	return int64(elapsed), nil
}
