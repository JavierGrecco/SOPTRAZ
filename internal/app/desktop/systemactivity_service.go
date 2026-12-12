package desktop

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sync"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/systemactivity"
)

const systemActivityJobHistoryLimit = 10

var (
	ErrSystemActivityRunnerRequired = errors.New("se requiere una fuente de actividad del equipo")
	ErrSystemActivityServiceClosed  = errors.New("el servicio de actividad del equipo está cerrado")
	ErrSystemActivityAlreadyRunning = errors.New("ya hay una medición de actividad del equipo en ejecución")
	ErrSystemActivityJobNotFound    = errors.New("no se encontró la medición de actividad del equipo")
	ErrSystemActivityJobNotRunning  = errors.New("la medición de actividad del equipo ya no está en curso")
	ErrSystemActivityInterval       = errors.New("el intervalo debe estar entre 1 y 30 segundos")
)

type SystemActivityRunner interface {
	Collect(context.Context, time.Duration) systemactivity.Report
}

type SystemActivityRunnerFunc func(context.Context, time.Duration) systemactivity.Report

func (runner SystemActivityRunnerFunc) Collect(ctx context.Context, interval time.Duration) systemactivity.Report {
	return runner(ctx, interval)
}

type nativeSystemActivityRunner struct{}

func NewNativeSystemActivityRunner() SystemActivityRunner {
	return nativeSystemActivityRunner{}
}

func (nativeSystemActivityRunner) Collect(ctx context.Context, interval time.Duration) systemactivity.Report {
	return systemactivity.Collect(ctx, systemactivity.NewNativeSource(), interval)
}

type SystemActivityJobStatus string

const (
	SystemActivityJobRunning   SystemActivityJobStatus = "running"
	SystemActivityJobCompleted SystemActivityJobStatus = "completed"
	SystemActivityJobCancelled SystemActivityJobStatus = "cancelled"
)

type SystemActivityJob struct {
	ID              string                    `json:"id"`
	Status          SystemActivityJobStatus   `json:"status"`
	IntervalSeconds int                       `json:"interval_seconds"`
	StartedAt       time.Time                 `json:"started_at"`
	FinishedAt      *time.Time                `json:"finished_at,omitempty"`
	Report          *systemactivity.Report    `json:"report,omitempty"`
}

type SystemActivityService struct {
	mu           sync.Mutex
	runner       SystemActivityRunner
	ctx          context.Context
	cancel       context.CancelFunc
	activeID     string
	activeCancel context.CancelFunc
	jobs         map[string]SystemActivityJob
	order        []string
	closed       bool
}

func NewSystemActivityService(runner SystemActivityRunner) (*SystemActivityService, error) {
	return NewSystemActivityServiceWithContext(context.Background(), runner)
}

func NewSystemActivityServiceWithContext(parent context.Context, runner SystemActivityRunner) (*SystemActivityService, error) {
	if runner == nil {
		return nil, ErrSystemActivityRunnerRequired
	}
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	return &SystemActivityService{
		runner: runner, ctx: ctx, cancel: cancel,
		jobs: make(map[string]SystemActivityJob),
	}, nil
}

func (service *SystemActivityService) StartSystemActivity(intervalSeconds int) (SystemActivityJob, error) {
	if service == nil {
		return SystemActivityJob{}, ErrSystemActivityServiceClosed
	}
	if intervalSeconds < int(systemactivity.MinInterval.Seconds()) || intervalSeconds > int(systemactivity.MaxInterval.Seconds()) {
		return SystemActivityJob{}, ErrSystemActivityInterval
	}
	id, err := newSystemActivityJobID()
	if err != nil {
		return SystemActivityJob{}, err
	}

	service.mu.Lock()
	if service.closed {
		service.mu.Unlock()
		return SystemActivityJob{}, ErrSystemActivityServiceClosed
	}
	if service.activeID != "" {
		service.mu.Unlock()
		return SystemActivityJob{}, ErrSystemActivityAlreadyRunning
	}

	interval := time.Duration(intervalSeconds) * time.Second
	ctx, cancel := context.WithTimeout(service.ctx, interval+30*time.Second)
	job := SystemActivityJob{
		ID: id, Status: SystemActivityJobRunning,
		IntervalSeconds: intervalSeconds, StartedAt: time.Now().UTC(),
	}
	service.jobs[id] = job
	service.order = append(service.order, id)
	service.activeID = id
	service.activeCancel = cancel
	service.pruneSystemActivityHistoryLocked()
	service.mu.Unlock()

	go service.collectSystemActivity(ctx, id, cancel, interval)
	return job, nil
}

func (service *SystemActivityService) GetSystemActivityJob(id string) (SystemActivityJob, error) {
	if service == nil {
		return SystemActivityJob{}, ErrSystemActivityServiceClosed
	}
	service.mu.Lock()
	defer service.mu.Unlock()
	job, ok := service.jobs[id]
	if !ok {
		return SystemActivityJob{}, ErrSystemActivityJobNotFound
	}
	return cloneSystemActivityJob(job), nil
}

