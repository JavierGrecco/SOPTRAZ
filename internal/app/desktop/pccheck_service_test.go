package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/contracts"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/pccheck"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/smartreport"
)

type pcCheckRunnerFunc func(context.Context) pccheck.Report

func (runner pcCheckRunnerFunc) Collect(ctx context.Context) pccheck.Report {
	return runner(ctx)
}

func TestNewPCCheckServiceRequiresRunner(t *testing.T) {
	if _, err := NewPCCheckService(nil); !errors.Is(err, ErrPCCheckRunnerRequired) {
		t.Fatalf("NewPCCheckService(nil) error = %v, want ErrPCCheckRunnerRequired", err)
	}
}

func TestStartPCCheckReturnsJobAndCollectsReport(t *testing.T) {
	service, err := NewPCCheckService(pcCheckRunnerFunc(func(context.Context) pccheck.Report {
		return pccheck.Report{Summary: "captura de prueba"}
	}))
	if err != nil {
		t.Fatalf("NewPCCheckService: %v", err)
	}
	defer service.Close()

	started, err := service.StartPCCheck()
	if err != nil {
		t.Fatalf("StartPCCheck: %v", err)
	}
	if started.ID == "" || started.Status != PCCheckJobRunning {
		t.Fatalf("started job = %#v, want a running job with ID", started)
	}

	completed := waitForPCCheckStatus(t, service, started.ID, PCCheckJobCompleted)
	if completed.Report == nil || completed.Report.Summary != "captura de prueba" {
		t.Fatalf("completed report = %#v, want test summary", completed.Report)
	}
	if completed.FinishedAt == nil || completed.FinishedAt.Before(completed.StartedAt) {
		t.Fatalf("invalid job timestamps: started=%v finished=%v", completed.StartedAt, completed.FinishedAt)
	}
}

func TestPCCheckServiceRejectsConcurrentRunAndPropagatesCancel(t *testing.T) {
	entered := make(chan struct{})
	service, err := NewPCCheckService(pcCheckRunnerFunc(func(ctx context.Context) pccheck.Report {
		close(entered)
		<-ctx.Done()
		return pccheck.Report{Summary: "captura interrompida"}
	}))
	if err != nil {
		t.Fatalf("NewPCCheckService: %v", err)
	}
	defer service.Close()

	started, err := service.StartPCCheck()
	if err != nil {
		t.Fatalf("StartPCCheck: %v", err)
	}
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("collector did not start")
	}

	if _, err := service.StartPCCheck(); !errors.Is(err, ErrPCCheckAlreadyRunning) {
		t.Fatalf("second StartPCCheck error = %v, want ErrPCCheckAlreadyRunning", err)
	}
	if err := service.CancelPCCheck(started.ID); err != nil {
		t.Fatalf("CancelPCCheck: %v", err)
	}
	cancelled := waitForPCCheckStatus(t, service, started.ID, PCCheckJobCancelled)
	if cancelled.Report == nil || cancelled.Report.Summary != "captura interrompida" {
		t.Fatalf("cancelled report = %#v, want partial evidence preserved", cancelled.Report)
	}
	if err := service.CancelPCCheck(started.ID); !errors.Is(err, ErrPCCheckJobNotRunning) {
		t.Fatalf("second CancelPCCheck error = %v, want ErrPCCheckJobNotRunning", err)
	}
}

func TestPCCheckServiceCloseCancelsActiveJobAndRejectsNewWork(t *testing.T) {
	entered := make(chan struct{})
	service, err := NewPCCheckService(pcCheckRunnerFunc(func(ctx context.Context) pccheck.Report {
		close(entered)
		<-ctx.Done()
		return pccheck.Report{}
	}))
	if err != nil {
		t.Fatalf("NewPCCheckService: %v", err)
	}

	started, err := service.StartPCCheck()
	if err != nil {
		t.Fatalf("StartPCCheck: %v", err)
	}
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("collector did not start")
	}

	if err := service.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	waitForPCCheckStatus(t, service, started.ID, PCCheckJobCancelled)
	if _, err := service.StartPCCheck(); !errors.Is(err, ErrPCCheckServiceClosed) {
		t.Fatalf("StartPCCheck after Close error = %v, want ErrPCCheckServiceClosed", err)
	}
}

func TestPCCheckServiceInheritsHostApplicationLifetime(t *testing.T) {
	parent, cancelParent := context.WithCancel(context.Background())
	entered := make(chan struct{})
	service, err := NewPCCheckServiceWithContext(parent, pcCheckRunnerFunc(func(ctx context.Context) pccheck.Report {
		close(entered)
		<-ctx.Done()
		return pccheck.Report{}
	}))
	if err != nil {
		t.Fatalf("NewPCCheckServiceWithContext: %v", err)
	}
	defer service.Close()

	started, err := service.StartPCCheck()
	if err != nil {
		t.Fatalf("StartPCCheck: %v", err)
	}
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("collector did not start")
	}

	cancelParent()
	waitForPCCheckStatus(t, service, started.ID, PCCheckJobCancelled)
}

