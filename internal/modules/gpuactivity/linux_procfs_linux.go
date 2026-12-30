//go:build linux

package gpuactivity

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"time"

	gopsutilprocess "github.com/shirou/gopsutil/v4/process"
	"golang.org/x/sys/unix"
)

const (
	LinuxProcMaxProcesses          = 128
	LinuxProcMaxTargets            = 1024
	LinuxProcMaxFDsPerProcess      = 128
	LinuxProcMaxFDsTotal           = 1024
	LinuxProcCollectionOK          = "ok"
	LinuxProcCollectionPartial     = "partial"
	LinuxProcCollectionUnavailable = "unavailable"
)

var ErrLinuxProcInvalidConfiguration = errors.New("invalid Linux procfs collection configuration")

// LinuxProcessTarget is a process already observed by SOPTRAZ's process
// inventory. StartTime is the UTC creation time from that inventory snapshot.
type LinuxProcessTarget struct {
	PID       int32
	StartTime time.Time
}

// LinuxProcLimits bounds process and fdinfo enumeration. Targets retain caller
// order so the caller can prioritize processes already ranked by activity.
type LinuxProcLimits struct {
	MaxProcesses     int
	MaxFDsPerProcess int
	MaxFDsTotal      int
}

func DefaultLinuxProcLimits() LinuxProcLimits {
	return LinuxProcLimits{
		MaxProcesses:     LinuxProcMaxProcesses,
		MaxFDsPerProcess: LinuxProcMaxFDsPerProcess,
		MaxFDsTotal:      LinuxProcMaxFDsTotal,
	}
}

// LinuxProcCollection is a metadata-only summary. It intentionally excludes
// FD numbers, paths, client names, command lines and raw fdinfo contents.
type LinuxProcCollection struct {
	CollectionStatus             string
	ProcessTargets               int
	InspectedProcesses           int
	InspectedFDs                 int
	DRMDescriptors               int
	NonDRMDescriptors            int
	MalformedDRMDescriptors      int
	OversizedDescriptors         int
	UnidentifiableDRMDescriptors int
	NoEngineMetricDescriptors    int
	PermissionDenied             int
	DescriptorRaces              int
	ProcessesChanged             int
	ReadFailures                 int
	InvalidTargets               int
	Truncated                    bool
	Interrupted                  bool
	Observations                 []LinuxFDObservation
	Aggregation                  LinuxAggregation
}

type linuxProcessStartTimeReader func(context.Context, int32) (time.Time, error)

// CollectLinuxFDInfo reads only numeric /proc/<pid>/fdinfo/<fd> entries for
// processes supplied by the caller. It never traverses /proc/<pid>/fd symlinks.
func CollectLinuxFDInfo(
	ctx context.Context,
	procRoot string,
	targets []LinuxProcessTarget,
	limits LinuxProcLimits,
) (LinuxProcCollection, error) {
	return collectLinuxFDInfo(ctx, procRoot, targets, limits, readLinuxProcessStartTime)
}

