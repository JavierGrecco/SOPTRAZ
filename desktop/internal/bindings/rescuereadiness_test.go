package bindings

import (
	"context"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/rescuereadiness"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func startRescueBinding(t *testing.T) *RescueReadinessBinding {
	t.Helper()
	binding := NewRescueReadinessBinding()
	if err := binding.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	return binding
}

func TestRescueReadinessBindingRequiresStartup(t *testing.T) {
	binding := NewRescueReadinessBinding()
	_, err := binding.GetRescueReadinessReport(rescuereadiness.Request{Scenario: rescuereadiness.ScenarioNoBoot})
	if err != ErrBindingNotStarted {
		t.Fatalf("error = %v, want %v", err, ErrBindingNotStarted)
	}
}

func TestRescueReadinessBindingReusesCoreGuidanceAndKeepsMutationsDisabled(t *testing.T) {
	binding := startRescueBinding(t)
	report, err := binding.GetRescueReadinessReport(rescuereadiness.Request{
		Scenario:     rescuereadiness.ScenarioNoBoot,
		TargetOS:     rescuereadiness.OSTargetWindows,
		Architecture: rescuereadiness.ArchitectureX64,
		DataPriority: rescuereadiness.DataPriorityPreserve,
		Encryption:   rescuereadiness.EncryptionBitLocker,
		BootMode:     rescuereadiness.BootModeUEFI,
		SecureBoot:   rescuereadiness.SecureBootEnabled,
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.Summary == "" || len(report.Checklist) == 0 || len(report.MediaOptions) == 0 {
		t.Fatalf("expected a useful guidance report, got %+v", report)
	}
	if report.USBWriteEnabled || report.ExternalToolsInvoked || report.DiskWritesEnabled || report.MutationsApplied {
		t.Fatalf("rescue guidance must remain non-mutating: %+v", report)
	}
}

func TestRescueReadinessBindingRejectsEncryptionMismatch(t *testing.T) {
	binding := startRescueBinding(t)
	_, err := binding.GetRescueReadinessReport(rescuereadiness.Request{
		Scenario:     rescuereadiness.ScenarioNoBoot,
		TargetOS:     rescuereadiness.OSTargetLinux,
		Architecture: rescuereadiness.ArchitectureX64,
		DataPriority: rescuereadiness.DataPriorityPreserve,
		Encryption:   rescuereadiness.EncryptionBitLocker,
		BootMode:     rescuereadiness.BootModeUEFI,
		SecureBoot:   rescuereadiness.SecureBootUnknown,
	})
	if err == nil {
		t.Fatal("expected BitLocker/Linux mismatch to be rejected")
	}
}

func TestRescueReadinessBindingStopsOnStorageFailureAndShutsDown(t *testing.T) {
	binding := startRescueBinding(t)
	report, err := binding.GetRescueReadinessReport(rescuereadiness.Request{
		Scenario:     rescuereadiness.ScenarioStorageFailure,
		TargetOS:     rescuereadiness.OSTargetUnknown,
		Architecture: rescuereadiness.ArchitectureUnknown,
		DataPriority: rescuereadiness.DataPriorityPreserve,
		Encryption:   rescuereadiness.EncryptionUnknown,
		BootMode:     rescuereadiness.BootModeUnknown,
		SecureBoot:   rescuereadiness.SecureBootUnknown,
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != rescuereadiness.StatusPreservationFirst || len(report.StopReasons) == 0 {
		t.Fatalf("storage failure must prioritize preservation: %+v", report)
	}
	if err := binding.ServiceShutdown(); err != nil {
		t.Fatal(err)
	}
	if _, err := binding.GetRescueReadinessReport(rescuereadiness.Request{}); err != ErrBindingNotStarted {
		t.Fatalf("after shutdown error = %v, want %v", err, ErrBindingNotStarted)
	}
}
