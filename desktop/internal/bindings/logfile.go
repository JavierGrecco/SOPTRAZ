package bindings

import (
	"context"
	"errors"
	"sync"
	"time"

	coredesktop "github.com/JavierGrecco/SOPTRAZ/internal/app/desktop"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const logFileDesktopTimeout = 90 * time.Second

var ErrLogFileScanAlreadyRunning = errors.New("ya hay una inspección de $LogFile en ejecución")

type LogFileBinding struct {
	mu     sync.Mutex
	ctx    context.Context
	cancel context.CancelFunc
	active bool
}

func NewLogFileBinding() *LogFileBinding {
	return &LogFileBinding{}
}

func (*LogFileBinding) ServiceName() string {
	return "SOPTRAZ Field NTFS Transaction Log"
}

func (binding *LogFileBinding) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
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

func (binding *LogFileBinding) ServiceShutdown() error {
	if binding == nil {
		return nil
	}
	binding.mu.Lock()
	cancel := binding.cancel
	binding.cancel = nil
	binding.active = false
	binding.ctx = nil
	binding.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return nil
}

func (binding *LogFileBinding) ScanLogFile(request coredesktop.LogFileRequest) (coredesktop.LogFileResponse, error) {
	if binding == nil {
		return coredesktop.LogFileResponse{}, ErrBindingNotStarted
	}
	binding.mu.Lock()
	if binding.ctx == nil {
		binding.mu.Unlock()
		return coredesktop.LogFileResponse{}, ErrBindingNotStarted
	}
	if binding.active {
		binding.mu.Unlock()
		return coredesktop.LogFileResponse{}, ErrLogFileScanAlreadyRunning
	}
	scanCtx, cancel := context.WithTimeout(binding.ctx, logFileDesktopTimeout)
	binding.cancel = cancel
	binding.active = true
	binding.mu.Unlock()

	defer func() {
		cancel()
		binding.mu.Lock()
		binding.cancel = nil
		binding.active = false
		binding.mu.Unlock()
	}()
	return coredesktop.ScanLogFile(scanCtx, request)
}

func (binding *LogFileBinding) CancelLogFileScan() error {
	if binding == nil {
		return ErrBindingNotStarted
	}
	binding.mu.Lock()
	cancel := binding.cancel
	binding.mu.Unlock()
	if cancel == nil {
		return errors.New("no hay una inspección de $LogFile en ejecución")
	}
	cancel()
	return nil
}
