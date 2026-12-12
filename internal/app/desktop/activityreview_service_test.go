package desktop

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/activityreview"
)

func TestNewActivityReviewServiceRequiresRunner(t *testing.T) {
	if _, err := NewActivityReviewService(nil); !errors.Is(err, ErrActivityReviewRunnerRequired) {
		t.Fatalf("expected runner required error, got %v", err)
	}
}

func TestActivityReviewServiceValidatesBounds(t *testing.T) {
	service, err := NewActivityReviewService(ActivityReviewRunnerFunc(func(context.Context, time.Duration, int) activityreview.Report {
		return activityreview.Report{}
	}))
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	for _, value := range []int{0, 31} {
		if _, err := service.StartActivityReview(value, 25); !errors.Is(err, ErrActivityReviewInterval) {
			t.Errorf("interval %d: %v", value, err)
		}
	}
	for _, value := range []int{0, 101} {
		if _, err := service.StartActivityReview(3, value); !errors.Is(err, ErrActivityReviewLimit) {
			t.Errorf("limit %d: %v", value, err)
		}
	}
}

func TestActivityReviewServiceReturnsDetachedResults(t *testing.T) {
	runner := ActivityReviewRunnerFunc(func(context.Context, time.Duration, int) activityreview.Report {
		return activityreview.Report{
			CollectionStatus: activityreview.CollectionOK,
			Observations:     []activityreview.Observation{{Code: "cpu", Processes: []activityreview.ObservedProcess{{PID: 12, Name: "worker"}}}},
			Recommendations:  []activityreview.Recommendation{{ID: "review", Steps: []string{"one"}}},
			Warnings:         []activityreview.Warning{{Code: "warning", Count: 1}},
		}
	})
	service, err := NewActivityReviewService(runner)
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	job, err := service.StartActivityReview(1, 25)
	if err != nil {
		t.Fatal(err)
	}
	result := waitForActivityReviewJob(t, service, job.ID)
	result.Report.Observations[0].Processes[0].Name = "changed"
	result.Report.Recommendations[0].Steps[0] = "changed"
	result.Report.Warnings[0].Code = "changed"
	again, err := service.GetActivityReviewJob(job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if again.Report.Observations[0].Processes[0].Name != "worker" ||
		again.Report.Recommendations[0].Steps[0] != "one" || again.Report.Warnings[0].Code != "warning" {
		t.Fatalf("caller mutation reached stored job: %#v", again.Report)
	}
}

func TestActivityReviewServiceRejectsConcurrentStartAndCanCancel(t *testing.T) {
	started := make(chan struct{})
	runner := ActivityReviewRunnerFunc(func(ctx context.Context, _ time.Duration, _ int) activityreview.Report {
		close(started)
		<-ctx.Done()
		return activityreview.Report{CollectionStatus: activityreview.CollectionPartial}
	})
	service, err := NewActivityReviewService(runner)
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	job, err := service.StartActivityReview(1, 25)
	if err != nil {
		t.Fatal(err)
	}
	<-started
	if _, err := service.StartActivityReview(1, 25); !errors.Is(err, ErrActivityReviewAlreadyRunning) {
		t.Fatalf("expected already-running error, got %v", err)
	}
	if err := service.CancelActivityReview(job.ID); err != nil {
		t.Fatal(err)
	}
	result := waitForActivityReviewJob(t, service, job.ID)
	if result.Status != ActivityReviewJobCancelled || result.Report == nil {
		t.Fatalf("expected cancelled job, got %#v", result)
	}
}

func TestActivityReviewServiceCloseCancelsRunner(t *testing.T) {
	started := make(chan struct{})
	service, err := NewActivityReviewService(ActivityReviewRunnerFunc(func(ctx context.Context, _ time.Duration, _ int) activityreview.Report {
		close(started)
		<-ctx.Done()
		return activityreview.Report{CollectionStatus: activityreview.CollectionPartial}
	}))
	if err != nil {
		t.Fatal(err)
	}
	job, err := service.StartActivityReview(1, 25)
	if err != nil {
		t.Fatal(err)
	}
	<-started
	if err := service.Close(); err != nil {
		t.Fatal(err)
	}
	result := waitForActivityReviewJob(t, service, job.ID)
	if result.Status != ActivityReviewJobCancelled {
		t.Fatalf("expected shutdown cancellation, got %q", result.Status)
	}
	if _, err := service.StartActivityReview(1, 25); !errors.Is(err, ErrActivityReviewServiceClosed) {
		t.Fatalf("expected closed service, got %v", err)
	}
}

func waitForActivityReviewJob(t *testing.T, service *ActivityReviewService, id string) ActivityReviewJob {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		job, err := service.GetActivityReviewJob(id)
		if err != nil {
			t.Fatal(err)
		}
		if job.Status != ActivityReviewJobRunning {
			return job
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("activity review job did not finish")
	return ActivityReviewJob{}
}
