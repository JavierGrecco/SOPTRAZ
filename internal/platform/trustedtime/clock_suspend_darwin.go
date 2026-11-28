//go:build darwin

package trustedtime

import (
	"errors"
	"fmt"
	"math"
	"math/bits"
	"sync"

	"github.com/ebitengine/purego"
)

type machTimebaseInfoData struct {
	Numer uint32
	Denom uint32
}

var (
	machClockOnce sync.Once
	machClockErr  error
	machClockLib  uintptr
	machClockRead func() uint64
	machTimebase  machTimebaseInfoData
)

func initializeMachContinuousClock() {
	machClockLib, machClockErr = purego.Dlopen(
		"/usr/lib/libSystem.B.dylib",
		purego.RTLD_NOW|purego.RTLD_GLOBAL,
	)
	if machClockErr != nil {
		machClockErr = fmt.Errorf("abrir libSystem para mach_continuous_time: %w", machClockErr)
		return
	}
	continuousSymbol, err := purego.Dlsym(machClockLib, "mach_continuous_time")
	if err != nil {
		machClockErr = fmt.Errorf("resolver mach_continuous_time: %w", err)
		return
	}
	if continuousSymbol == 0 {
		machClockErr = errors.New("mach_continuous_time no está disponible en libSystem")
		return
	}
	timebaseSymbol, err := purego.Dlsym(machClockLib, "mach_timebase_info")
	if err != nil {
		machClockErr = fmt.Errorf("resolver mach_timebase_info: %w", err)
		return
	}
	if timebaseSymbol == 0 {
		machClockErr = errors.New("mach_timebase_info no está disponible en libSystem")
		return
	}

	purego.RegisterFunc(&machClockRead, continuousSymbol)
	var readTimebase func(*machTimebaseInfoData) int32
	purego.RegisterFunc(&readTimebase, timebaseSymbol)
	if status := readTimebase(&machTimebase); status != 0 {
		machClockErr = fmt.Errorf("mach_timebase_info devolvió kern_return_t=%d", status)
		return
	}
	if machTimebase.Numer == 0 || machTimebase.Denom == 0 {
		machClockErr = errors.New("mach_timebase_info devolvió una escala inválida")
		return
	}
}

// suspendAwareMonotonicNanos uses mach_continuous_time rather than Go's
// standard monotonic clock (mach_absolute_time), because the latter pauses
// while macOS sleeps. The Mach timebase converts ticks to nanoseconds.
func suspendAwareMonotonicNanos() (int64, error) {
	machClockOnce.Do(initializeMachContinuousClock)
	if machClockErr != nil {
		return 0, machClockErr
	}
	ticks := machClockRead()
	high, low := bits.Mul64(ticks, uint64(machTimebase.Numer))
	if high >= uint64(machTimebase.Denom) {
		return 0, errors.New("mach_continuous_time excede el rango de nanosegundos")
	}
	nanos, _ := bits.Div64(high, low, uint64(machTimebase.Denom))
	if nanos > math.MaxInt64 {
		return 0, errors.New("mach_continuous_time excede el rango de nanosegundos")
	}
	return int64(nanos), nil
}
