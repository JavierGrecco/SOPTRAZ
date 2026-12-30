package bindings

import (
	"context"
	"errors"
	"testing"
	"time"

	coredesktop "github.com/JavierGrecco/SOPTRAZ/internal/app/desktop"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/cleanup"
	"github.com/wailsapp/wails/v3/pkg/application"
)

type cleanupRunnerFunc func(context.Context) cleanup.Report

func (runner cleanupRunnerFunc) Collect(ctx context.Context) cleanup.Report {
	return runner(ctx)
}

func TestCleanupBindingRequiresStartup(t *testing.T) {
	binding := NewCleanupBinding()
	if _, err := binding.GetCleanupReport(); !errors.Is(err, ErrBindingNotStarted) {
		t.Fatalf("GetCleanupReport error = %v, want ErrBindingNotStarted", err)
	}
}

func TestCleanupBindingExposesOnlyReadOnlyReport(t *testing.T) {
	expected := cleanup.Report{
		SchemaVersion:    cleanup.SchemaVersion,
		GeneratedAt:      time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC),
		Platform:         "test",
		Status:           "available",
		Candidates:       []cleanup.Candidate{{ID: "candidate", RelativePath: "old.tmp", SizeBytes: 100}},
		ExecutionEnabled: false,
		MutationsApplied: false,
	}
	binding := NewCleanupBindingWithRunner(cleanupRunnerFunc(func(context.Context) cleanup.Report {
		return expected
	}))
	if err := binding.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := binding.ServiceStartup(context.Background(), application.ServiceOptions{}); !errors.Is(err, ErrBindingStarted) {
		t.Fatalf("second startup error = %v, want ErrBindingStarted", err)
	}
	report, err := binding.GetCleanupReport()
	if err != nil {
		t.Fatal(err)
	}
	if report.Platform != "test" || len(report.Candidates) != 1 {
		t.Fatalf("unexpected report: %+v", report)
	}
	if report.ExecutionEnabled || report.MutationsApplied {
		t.Fatal("cleanup binding must never expose mutating execution")
	}
	if err := binding.ServiceShutdown(); err != nil {
		t.Fatal(err)
	}
	if _, err := binding.GetCleanupReport(); !errors.Is(err, ErrBindingNotStarted) {
		t.Fatalf("GetCleanupReport after shutdown error = %v, want ErrBindingNotStarted", err)
	}
}

func TestCleanupBindingRejectsMissingRunner(t *testing.T) {
	binding := NewCleanupBindingWithRunner(nil)
	if err := binding.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := binding.GetCleanupReport(); !errors.Is(err, coredesktop.ErrCleanupRunnerRequired) {
		t.Fatalf("GetCleanupReport error = %v, want ErrCleanupRunnerRequired", err)
	}
}
