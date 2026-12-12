// Package desktop contains framework-independent services for the future
// SOPTRAZ Field desktop application.
package desktop

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/contracts"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/pccheck"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/smartreport"
)

const pcCheckJobHistoryLimit = 10

var (
	ErrPCCheckRunnerRequired         = errors.New("se requiere un ejecutor de diagnóstico PC")
	ErrPCCheckServiceClosed          = errors.New("el servicio de diagnóstico de escritorio está cerrado")
	ErrPCCheckAlreadyRunning         = errors.New("ya hay un diagnóstico PC en ejecución")
	ErrPCCheckJobNotFound            = errors.New("no se encontró la ejecución de diagnóstico PC")
	ErrPCCheckJobNotRunning          = errors.New("la ejecución de diagnóstico PC ya no está en curso")
	ErrPCCheckStorageCaptureTooLarge = errors.New("la captura SMART supera el tamaño máximo permitido")
)

// PCCheckRunner is implemented by the shared pccheck use case. The interface
// keeps this application service independent from Wails and easy to test.
type PCCheckRunner interface {
	Collect(context.Context) pccheck.Report
}

// PCCheckJobStatus describes the lifecycle of one asynchronous desktop request.
type PCCheckJobStatus string

const (
	PCCheckJobRunning   PCCheckJobStatus = "running"
	PCCheckJobCompleted PCCheckJobStatus = "completed"
	PCCheckJobCancelled PCCheckJobStatus = "cancelled"
)

// PCCheckJob is a bounded, in-memory snapshot that a desktop frontend can poll.
// A cancelled job may contain a partial report; its status makes the
// interruption explicit instead of presenting it as a complete capture.
type PCCheckJob struct {
	ID         string           `json:"id"`
	Status     PCCheckJobStatus `json:"status"`
	StartedAt  time.Time        `json:"started_at"`
	FinishedAt *time.Time       `json:"finished_at,omitempty"`
	Report     *pccheck.Report  `json:"report,omitempty"`
}

// PCCheckService provides start, inspect and cancel operations for the shared
// PC-check use case. It permits one active capture per service instance and
// retains only a small, in-memory history.
type PCCheckService struct {
	mu           sync.Mutex
	runner       PCCheckRunner
	ctx          context.Context
	cancel       context.CancelFunc
	activeID     string
	activeCancel context.CancelFunc
	jobs         map[string]PCCheckJob
	order        []string
	closed       bool
}

// NewPCCheckService creates a service around the shared PC-check use case
// with a lifetime independent from any UI framework.
func NewPCCheckService(runner PCCheckRunner) (*PCCheckService, error) {
	return NewPCCheckServiceWithContext(context.Background(), runner)
}

// NewPCCheckServiceWithContext ties the service lifetime to its host application.
// Cancelling parent stops active and future captures; nil uses Background.
func NewPCCheckServiceWithContext(parent context.Context, runner PCCheckRunner) (*PCCheckService, error) {
	if runner == nil {
		return nil, ErrPCCheckRunnerRequired
	}
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	return &PCCheckService{
		runner: runner,
		ctx:    ctx,
		cancel: cancel,
		jobs:   make(map[string]PCCheckJob),
	}, nil
}

// StartPCCheck starts a local, read-only capture and immediately returns its
// job ID. The frontend can poll GetPCCheckJob and cancel with CancelPCCheck.
func (service *PCCheckService) StartPCCheck() (PCCheckJob, error) {
	return service.startPCCheck(nil)
}

// StartPCCheckWithStorageCapture validates and normalizes a technician-selected
// smartctl JSON capture. Raw capture bytes are never stored in the job history.
func (service *PCCheckService) StartPCCheckWithStorageCapture(rawJSON string) (PCCheckJob, error) {
	if len(rawJSON) > contracts.MaxDocumentBytes {
		return PCCheckJob{}, fmt.Errorf("%w: máximo %d bytes", ErrPCCheckStorageCaptureTooLarge, contracts.MaxDocumentBytes)
	}
	storage, err := smartreport.Parse([]byte(rawJSON))
	if err != nil {
		return PCCheckJob{}, fmt.Errorf("no se pudo analizar la captura SMART: %w", err)
	}
	return service.startPCCheck(&storage)
}

func (service *PCCheckService) startPCCheck(storage *smartreport.Report) (PCCheckJob, error) {
	if service == nil {
		return PCCheckJob{}, ErrPCCheckServiceClosed
	}

	id, err := newPCCheckJobID()
	if err != nil {
		return PCCheckJob{}, err
	}

	service.mu.Lock()
	if service.closed {
		service.mu.Unlock()
		return PCCheckJob{}, ErrPCCheckServiceClosed
	}
	if service.activeID != "" {
		service.mu.Unlock()
		return PCCheckJob{}, ErrPCCheckAlreadyRunning
	}

	ctx, cancel := context.WithCancel(service.ctx)
	job := PCCheckJob{
		ID:        id,
		Status:    PCCheckJobRunning,
		StartedAt: time.Now().UTC(),
	}
	service.jobs[id] = job
	service.order = append(service.order, id)
	service.activeID = id
	service.activeCancel = cancel
	service.pruneHistoryLocked()
	service.mu.Unlock()

	go service.collect(ctx, id, cancel, storage)
	return job, nil
}

// GetPCCheckJob returns a snapshot of a known job without exposing service state.
func (service *PCCheckService) GetPCCheckJob(id string) (PCCheckJob, error) {
	if service == nil {
		return PCCheckJob{}, ErrPCCheckServiceClosed
	}
	service.mu.Lock()
	defer service.mu.Unlock()

	job, ok := service.jobs[id]
	if !ok {
		return PCCheckJob{}, ErrPCCheckJobNotFound
	}
	return clonePCCheckJob(job), nil
}

// CancelPCCheck requests cancellation of the currently running job.
// The job changes to "cancelled" after its collector returns.
func (service *PCCheckService) CancelPCCheck(id string) error {
	if service == nil {
		return ErrPCCheckServiceClosed
	}
	service.mu.Lock()
	defer service.mu.Unlock()

	if service.closed {
		return ErrPCCheckServiceClosed
	}
	job, ok := service.jobs[id]
	if !ok {
		return ErrPCCheckJobNotFound
	}
	if job.Status != PCCheckJobRunning || service.activeID != id || service.activeCancel == nil {
		return ErrPCCheckJobNotRunning
	}
	service.activeCancel()
	return nil
}

// Close cancels the service lifetime and any active capture. It does not wait
// for a platform collector that ignores context cancellation to return.
func (service *PCCheckService) Close() error {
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

func (service *PCCheckService) collect(ctx context.Context, id string, cancel context.CancelFunc, storage *smartreport.Report) {
	report := service.runner.Collect(ctx)
	if storage != nil {
		report = pccheck.WithStorageReport(report, *storage)
	}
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
		job.Status = PCCheckJobCancelled
	} else {
		job.Status = PCCheckJobCompleted
	}
	service.jobs[id] = job

	if service.activeID == id {
		service.activeID = ""
		service.activeCancel = nil
	}
	service.pruneHistoryLocked()
}

func (service *PCCheckService) pruneHistoryLocked() {
	for len(service.order) > pcCheckJobHistoryLimit {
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

func clonePCCheckJob(job PCCheckJob) PCCheckJob {
	if job.Report != nil {
		report := *job.Report
		job.Report = &report
	}
	if job.FinishedAt != nil {
		finished := *job.FinishedAt
		job.FinishedAt = &finished
	}
	return job
}

func newPCCheckJobID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}
