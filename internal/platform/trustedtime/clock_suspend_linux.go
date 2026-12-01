//go:build linux

package trustedtime

import (
	"errors"
	"fmt"
	"math"

	"golang.org/x/sys/unix"
)

// suspendAwareMonotonicNanos returns CLOCK_BOOTTIME, which is monotonic and
// includes time spent in suspend. CLOCK_MONOTONIC is deliberately not used:
// Linux freezes that clock while the machine sleeps.
func suspendAwareMonotonicNanos() (int64, error) {
	var reading unix.Timespec
	if err := unix.ClockGettime(unix.CLOCK_BOOTTIME, &reading); err != nil {
		return 0, fmt.Errorf("leer CLOCK_BOOTTIME: %w", err)
	}
	if reading.Sec < 0 || reading.Nsec < 0 || reading.Nsec >= 1_000_000_000 {
		return 0, errors.New("CLOCK_BOOTTIME devolvió un intervalo fuera de rango")
	}
	if reading.Sec > math.MaxInt64/1_000_000_000 {
		return 0, errors.New("CLOCK_BOOTTIME excede el rango de nanosegundos")
	}
	nanos := reading.Sec*1_000_000_000 + reading.Nsec
	if nanos < 0 {
		return 0, errors.New("CLOCK_BOOTTIME devolvió un valor negativo")
	}
	return nanos, nil
}
