package desktop

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/processactivity"
)

func TestNewProcessActivityServiceRequiresRunner(t *testing.T) {
	if _, err := NewProcessActivityService(nil); !errors.Is(err, ErrProcessActivityRunnerRequired) {
		t.Fatalf("NewProcessActivityService(nil) error = %v, want ErrProcessActivityRunnerRequired", err)
	}
}
func TestStartProcessActivityValidatesBounds(t *testing.T) {
	service, err := NewProcessActivityService(ProcessActivityRunnerFunc(func(context.Context, time.Duration, int) processactivity.Report { return processactivity.Report{} }))
	if err != nil {
		t.Fatalf("NewProcessActivityService: %v", err)
	}
	defer service.Close()
	for _, interval := range []int{0, -1, 31} {
		if _, err := service.StartProcessActivity(interval, 25); !errors.Is(err, ErrProcessActivityInterval) {
			t.Errorf("interval %d error = %v", interval, err)
		}
	}
	for _, limit := range []int{0, 101} {
		if _, err := service.StartProcessActivity(1, limit); !errors.Is(err, ErrProcessActivityLimit) {
			t.Errorf("limit %d error = %v", limit, err)
		}
	}
}
func TestStartProcessActivityReturnsDetachedReport(t *testing.T) {
	service, err := NewProcessActivityService(ProcessActivityRunnerFunc(func(_ context.Context, interval time.Duration, limit int) processactivity.Report {
		if interval != 2*time.Second || limit != 7 {
			t.Errorf("runner received interval=%v limit=%d", interval, limit)
		}
		cpu, rss := 12.5, uint64(4096)
		return processactivity.Report{
			CollectionStatus: processactivity.CollectionOK,
			Processes:        []processactivity.ProcessActivity{{PID: 42, Name: "worker", CPUPercentTotalCapacity: &cpu, RSSBytes: &rss}},
			Warnings:         []processactivity.Warning{}, MutationsApplied: false,
		}
	}))
	if err != nil {
		t.Fatalf("NewProcessActivityService: %v", err)
	}
	defer service.Close()
	started, err := service.StartProcessActivity(2, 7)
	if err != nil {
		t.Fatalf("StartProcessActivity: %v", err)
	}
	if started.ID == "" || started.Status != ProcessActivityJobRunning || started.IntervalSeconds != 2 || started.Limit != 7 {
		t.Fatalf("started job = %#v", started)
	}
	completed := waitForProcessActivityStatus(t, service, started.ID, ProcessActivityJobCompleted)
	if completed.Report == nil || len(completed.Report.Processes) != 1 || completed.Report.Processes[0].PID != 42 {
		t.Fatalf("completed report = %#v", completed.Report)
	}
	if completed.FinishedAt == nil || completed.FinishedAt.Before(completed.StartedAt) {
		t.Fatal("invalid job timestamps")
	}
	*completed.Report.Processes[0].RSSBytes = 999
	again, err := service.GetProcessActivityJob(started.ID)
	if err != nil {
		t.Fatalf("GetProcessActivityJob: %v", err)
	}
	if got := *again.Report.Processes[0].RSSBytes; got != 4096 {
		t.Fatalf("stored RSS = %d, want 4096 after caller mutation", got)
	}
}
func TestProcessActivityServiceRejectsConcurrentRunAndPropagatesCancel(t *testing.T) {
	entered := make(chan struct{})
	service, err := NewProcessActivityService(ProcessActivityRunnerFunc(func(ctx context.Context, _ time.Duration, _ int) processactivity.Report {
		close(entered)
		<-ctx.Done()
		return processactivity.Report{CollectionStatus: processactivity.CollectionPartial}
	}))
	if err != nil {
		t.Fatalf("NewProcessActivityService: %v", err)
	}
	defer service.Close()
	started, err := service.StartProcessActivity(3, 25)
	if err != nil {
		t.Fatalf("StartProcessActivity: %v", err)
	}
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("collector did not start")
	}
	if _, err := service.StartProcessActivity(3, 25); !errors.Is(err, ErrProcessActivityAlreadyRunning) {
		t.Fatalf("second start error = %v", err)
	}
	if err := service.CancelProcessActivity(started.ID); err != nil {
		t.Fatalf("CancelProcessActivity: %v", err)
	}
	cancelled := waitForProcessActivityStatus(t, service, started.ID, ProcessActivityJobCancelled)
	if cancelled.Report == nil {
		t.Fatal("cancelled job lost partial report")
	}
	if err := service.CancelProcessActivity(started.ID); !errors.Is(err, ErrProcessActivityJobNotRunning) {
		t.Fatalf("second cancel error = %v", err)
	}
}
func TestProcessActivityServiceSupportsConcurrentReads(t *testing.T) {
	service, err := NewProcessActivityService(ProcessActivityRunnerFunc(func(context.Context, time.Duration, int) processactivity.Report {
		return processactivity.Report{CollectionStatus: processactivity.CollectionOK, Processes: []processactivity.ProcessActivity{}}
	}))
	if err != nil {
		t.Fatalf("NewProcessActivityService: %v", err)
	}
	defer service.Close()
	started, err := service.StartProcessActivity(1, 1)
	if err != nil {
		t.Fatalf("StartProcessActivity: %v", err)
	}
	var wait sync.WaitGroup
	for range 12 {
		wait.Add(1)
		go func() {
			defer wait.Done()
			for range 20 {
				_, _ = service.GetProcessActivityJob(started.ID)
			}
		}()
	}
	wait.Wait()
	waitForProcessActivityStatus(t, service, started.ID, ProcessActivityJobCompleted)
}
func TestProcessActivityServiceCloseCancelsActiveMeasurement(t *testing.T) {
	entered := make(chan struct{})
	service, err := NewProcessActivityService(ProcessActivityRunnerFunc(func(ctx context.Context, _ time.Duration, _ int) processactivity.Report {
		close(entered)
		<-ctx.Done()
		return processactivity.Report{}
	}))
	if err != nil {
		t.Fatalf("NewProcessActivityService: %v", err)
	}
	started, err := service.StartProcessActivity(3, 25)
	if err != nil {
		t.Fatalf("StartProcessActivity: %v", err)
	}
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("collector did not start")
	}
	if err := service.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	waitForProcessActivityStatus(t, service, started.ID, ProcessActivityJobCancelled)
	if _, err := service.StartProcessActivity(3, 25); !errors.Is(err, ErrProcessActivityServiceClosed) {
		t.Fatalf("start after close error = %v", err)
	}
}
func waitForProcessActivityStatus(t *testing.T, service *ProcessActivityService, id string, expected ProcessActivityJobStatus) ProcessActivityJob {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		job, err := service.GetProcessActivityJob(id)
		if err != nil {
			t.Fatalf("GetProcessActivityJob: %v", err)
		}
		if job.Status == expected {
			return job
		}
		time.Sleep(time.Millisecond)
	}
	job, err := service.GetProcessActivityJob(id)
	if err != nil {
		t.Fatalf("GetProcessActivityJob after timeout: %v", err)
	}
	t.Fatalf("job status = %q, want %q", job.Status, expected)
	return ProcessActivityJob{}
}
