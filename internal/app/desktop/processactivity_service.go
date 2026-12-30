package desktop

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"runtime"
	"sync"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/processactivity"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/processinventory"
)

const processActivityJobHistoryLimit = 10

var (
	ErrProcessActivityRunnerRequired = errors.New("se requiere un ejecutor de actividad de procesos")
	ErrProcessActivityServiceClosed  = errors.New("el servicio de actividad de procesos está cerrado")
	ErrProcessActivityAlreadyRunning = errors.New("ya hay una medición de procesos en ejecución")
	ErrProcessActivityJobNotFound    = errors.New("no se encontró la medición de procesos")
	ErrProcessActivityJobNotRunning  = errors.New("la medición de procesos ya no está en curso")
	ErrProcessActivityInterval       = errors.New("el intervalo debe estar entre 1 y 30 segundos")
	ErrProcessActivityLimit          = errors.New("el límite debe estar entre 1 y 100 procesos")
)

type ProcessActivityRunner interface {
	Collect(context.Context, time.Duration, int) processactivity.Report
}

type ProcessActivityRunnerFunc func(context.Context, time.Duration, int) processactivity.Report

func (runner ProcessActivityRunnerFunc) Collect(ctx context.Context, interval time.Duration, limit int) processactivity.Report {
	return runner(ctx, interval, limit)
}

type nativeProcessActivityRunner struct{}

func NewNativeProcessActivityRunner() ProcessActivityRunner {
	return nativeProcessActivityRunner{}
}

func (nativeProcessActivityRunner) Collect(ctx context.Context, interval time.Duration, limit int) processactivity.Report {
	return processactivity.Collect(ctx, processinventory.NewNativeSource(), interval, runtime.NumCPU(), limit)
}

type ProcessActivityJobStatus string

const (
	ProcessActivityJobRunning   ProcessActivityJobStatus = "running"
	ProcessActivityJobCompleted ProcessActivityJobStatus = "completed"
	ProcessActivityJobCancelled ProcessActivityJobStatus = "cancelled"
)

type ProcessActivityJob struct {
	ID              string                   `json:"id"`
	Status          ProcessActivityJobStatus `json:"status"`
	IntervalSeconds int                      `json:"interval_seconds"`
	Limit           int                      `json:"limit"`
	StartedAt       time.Time                `json:"started_at"`
	FinishedAt      *time.Time               `json:"finished_at,omitempty"`
	Report          *processactivity.Report  `json:"report,omitempty"`
}

type ProcessActivityService struct {
	mu           sync.Mutex
	runner       ProcessActivityRunner
	ctx          context.Context
	cancel       context.CancelFunc
	activeID     string
	activeCancel context.CancelFunc
	jobs         map[string]ProcessActivityJob
	order        []string
	closed       bool
}

func NewProcessActivityService(runner ProcessActivityRunner) (*ProcessActivityService, error) {
	return NewProcessActivityServiceWithContext(context.Background(), runner)
}

func NewProcessActivityServiceWithContext(parent context.Context, runner ProcessActivityRunner) (*ProcessActivityService, error) {
	if runner == nil {
		return nil, ErrProcessActivityRunnerRequired
	}
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	return &ProcessActivityService{runner: runner, ctx: ctx, cancel: cancel, jobs: make(map[string]ProcessActivityJob)}, nil
}

func (service *ProcessActivityService) StartProcessActivity(intervalSeconds, limit int) (ProcessActivityJob, error) {
	if service == nil {
		return ProcessActivityJob{}, ErrProcessActivityServiceClosed
	}
	if intervalSeconds < int(processactivity.MinInterval.Seconds()) || intervalSeconds > int(processactivity.MaxInterval.Seconds()) {
		return ProcessActivityJob{}, ErrProcessActivityInterval
	}
	if limit < processinventory.MinLimit || limit > processinventory.MaxLimit {
		return ProcessActivityJob{}, ErrProcessActivityLimit
	}
	id, err := newProcessActivityJobID()
	if err != nil {
		return ProcessActivityJob{}, err
	}

	service.mu.Lock()
	if service.closed {
		service.mu.Unlock()
		return ProcessActivityJob{}, ErrProcessActivityServiceClosed
	}
	if service.activeID != "" {
		service.mu.Unlock()
		return ProcessActivityJob{}, ErrProcessActivityAlreadyRunning
	}
	interval := time.Duration(intervalSeconds) * time.Second
	ctx, cancel := context.WithTimeout(service.ctx, interval+20*time.Second)
	job := ProcessActivityJob{
		ID: id, Status: ProcessActivityJobRunning, IntervalSeconds: intervalSeconds,
		Limit: limit, StartedAt: time.Now().UTC(),
	}
	service.jobs[id] = job
	service.order = append(service.order, id)
	service.activeID = id
	service.activeCancel = cancel
	service.pruneHistoryLocked()
	service.mu.Unlock()

	go service.collect(ctx, id, cancel, interval, limit)
	return job, nil
}

