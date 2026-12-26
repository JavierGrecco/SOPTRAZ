package bindings

import (
	"context"
	"errors"
	"sync"
	"time"

	coredesktop "github.com/JavierGrecco/SOPTRAZ/internal/app/desktop"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const usnJournalDesktopTimeout = 90 * time.Second

var ErrUSNJournalScanAlreadyRunning = errors.New("ya hay una cronología USN en ejecución")

// USNJournalBinding exposes the shared read-only NTFS/USN use case to Field.
type USNJournalBinding struct {
	mu     sync.Mutex
	ctx    context.Context
	cancel context.CancelFunc
	active bool
}

func NewUSNJournalBinding() *USNJournalBinding {
	return &USNJournalBinding{}
}

func (*USNJournalBinding) ServiceName() string {
	return "SOPTRAZ Field NTFS USN Timeline"
}

func (binding *USNJournalBinding) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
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

func (binding *USNJournalBinding) ServiceShutdown() error {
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

func (binding *USNJournalBinding) ScanUSNJournal(request coredesktop.USNJournalRequest) (coredesktop.USNJournalResponse, error) {
	if binding == nil {
		return coredesktop.USNJournalResponse{}, ErrBindingNotStarted
	}
	binding.mu.Lock()
	if binding.ctx == nil {
		binding.mu.Unlock()
		return coredesktop.USNJournalResponse{}, ErrBindingNotStarted
	}
	if binding.active {
		binding.mu.Unlock()
		return coredesktop.USNJournalResponse{}, ErrUSNJournalScanAlreadyRunning
	}
	scanCtx, cancel := context.WithTimeout(binding.ctx, usnJournalDesktopTimeout)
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
	return coredesktop.ScanUSNJournal(scanCtx, request)
}

func (binding *USNJournalBinding) CancelUSNJournalScan() error {
	if binding == nil {
		return ErrBindingNotStarted
	}
	binding.mu.Lock()
	cancel := binding.cancel
	binding.mu.Unlock()
	if cancel == nil {
		return errors.New("no hay una cronología USN en ejecución")
	}
	cancel()
	return nil
}
