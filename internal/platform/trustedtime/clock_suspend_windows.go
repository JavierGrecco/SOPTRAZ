//go:build windows

package trustedtime

import (
	"errors"
	"time"
)

var windowsMonotonicOrigin = time.Now()

// suspendAwareMonotonicNanos uses Go's Windows monotonic source. Go 1.27.4
// implements nanotime with QueryPerformanceCounter. Microsoft documents that
// QPC includes time spent in sleep, hibernation, and connected standby; it is
// independent of the adjustable wall clock.
func suspendAwareMonotonicNanos() (int64, error) {
	elapsed := time.Since(windowsMonotonicOrigin)
	if elapsed < 0 {
		return 0, errors.New("el reloj monotónico de Windows retrocedió")
	}
	return int64(elapsed), nil
}
