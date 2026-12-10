//go:build darwin

// This adapter mirrors the public XNU ABI in bsd/sys/proc_info.h. It deliberately
// avoids gopsutil process methods that can invoke ps on macOS.

package processinventory

import (
	"bytes"
	"context"
	"errors"
	"math"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	gopsutilprocess "github.com/shirou/gopsutil/v4/process"
)

const (
	darwinRTLDLazy           = 1
	darwinProcAllPIDs        = 1
	darwinProcPIDTBSDInfo    = 3
	darwinProcPIDTaskInfo    = 4
	darwinMaxProcessesListed = 16384
	darwinBSDInfoSize        = 136
	darwinTaskInfoSize       = 96
)

// darwinProcBSDInfo mirrors struct proc_bsdinfo (MAXCOMLEN = 16).
type darwinProcBSDInfo struct {
	Flags      uint32
	Status     uint32
	ExitStatus uint32
	PID        uint32
	ParentPID  uint32
	UID        uint32
	GID        uint32
	RealUID    uint32
	RealGID    uint32
	SavedUID   uint32
	SavedGID   uint32
	Reserved   uint32
	Command    [16]byte
	Name       [32]byte
	OpenFiles  uint32
	ProcessGID uint32
	JobCount   uint32
	TTYDevice  uint32
	TTYProcess uint32
	Nice       int32
	StartSec   uint64
	StartUsec  uint64
}

// darwinProcTaskInfo mirrors struct proc_taskinfo.
type darwinProcTaskInfo struct {
	VirtualBytes     uint64
	ResidentBytes    uint64
	TotalUserTicks   uint64
	TotalSystemTicks uint64
	ThreadsUser      uint64
	ThreadsSystem    uint64
	Policy           int32
	Faults           int32
	PageIns          int32
	COWFaults        int32
	MessagesSent     int32
	MessagesReceived int32
	MachSyscalls     int32
	UnixSyscalls     int32
	ContextSwitches  int32
	ThreadCount      int32
	RunningThreads   int32
	Priority         int32
}

type darwinProcAPI struct {
	listPIDs       func(uint32, uint32, unsafe.Pointer, int32) int32
	pidInfo        func(int32, int32, uint64, unsafe.Pointer, int32) int32
	sysctlByName   func(*byte, unsafe.Pointer, *uintptr, unsafe.Pointer, uintptr) int32
	ticksPerSecond uint64
	handles        []uintptr
}

var (
	darwinAPIOnce sync.Once
	darwinAPI     *darwinProcAPI
	darwinAPIErr  error
)

func loadDarwinProcAPI() (*darwinProcAPI, error) {
	darwinAPIOnce.Do(func() {
		procHandle, err := purego.Dlopen("/usr/lib/libproc.dylib", darwinRTLDLazy)
		if err != nil {
			darwinAPIErr = errors.New("no se pudo cargar la API nativa libproc de macOS")
			return
		}
		systemHandle, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", darwinRTLDLazy)
		if err != nil {
			darwinAPIErr = errors.New("no se pudo cargar la API nativa del sistema de macOS")
			return
		}
		api := &darwinProcAPI{handles: []uintptr{procHandle, systemHandle}}
		listSymbol, err := purego.Dlsym(procHandle, "proc_listpids")
		if err != nil {
			darwinAPIErr = errors.New("la API libproc no expone proc_listpids")
			return
		}
		infoSymbol, err := purego.Dlsym(procHandle, "proc_pidinfo")
		if err != nil {
			darwinAPIErr = errors.New("la API libproc no expone proc_pidinfo")
			return
		}
		sysctlSymbol, err := purego.Dlsym(systemHandle, "sysctlbyname")
		if err != nil {
			darwinAPIErr = errors.New("la API del sistema no expone sysctlbyname")
			return
		}
		purego.RegisterFunc(&api.listPIDs, listSymbol)
		purego.RegisterFunc(&api.pidInfo, infoSymbol)
		purego.RegisterFunc(&api.sysctlByName, sysctlSymbol)

		timebaseName := []byte("hw.tbfrequency\x00")
		frequencySize := uintptr(unsafe.Sizeof(api.ticksPerSecond))
		result := api.sysctlByName(
			&timebaseName[0],
			unsafe.Pointer(&api.ticksPerSecond),
			&frequencySize,
			nil,
			0,
		)
		runtime.KeepAlive(timebaseName)
		if result != 0 || frequencySize != unsafe.Sizeof(api.ticksPerSecond) || api.ticksPerSecond == 0 {
			darwinAPIErr = errors.New("no se pudo obtener una frecuencia válida para la base temporal del sistema de macOS")
			return
		}
		darwinAPI = api
	})
	if darwinAPIErr != nil {
		return nil, darwinAPIErr
	}
	return darwinAPI, nil
}

