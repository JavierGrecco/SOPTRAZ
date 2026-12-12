package bindings

import (
	"context"
	"testing"
	"time"

	coredesktop "github.com/JavierGrecco/SOPTRAZ/internal/app/desktop"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/systemactivity"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestSystemActivityBindingLifecycle(t *testing.T) {
	binding := NewSystemActivityBindingWithRunner(coredesktop.SystemActivityRunnerFunc(func(context.Context, time.Duration) systemactivity.Report {
		return systemactivity.Report{CollectionStatus: systemactivity.CollectionOK}
	}))
	if _, err := binding.StartSystemActivity(1); err != ErrBindingNotStarted {
		t.Fatalf("expected binding not started, got %v", err)
	}
	if err := binding.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := binding.ServiceStartup(context.Background(), application.ServiceOptions{}); err != ErrBindingStarted {
		t.Fatalf("expected duplicate startup error, got %v", err)
	}
	job, err := binding.StartSystemActivity(1)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		job, err = binding.GetSystemActivityJob(job.ID)
		if err != nil {
			t.Fatal(err)
		}
		if job.Status != coredesktop.SystemActivityJobRunning {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if job.Status != coredesktop.SystemActivityJobCompleted || job.Report == nil {
		t.Fatalf("unexpected completed job: %#v", job)
	}
	if err := binding.ServiceShutdown(); err != nil {
		t.Fatal(err)
	}
	if _, err := binding.GetSystemActivityJob(job.ID); err != ErrBindingNotStarted {
		t.Fatalf("expected shutdown binding error, got %v", err)
	}
}
