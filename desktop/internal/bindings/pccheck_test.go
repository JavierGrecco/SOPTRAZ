package bindings

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	coredesktop "github.com/JavierGrecco/SOPTRAZ/internal/app/desktop"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/pccheck"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/smartreport"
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

func TestBindingExposesExplicitSMARTCapture(t *testing.T) {
	binding := NewPCCheckBindingWithRunner(runnerFunc(func(context.Context) pccheck.Report {
		return pccheck.Report{Status: pccheck.StatusNoMajorFindings, Findings: []pccheck.Finding{}}
	}))
	if err := binding.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatalf("ServiceStartup: %v", err)
	}
	defer binding.ServiceShutdown()

	capture := `{"json_format_version":[1,0],"smartctl":{"version":[7,5],"exit_status":0},"device":{"name":"/dev/sda","protocol":"ATA"},"model_name":"Example SATA","serial_number":"PRIVATE-SERIAL","smart_support":{"available":true,"enabled":true},"smart_status":{"passed":true},"ata_smart_attributes":{"table":[{"id":5,"name":"Reallocated_Sector_Ct","value":100,"worst":100,"thresh":10,"when_failed":"-"}]}}`
	started, err := binding.StartPCCheckWithStorageCapture(capture)
	if err != nil {
		t.Fatalf("StartPCCheckWithStorageCapture: %v", err)
	}
	completed := waitForStatus(t, binding, started.ID, coredesktop.PCCheckJobCompleted)
	if completed.Report == nil || completed.Report.Storage == nil || completed.Report.Storage.Status != smartreport.StatusHealthy {
		t.Fatalf("SMART capture was not normalized into the report: %#v", completed.Report)
	}
	encoded, err := json.Marshal(completed.Report)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "PRIVATE-SERIAL") || strings.Contains(string(encoded), "/dev/sda") {
		t.Fatalf("binding retained raw SMART identity: %s", encoded)
	}
}
