// Package bindings contains the deliberately small Wails-facing API.
// The framework adapter depends on SOPTRAZ's application service, not on CLI.
package bindings

import (
	"context"
	"errors"
	"sync"

	coredesktop "github.com/JavierGrecco/SOPTRAZ/internal/app/desktop"
	pccheckusecase "github.com/JavierGrecco/SOPTRAZ/internal/usecases/pccheck"
	"github.com/wailsapp/wails/v3/pkg/application"
)

var (
	ErrBindingNotStarted = errors.New("el servicio Wails de SOPTRAZ no está iniciado")
	ErrBindingStarted    = errors.New("el servicio Wails de SOPTRAZ ya fue iniciado")
)

// PCCheckBinding exposes only the actions that the Field desktop frontend needs.
// Lifecycle hooks and the underlying service are never exposed to JavaScript.
type PCCheckBinding struct {
	mu      sync.RWMutex
	runner  coredesktop.PCCheckRunner
	service *coredesktop.PCCheckService
}

// NewPCCheckBinding wires the shared read-only PC-check use case.
func NewPCCheckBinding() *PCCheckBinding {
	return NewPCCheckBindingWithRunner(pccheckusecase.New())
}

// NewPCCheckBindingWithRunner permits deterministic tests and controlled hosts.
func NewPCCheckBindingWithRunner(runner coredesktop.PCCheckRunner) *PCCheckBinding {
	return &PCCheckBinding{runner: runner}
}

// ServiceName supplies a stable diagnostic name to Wails.
func (*PCCheckBinding) ServiceName() string {
	return "SOPTRAZ Field PC Check"
}

// ServiceStartup receives Wails' application-lifetime context. Cancelling the
// application context also cancels the shared PC-check use case.
func (binding *PCCheckBinding) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	if binding == nil {
		return ErrBindingNotStarted
	}
	binding.mu.Lock()
	defer binding.mu.Unlock()

	if binding.service != nil {
		return ErrBindingStarted
	}
	service, err := coredesktop.NewPCCheckServiceWithContext(ctx, binding.runner)
	if err != nil {
		return err
	}
	binding.service = service
	return nil
}

// ServiceShutdown cancels the active capture and releases the service reference.
func (binding *PCCheckBinding) ServiceShutdown() error {
	if binding == nil {
		return nil
	}
	binding.mu.Lock()
	service := binding.service
	binding.service = nil
	binding.mu.Unlock()
	return service.Close()
}

// StartPCCheck begins the local capture and returns immediately with its job ID.
func (binding *PCCheckBinding) StartPCCheck() (coredesktop.PCCheckJob, error) {
	service, err := binding.currentService()
	if err != nil {
		return coredesktop.PCCheckJob{}, err
	}
	return service.StartPCCheck()
}

// StartPCCheckWithStorageCapture starts a diagnostic using a user-selected
// smartctl JSON capture. The service normalizes it and retains no raw bytes.
func (binding *PCCheckBinding) StartPCCheckWithStorageCapture(rawJSON string) (coredesktop.PCCheckJob, error) {
	service, err := binding.currentService()
	if err != nil {
		return coredesktop.PCCheckJob{}, err
	}
	return service.StartPCCheckWithStorageCapture(rawJSON)
}

// GetPCCheckJob returns the bounded in-memory snapshot for a running or finished job.
func (binding *PCCheckBinding) GetPCCheckJob(id string) (coredesktop.PCCheckJob, error) {
	service, err := binding.currentService()
	if err != nil {
		return coredesktop.PCCheckJob{}, err
	}
	return service.GetPCCheckJob(id)
}

// CancelPCCheck requests cancellation of the identified running capture.
func (binding *PCCheckBinding) CancelPCCheck(id string) error {
	service, err := binding.currentService()
	if err != nil {
		return err
	}
	return service.CancelPCCheck(id)
}

func (binding *PCCheckBinding) currentService() (*coredesktop.PCCheckService, error) {
	if binding == nil {
		return nil, ErrBindingNotStarted
	}
	binding.mu.RLock()
	defer binding.mu.RUnlock()
	if binding.service == nil {
		return nil, ErrBindingNotStarted
	}
	return binding.service, nil
}
