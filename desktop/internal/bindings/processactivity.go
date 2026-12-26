package bindings

import (
	"context"
	"sync"

	coredesktop "github.com/JavierGrecco/SOPTRAZ/internal/app/desktop"
	"github.com/wailsapp/wails/v3/pkg/application"
)

type ProcessActivityBinding struct {
	mu      sync.RWMutex
	runner  coredesktop.ProcessActivityRunner
	service *coredesktop.ProcessActivityService
}

func NewProcessActivityBinding() *ProcessActivityBinding {
	return NewProcessActivityBindingWithRunner(coredesktop.NewNativeProcessActivityRunner())
}
func NewProcessActivityBindingWithRunner(runner coredesktop.ProcessActivityRunner) *ProcessActivityBinding {
	return &ProcessActivityBinding{runner: runner}
}
func (*ProcessActivityBinding) ServiceName() string {
	return "SOPTRAZ Field Process Activity"
}
func (binding *ProcessActivityBinding) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	if binding == nil {
		return ErrBindingNotStarted
	}
	binding.mu.Lock()
	defer binding.mu.Unlock()
	if binding.service != nil {
		return ErrBindingStarted
	}
	service, err := coredesktop.NewProcessActivityServiceWithContext(ctx, binding.runner)
	if err != nil {
		return err
	}
	binding.service = service
	return nil
}
func (binding *ProcessActivityBinding) ServiceShutdown() error {
	if binding == nil {
		return nil
	}
	binding.mu.Lock()
	service := binding.service
	binding.service = nil
	binding.mu.Unlock()
	return service.Close()
}
func (binding *ProcessActivityBinding) StartProcessActivity(intervalSeconds, limit int) (coredesktop.ProcessActivityJob, error) {
	service, err := binding.currentService()
	if err != nil {
		return coredesktop.ProcessActivityJob{}, err
	}
	return service.StartProcessActivity(intervalSeconds, limit)
}
func (binding *ProcessActivityBinding) GetProcessActivityJob(id string) (coredesktop.ProcessActivityJob, error) {
	service, err := binding.currentService()
	if err != nil {
		return coredesktop.ProcessActivityJob{}, err
	}
	return service.GetProcessActivityJob(id)
}
func (binding *ProcessActivityBinding) CancelProcessActivity(id string) error {
	service, err := binding.currentService()
	if err != nil {
		return err
	}
	return service.CancelProcessActivity(id)
}
func (binding *ProcessActivityBinding) currentService() (*coredesktop.ProcessActivityService, error) {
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