func (service *SystemActivityService) CancelSystemActivity(id string) error {
	if service == nil {
		return ErrSystemActivityServiceClosed
	}
	service.mu.Lock()
	defer service.mu.Unlock()
	if service.closed {
		return ErrSystemActivityServiceClosed
	}
	job, ok := service.jobs[id]
	if !ok {
		return ErrSystemActivityJobNotFound
	}
	if job.Status != SystemActivityJobRunning || service.activeID != id || service.activeCancel == nil {
		return ErrSystemActivityJobNotRunning
	}
	service.activeCancel()
	return nil
}

func (service *SystemActivityService) Close() error {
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

func (service *SystemActivityService) collectSystemActivity(ctx context.Context, id string, cancel context.CancelFunc, interval time.Duration) {
	report := service.runner.Collect(ctx, interval)
	wasCancelled := ctx.Err() != nil
	cancel()
	finished := time.Now().UTC()

	service.mu.Lock()
	defer service.mu.Unlock()
	job, ok := service.jobs[id]
	if !ok {
		return
	}
	reportCopy := cloneSystemActivityReport(report)
	job.Report = &reportCopy
	job.FinishedAt = &finished
	if wasCancelled {
		job.Status = SystemActivityJobCancelled
	} else {
		job.Status = SystemActivityJobCompleted
	}
	service.jobs[id] = job
	if service.activeID == id {
		service.activeID = ""
		service.activeCancel = nil
	}
	service.pruneSystemActivityHistoryLocked()
}

func (service *SystemActivityService) pruneSystemActivityHistoryLocked() {
	for len(service.order) > systemActivityJobHistoryLimit {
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

func cloneSystemActivityJob(job SystemActivityJob) SystemActivityJob {
	if job.FinishedAt != nil {
		finished := *job.FinishedAt
		job.FinishedAt = &finished
	}
	if job.Report != nil {
		report := cloneSystemActivityReport(*job.Report)
		job.Report = &report
	}
	return job
}

func cloneSystemActivityReport(report systemactivity.Report) systemactivity.Report {
	report.CPU.UtilizationPercent = cloneFloat64(report.CPU.UtilizationPercent)
	report.CPU.UserPercent = cloneFloat64(report.CPU.UserPercent)
	report.CPU.SystemPercent = cloneFloat64(report.CPU.SystemPercent)
	report.CPU.IOWaitPercent = cloneFloat64(report.CPU.IOWaitPercent)

	report.Memory.UsedPercent = cloneFloat64(report.Memory.UsedPercent)
	report.Memory.AvailableDeltaBytes = cloneInt64(report.Memory.AvailableDeltaBytes)
	report.Memory.UsedDeltaBytes = cloneInt64(report.Memory.UsedDeltaBytes)
	report.Memory.UsedPercentDelta = cloneFloat64(report.Memory.UsedPercentDelta)

	report.Swap.UsedPercent = cloneFloat64(report.Swap.UsedPercent)
	report.Swap.UsedDeltaBytes = cloneInt64(report.Swap.UsedDeltaBytes)
	report.Swap.UsedPercentDelta = cloneFloat64(report.Swap.UsedPercentDelta)

	report.Disks = append([]systemactivity.DiskActivity(nil), report.Disks...)
	for index := range report.Disks {
		item := &report.Disks[index]
		item.ReadBytesPerSecond = cloneFloat64(item.ReadBytesPerSecond)
		item.WriteBytesPerSecond = cloneFloat64(item.WriteBytesPerSecond)
		item.ReadOperationsPerSecond = cloneFloat64(item.ReadOperationsPerSecond)
		item.WriteOperationsPerSecond = cloneFloat64(item.WriteOperationsPerSecond)
		item.ReadTimeMSPerOperation = cloneFloat64(item.ReadTimeMSPerOperation)
		item.WriteTimeMSPerOperation = cloneFloat64(item.WriteTimeMSPerOperation)
	}

	report.NetworkInterfaces = append([]systemactivity.NetworkActivity(nil), report.NetworkInterfaces...)
	for index := range report.NetworkInterfaces {
		item := &report.NetworkInterfaces[index]
		item.ReceiveBytesPerSecond = cloneFloat64(item.ReceiveBytesPerSecond)
		item.SendBytesPerSecond = cloneFloat64(item.SendBytesPerSecond)
		item.ReceivePacketsPerSecond = cloneFloat64(item.ReceivePacketsPerSecond)
		item.SendPacketsPerSecond = cloneFloat64(item.SendPacketsPerSecond)
		item.ReceiveErrorsDelta = cloneUint64(item.ReceiveErrorsDelta)
		item.SendErrorsDelta = cloneUint64(item.SendErrorsDelta)
		item.ReceiveDropsDelta = cloneUint64(item.ReceiveDropsDelta)
		item.SendDropsDelta = cloneUint64(item.SendDropsDelta)
	}
	report.Warnings = append([]systemactivity.Warning(nil), report.Warnings...)
	return report
}

func newSystemActivityJobID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}
