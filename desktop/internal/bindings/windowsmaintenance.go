package bindings

import (
	"context"
	"sync"

	coredesktop "github.com/JavierGrecco/SOPTRAZ/internal/app/desktop"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// WindowsMaintenanceBinding exposes a bounded, read-only Windows services
// and startup snapshot to the Field desktop frontend.
type WindowsMaintenanceBinding struct {
	mu     sync.RWMutex
	runner coredesktop.WindowsMaintenanceRunner
	ctx    context.Context
}

func NewWindowsMaintenanceBinding() *WindowsMaintenanceBinding {
	return NewWindowsMaintenanceBindingWithRunner(coredesktop.NewNativeWindowsMaintenanceRunner())
}

func NewWindowsMaintenanceBindingWithRunner(runner coredesktop.WindowsMaintenanceRunner) *WindowsMaintenanceBinding {
	return &WindowsMaintenanceBinding{runner: runner}
}

func (*WindowsMaintenanceBinding) ServiceName() string {
	return "SOPTRAZ Field Windows Maintenance"
}

func (binding *WindowsMaintenanceBinding) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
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

func (binding *WindowsMaintenanceBinding) ServiceShutdown() error {
	if binding == nil {
		return nil
	}
	binding.mu.Lock()
	binding.ctx = nil
	binding.mu.Unlock()
	return nil
}

// GetWindowsMaintenanceReport collects a single bounded snapshot. The source
// runner enforces its own timeout and does not expose any mutating operation.
func (binding *WindowsMaintenanceBinding) GetWindowsMaintenanceReport() (coredesktop.WindowsMaintenanceReport, error) {
	if binding == nil {
		return coredesktop.WindowsMaintenanceReport{}, ErrBindingNotStarted
	}
	binding.mu.RLock()
	ctx := binding.ctx
	runner := binding.runner
	binding.mu.RUnlock()
	if ctx == nil {
		return coredesktop.WindowsMaintenanceReport{}, ErrBindingNotStarted
	}
	if runner == nil {
		return coredesktop.WindowsMaintenanceReport{}, coredesktop.ErrWindowsMaintenanceRunnerRequired
	}
	return runner.Collect(ctx), nil
}
