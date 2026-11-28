//go:build windows

package trustedtime

import (
	"errors"
	"time"
)

var windowsMonotonicOrigin = time.Now()

// suspendAwareMonotonicNanos uses Go's Windows monotonic source. The Go
// runtime obtains this from QueryInterruptTimePrecise, whose interrupt-time
// counter includes standby/hibernation. QueryUnbiasedInterruptTimePrecise is
// intentionally not used because Windows documents that it excludes sleep.
func suspendAwareMonotonicNanos() (int64, error) {
	elapsed := time.Since(windowsMonotonicOrigin)
	if elapsed < 0 {
		return 0, errors.New("el reloj monotónico de Windows retrocedió")
	}
	return int64(elapsed), nil
}
