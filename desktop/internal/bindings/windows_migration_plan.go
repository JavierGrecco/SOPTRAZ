package bindings

import (
	"context"
	"errors"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsmigration"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const windowsMigrationPlanBindingTimeout = 60 * time.Minute

var ErrMigrationPlanUnsupportedPlatform = errors.New("el plan de restauración de bundles requiere Windows o WinPE")

type migrationPlanBuilder func(context.Context, string) (windowsmigration.MigrationRestorePlanReport, error)

// WindowsMigrationPlanBinding exposes the same verifier used by the rescue CLI and WinPE console.
type WindowsMigrationPlanBinding struct {
	mu      sync.RWMutex
	ctx     context.Context
	builder migrationPlanBuilder
}

func NewWindowsMigrationPlanBinding() *WindowsMigrationPlanBinding {
	return NewWindowsMigrationPlanBindingWithBuilder(func(ctx context.Context, directory string) (windowsmigration.MigrationRestorePlanReport, error) {
		return windowsmigration.BuildMigrationRestorePlan(ctx, directory, windowsmigration.NewNativeBundleFileSystem())
	})
}

func NewWindowsMigrationPlanBindingWithBuilder(builder migrationPlanBuilder) *WindowsMigrationPlanBinding {
	return &WindowsMigrationPlanBinding{builder: builder}
}

func (*WindowsMigrationPlanBinding) ServiceName() string {
	return "SOPTRAZ Field Migration Restore Plan"
}

func (binding *WindowsMigrationPlanBinding) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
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

func (binding *WindowsMigrationPlanBinding) ServiceShutdown() error {
	if binding == nil {
		return nil
	}
	binding.mu.Lock()
	binding.ctx = nil
	binding.mu.Unlock()
	return nil
}

// BuildWindowsMigrationRestorePlan verifies the entire bundle and returns a review-only report.
func (binding *WindowsMigrationPlanBinding) BuildWindowsMigrationRestorePlan(bundleDirectory string) (windowsmigration.MigrationRestorePlanReport, error) {
	if binding == nil {
		return windowsmigration.MigrationRestorePlanReport{}, ErrBindingNotStarted
	}
	if runtime.GOOS != "windows" {
		return windowsmigration.MigrationRestorePlanReport{}, ErrMigrationPlanUnsupportedPlatform
	}
	if strings.TrimSpace(bundleDirectory) == "" || !filepath.IsAbs(bundleDirectory) {
		return windowsmigration.MigrationRestorePlanReport{}, errors.New("la ruta del bundle debe ser absoluta")
	}
	binding.mu.RLock()
	ctx, builder := binding.ctx, binding.builder
	binding.mu.RUnlock()
	if ctx == nil {
		return windowsmigration.MigrationRestorePlanReport{}, ErrBindingNotStarted
	}
	if builder == nil {
		return windowsmigration.MigrationRestorePlanReport{}, errors.New("el verificador de bundles no está disponible")
	}
	scanCtx, cancel := context.WithTimeout(ctx, windowsMigrationPlanBindingTimeout)
	defer cancel()
	return builder(scanCtx, bundleDirectory)
}
