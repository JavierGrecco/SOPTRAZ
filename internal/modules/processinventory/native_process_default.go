//go:build !darwin

package processinventory

import (
	"context"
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
