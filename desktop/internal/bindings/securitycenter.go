// Package bindings contains the deliberately small Wails-facing API.
// The framework adapter depends on SOPTRAZ's application services, not on CLI.
package bindings

import (
	"context"
	"sync"

	coredesktop "github.com/JavierGrecco/SOPTRAZ/internal/app/desktop"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// SecurityCenterBinding exposes current audit posture and retained historical
// evidence as separate read-only report sections. It has no export or mutation API.
type SecurityCenterBinding struct {
	mu      sync.RWMutex
	runner  coredesktop.SecurityCenterRunner
	service *coredesktop.SecurityCenterService
}

func NewSecurityCenterBinding() *SecurityCenterBinding {
	return NewSecurityCenterBindingWithRunner(coredesktop.NewNativeSecurityCenterRunner())
}

func NewSecurityCenterBindingWithRunner(runner coredesktop.SecurityCenterRunner) *SecurityCenterBinding {
	return &SecurityCenterBinding{runner: runner}
}

func (*SecurityCenterBinding) ServiceName() string {
	return "SOPTRAZ Field Security Center"
}

func (binding *SecurityCenterBinding) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	if binding == nil {
		return ErrBindingNotStarted
	}
	binding.mu.Lock()
	defer binding.mu.Unlock()

	if binding.service != nil {
		return ErrBindingStarted
	}
	service, err := coredesktop.NewSecurityCenterServiceWithContext(ctx, binding.runner)
	if err != nil {
		return err
	}
	binding.service = service
	return nil
}

func (binding *SecurityCenterBinding) ServiceShutdown() error {
	if binding == nil {
		return nil
	}
	binding.mu.Lock()
	service := binding.service
	binding.service = nil
	binding.mu.Unlock()
	return service.Close()
}

// StartSecurityCenter starts a bounded local report. Event 4688 collection
// requires both IncludeProcesses and ProcessCollectionAcknowledged to be true.
func (binding *SecurityCenterBinding) StartSecurityCenter(request coredesktop.SecurityCenterRequest) (coredesktop.SecurityCenterJob, error) {
	service, err := binding.currentService()
	if err != nil {
		return coredesktop.SecurityCenterJob{}, err
	}
	return service.StartSecurityCenter(request)
}

func (binding *SecurityCenterBinding) GetSecurityCenterJob(id string) (coredesktop.SecurityCenterJob, error) {
	service, err := binding.currentService()
	if err != nil {
		return coredesktop.SecurityCenterJob{}, err
	}
	return service.GetSecurityCenterJob(id)
}

func (binding *SecurityCenterBinding) CancelSecurityCenter(id string) error {
	service, err := binding.currentService()
	if err != nil {
		return err
	}
	return service.CancelSecurityCenter(id)
}

func (binding *SecurityCenterBinding) currentService() (*coredesktop.SecurityCenterService, error) {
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
