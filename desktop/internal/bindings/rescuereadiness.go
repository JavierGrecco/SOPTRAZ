package bindings

import (
	"context"
	"sync"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/rescuereadiness"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// RescueReadinessBinding exposes the shared, pure Field Rescue guidance engine.
// It does not inspect the target device or perform recovery operations.
type RescueReadinessBinding struct {
	mu  sync.RWMutex
	ctx context.Context
}

func NewRescueReadinessBinding() *RescueReadinessBinding {
	return &RescueReadinessBinding{}
}

func (*RescueReadinessBinding) ServiceName() string {
	return "SOPTRAZ Field Rescue Readiness"
}

func (binding *RescueReadinessBinding) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	if binding == nil {
		return ErrBindingNotStarted
	}
	binding.mu.Lock()
	defer binding.mu.Unlock()
	if binding.ctx != nil {
		return ErrBindingStarted
	}
	if ctx == nil {
		ctx = context.Background()
	}
	binding.ctx = ctx
	return nil
}

func (binding *RescueReadinessBinding) ServiceShutdown() error {
	if binding == nil {
		return nil
	}
	binding.mu.Lock()
	binding.ctx = nil
	binding.mu.Unlock()
	return nil
}

// GetRescueReadinessReport validates the technician-declared scenario and
// returns the same read-only guidance used by the CLI.
func (binding *RescueReadinessBinding) GetRescueReadinessReport(request rescuereadiness.Request) (rescuereadiness.Report, error) {
	if binding == nil {
		return rescuereadiness.Report{}, ErrBindingNotStarted
	}
	binding.mu.RLock()
	ctx := binding.ctx
	binding.mu.RUnlock()
	if ctx == nil {
		return rescuereadiness.Report{}, ErrBindingNotStarted
	}
	if err := ctx.Err(); err != nil {
		return rescuereadiness.Report{}, err
	}
	if err := request.Validate(); err != nil {
		return rescuereadiness.Report{}, err
	}
	return rescuereadiness.Build(request), nil
}
