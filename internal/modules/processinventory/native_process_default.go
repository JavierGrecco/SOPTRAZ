//go:build !darwin

package processinventory

import (
	"context"
	"runtime"
	"time"

	gopsutilprocess "github.com/shirou/gopsutil/v4/process"
)

type nativeProcess struct {
	process *gopsutilprocess.Process
}

func nativeProcesses(ctx context.Context) ([]Process, bool, error) {
	items, err := gopsutilprocess.ProcessesWithContext(ctx)
	if err != nil {
		return nil, false, err
	}
	result := make([]Process, 0, len(items))
	for _, item := range items {
		if item == nil {
			continue
		}
		result = append(result, nativeProcess{process: item})
	}
	return result, false, nil
}

func (p nativeProcess) PID() int32 {
	return p.process.Pid
}

func (p nativeProcess) StartTime(ctx context.Context) (time.Time, error) {
	createdAt, err := p.process.CreateTimeWithContext(ctx)
	if err != nil {
		return time.Time{}, err
	}
	if createdAt <= 0 {
		return time.Time{}, errProcessDetailUnavailable
	}
	return time.UnixMilli(createdAt).UTC(), nil
}

func (p nativeProcess) Name(ctx context.Context) (string, error) {
	return p.process.NameWithContext(ctx)
}

func (p nativeProcess) Status(ctx context.Context) ([]string, error) {
	return p.process.StatusWithContext(ctx)
}

func (p nativeProcess) Memory(ctx context.Context) (uint64, uint64, error) {
	value, err := p.process.MemoryInfoWithContext(ctx)
	if err != nil {
		return 0, 0, err
	}
	if value == nil {
		return 0, 0, errProcessDetailUnavailable
	}
	return value.RSS, value.VMS, nil
}

func (p nativeProcess) Threads(ctx context.Context) (int32, error) {
	return p.process.NumThreadsWithContext(ctx)
}

func (p nativeProcess) CPUTimes(ctx context.Context) (float64, float64, error) {
	value, err := p.process.TimesWithContext(ctx)
	if err != nil {
		return 0, 0, err
	}
	if value == nil {
		return 0, 0, errProcessDetailUnavailable
	}
	return value.User, value.System, nil
}

 
// IOCounters returns cumulative process I/O and, on Linux, separate disk I/O.
// Windows exposes transfer bytes for the process, not disk-only I/O.
func (p nativeProcess) IOCounters(ctx context.Context) (IOCounters, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return IOCounters{}, err
	}
	value, err := p.process.IOCountersWithContext(ctx)
	if err != nil {
		return IOCounters{}, err
	}
	switch runtime.GOOS {
	case "linux":
		return IOCounters{
			ProcessReadBytes:    value.ReadBytes,
			ProcessWriteBytes:   value.WriteBytes,
			DiskReadBytes:       value.DiskReadBytes,
			DiskWriteBytes:      value.DiskWriteBytes,
			ProcessIOAvailable:  true,
			DiskIOAvailable:     true,
		}, nil
	case "windows":
		return IOCounters{
			ProcessReadBytes:   value.ReadBytes,
			ProcessWriteBytes:  value.WriteBytes,
			ProcessIOAvailable: true,
		}, nil
	default:
		return IOCounters{}, errProcessDetailUnavailable
	}
}
