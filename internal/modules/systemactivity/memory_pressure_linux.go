//go:build linux

package systemactivity

import (
	"context"
	"errors"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
)

const (
	linuxMemoryPressureSource   = "linux-proc-pressure-memory"
	maxLinuxMemoryPressureBytes = 4096
)

func captureMemoryPressure(ctx context.Context) (*MemoryPressureCounters, string, error) {
	if ctx == nil {
		return nil, MemoryPressureUnavailable, nil
	}
	pressure, err := readLinuxMemoryPressureFile(ctx, "/proc/pressure/memory")
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, MemoryPressureUnavailable, err
		}
		return nil, MemoryPressureUnavailable, nil
	}
	status := MemoryPressureAvailable
	if pressure.Full == nil {
		status = MemoryPressurePartial
	}
	return pressure, status, nil
}

func readLinuxMemoryPressureFile(ctx context.Context, path string) (*MemoryPressureCounters, error) {
	if ctx == nil {
		return nil, context.Canceled
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxLinuxMemoryPressureBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxLinuxMemoryPressureBytes {
		return nil, errors.New("memory pressure input exceeds limit")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return parseLinuxMemoryPressure(data)
}

func parseLinuxMemoryPressure(data []byte) (*MemoryPressureCounters, error) {
	if len(data) == 0 || len(data) > maxLinuxMemoryPressureBytes {
		return nil, errors.New("memory pressure input size is invalid")
	}
	result := &MemoryPressureCounters{Source: linuxMemoryPressureSource}
	seenSome, seenFull := false, false
	for _, rawLine := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		fields := strings.Fields(rawLine)
		if len(fields) == 0 {
			continue
		}
		level, err := parseLinuxPressureLine(fields)
		if err != nil {
			return nil, err
		}
		switch fields[0] {
		case "some":
			if seenSome {
				return nil, errors.New("duplicate some pressure line")
			}
			result.Some = level
			seenSome = true
		case "full":
			if seenFull {
				return nil, errors.New("duplicate full pressure line")
			}
			result.Full = &level
			seenFull = true
		default:
			return nil, errors.New("unknown pressure level")
		}
	}
	if !seenSome {
		return nil, errors.New("required some pressure line is missing")
	}
	return result, nil
}

func parseLinuxPressureLine(fields []string) (PressureStallCounters, error) {
	var result PressureStallCounters
	if len(fields) != 5 || (fields[0] != "some" && fields[0] != "full") {
		return result, errors.New("invalid pressure line shape")
	}
	values := make(map[string]string, 4)
	for _, field := range fields[1:] {
		key, value, ok := strings.Cut(field, "=")
		if !ok || key == "" || value == "" {
			return result, errors.New("invalid pressure field")
		}
		if _, duplicate := values[key]; duplicate {
			return result, errors.New("duplicate pressure field")
		}
		values[key] = value
	}
	if len(values) != 4 {
		return result, errors.New("incomplete pressure fields")
	}
	for _, key := range []string{"avg10", "avg60", "avg300"} {
		raw, ok := values[key]
		if !ok {
			return result, errors.New("missing pressure average")
		}
		value, err := strconv.ParseFloat(raw, 64)
		if err != nil || math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value > 100 {
			return result, errors.New("pressure average is outside the valid range")
		}
		switch key {
		case "avg10":
			result.Avg10Percent = value
		case "avg60":
			result.Avg60Percent = value
		case "avg300":
			result.Avg300Percent = value
		}
	}
	total, ok := values["total"]
	if !ok {
		return result, errors.New("missing cumulative pressure total")
	}
	parsedTotal, err := strconv.ParseUint(total, 10, 64)
	if err != nil {
		return result, errors.New("invalid cumulative pressure total")
	}
	result.TotalStallMicroseconds = parsedTotal
	return result, nil
}
