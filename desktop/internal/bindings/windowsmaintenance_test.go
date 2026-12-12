package bindings

import (
	"context"
	"testing"
	"time"

	coredesktop "github.com/JavierGrecco/SOPTRAZ/internal/app/desktop"
	"github.com/wailsapp/wails/v3/pkg/application"
)

type windowsMaintenanceRunnerFunc func(context.Context) coredesktop.WindowsMaintenanceReport

func (runner windowsMaintenanceRunnerFunc) Collect(ctx context.Context) coredesktop.WindowsMaintenanceReport {
	return runner(ctx)
}

func TestWindowsMaintenanceBindingReturnsReadOnlyReport(t *testing.T) {
	binding := NewWindowsMaintenanceBindingWithRunner(windowsMaintenanceRunnerFunc(func(context.Context) coredesktop.WindowsMaintenanceReport {
		return coredesktop.WindowsMaintenanceReport{
			SchemaVersion:    "1.0.0",
			GeneratedAt:      time.Now().UTC(),
			Platform:         "windows",
			Status:           "partial",
			Warnings:         []string{"cobertura parcial"},
			ExecutionEnabled: false,
			MutationsApplied: false,
		}
	}))
	if err := binding.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	report, err := binding.GetWindowsMaintenanceReport()
	if err != nil {
		t.Fatal(err)
	}
	if report.Platform != "windows" || report.Status != "partial" {
		t.Fatalf("unexpected report: %+v", report)
	}
	if report.ExecutionEnabled || report.MutationsApplied {
		t.Fatal("binding exposed a mutating report")
	}
}

func TestWindowsMaintenanceBindingRequiresStartup(t *testing.T) {
	binding := NewWindowsMaintenanceBinding()
	if _, err := binding.GetWindowsMaintenanceReport(); err != ErrBindingNotStarted {
		t.Fatalf("error = %v, want %v", err, ErrBindingNotStarted)
	}
}
