//go:build windows

package windowsstartup

import (
	"context"
	"testing"
	"time"
)

func TestTaskSchedulerReadOnlySmoke(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	tasks, folders, inspected, unclassified, truncated, warnings := inspectTaskScheduler(ctx)
	if folders < 0 || folders > MaxTaskSchedulerFolders {
		t.Fatalf("inspected folder count %d exceeds bound %d", folders, MaxTaskSchedulerFolders)
	}
	if inspected < 0 || inspected > MaxTaskSchedulerItems {
		t.Fatalf("inspected task count %d exceeds bound %d", inspected, MaxTaskSchedulerItems)
	}
	if unclassified < 0 || unclassified > MaxTaskSchedulerItems {
		t.Fatalf("unclassified task count %d exceeds bound %d", unclassified, MaxTaskSchedulerItems)
	}
	if len(tasks) > MaxScheduledTasks {
		t.Fatalf("reported %d scheduled tasks, exceeds bound %d", len(tasks), MaxScheduledTasks)
	}
	if folders == 0 && len(warnings) == 0 {
		t.Fatal("no task folders were inspected and no coverage warning was returned")
	}
	if truncated && len(warnings) == 0 {
		t.Fatal("truncated task inventory did not return a coverage warning")
	}
	for _, task := range tasks {
		if task.Name == "" {
			t.Fatal("reported scheduled task has an empty name")
		}
		if task.EnabledBootTriggerCount > task.BootTriggerCount ||
			task.EnabledLogonTriggerCount > task.LogonTriggerCount {
			t.Fatalf("enabled trigger counts exceed totals: %#v", task)
		}
		if task.TriggersComplete && (!task.BootTriggerEnabledKnown || !task.LogonTriggerEnabledKnown) {
			t.Fatalf("complete trigger inventory has unknown enabled state: %#v", task)
		}
		if !task.TaskEnabledKnown && task.TaskEnabled {
			t.Fatalf("unknown task state was represented as enabled: %#v", task)
		}
	}
}
