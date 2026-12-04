package smartreport

import (
	"strings"
	"testing"
)

func TestPreservationPlanForCriticalDeviceStopsRepairsAndRecommendsImage(t *testing.T) {
	plan := BuildPreservationPlan(Report{Status: StatusCritical})
	if plan.Priority != "urgent" {
		t.Fatalf("priority = %q, want urgent", plan.Priority)
	}
	if !plan.StopBeforeRepair || !plan.KeepSourceReadOnly || !plan.RecommendDiskImage || !plan.MapfileRequired {
		t.Fatalf("critical plan missing safety gates: %#v", plan)
	}
	if plan.ExecutionEnabled {
		t.Fatal("preservation planner must never enable execution")
	}
	if !containsText(plan.Actions, "GNU ddrescue") || !containsText(plan.Actions, "segunda copia") {
		t.Fatalf("critical plan lacks resumable image/copy workflow: %#v", plan.Actions)
	}
	if !containsText(plan.Avoid, "CHKDSK") || !containsText(plan.Avoid, "origen como destino") {
		t.Fatalf("critical plan lacks write/source-destination warnings: %#v", plan.Avoid)
	}
	if !containsText(plan.DestinationRequirements, "mapfile") {
		t.Fatalf("critical plan does not require a separate mapfile: %#v", plan.DestinationRequirements)
	}
}

func TestPreservationPlanForAttentionPrioritizesVerifiedLogicalBackup(t *testing.T) {
	plan := BuildPreservationPlan(Report{Status: StatusAttention})
	if plan.Priority != "high" || !plan.StopBeforeRepair || !plan.KeepSourceReadOnly {
		t.Fatalf("unexpected attention plan: %#v", plan)
	}
	if plan.RecommendDiskImage || plan.MapfileRequired {
		t.Fatalf("historical/warning-only evidence must not automatically mandate a disk image: %#v", plan)
	}
	if !containsText(plan.Actions, "backup lógico") || !containsText(plan.Actions, "restaurar una muestra") {
		t.Fatalf("plan must require verified backup: %#v", plan.Actions)
	}
	if plan.ExecutionEnabled {
		t.Fatal("preservation planner must never enable execution")
	}
}

func TestPreservationPlanForHealthyDeviceStillRequiresRoutineBackups(t *testing.T) {
	plan := BuildPreservationPlan(Report{Status: StatusHealthy})
	if plan.Priority != "routine" || plan.StopBeforeRepair || plan.KeepSourceReadOnly {
		t.Fatalf("unexpected healthy plan: %#v", plan)
	}
	if !containsText(plan.Actions, "periódicos") || plan.ExecutionEnabled {
		t.Fatalf("healthy plan must recommend routine backup and stay advisory: %#v", plan)
	}
}

func TestPreservationPlanDoesNotTreatUnknownOrUnavailableAsHealthy(t *testing.T) {
	for _, status := range []string{StatusUnknown, StatusUnavailable, StatusUnsupported, ""} {
		plan := BuildPreservationPlan(Report{Status: status})
		if plan.Priority != "cannot_assess" || !plan.StopBeforeRepair || !plan.KeepSourceReadOnly {
			t.Fatalf("status %q got unsafe plan: %#v", status, plan)
		}
		if plan.RecommendDiskImage {
			t.Fatalf("status %q must not infer that a disk image is required: %#v", status, plan)
		}
		if plan.ExecutionEnabled {
			t.Fatalf("status %q unexpectedly enabled execution", status)
		}
	}
}

func TestPreservationPlanNeverIncludesDeviceIdentifiers(t *testing.T) {
	plan := BuildPreservationPlan(Report{
		Status: StatusCritical,
		Device: Device{Model: "Example", Protocol: "NVMe"},
	})
	for _, value := range append(append([]string{}, plan.Actions...), plan.DestinationRequirements...) {
		if strings.Contains(value, "/dev/sd") || strings.Contains(strings.ToLower(value), "serial") {
			t.Fatalf("plan must not guess device paths or expose identifiers: %q", value)
		}
	}
}

func containsText(values []string, expected string) bool {
	for _, value := range values {
		if strings.Contains(strings.ToLower(value), strings.ToLower(expected)) {
			return true
		}
	}
	return false
}
