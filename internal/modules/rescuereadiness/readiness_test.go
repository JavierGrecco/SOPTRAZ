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
	if states["winre"] != OptionRecommended || states["winpe"] != OptionOptional || states["hirens-pe"] != OptionOptional || states["autoruns-offline"] != OptionOptional || states["systemrescue-online"] != OptionOptional {
		t.Fatalf("unexpected Windows recommendations: %#v", report.MediaOptions)
	}
	if !containsChecklist(report.Checklist, "boot-online-rescue") {
		t.Fatalf("missing same-machine online rescue guidance: %#v", report.Checklist)
	}
}

func TestWindowsARM64DoesNotRecommendHirens(t *testing.T) {
	request := requestFor(ScenarioNoBoot)
	request.TargetOS, request.Architecture = OSTargetWindows, ArchitectureARM64
	report := Build(request)
	for _, option := range report.MediaOptions {
		if option.ID == "hirens-pe" || option.ID == "systemrescue-online" {
			t.Fatalf("x64 rescue medium %q recommended for ARM64", option.ID)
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

func TestBootLoopWindowsStartsWithWinREAndKeepsChangesDisabled(t *testing.T) {
	request := requestFor(ScenarioBootLoop)
	request.TargetOS, request.Architecture = OSTargetWindows, ArchitectureX64
	report := Build(request)
	states := map[string]string{}
	for _, option := range report.MediaOptions {
		states[option.ID] = option.State
	}
	if states["winre"] != OptionRecommended || states["winpe"] != OptionOptional {
		t.Fatalf("unexpected Windows boot-loop media: %#v", report.MediaOptions)
	}
	if _, exists := states["hirens-pe"]; exists {
		t.Fatal("generic third-party rescue bundle should not be the first boot-loop recommendation")
	}
	if !containsChecklist(report.Checklist, "loop-windows-safe-mode") || !containsChecklist(report.Checklist, "loop-windows-update") {
		t.Fatalf("missing Windows safe-mode/update guidance: %#v", report.Checklist)
	}
	if report.USBWriteEnabled || report.ExternalToolsInvoked || report.DiskWritesEnabled || report.MutationsApplied {
		t.Fatalf("boot-loop guidance must remain non-mutating: %#v", report)
	}
}

func TestBootLoopLinuxUsesPreviousKernelBeforeExternalImaging(t *testing.T) {
	request := requestFor(ScenarioBootLoop)
	request.TargetOS, request.Architecture = OSTargetLinux, ArchitectureX64
	report := Build(request)
	if !hasMediaOption(report.MediaOptions, "linux-previous-kernel", OptionRecommended) {
		t.Fatalf("previous-kernel guidance missing: %#v", report.MediaOptions)
	}
	if hasMediaOption(report.MediaOptions, "rescuezilla", OptionRecommended) || hasMediaOption(report.MediaOptions, "systemrescue", OptionRecommended) {
		t.Fatalf("generic imaging/live media should not be first route for a boot loop: %#v", report.MediaOptions)
	}
	if !containsChecklist(report.Checklist, "loop-linux-recovery") {
		t.Fatalf("recovery evidence step missing: %#v", report.Checklist)
	}
}

func TestBootLoopMacOSUsesSafeModeAndNativeRecoveryWithoutDFU(t *testing.T) {
	request := requestFor(ScenarioBootLoop)
	request.TargetOS, request.Architecture = OSTargetMacOS, ArchitectureARM64
	report := Build(request)
	if !hasMediaOption(report.MediaOptions, "macos-safe-mode", OptionRecommended) ||
		!hasMediaOption(report.MediaOptions, "macos-recovery", OptionOptional) {
		t.Fatalf("native macOS boot-loop guidance missing: %#v", report.MediaOptions)
	}
	if hasMediaOption(report.MediaOptions, "apple-dfu", OptionRecommended) || hasMediaOption(report.MediaOptions, "apple-dfu", OptionOptional) {
		t.Fatalf("DFU must not be recommended for a generic boot loop: %#v", report.MediaOptions)
	}
}

func TestBootLoopUnknownOSDoesNotSuggestRandomMedia(t *testing.T) {
	report := Build(requestFor(ScenarioBootLoop))
	if !hasMediaOption(report.MediaOptions, "identify-os", OptionConditional) || len(report.Checklist) == 0 {
		t.Fatalf("unknown platform should require identification first: %#v", report)
	}
}

func TestBootLoopScenarioValidates(t *testing.T) {
	request := requestFor(ScenarioBootLoop)
	if err := request.Validate(); err != nil {
		t.Fatalf("boot-loop scenario rejected: %v", err)
	}
}

func hasMediaOption(options []MediaOption, id, state string) bool {
	for _, option := range options {
		if option.ID == id && option.State == state {
			return true
		}
	}
	return false
}

func containsChecklist(items []ChecklistItem, id string) bool {
	for _, item := range items {
		if item.ID == id {
			return true
		}
	}
	return false
}
