package bindings

import (
	"context"
	"errors"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsmigration"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestWindowsMigrationPlanBindingRequiresStartup(t *testing.T) {
	binding := NewWindowsMigrationPlanBindingWithBuilder(nil)
	_, err := binding.BuildWindowsMigrationRestorePlan(filepath.Join(t.TempDir(), "bundle"))
	if runtime.GOOS != "windows" {
		if !errors.Is(err, ErrMigrationPlanUnsupportedPlatform) {
			t.Fatalf("error = %v, want unsupported platform", err)
		}
		return
	}
	if !errors.Is(err, ErrBindingNotStarted) {
		t.Fatalf("error = %v, want %v", err, ErrBindingNotStarted)
	}
}

func TestWindowsMigrationPlanBindingUsesSharedBuilderAndAbsolutePath(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("native migration bundle planning is Windows-only")
	}
	root := filepath.Join(t.TempDir(), "bundle")
	called := false
	binding := NewWindowsMigrationPlanBindingWithBuilder(func(ctx context.Context, directory string) (windowsmigration.MigrationRestorePlanReport, error) {
		called = true
		if directory != root {
			t.Fatalf("directory = %q, want %q", directory, root)
		}
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("builder did not receive a bounded context")
		}
		return windowsmigration.MigrationRestorePlanReport{
			Status:                  windowsmigration.MigrationRestorePlanVerifiedReviewRequired,
			ExecutionEnabled:        false,
			AutomaticRestoreEnabled: false,
			MutationsApplied:        false,
			Items:                   []windowsmigration.MigrationRestorePlanItem{},
			Warnings:                []windowsmigration.Warning{},
		}, nil
	})
	if err := binding.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	report, err := binding.BuildWindowsMigrationRestorePlan(root)
	if err != nil {
		t.Fatal(err)
	}
	if !called || report.Status != windowsmigration.MigrationRestorePlanVerifiedReviewRequired ||
		report.ExecutionEnabled || report.AutomaticRestoreEnabled || report.MutationsApplied {
		t.Fatalf("unexpected plan report: called=%t report=%+v", called, report)
	}
	if err := binding.ServiceShutdown(); err != nil {
		t.Fatal(err)
	}
	if _, err := binding.BuildWindowsMigrationRestorePlan(root); err != ErrBindingNotStarted {
		t.Fatalf("after shutdown error = %v, want %v", err, ErrBindingNotStarted)
	}
}

func TestWindowsMigrationPlanBindingRejectsRelativePathBeforeBuilder(t *testing.T) {
	called := false
	binding := NewWindowsMigrationPlanBindingWithBuilder(func(context.Context, string) (windowsmigration.MigrationRestorePlanReport, error) {
		called = true
		return windowsmigration.MigrationRestorePlanReport{}, nil
	})
	if err := binding.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	defer binding.ServiceShutdown()
	_, err := binding.BuildWindowsMigrationRestorePlan("relative")
	if runtime.GOOS == "windows" {
		if err == nil || called {
			t.Fatalf("relative path reached builder: called=%t err=%v", called, err)
		}
		return
	}
	if !errors.Is(err, ErrMigrationPlanUnsupportedPlatform) || called {
		t.Fatalf("unexpected unsupported-platform result: called=%t err=%v", called, err)
	}
}
