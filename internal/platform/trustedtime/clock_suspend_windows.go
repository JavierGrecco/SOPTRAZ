//go:build windows

package trustedtime

import (
	"errors"
	"time"
)

var windowsMonotonicOrigin = time.Now()

// suspendAwareMonotonicNanos uses Go's Windows monotonic source. The runtime
// reads QueryInterruptTimePrecise, whose interrupt-time counter includes time
// spent in sleep and hibernation. The unbiased variant is not used because it
// deliberately excludes that time.
func suspendAwareMonotonicNanos() (int64, error) {
	elapsed := time.Since(windowsMonotonicOrigin)
	if elapsed < 0 {
		return 0, errors.New("el reloj monotónico de Windows retrocedió")
	}
	return int64(elapsed), nil
}
