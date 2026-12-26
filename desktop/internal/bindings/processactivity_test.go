package bindings

import (
	"context"
	"errors"
	"testing"
	"time"

	coredesktop "github.com/JavierGrecco/SOPTRAZ/internal/app/desktop"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/processactivity"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestProcessActivityBindingLifecycleAndMethods(t *testing.T) {
	binding := NewProcessActivityBindingWithRunner(coredesktop.ProcessActivityRunnerFunc(func(context.Context, time.Duration, int) processactivity.Report {
		return processactivity.Report{CollectionStatus: processactivity.CollectionOK, Processes: []processactivity.ProcessActivity{}}
	}))
	if _, err := binding.StartProcessActivity(3, 25); !errors.Is(err, ErrBindingNotStarted) {
		t.Fatalf("start before startup error = %v", err)
	}
	if err := binding.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatalf("ServiceStartup: %v", err)
	}
	if err := binding.ServiceStartup(context.Background(), application.ServiceOptions{}); !errors.Is(err, ErrBindingStarted) {
		t.Fatalf("second startup error = %v", err)
	}
	started, err := binding.StartProcessActivity(3, 25)
	if err != nil {
		t.Fatalf("StartProcessActivity: %v", err)
	}
	job := waitForProcessActivityBindingStatus(t, binding, started.ID, coredesktop.ProcessActivityJobCompleted)
	if job.Report == nil {
		t.Fatal("completed report is nil")
	}
	if err := binding.ServiceShutdown(); err != nil {
		t.Fatalf("ServiceShutdown: %v", err)
	}
	if _, err := binding.GetProcessActivityJob(started.ID); !errors.Is(err, ErrBindingNotStarted) {
		t.Fatalf("get after shutdown error = %v", err)
	}
}
func TestProcessActivityBindingShutdownCancelsMeasurement(t *testing.T) {
	entered := make(chan struct{})
	binding := NewProcessActivityBindingWithRunner(coredesktop.ProcessActivityRunnerFunc(func(ctx context.Context, _ time.Duration, _ int) processactivity.Report {
		close(entered)
		<-ctx.Done()
		return processactivity.Report{}
	}))
	if err := binding.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatalf("ServiceStartup: %v", err)
	}
	if _, err := binding.StartProcessActivity(3, 25); err != nil {
		t.Fatalf("StartProcessActivity: %v", err)
	}
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("collector did not start")
	}
	if err := binding.ServiceShutdown(); err != nil {
		t.Fatalf("ServiceShutdown: %v", err)
	}
}
func waitForProcessActivityBindingStatus(t *testing.T, binding *ProcessActivityBinding, id string, expected coredesktop.ProcessActivityJobStatus) coredesktop.ProcessActivityJob {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		job, err := binding.GetProcessActivityJob(id)
		if err != nil {
			t.Fatalf("GetProcessActivityJob: %v", err)
		}
		if job.Status == expected {
			return job
		}
		time.Sleep(time.Millisecond)
	}
	job, err := binding.GetProcessActivityJob(id)
	if err != nil {
		t.Fatalf("GetProcessActivityJob after timeout: %v", err)
	}
	t.Fatalf("job status = %q, want %q", job.Status, expected)
	return coredesktop.ProcessActivityJob{}
}
