package rescuereadiness

import (
	"strings"
	"testing"
)

func requestFor(scenario string) Request {
	return Request{
		Scenario: scenario, TargetOS: OSTargetUnknown, Architecture: ArchitectureUnknown,
		DataPriority: DataPriorityUnknown, Encryption: EncryptionUnknown,
		BootMode: BootModeUnknown, SecureBoot: SecureBootUnknown,
	}
}

func TestNoPowerDoesNotRecommendBootMedia(t *testing.T) {
	report := Build(requestFor(ScenarioNoPower))
	if len(report.MediaOptions) != 1 || report.MediaOptions[0].State != OptionNotApplicable {
		t.Fatalf("unexpected media: %#v", report.MediaOptions)
	}
	if report.USBWriteEnabled || report.ExternalToolsInvoked || report.DiskWritesEnabled || report.MutationsApplied {
		t.Fatalf("actions unexpectedly enabled: %#v", report)
	}
}

func TestNoBootWindowsX64RecommendsWinREAndOptionalHirens(t *testing.T) {
	request := requestFor(ScenarioNoBoot)
	request.TargetOS, request.Architecture = OSTargetWindows, ArchitectureX64
	report := Build(request)
	states := map[string]string{}
	for _, option := range report.MediaOptions {
		states[option.ID] = option.State
	}
	if states["winre"] != OptionRecommended || states["winpe"] != OptionOptional || states["hirens-pe"] != OptionOptional || states["autoruns-offline"] != OptionOptional {
		t.Fatalf("unexpected Windows recommendations: %#v", report.MediaOptions)
	}
}

func TestWindowsARM64DoesNotRecommendHirens(t *testing.T) {
	request := requestFor(ScenarioNoBoot)
	request.TargetOS, request.Architecture = OSTargetWindows, ArchitectureARM64
	report := Build(request)
	for _, option := range report.MediaOptions {
		if option.ID == "hirens-pe" {
			t.Fatal("Hiren's x64 recommended for ARM64")
		}
	}
	if !strings.Contains(strings.Join(report.Warnings, " "), "no usarlo como medio ARM64") {
		t.Fatalf("missing ARM warning: %#v", report.Warnings)
	}
}

func TestLinuxARM64UsesDistributionMedia(t *testing.T) {
	request := requestFor(ScenarioNoBoot)
	request.TargetOS, request.Architecture = OSTargetLinux, ArchitectureARM64
	report := Build(request)
	foundDistro := false
	for _, option := range report.MediaOptions {
		if option.ID == "linux-arm64-live" && option.State == OptionRecommended {
			foundDistro = true
		}
		if option.ID == "systemrescue" {
			t.Fatal("amd64 SystemRescue recommended for ARM64")
		}
	}
	if !foundDistro {
		t.Fatalf("distribution recovery missing: %#v", report.MediaOptions)
	}
}

func TestMacOSUsesNativeRecovery(t *testing.T) {
	request := requestFor(ScenarioNoBoot)
	request.TargetOS, request.Architecture = OSTargetMacOS, ArchitectureARM64
	report := Build(request)
	states := map[string]string{}
	for _, option := range report.MediaOptions {
		states[option.ID] = option.State
	}
	if states["macos-recovery"] != OptionRecommended || states["apple-dfu"] != OptionConditional {
		t.Fatalf("missing native Mac guidance: %#v", report.MediaOptions)
	}
	if _, exists := states["winre"]; exists {
		t.Fatal("Windows media shown for macOS")
	}
}

func TestStorageFailurePrioritizesPreservation(t *testing.T) {
	report := Build(requestFor(ScenarioStorageFailure))
	if report.Status != StatusPreservationFirst || len(report.StopReasons) == 0 {
		t.Fatalf("preservation was not prioritized: %#v", report)
	}
	if report.USBWriteEnabled || report.ExternalToolsInvoked || report.DiskWritesEnabled || report.MutationsApplied {
		t.Fatalf("storage failure enabled a mutation: %#v", report)
	}
}

func TestPhysicalHazardsStopWorkflow(t *testing.T) {
	request := requestFor(ScenarioNoBoot)
	request.BatterySwollen, request.LiquidDamage = true, true
	report := Build(request)
	if report.Status != StatusStopAndEscalate || len(report.StopReasons) < 2 {
		t.Fatalf("hazards did not stop workflow: %#v", report)
	}
}

func TestRejectEncryptionPlatformMismatch(t *testing.T) {
	request := requestFor(ScenarioNoBoot)
	request.TargetOS, request.Encryption = OSTargetLinux, EncryptionBitLocker
	if err := request.Validate(); err == nil {
		t.Fatal("BitLocker accepted for Linux")
	}
}

func TestValidateAcceptsBitLockerWindows(t *testing.T) {
	request := requestFor(ScenarioNoBoot)
	request.TargetOS, request.Encryption = OSTargetWindows, EncryptionBitLocker
	if err := request.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestNoDisplayIsNotMisclassifiedAsNoPOST(t *testing.T) {
	report := Build(requestFor(ScenarioNoDisplay))
	if !strings.Contains(report.Summary, "no equivale automáticamente a fallo POST") {
		t.Fatalf("no-display conflated with no-POST: %s", report.Summary)
	}
}
