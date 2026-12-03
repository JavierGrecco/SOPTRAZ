package bindings

import (
	"context"
	"errors"
	"testing"
	"time"

	coredesktop "github.com/JavierGrecco/SOPTRAZ/internal/app/desktop"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/pccheck"
	"github.com/wailsapp/wails/v3/pkg/application"
)

type runnerFunc func(context.Context) pccheck.Report

func (runner runnerFunc) Collect(ctx context.Context) pccheck.Report {
	return runner(ctx)
}

func TestBindingRequiresRunnerAndStartup(t *testing.T) {
	binding := NewPCCheckBindingWithRunner(nil)
	if err := binding.ServiceStartup(context.Background(), application.ServiceOptions{}); !errors.Is(err, coredesktop.ErrPCCheckRunnerRequired) {
		t.Fatalf("startup error = %v, want ErrPCCheckRunnerRequired", err)
	}
	if _, err := binding.StartPCCheck(); !errors.Is(err, ErrBindingNotStarted) {
		t.Fatalf("start before startup error = %v, want ErrBindingNotStarted", err)
	}
}

func TestBindingExposesStartGetAndCancelAfterStartup(t *testing.T) {
	binding := NewPCCheckBindingWithRunner(runnerFunc(func(context.Context) pccheck.Report {
		return pccheck.Report{}
	}))
	if err := binding.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatalf("ServiceStartup: %v", err)
	}
	if err := binding.ServiceStartup(context.Background(), application.ServiceOptions{}); !errors.Is(err, ErrBindingStarted) {
		t.Fatalf("second ServiceStartup error = %v, want ErrBindingStarted", err)
	}

	started, err := binding.StartPCCheck()
	if err != nil {
		t.Fatalf("StartPCCheck: %v", err)
	}
	if started.ID == "" || started.Status != coredesktop.PCCheckJobRunning {
		t.Fatalf("started job = %#v, want running ID", started)
	}
	completed := waitForStatus(t, binding, started.ID, coredesktop.PCCheckJobCompleted)
	if completed.Report == nil {
		t.Fatal("completed report is nil")
	}
	if err := binding.CancelPCCheck(started.ID); !errors.Is(err, coredesktop.ErrPCCheckJobNotRunning) {
		t.Fatalf("CancelPCCheck completed job error = %v, want ErrPCCheckJobNotRunning", err)
	}
	if err := binding.ServiceShutdown(); err != nil {
		t.Fatalf("ServiceShutdown: %v", err)
	}
	if _, err := binding.StartPCCheck(); !errors.Is(err, ErrBindingNotStarted) {
		t.Fatalf("StartPCCheck after shutdown = %v, want ErrBindingNotStarted", err)
	}
}

func TestBindingShutdownCancelsActiveCapture(t *testing.T) {
	entered := make(chan struct{})
	binding := NewPCCheckBindingWithRunner(runnerFunc(func(ctx context.Context) pccheck.Report {
		close(entered)
		<-ctx.Done()
		return pccheck.Report{}
	}))
	if err := binding.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatalf("ServiceStartup: %v", err)
	}

	_, err := binding.StartPCCheck()
	if err != nil {
		t.Fatalf("StartPCCheck: %v", err)
	}
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("collector did not start")
	}

	if err := binding.ServiceShutdown(); err != nil {
		t.Fatalf("ServiceShutdown: %v", err)
	}
	if _, err := binding.GetPCCheckJob("unknown"); !errors.Is(err, ErrBindingNotStarted) {
		t.Fatalf("GetPCCheckJob after shutdown = %v, want ErrBindingNotStarted", err)
	}
}

func waitForStatus(t *testing.T, binding *PCCheckBinding, id string, status coredesktop.PCCheckJobStatus) coredesktop.PCCheckJob {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		job, err := binding.GetPCCheckJob(id)
		if err != nil {
			t.Fatalf("GetPCCheckJob(%q): %v", id, err)
		}
		if job.Status == status {
			return job
		}
		time.Sleep(time.Millisecond)
	}
	job, err := binding.GetPCCheckJob(id)
	if err != nil {
		t.Fatalf("GetPCCheckJob(%q) after timeout: %v", id, err)
	}
	t.Fatalf("job status = %q, want %q", job.Status, status)
	return coredesktop.PCCheckJob{}
}
