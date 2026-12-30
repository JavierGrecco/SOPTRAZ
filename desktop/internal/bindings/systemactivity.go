package bindings

import (
	"context"
	"sync"

	coredesktop "github.com/JavierGrecco/SOPTRAZ/internal/app/desktop"
	"github.com/wailsapp/wails/v3/pkg/application"
)

type SystemActivityBinding struct {
	mu      sync.RWMutex
	runner  coredesktop.SystemActivityRunner
	service *coredesktop.SystemActivityService
}

func NewSystemActivityBinding() *SystemActivityBinding {
	return NewSystemActivityBindingWithRunner(coredesktop.NewNativeSystemActivityRunner())
}

func NewSystemActivityBindingWithRunner(runner coredesktop.SystemActivityRunner) *SystemActivityBinding {
	return &SystemActivityBinding{runner: runner}
}

func (*SystemActivityBinding) ServiceName() string {
	return "SOPTRAZ Field System Activity"
}

func (binding *SystemActivityBinding) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	if binding == nil {
		return ErrBindingNotStarted
	}
	binding.mu.Lock()
	defer binding.mu.Unlock()
	if binding.service != nil {
		return ErrBindingStarted
	}
	service, err := coredesktop.NewSystemActivityServiceWithContext(ctx, binding.runner)
	if err != nil {
		return err
	}
	binding.service = service
	return nil
}

func (binding *SystemActivityBinding) ServiceShutdown() error {
	if binding == nil {
		return nil
	}
	binding.mu.Lock()
	service := binding.service
	binding.service = nil
	binding.mu.Unlock()
	return service.Close()
}

func (binding *SystemActivityBinding) StartSystemActivity(intervalSeconds int) (coredesktop.SystemActivityJob, error) {
	service, err := binding.currentService()
	if err != nil {
		return coredesktop.SystemActivityJob{}, err
	}
	return service.StartSystemActivity(intervalSeconds)
}

func (binding *SystemActivityBinding) GetSystemActivityJob(id string) (coredesktop.SystemActivityJob, error) {
	service, err := binding.currentService()
	if err != nil {
		return coredesktop.SystemActivityJob{}, err
	}
	return service.GetSystemActivityJob(id)
}

func (binding *SystemActivityBinding) CancelSystemActivity(id string) error {
	service, err := binding.currentService()
	if err != nil {
		return err
	}
	return service.CancelSystemActivity(id)
}

func (binding *SystemActivityBinding) currentService() (*coredesktop.SystemActivityService, error) {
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