func collectLinuxFDInfo(
	ctx context.Context,
	procRoot string,
	targets []LinuxProcessTarget,
	limits LinuxProcLimits,
	readStartTime linuxProcessStartTimeReader,
) (LinuxProcCollection, error) {
	result := LinuxProcCollection{
		CollectionStatus: LinuxProcCollectionUnavailable,
		ProcessTargets:   len(targets),
		Observations:     []LinuxFDObservation{},
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if procRoot == "" {
		procRoot = "/proc"
	}
	if !filepath.IsAbs(procRoot) || !validLinuxProcLimits(limits) || readStartTime == nil {
		return result, ErrLinuxProcInvalidConfiguration
	}
	if err := ctx.Err(); err != nil {
		result.Interrupted = true
		return result, nil
	}
	if len(targets) == 0 {
		result.CollectionStatus = LinuxProcCollectionUnavailable
		return result, nil
	}
	result.CollectionStatus = LinuxProcCollectionOK
	if len(targets) > LinuxProcMaxTargets {
		targets = targets[:LinuxProcMaxTargets]
		result.Truncated = true
	}

	// Ambiguous duplicate PIDs are rejected in full; choosing one start time
	// would make a stale process target indistinguishable from PID reuse.
	pidCounts := make(map[int32]int, len(targets))
	for _, target := range targets {
		pidCounts[target.PID]++
	}
	seen := make(map[int32]struct{}, len(targets))
	accepted := 0
	stopAll := false

	for _, target := range targets {
		if err := ctx.Err(); err != nil {
			result.Interrupted = true
			break
		}
		if target.PID <= 0 || target.StartTime.IsZero() || pidCounts[target.PID] != 1 {
			result.InvalidTargets++
			continue
		}
		if _, duplicate := seen[target.PID]; duplicate {
			continue
		}
		seen[target.PID] = struct{}{}
		if accepted >= limits.MaxProcesses {
			result.Truncated = true
			break
		}
		accepted++

		before, err := readStartTime(ctx, target.PID)
		if err != nil {
			classifyLinuxProcessReadError(&result, err)
			continue
		}
		if before.UnixMilli() != target.StartTime.UTC().UnixMilli() {
			result.ProcessesChanged++
			continue
		}
		result.InspectedProcesses++

		fdInfoDir := filepath.Join(procRoot, strconv.FormatInt(int64(target.PID), 10), "fdinfo")
		directoryFD, err := unix.Open(fdInfoDir, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_DIRECTORY|unix.O_NOFOLLOW, 0)
		if err != nil {
			classifyLinuxProcessReadError(&result, err)
			continue
		}
		directory := os.NewFile(uintptr(directoryFD), fdInfoDir)
		if directory == nil {
			_ = unix.Close(directoryFD)
			result.ReadFailures++
			continue
		}

		processObservations := make([]LinuxFDObservation, 0, 4)
		inspectedForProcess := 0

		for {
			if err := ctx.Err(); err != nil {
				result.Interrupted = true
				break
			}
			entries, readErr := directory.ReadDir(1)
			if errors.Is(readErr, io.EOF) {
				break
			}
			if readErr != nil {
				result.ReadFailures++
				break
			}
			if len(entries) == 0 {
				break
			}
			name := entries[0].Name()
			if !isNumericLinuxFDName(name) {
				continue
			}
			if inspectedForProcess >= limits.MaxFDsPerProcess || result.InspectedFDs >= limits.MaxFDsTotal {
				result.Truncated = true
				if result.InspectedFDs >= limits.MaxFDsTotal {
					stopAll = true
				}
				break
			}

			inspectedForProcess++
			result.InspectedFDs++
			data, readErr := readLinuxFDInfoFile(directory, name)
			if errors.Is(readErr, ErrLinuxFDInfoTooLarge) {
				result.OversizedDescriptors++
				continue
			}
			if readErr != nil {
				classifyLinuxDescriptorReadError(&result, readErr)
				continue
			}

			info, parseErr := ParseLinuxFDInfo(data)
			if errors.Is(parseErr, ErrLinuxFDInfoNotDRM) {
				result.NonDRMDescriptors++
				continue
			}
			if errors.Is(parseErr, ErrLinuxFDInfoTooLarge) {
				result.OversizedDescriptors++
				continue
			}
			if parseErr != nil {
				result.MalformedDRMDescriptors++
				continue
			}

			result.DRMDescriptors++
			if !info.clientIDPresent {
				result.UnidentifiableDRMDescriptors++
			}
			if len(info.Engines) == 0 {
				result.NoEngineMetricDescriptors++
			}
			processObservations = append(processObservations, LinuxFDObservation{
				Process: LinuxProcessIdentity{
					PID:               target.PID,
					StartTimeUnixNano: target.StartTime.UTC().UnixNano(),
				},
				Info: info,
			})
		}
		if closeErr := directory.Close(); closeErr != nil {
			result.ReadFailures++
		}

		after, afterErr := readStartTime(ctx, target.PID)
		if afterErr != nil || after.UnixMilli() != target.StartTime.UTC().UnixMilli() {
			if afterErr != nil && !errors.Is(afterErr, fs.ErrNotExist) {
				classifyLinuxProcessReadError(&result, afterErr)
			}
			result.ProcessesChanged++
			processObservations = nil
		}
		if ctx.Err() != nil {
			result.Interrupted = true
			processObservations = nil
		}
		result.Observations = append(result.Observations, processObservations...)
		if stopAll {
			break
		}
	}

	result.Aggregation = AggregateLinuxFDObservations(result.Observations)
	switch {
	case result.Interrupted && result.InspectedProcesses == 0:
		result.CollectionStatus = LinuxProcCollectionUnavailable
	case result.Truncated || result.Interrupted || result.PermissionDenied > 0 ||
		result.DescriptorRaces > 0 || result.ProcessesChanged > 0 || result.ReadFailures > 0 ||
		result.MalformedDRMDescriptors > 0 || result.OversizedDescriptors > 0 ||
		result.UnidentifiableDRMDescriptors > 0 || result.NoEngineMetricDescriptors > 0 ||
		result.InvalidTargets > 0:
		result.CollectionStatus = LinuxProcCollectionPartial
	default:
		result.CollectionStatus = LinuxProcCollectionOK
	}
	return result, nil
}

func validLinuxProcLimits(limits LinuxProcLimits) bool {
	return limits.MaxProcesses >= 1 && limits.MaxProcesses <= LinuxProcMaxProcesses &&
		limits.MaxFDsPerProcess >= 1 && limits.MaxFDsPerProcess <= LinuxProcMaxFDsPerProcess &&
		limits.MaxFDsTotal >= 1 && limits.MaxFDsTotal <= LinuxProcMaxFDsTotal
}

func classifyLinuxProcessReadError(result *LinuxProcCollection, err error) {
	switch {
	case errors.Is(err, fs.ErrPermission):
		result.PermissionDenied++
	case errors.Is(err, fs.ErrNotExist):
		result.ProcessesChanged++
	default:
		result.ReadFailures++
	}
}

func classifyLinuxDescriptorReadError(result *LinuxProcCollection, err error) {
	switch {
	case errors.Is(err, fs.ErrPermission):
		result.PermissionDenied++
	case errors.Is(err, fs.ErrNotExist):
		result.DescriptorRaces++
	default:
		result.ReadFailures++
	}
}

func isNumericLinuxFDName(value string) bool {
	if value == "" || len(value) > 10 {
		return false
	}
	for _, character := range value {
		if character < '0' || character > '9' {
			return false
		}
	}
	_, err := strconv.ParseUint(value, 10, 31)
	return err == nil
}

// readLinuxFDInfoFile opens an fdinfo entry relative to its already-open
// directory and refuses symlinks. This prevents numeric-looking fixture or
// namespace entries from redirecting the collector to arbitrary files.
func readLinuxFDInfoFile(directory *os.File, name string) ([]byte, error) {
	fd, err := unix.Openat(int(directory.Fd()), name, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	var metadata unix.Stat_t
	if err := unix.Fstat(fd, &metadata); err != nil {
		_ = unix.Close(fd)
		return nil, err
	}
	if metadata.Mode&unix.S_IFMT != unix.S_IFREG {
		_ = unix.Close(fd)
		return nil, errors.New("fdinfo entry is not a regular file")
	}
	file := os.NewFile(uintptr(fd), name)
	if file == nil {
		_ = unix.Close(fd)
		return nil, errors.New("could not wrap fdinfo descriptor")
	}
	data, readErr := io.ReadAll(io.LimitReader(file, LinuxFDInfoMaxBytes+1))
	closeErr := file.Close()
	if readErr != nil {
		return nil, readErr
	}
	if closeErr != nil {
		return nil, closeErr
	}
	if len(data) > LinuxFDInfoMaxBytes {
		return data, ErrLinuxFDInfoTooLarge
	}
	return data, nil
}

func readLinuxProcessStartTime(ctx context.Context, pid int32) (time.Time, error) {
	if err := ctx.Err(); err != nil {
		return time.Time{}, err
	}
	process, err := gopsutilprocess.NewProcessWithContext(ctx, pid)
	if err != nil {
		return time.Time{}, err
	}
	createdAt, err := process.CreateTimeWithContext(ctx)
	if err != nil {
		return time.Time{}, err
	}
	if createdAt <= 0 {
		return time.Time{}, fmt.Errorf("process start time unavailable for pid %d", pid)
	}
	return time.UnixMilli(createdAt).UTC(), nil
}