func nativeProcesses(ctx context.Context) ([]Process, bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	api, err := loadDarwinProcAPI()
	if err != nil {
		return nil, false, err
	}

	pids := make([]int32, darwinMaxProcessesListed)
	bytesWritten := api.listPIDs(
		darwinProcAllPIDs,
		0,
		unsafe.Pointer(&pids[0]),
		int32(len(pids)*int(unsafe.Sizeof(pids[0]))),
	)
	runtime.KeepAlive(pids)
	if bytesWritten == 0 {
		return nil, false, errors.New("macOS no devolvió la lista de procesos del sistema")
	}
	if bytesWritten < 0 || bytesWritten > int32(len(pids)*int(unsafe.Sizeof(pids[0]))) {
		return nil, false, errors.New("la enumeración nativa de procesos devolvió un tamaño inválido")
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if bytesWritten%int32(unsafe.Sizeof(pids[0])) != 0 {
		return nil, false, errors.New("la enumeración nativa de procesos devolvió datos incompletos")
	}

	count := int(bytesWritten / int32(unsafe.Sizeof(pids[0])))
	truncated := count == len(pids)
	seen := make(map[int32]struct{}, count)
	result := make([]Process, 0, count)
	for _, pid := range pids[:count] {
		if pid <= 0 {
			continue
		}
		if _, exists := seen[pid]; exists {
			continue
		}
		seen[pid] = struct{}{}
		result = append(result, &darwinProcess{pid: pid, api: api})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].PID() < result[j].PID() })
	return result, truncated, nil
}

type darwinProcess struct {
	pid int32
	api *darwinProcAPI

	bsdOnce sync.Once
	bsdInfo darwinProcBSDInfo
	bsdErr  error

	taskOnce sync.Once
	taskInfo darwinProcTaskInfo
	taskErr  error
}

func (p *darwinProcess) PID() int32 { return p.pid }

func (p *darwinProcess) StartTime(ctx context.Context) (time.Time, error) {
	info, err := p.bsd(ctx)
	if err != nil {
		return time.Time{}, err
	}
	if info.StartSec == 0 || info.StartUsec >= 1_000_000 {
		return time.Time{}, errProcessDetailUnavailable
	}
	return time.Unix(int64(info.StartSec), int64(info.StartUsec)*int64(time.Microsecond)).UTC(), nil
}

func (p *darwinProcess) bsd(ctx context.Context) (darwinProcBSDInfo, error) {
	if err := ctx.Err(); err != nil {
		return darwinProcBSDInfo{}, err
	}
	p.bsdOnce.Do(func() {
		size := int32(unsafe.Sizeof(p.bsdInfo))
		if size != darwinBSDInfoSize {
			p.bsdErr = errors.New("el contrato de memoria proc_bsdinfo no coincide con macOS")
			return
		}
		written := p.api.pidInfo(p.pid, darwinProcPIDTBSDInfo, 0, unsafe.Pointer(&p.bsdInfo), size)
		if written != size || p.bsdInfo.PID != uint32(p.pid) {
			p.bsdErr = errors.New("macOS no permitió obtener la ficha BSD del proceso")
		}
	})
	if err := ctx.Err(); err != nil {
		return darwinProcBSDInfo{}, err
	}
	return p.bsdInfo, p.bsdErr
}

func (p *darwinProcess) task(ctx context.Context) (darwinProcTaskInfo, error) {
	if err := ctx.Err(); err != nil {
		return darwinProcTaskInfo{}, err
	}
	p.taskOnce.Do(func() {
		size := int32(unsafe.Sizeof(p.taskInfo))
		if size != darwinTaskInfoSize {
			p.taskErr = errors.New("el contrato de memoria proc_taskinfo no coincide con macOS")
			return
		}
		written := p.api.pidInfo(p.pid, darwinProcPIDTaskInfo, 0, unsafe.Pointer(&p.taskInfo), size)
		if written != size {
			p.taskErr = errors.New("macOS no permitió obtener las métricas del proceso")
		}
	})
	if err := ctx.Err(); err != nil {
		return darwinProcTaskInfo{}, err
	}
	return p.taskInfo, p.taskErr
}

