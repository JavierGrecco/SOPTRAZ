package bindings

import (
	"context"
	"sync"

	coredesktop "github.com/JavierGrecco/SOPTRAZ/internal/app/desktop"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/cleanup"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// CleanupBinding exposes only a bounded, read-only cleanup inventory.
type CleanupBinding struct {
	mu     sync.RWMutex
	ctx    context.Context
	runner coredesktop.CleanupRunner
}

func NewCleanupBinding() *CleanupBinding {
	return NewCleanupBindingWithRunner(coredesktop.NewNativeCleanupRunner())
}

func NewCleanupBindingWithRunner(runner coredesktop.CleanupRunner) *CleanupBinding {
	return &CleanupBinding{runner: runner}
}

func (*CleanupBinding) ServiceName() string {
	return "SOPTRAZ Field Cleanup Inventory"
}

func (binding *CleanupBinding) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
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

func (binding *CleanupBinding) ServiceShutdown() error {
	if binding == nil {
		return nil
	}
	binding.mu.Lock()
	binding.ctx = nil
	binding.mu.Unlock()
	return nil
}

// GetCleanupReport performs a bounded local inventory. It has no delete or
// mutation operation and returns only paths relative to the allowlisted root.
func (binding *CleanupBinding) GetCleanupReport() (cleanup.Report, error) {
	if binding == nil {
		return cleanup.Report{}, ErrBindingNotStarted
	}
	binding.mu.RLock()
	ctx, runner := binding.ctx, binding.runner
	binding.mu.RUnlock()
	if ctx == nil {
		return cleanup.Report{}, ErrBindingNotStarted
	}
	if runner == nil {
		return cleanup.Report{}, coredesktop.ErrCleanupRunnerRequired
	}
	return runner.Collect(ctx), nil
}
