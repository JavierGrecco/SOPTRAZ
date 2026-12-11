package bindings

import (
	"context"
	"errors"
	"testing"
	"time"

	coredesktop "github.com/JavierGrecco/SOPTRAZ/internal/app/desktop"
	"github.com/wailsapp/wails/v3/pkg/application"
)

type securityCenterRunnerFunc func(context.Context, coredesktop.SecurityCenterRequest) coredesktop.SecurityCenterReport

func (runner securityCenterRunnerFunc) Collect(ctx context.Context, request coredesktop.SecurityCenterRequest) coredesktop.SecurityCenterReport {
	return runner(ctx, request)
}

func TestSecurityCenterBindingRequiresStartup(t *testing.T) {
	binding := NewSecurityCenterBindingWithRunner(nil)
	if err := binding.ServiceStartup(context.Background(), application.ServiceOptions{}); !errors.Is(err, coredesktop.ErrSecurityCenterRunnerRequired) {
		t.Fatalf("ServiceStartup error = %v, want ErrSecurityCenterRunnerRequired", err)
	}
	if _, err := binding.StartSecurityCenter(coredesktop.SecurityCenterRequest{}); !errors.Is(err, ErrBindingNotStarted) {
		t.Fatalf("StartSecurityCenter before startup error = %v, want ErrBindingNotStarted", err)
	}
}

func TestSecurityCenterBindingExposesStartGetAndCancel(t *testing.T) {
	binding := NewSecurityCenterBindingWithRunner(securityCenterRunnerFunc(func(context.Context, coredesktop.SecurityCenterRequest) coredesktop.SecurityCenterReport {
		return coredesktop.SecurityCenterReport{}
	}))
	if err := binding.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatalf("ServiceStartup: %v", err)
	}
	if err := binding.ServiceStartup(context.Background(), application.ServiceOptions{}); !errors.Is(err, ErrBindingStarted) {
		t.Fatalf("second ServiceStartup error = %v, want ErrBindingStarted", err)
	}

	started, err := binding.StartSecurityCenter(coredesktop.SecurityCenterRequest{})
	if err != nil {
		t.Fatalf("StartSecurityCenter: %v", err)
	}
	if started.ID == "" || started.Status != coredesktop.SecurityCenterJobRunning {
		t.Fatalf("started job = %#v, want running job with ID", started)
	}
	completed := waitForSecurityCenterBindingStatus(t, binding, started.ID, coredesktop.SecurityCenterJobCompleted)
	if completed.Report == nil {
		t.Fatal("completed report is nil")
	}
	if err := binding.CancelSecurityCenter(started.ID); !errors.Is(err, coredesktop.ErrSecurityCenterJobNotRunning) {
		t.Fatalf("CancelSecurityCenter completed job error = %v", err)
	}
	if err := binding.ServiceShutdown(); err != nil {
		t.Fatalf("ServiceShutdown: %v", err)
	}
	if _, err := binding.StartSecurityCenter(coredesktop.SecurityCenterRequest{}); !errors.Is(err, ErrBindingNotStarted) {
		t.Fatalf("StartSecurityCenter after shutdown error = %v", err)
	}
}

func TestSecurityCenterBindingShutdownCancelsActiveCollection(t *testing.T) {
	entered := make(chan struct{})
	binding := NewSecurityCenterBindingWithRunner(securityCenterRunnerFunc(func(ctx context.Context, _ coredesktop.SecurityCenterRequest) coredesktop.SecurityCenterReport {
		close(entered)
		<-ctx.Done()
		return coredesktop.SecurityCenterReport{}
	}))
	if err := binding.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatalf("ServiceStartup: %v", err)
	}
	started, err := binding.StartSecurityCenter(coredesktop.SecurityCenterRequest{})
	if err != nil {
		t.Fatalf("StartSecurityCenter: %v", err)
	}
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("security center collection did not start")
	}
	if err := binding.ServiceShutdown(); err != nil {
		t.Fatalf("ServiceShutdown: %v", err)
	}
	if _, err := binding.GetSecurityCenterJob(started.ID); !errors.Is(err, ErrBindingNotStarted) {
		t.Fatalf("GetSecurityCenterJob after shutdown error = %v", err)
	}
}

func waitForSecurityCenterBindingStatus(t *testing.T, binding *SecurityCenterBinding, id string, status coredesktop.SecurityCenterJobStatus) coredesktop.SecurityCenterJob {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		job, err := binding.GetSecurityCenterJob(id)
		if err != nil {
			t.Fatalf("GetSecurityCenterJob(%q): %v", id, err)
		}
		if job.Status == status {
			return job
		}
		time.Sleep(time.Millisecond)
	}
	job, err := binding.GetSecurityCenterJob(id)
	if err != nil {
		t.Fatalf("GetSecurityCenterJob(%q) after timeout: %v", id, err)
	}
	t.Fatalf("job status = %q, want %q", job.Status, status)
	return coredesktop.SecurityCenterJob{}
}