func (p *darwinProcess) Name(ctx context.Context) (string, error) {
	info, err := p.bsd(ctx)
	if err != nil {
		return "", err
	}
	name := darwinCString(info.Name[:])
	if name == "" {
		name = darwinCString(info.Command[:])
	}
	if name == "" {
		return "", errProcessDetailUnavailable
	}
	return name, nil
}

func (p *darwinProcess) Status(ctx context.Context) ([]string, error) {
	info, err := p.bsd(ctx)
	if err != nil {
		return nil, err
	}
	return []string{darwinStatusCode(info.Status)}, nil
}

func darwinStatusCode(status uint32) string {
	switch status {
	case 1: // SIDL
		return "idle"
	case 2: // SRUN
		return "running"
	case 3: // SSLEEP
		return "sleep"
	case 4: // SSTOP
		return "stop"
	case 5: // SZOMB
		return "zombie"
	default:
		return "unknown"
	}
}

func (p *darwinProcess) Memory(ctx context.Context) (uint64, uint64, error) {
	info, err := p.task(ctx)
	if err != nil {
		return 0, 0, err
	}
	return info.ResidentBytes, info.VirtualBytes, nil
}

func (p *darwinProcess) Threads(ctx context.Context) (int32, error) {
	info, err := p.task(ctx)
	if err != nil {
		return 0, err
	}
	if info.ThreadCount < 0 {
		return 0, errProcessDetailUnavailable
	}
	return info.ThreadCount, nil
}

func darwinTicksToSeconds(ticks, ticksPerSecond uint64) (float64, error) {
	if ticksPerSecond == 0 {
		return 0, errProcessDetailUnavailable
	}
	seconds := float64(ticks) / float64(ticksPerSecond)
	if math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds < 0 {
		return 0, errProcessDetailUnavailable
	}
	return seconds, nil
}

func (p *darwinProcess) CPUTimes(ctx context.Context) (float64, float64, error) {
	info, err := p.task(ctx)
	if err != nil {
		return 0, 0, err
	}
	userSeconds, err := darwinTicksToSeconds(info.TotalUserTicks, p.api.ticksPerSecond)
	if err != nil {
		return 0, 0, err
	}
	systemSeconds, err := darwinTicksToSeconds(info.TotalSystemTicks, p.api.ticksPerSecond)
	if err != nil {
		return 0, 0, err
	}
	return userSeconds, systemSeconds, nil
}

// IOCounters uses gopsutil's Darwin adapter for proc_pid_rusage(RUSAGE_INFO_V2).
// Darwin exposes disk-byte counters here, not the general process-I/O byte
// counters available on Windows and Linux.
func (p *darwinProcess) IOCounters(ctx context.Context) (IOCounters, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return IOCounters{}, err
	}
	probe, err := gopsutilprocess.NewProcessWithContext(ctx, p.pid)
	if err != nil {
		return IOCounters{}, err
	}
	createdAt, err := probe.CreateTimeWithContext(ctx)
	if err != nil || createdAt <= 0 {
		return IOCounters{}, errProcessDetailUnavailable
	}
	startedAt, err := p.StartTime(ctx)
	if err != nil || !time.UnixMilli(createdAt).Equal(startedAt.Truncate(time.Millisecond)) {
		return IOCounters{}, errProcessDetailUnavailable
	}
	value, err := probe.IOCountersWithContext(ctx)
	if err != nil {
		return IOCounters{}, err
	}
	if err := ctx.Err(); err != nil {
		return IOCounters{}, err
	}
	return IOCounters{
		DiskReadBytes:   value.DiskReadBytes,
		DiskWriteBytes:  value.DiskWriteBytes,
		DiskIOAvailable: true,
	}, nil
}

func darwinCString(value []byte) string {
	if index := bytes.IndexByte(value, 0); index >= 0 {
		value = value[:index]
	}
	return strings.TrimSpace(string(value))
}

var _ Source = (*nativeSource)(nil)
var _ Process = (*darwinProcess)(nil)