func TestPCCheckServiceSupportsSafeConcurrentAccess(t *testing.T) {
	service, err := NewPCCheckService(pcCheckRunnerFunc(func(context.Context) pccheck.Report {
		return pccheck.Report{}
	}))
	if err != nil {
		t.Fatalf("NewPCCheckService: %v", err)
	}
	defer service.Close()

	started, err := service.StartPCCheck()
	if err != nil {
		t.Fatalf("StartPCCheck: %v", err)
	}

	var wait sync.WaitGroup
	for range 16 {
		wait.Add(1)
		go func() {
			defer wait.Done()
			for range 20 {
				_, _ = service.GetPCCheckJob(started.ID)
			}
		}()
	}
	wait.Wait()
	waitForPCCheckStatus(t, service, started.ID, PCCheckJobCompleted)
}

func waitForPCCheckStatus(t *testing.T, service *PCCheckService, id string, status PCCheckJobStatus) PCCheckJob {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		job, err := service.GetPCCheckJob(id)
		if err != nil {
			t.Fatalf("GetPCCheckJob(%q): %v", id, err)
		}
		if job.Status == status {
			return job
		}
		time.Sleep(time.Millisecond)
	}
	job, err := service.GetPCCheckJob(id)
	if err != nil {
		t.Fatalf("GetPCCheckJob(%q) after timeout: %v", id, err)
	}
	t.Fatalf("job status = %q, want %q", job.Status, status)
	return PCCheckJob{}
}

func TestPCCheckServiceAttachesNormalizedSMARTCaptureWithoutRetainingRawIdentity(t *testing.T) {
	service, err := NewPCCheckService(pcCheckRunnerFunc(func(context.Context) pccheck.Report {
		return pccheck.Report{Status: pccheck.StatusNoMajorFindings, Findings: []pccheck.Finding{}}
	}))
	if err != nil {
		t.Fatalf("NewPCCheckService: %v", err)
	}
	defer service.Close()

	capture := `{"json_format_version":[1,0],"smartctl":{"version":[7,5],"exit_status":0},"device":{"name":"/dev/nvme0","protocol":"NVMe"},"model_name":"Example Drive","serial_number":"PRIVATE-SERIAL","smart_support":{"available":true,"enabled":true},"smart_status":{"passed":true},"nvme_smart_health_information_log":{"critical_warning":0,"temperature":38,"available_spare":100,"available_spare_threshold":10,"percentage_used":7,"media_errors":0,"num_err_log_entries":0}}`
	started, err := service.StartPCCheckWithStorageCapture(capture)
	if err != nil {
		t.Fatalf("StartPCCheckWithStorageCapture: %v", err)
	}
	completed := waitForPCCheckStatus(t, service, started.ID, PCCheckJobCompleted)
	if completed.Report == nil || completed.Report.Storage == nil {
		t.Fatal("normalized SMART report was not attached")
	}
	if completed.Report.Storage.Status != smartreport.StatusHealthy || completed.Report.Collections.Storage != smartreport.StatusHealthy {
		t.Fatalf("unexpected storage state: %#v", completed.Report.Storage)
	}
	encoded, err := json.Marshal(completed.Report)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "PRIVATE-SERIAL") || strings.Contains(string(encoded), "/dev/nvme0") {
		t.Fatalf("raw device identity leaked into desktop job history: %s", encoded)
	}
}

func TestPCCheckServiceRejectsInvalidAndOversizedSMARTCaptures(t *testing.T) {
	service, err := NewPCCheckService(pcCheckRunnerFunc(func(context.Context) pccheck.Report { return pccheck.Report{} }))
	if err != nil {
		t.Fatalf("NewPCCheckService: %v", err)
	}
	defer service.Close()
	if _, err := service.StartPCCheckWithStorageCapture("{"); err == nil || !strings.Contains(err.Error(), "captura SMART") {
		t.Fatalf("invalid SMART capture error = %v", err)
	}
	oversized := strings.Repeat(" ", contracts.MaxDocumentBytes+1)
	if _, err := service.StartPCCheckWithStorageCapture(oversized); !errors.Is(err, ErrPCCheckStorageCaptureTooLarge) {
		t.Fatalf("oversized SMART capture error = %v, want ErrPCCheckStorageCaptureTooLarge", err)
	}
}