func (service *ProcessActivityService) GetProcessActivityJob(id string) (ProcessActivityJob, error) {
	if service == nil {
		return ProcessActivityJob{}, ErrProcessActivityServiceClosed
	}
	service.mu.Lock()
	defer service.mu.Unlock()
	job, ok := service.jobs[id]
	if !ok {
		return ProcessActivityJob{}, ErrProcessActivityJobNotFound
	}
	return cloneProcessActivityJob(job), nil
}

func (service *ProcessActivityService) CancelProcessActivity(id string) error {
	if service == nil {
		return ErrProcessActivityServiceClosed
	}
	service.mu.Lock()
	defer service.mu.Unlock()
	if service.closed {
		return ErrProcessActivityServiceClosed
	}
	job, ok := service.jobs[id]
	if !ok {
		return ErrProcessActivityJobNotFound
	}
	if job.Status != ProcessActivityJobRunning || service.activeID != id || service.activeCancel == nil {
		return ErrProcessActivityJobNotRunning
	}
	service.activeCancel()
	return nil
}

func (service *ProcessActivityService) Close() error {
	if service == nil {
		return nil
	}
	service.mu.Lock()
	defer service.mu.Unlock()
	if service.closed {
		return nil
	}
	service.closed = true
	service.cancel()
	if service.activeCancel != nil {
		service.activeCancel()
	}
	return nil
}

func (service *ProcessActivityService) collect(ctx context.Context, id string, cancel context.CancelFunc, interval time.Duration, limit int) {
	report := service.runner.Collect(ctx, interval, limit)
	wasCancelled := ctx.Err() != nil
	cancel()
	finished := time.Now().UTC()

	service.mu.Lock()
	defer service.mu.Unlock()
	job, ok := service.jobs[id]
	if !ok {
		return
	}
	job.Report = &report
	job.FinishedAt = &finished
	if wasCancelled {
		job.Status = ProcessActivityJobCancelled
	} else {
		job.Status = ProcessActivityJobCompleted
	}
	service.jobs[id] = job
	if service.activeID == id {
		service.activeID = ""
		service.activeCancel = nil
	}
	service.pruneHistoryLocked()
}

func (service *ProcessActivityService) pruneHistoryLocked() {
	for len(service.order) > processActivityJobHistoryLimit {
		removeAt := -1
		for index, id := range service.order {
			job := service.jobs[id]
			if id != service.activeID && job.FinishedAt != nil {
				removeAt = index
				break
			}
		}
		if removeAt < 0 {
			return
		}
		id := service.order[removeAt]
		delete(service.jobs, id)
		service.order = append(service.order[:removeAt], service.order[removeAt+1:]...)
	}
}

func cloneProcessActivityJob(job ProcessActivityJob) ProcessActivityJob {
	if job.FinishedAt != nil {
		finished := *job.FinishedAt
		job.FinishedAt = &finished
	}
	if job.Report != nil {
		report := *job.Report
		report.Processes = append([]processactivity.ProcessActivity(nil), job.Report.Processes...)
		for index := range report.Processes {
			item := &report.Processes[index]
			item.CPUPercentTotalCapacity = cloneFloat64(item.CPUPercentTotalCapacity)
			item.CPUUserDeltaSeconds = cloneFloat64(item.CPUUserDeltaSeconds)
			item.CPUSystemDeltaSeconds = cloneFloat64(item.CPUSystemDeltaSeconds)
			item.RSSBytes = cloneUint64(item.RSSBytes)
			item.RSSDeltaBytes = cloneInt64(item.RSSDeltaBytes)
			item.ProcessIOReadBytesDelta = cloneUint64(item.ProcessIOReadBytesDelta)
			item.ProcessIOWriteBytesDelta = cloneUint64(item.ProcessIOWriteBytesDelta)
			item.ProcessIOReadBytesPerSecond = cloneFloat64(item.ProcessIOReadBytesPerSecond)
			item.ProcessIOWriteBytesPerSecond = cloneFloat64(item.ProcessIOWriteBytesPerSecond)
			item.DiskIOReadBytesDelta = cloneUint64(item.DiskIOReadBytesDelta)
			item.DiskIOWriteBytesDelta = cloneUint64(item.DiskIOWriteBytesDelta)
			item.DiskIOReadBytesPerSecond = cloneFloat64(item.DiskIOReadBytesPerSecond)
			item.DiskIOWriteBytesPerSecond = cloneFloat64(item.DiskIOWriteBytesPerSecond)
		}
		report.Warnings = append([]processactivity.Warning(nil), job.Report.Warnings...)
		job.Report = &report
	}
	return job
}

func cloneFloat64(value *float64) *float64 {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}
func cloneUint64(value *uint64) *uint64 {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}
func cloneInt64(value *int64) *int64 {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}
func newProcessActivityJobID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}
