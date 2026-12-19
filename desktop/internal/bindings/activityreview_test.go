package bindings

import (
	"context"
	"testing"
	"time"

	coredesktop "github.com/JavierGrecco/SOPTRAZ/internal/app/desktop"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/activityreview"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestActivityReviewBindingLifecycle(t *testing.T) {
	binding := NewActivityReviewBindingWithRunner(coredesktop.ActivityReviewRunnerFunc(func(context.Context, time.Duration, int) activityreview.Report {
		return activityreview.Report{CollectionStatus: activityreview.CollectionOK}
	}))
	if _, err := binding.StartActivityReview(1, 25); err != ErrBindingNotStarted {
		t.Fatalf("expected not started, got %v", err)
	}
	if err := binding.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := binding.ServiceStartup(context.Background(), application.ServiceOptions{}); err != ErrBindingStarted {
		t.Fatalf("expected duplicate startup error, got %v", err)
	}
	job, err := binding.StartActivityReview(1, 25)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		job, err = binding.GetActivityReviewJob(job.ID)
		if err != nil {
			t.Fatal(err)
		}
		if job.Status != coredesktop.ActivityReviewJobRunning {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if job.Status != coredesktop.ActivityReviewJobCompleted || job.Report == nil {
		t.Fatalf("unexpected job: %#v", job)
	}
	if err := binding.ServiceShutdown(); err != nil {
		t.Fatal(err)
	}
	if _, err := binding.GetActivityReviewJob(job.ID); err != ErrBindingNotStarted {
		t.Fatalf("expected shutdown error, got %v", err)
	}
}
