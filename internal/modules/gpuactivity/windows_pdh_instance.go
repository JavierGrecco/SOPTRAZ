package gpuactivity

import (
	"errors"
	"strconv"
	"strings"
)

const (
	maxWindowsGPUCounterInstanceLength = 256
	maxWindowsGPUEngineTypeLength      = 64
)

var ErrWindowsGPUCounterInstanceMalformed = errors.New("malformed Windows GPU performance-counter instance")

// WindowsGPUCounterInstance is a parsed identity from the Windows GPU Engine
// performance-counter provider. Adapter LUID is session-local, not permanent.
type WindowsGPUCounterInstance struct {
	ProcessID       int32
	AdapterLUIDHigh uint32
	AdapterLUIDLow  uint32
	PhysicalIndex   uint32
	EngineIndex     uint32
	EngineType      string
}

// ParseWindowsGPUCounterInstance parses a Windows GPU Engine PDH instance name.
// It never guesses missing fields or interprets arbitrary suffixes as a PID.
// Unknown engine types are preserved as long as they contain safe ASCII tokens.
func ParseWindowsGPUCounterInstance(name string) (WindowsGPUCounterInstance, error) {
	var result WindowsGPUCounterInstance
	if len(name) == 0 || len(name) > maxWindowsGPUCounterInstanceLength {
		return result, ErrWindowsGPUCounterInstanceMalformed
	}
	parts := strings.Split(name, "_")
	if len(parts) < 11 ||
		!strings.EqualFold(parts[0], "pid") ||
		!strings.EqualFold(parts[2], "luid") ||
		!strings.EqualFold(parts[5], "phys") ||
		!strings.EqualFold(parts[7], "eng") ||
		!strings.EqualFold(parts[9], "engtype") {
		return result, ErrWindowsGPUCounterInstanceMalformed
	}

	pid, err := strconv.ParseUint(parts[1], 10, 31)
	if err != nil || pid == 0 {
		return result, ErrWindowsGPUCounterInstanceMalformed
	}
	luidHigh, err := parseWindowsGPUInstanceLUIDPart(parts[3])
	if err != nil {
		return result, ErrWindowsGPUCounterInstanceMalformed
	}
	luidLow, err := parseWindowsGPUInstanceLUIDPart(parts[4])
	if err != nil {
		return result, ErrWindowsGPUCounterInstanceMalformed
	}
	physical, err := strconv.ParseUint(parts[6], 10, 32)
	if err != nil {
		return result, ErrWindowsGPUCounterInstanceMalformed
	}
	engine, err := strconv.ParseUint(parts[8], 10, 32)
	if err != nil {
		return result, ErrWindowsGPUCounterInstanceMalformed
	}

	engineType := strings.Join(parts[10:], "_")
	if len(engineType) == 0 || len(engineType) > maxWindowsGPUEngineTypeLength ||
		!validWindowsGPUEngineType(engineType) {
		return result, ErrWindowsGPUCounterInstanceMalformed
	}

	result = WindowsGPUCounterInstance{
		ProcessID:       int32(pid),
		AdapterLUIDHigh: uint32(luidHigh),
		AdapterLUIDLow:  uint32(luidLow),
		PhysicalIndex:   uint32(physical),
		EngineIndex:     uint32(engine),
		EngineType:      engineType,
	}
	return result, nil
}

func parseWindowsGPUInstanceLUIDPart(value string) (uint64, error) {
	if len(value) != 10 || !strings.EqualFold(value[:2], "0x") {
		return 0, ErrWindowsGPUCounterInstanceMalformed
	}
	return strconv.ParseUint(value[2:], 16, 32)
}

func validWindowsGPUEngineType(value string) bool {
	for _, character := range value {
		if !(character >= 'a' && character <= 'z') &&
			!(character >= 'A' && character <= 'Z') &&
			!(character >= '0' && character <= '9') &&
			character != '_' && character != '-' {
			return false
		}
	}
	return true
}
