package bindings

import (
	"context"
	"sync"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/uefiboot"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const uefiBootReportTimeout = 12 * time.Second

// UEFIBootBinding exposes a bounded, read-only firmware boot inventory to Field.
type UEFIBootBinding struct {
	mu     sync.RWMutex
	ctx    context.Context
	source uefiboot.Source
}

func NewUEFIBootBinding() *UEFIBootBinding {
	return NewUEFIBootBindingWithSource(uefiboot.NewNativeSource())
}

func NewUEFIBootBindingWithSource(source uefiboot.Source) *UEFIBootBinding {
	return &UEFIBootBinding{source: source}
}

func (*UEFIBootBinding) ServiceName() string {
	return "SOPTRAZ Field UEFI Boot Inventory"
}

func (binding *UEFIBootBinding) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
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

func (binding *UEFIBootBinding) ServiceShutdown() error {
	if binding == nil {
		return nil
	}
	binding.mu.Lock()
	binding.ctx = nil
	binding.mu.Unlock()
	return nil
}

// GetUEFIBootReport reads only the firmware variables allowlisted by the module.
// Access-denied and partial captures are returned as evidence, not hidden errors.
func (binding *UEFIBootBinding) GetUEFIBootReport() (uefiboot.Report, error) {
	if binding == nil {
		return uefiboot.Report{}, ErrBindingNotStarted
	}
	binding.mu.RLock()
	ctx, source := binding.ctx, binding.source
	binding.mu.RUnlock()
	if ctx == nil {
		return uefiboot.Report{}, ErrBindingNotStarted
	}
	scanCtx, cancel := context.WithTimeout(ctx, uefiBootReportTimeout)
	defer cancel()
	return uefiboot.Collect(scanCtx, source), nil
}
