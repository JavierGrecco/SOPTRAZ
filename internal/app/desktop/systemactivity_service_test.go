package desktop

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/systemactivity"
)

func TestNewSystemActivityServiceRequiresRunner(t *testing.T) {
	if _, err := NewSystemActivityService(nil); !errors.Is(err, ErrSystemActivityRunnerRequired) {
		t.Fatalf("expected runner required error, got %v", err)
	}
}

func TestSystemActivityServiceValidatesInterval(t *testing.T) {
	service, err := NewSystemActivityService(SystemActivityRunnerFunc(func(context.Context, time.Duration) systemactivity.Report {
		return systemactivity.Report{}
	}))
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()

	for _, interval := range []int{0, -1, 31} {
		if _, err := service.StartSystemActivity(interval); !errors.Is(err, ErrSystemActivityInterval) {
			t.Errorf("interval %d: expected validation error, got %v", interval, err)
		}
	}
}

func TestSystemActivityServiceCollectsAndReturnsDetachedReport(t *testing.T) {
	value := 42.5
	readRate := 1024.0
	usedDelta := int64(-4096)
	runner := SystemActivityRunnerFunc(func(context.Context, time.Duration) systemactivity.Report {
		return systemactivity.Report{
			CollectionStatus: systemactivity.CollectionOK,
			CPU:              systemactivity.CPUReport{Available: true, UtilizationPercent: &value},
			Memory:           systemactivity.MemoryReport{Available: true, UsedDeltaBytes: &usedDelta},
			Disks:            []systemactivity.DiskActivity{{Name: "disk0", ReadBytesPerSecond: &readRate}},
			Warnings:         []systemactivity.Warning{{Code: "sample", Count: 1, Message: "warning"}},
		}
	})
	service, err := NewSystemActivityService(runner)
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()

	job, err := service.StartSystemActivity(1)
	if err != nil {
		t.Fatal(err)
	}
	result := waitForSystemActivityJob(t, service, job.ID)
	if result.Status != SystemActivityJobCompleted || result.Report == nil {
		t.Fatalf("unexpected job result: %#v", result)
	}
	if result.Report.CPU.UtilizationPercent == nil || *result.Report.CPU.UtilizationPercent != 42.5 {
		t.Fatalf("unexpected CPU report: %#v", result.Report.CPU)
	}

	*result.Report.CPU.UtilizationPercent = 99
	*result.Report.Memory.UsedDeltaBytes = 99
	*result.Report.Disks[0].ReadBytesPerSecond = 99
	result.Report.Warnings[0].Message = "changed"
	again, err := service.GetSystemActivityJob(job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if *again.Report.CPU.UtilizationPercent != 42.5 || *again.Report.Memory.UsedDeltaBytes != -4096 ||
		*again.Report.Disks[0].ReadBytesPerSecond != 1024 || again.Report.Warnings[0].Message != "warning" {
		t.Fatalf("caller mutation reached stored report: %#v", again.Report)
	}
}

func TestSystemActivityServiceRejectsConcurrentMeasurementsAndCancels(t *testing.T) {
	started := make(chan struct{})
	runner := SystemActivityRunnerFunc(func(ctx context.Context, _ time.Duration) systemactivity.Report {
		close(started)
		<-ctx.Done()
		return systemactivity.Report{CollectionStatus: systemactivity.CollectionPartial}
	})
	service, err := NewSystemActivityService(runner)
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()

	job, err := service.StartSystemActivity(1)
	if err != nil {
		t.Fatal(err)
	}
	<-started
	if _, err := service.StartSystemActivity(1); !errors.Is(err, ErrSystemActivityAlreadyRunning) {
		t.Fatalf("expected already-running error, got %v", err)
	}
	if err := service.CancelSystemActivity(job.ID); err != nil {
		t.Fatal(err)
	}
	result := waitForSystemActivityJob(t, service, job.ID)
	if result.Status != SystemActivityJobCancelled || result.Report == nil {
		t.Fatalf("expected cancelled report, got %#v", result)
	}
	if err := service.CancelSystemActivity(job.ID); !errors.Is(err, ErrSystemActivityJobNotRunning) {
		t.Fatalf("expected not-running error, got %v", err)
	}
}

func TestSystemActivityServiceCloseCancelsActiveJob(t *testing.T) {
	started := make(chan struct{})
	service, err := NewSystemActivityService(SystemActivityRunnerFunc(func(ctx context.Context, _ time.Duration) systemactivity.Report {
		close(started)
		<-ctx.Done()
		return systemactivity.Report{CollectionStatus: systemactivity.CollectionPartial}
	}))
	if err != nil {
		t.Fatal(err)
	}
	job, err := service.StartSystemActivity(1)
	if err != nil {
		t.Fatal(err)
	}
	<-started
	if err := service.Close(); err != nil {
		t.Fatal(err)
	}
	result := waitForSystemActivityJob(t, service, job.ID)
	if result.Status != SystemActivityJobCancelled {
		t.Fatalf("expected close to cancel active job, got %q", result.Status)
	}
	if _, err := service.StartSystemActivity(1); !errors.Is(err, ErrSystemActivityServiceClosed) {
		t.Fatalf("expected closed service error, got %v", err)
	}
}

func waitForSystemActivityJob(t *testing.T, service *SystemActivityService, id string) SystemActivityJob {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		job, err := service.GetSystemActivityJob(id)
		if err != nil {
			t.Fatal(err)
		}
		if job.Status != SystemActivityJobRunning {
			return job
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("system activity job did not finish")
	return SystemActivityJob{}
}
