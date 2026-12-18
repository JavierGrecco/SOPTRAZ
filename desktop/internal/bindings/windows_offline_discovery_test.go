package bindings

import (
	"context"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsoffline"
	"github.com/wailsapp/wails/v3/pkg/application"
)

type fakeWindowsOfflineSource struct {
	snapshot windowsoffline.Snapshot
	calls    int
}

func (source *fakeWindowsOfflineSource) Snapshot(context.Context) (windowsoffline.Snapshot, error) {
	source.calls++
	return source.snapshot, nil
}

func startWindowsOfflineBinding(t *testing.T, source windowsoffline.Source) *WindowsOfflineDiscoveryBinding {
	t.Helper()
	binding := NewWindowsOfflineDiscoveryBindingWithSource(source)
	if err := binding.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	return binding
}

func TestWindowsOfflineDiscoveryBindingRequiresStartup(t *testing.T) {
	binding := NewWindowsOfflineDiscoveryBindingWithSource(&fakeWindowsOfflineSource{})
	if _, err := binding.GetWindowsOfflineDiscoveryReport(); err != ErrBindingNotStarted {
		t.Fatalf("error = %v, want %v", err, ErrBindingNotStarted)
	}
}

func TestWindowsOfflineDiscoveryBindingReturnsReadOnlySnapshot(t *testing.T) {
	ref := "\\\\?\\Volume{01234567-89ab-cdef-0123-456789abcdef}\\"
	source := &fakeWindowsOfflineSource{snapshot: windowsoffline.Snapshot{
		CollectionStatus: windowsoffline.StatusPartial,
		InspectedVolumes: 1,
		Volumes: []windowsoffline.Volume{{
			Ref: ref, FileSystem: "NTFS",
			DriveLetters: []string{"E:"}, InspectionStatus: windowsoffline.VolumeAvailable,
		}},
		Installations: []windowsoffline.Installation{{
			VolumeRef: ref, WindowsDirectory: "Windows",
			SystemHivePresent: true, SoftwareHivePresent: true,
		}},
		Warnings: []windowsoffline.Warning{{
			Code: "root_limited", Message: "El recorrido alcanzó su límite.",
		}},
	}}
	binding := startWindowsOfflineBinding(t, source)
	report, err := binding.GetWindowsOfflineDiscoveryReport()
	if err != nil {
		t.Fatal(err)
	}
	if source.calls != 1 || report.Status != windowsoffline.StatusPartial ||
		report.VolumeCount != 1 || report.InstallationCount != 1 {
		t.Fatalf("unexpected discovery report: calls=%d report=%+v", source.calls, report)
	}
	if report.Installations[0].Status != windowsoffline.InstallCandidate {
		t.Fatalf("installation status = %q, want candidate", report.Installations[0].Status)
	}
	if report.MutationsApplied || report.DiskWritesEnabled || report.ToolsInvoked {
		t.Fatalf("desktop discovery enabled a mutating capability: %+v", report)
	}
	if err := binding.ServiceShutdown(); err != nil {
		t.Fatal(err)
	}
	if _, err := binding.GetWindowsOfflineDiscoveryReport(); err != ErrBindingNotStarted {
		t.Fatalf("after shutdown error = %v, want %v", err, ErrBindingNotStarted)
	}
}

func TestWindowsOfflineDiscoveryBindingKeepsUnavailableSourceExplicit(t *testing.T) {
	binding := startWindowsOfflineBinding(t, nil)
	report, err := binding.GetWindowsOfflineDiscoveryReport()
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != windowsoffline.StatusUnavailable || len(report.Warnings) == 0 {
		t.Fatalf("unavailable source must be explicit: %+v", report)
	}
	if report.MutationsApplied || report.DiskWritesEnabled || report.ToolsInvoked {
		t.Fatalf("unavailable source must remain non-mutating: %+v", report)
	}
}

func TestWindowsOfflineDiscoveryBindingRevalidatesSelection(t *testing.T) {
	ref := "\\\\?\\Volume{01234567-89ab-cdef-0123-456789abcdef}\\"
	source := &fakeWindowsOfflineSource{snapshot: windowsoffline.Snapshot{
		CollectionStatus: windowsoffline.StatusAvailable,
		InspectedVolumes: 1,
		Volumes: []windowsoffline.Volume{{
			Ref:        ref,
			FileSystem: "NTFS", DriveLetters: []string{"E:"},
			InspectionStatus: windowsoffline.VolumeAvailable,
		}},
		Installations: []windowsoffline.Installation{{
			VolumeRef: ref, WindowsDirectory: "Windows",
			SystemHivePresent: true, SoftwareHivePresent: true,
			KernelImagePresent: true, CoreLibraryPresent: true,
		}},
	}}
	binding := startWindowsOfflineBinding(t, source)
	inventory, err := binding.GetWindowsOfflineDiscoveryReport()
	if err != nil {
		t.Fatal(err)
	}
	if inventory.InstallationCount != 1 {
		t.Fatalf("expected one candidate, got %d", inventory.InstallationCount)
	}
	selected, err := binding.SelectWindowsOfflineInstallation(inventory.Installations[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if !selected.Selected || selected.Installation.ID != inventory.Installations[0].ID ||
		selected.Volume.Ref != ref || selected.Status != windowsoffline.StatusAvailable {
		t.Fatalf("selection was not revalidated: %+v", selected)
	}
	if source.calls != 2 {
		t.Fatalf("selection did not rescan current volumes, calls=%d", source.calls)
	}
	if selected.MutationsApplied || selected.DiskWritesEnabled || selected.ToolsInvoked {
		t.Fatalf("selection enabled a mutating capability: %+v", selected)
	}
}

func TestWindowsOfflineDiscoveryBindingRejectsStaleSelection(t *testing.T) {
	source := &fakeWindowsOfflineSource{snapshot: windowsoffline.Snapshot{
		CollectionStatus: windowsoffline.StatusAvailable,
		Volumes: []windowsoffline.Volume{{
			Ref:        "\\\\?\\Volume{01234567-89ab-cdef-0123-456789abcdef}\\",
			FileSystem: "NTFS", InspectionStatus: windowsoffline.VolumeAvailable,
		}},
	}}
	binding := startWindowsOfflineBinding(t, source)
	selected, err := binding.SelectWindowsOfflineInstallation("win-0000000000000000000000000000000000000000000000000000000000000000")
	if err != nil {
		t.Fatal(err)
	}
	if selected.Selected || selected.Status != windowsoffline.StatusUnavailable || len(selected.Warnings) == 0 {
		t.Fatalf("stale selection was not rejected: %+v", selected)
	}
}

type fakeWindowsOfflineRegistrySource struct {
	errs  map[string]error
	calls []string
}

func (source *fakeWindowsOfflineRegistrySource) CaptureRegistryHiveSnapshot(
	_ context.Context, _ windowsoffline.Installation, hive string,
) (*windowsoffline.RegistryHiveSnapshot, error) {
	source.calls = append(source.calls, hive)
	return nil, source.errs[hive]
}

func TestWindowsOfflineDiscoveryBindingReadsOnlyTheTwoAllowlistedHives(t *testing.T) {
	ref := "\\\\?\\Volume{01234567-89ab-cdef-0123-456789abcdef}\\"
	discovery := &fakeWindowsOfflineSource{snapshot: windowsoffline.Snapshot{
		CollectionStatus: windowsoffline.StatusAvailable,
		InspectedVolumes: 1,
		Volumes: []windowsoffline.Volume{{
			Ref: ref, FileSystem: "NTFS", InspectionStatus: windowsoffline.VolumeAvailable,
		}},
		Installations: []windowsoffline.Installation{{
			VolumeRef: ref, WindowsDirectory: "Windows",
			SystemHivePresent: true, SoftwareHivePresent: true,
			KernelImagePresent: true, CoreLibraryPresent: true,
		}},
	}}
	hives := &fakeWindowsOfflineRegistrySource{errs: map[string]error{
		"SOFTWARE": windowsoffline.ErrRegistryHiveSnapshotUnsupported,
		"SYSTEM":   windowsoffline.ErrRegistryHiveSnapshotUnsupported,
	}}
	binding := NewWindowsOfflineDiscoveryBindingWithSources(discovery, hives)
	if err := binding.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	inventory, err := binding.GetWindowsOfflineDiscoveryReport()
	if err != nil || inventory.InstallationCount != 1 {
		t.Fatalf("inventory = %+v err=%v", inventory, err)
	}
	report, err := binding.ReadWindowsOfflineRegistryMetadata(inventory.Installations[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if !report.Selection.Selected || report.Status != windowsoffline.RegistryMetadataUnsupported {
		t.Fatalf("metadata report = %+v", report)
	}
	if discovery.calls != 2 || len(hives.calls) != 2 ||
		hives.calls[0] != "SOFTWARE" || hives.calls[1] != "SYSTEM" {
		t.Fatalf("discovery calls=%d hive calls=%v", discovery.calls, hives.calls)
	}
	if report.MutationsApplied || report.DiskWritesEnabled || report.ToolsInvoked {
		t.Fatalf("read-only binding advertised mutations: %+v", report)
	}
}

func TestWindowsOfflineDiscoveryBindingDoesNotReadHivesForStaleSelection(t *testing.T) {
	ref := "\\\\?\\Volume{01234567-89ab-cdef-0123-456789abcdef}\\"
	discovery := &fakeWindowsOfflineSource{snapshot: windowsoffline.Snapshot{
		CollectionStatus: windowsoffline.StatusAvailable,
		Volumes: []windowsoffline.Volume{{
			Ref: ref, FileSystem: "NTFS", InspectionStatus: windowsoffline.VolumeAvailable,
		}},
	}}
	hives := &fakeWindowsOfflineRegistrySource{}
	binding := NewWindowsOfflineDiscoveryBindingWithSources(discovery, hives)
	if err := binding.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	report, err := binding.ReadWindowsOfflineRegistryMetadata("win-0000000000000000000000000000000000000000000000000000000000000000")
	if err != nil {
		t.Fatal(err)
	}
	if report.Selection.Selected || len(hives.calls) != 0 || report.Status != windowsoffline.RegistryMetadataUnavailable {
		t.Fatalf("stale selection read a hive: %+v calls=%v", report, hives.calls)
	}
}

type fakeWindowsOfflineEVTXStagingSource struct {
	called       bool
	installation windowsoffline.Installation
	channel      string
	err          error
}

func (source *fakeWindowsOfflineEVTXStagingSource) Stage(
	_ context.Context,
	installation windowsoffline.Installation,
	channel string,
) (*windowsoffline.EVTXStagedFile, error) {
	source.called = true
	source.installation = installation
	source.channel = channel
	return nil, source.err
}

type fakeWindowsOfflineEVTXProbeSource struct {
	called bool
}

func (source *fakeWindowsOfflineEVTXProbeSource) ProbeStaged(
	context.Context,
	*windowsoffline.EVTXStagedFile,
) windowsoffline.EVTXProbeReport {
	source.called = true
	return windowsoffline.EVTXProbeReport{Status: windowsoffline.EVTXProbeAvailable}
}

func TestWindowsOfflineDiscoveryBindingStagesOnlyAfterRevalidatingSelection(t *testing.T) {
	ref := "\\\\?\\Volume{01234567-89ab-cdef-0123-456789abcdef}\\"
	installation := windowsoffline.Installation{
		VolumeRef: ref, WindowsDirectory: "Windows",
		SystemHivePresent: true, SoftwareHivePresent: true,
		KernelImagePresent: true, CoreLibraryPresent: true,
	}
	discovery := &fakeWindowsOfflineSource{snapshot: windowsoffline.Snapshot{
		CollectionStatus: windowsoffline.StatusAvailable,
		InspectedVolumes: 1,
		Volumes: []windowsoffline.Volume{{
			Ref: ref, FileSystem: "NTFS", DriveLetters: []string{"E:"},
			InspectionStatus: windowsoffline.VolumeAvailable,
		}},
		Installations: []windowsoffline.Installation{installation},
	}}
	stage := &fakeWindowsOfflineEVTXStagingSource{err: windowsoffline.ErrEVTXStagingUnsupported}
	probe := &fakeWindowsOfflineEVTXProbeSource{}
	binding := NewWindowsOfflineDiscoveryBindingWithEVTXSources(
		discovery, &fakeWindowsOfflineRegistrySource{}, stage, probe,
	)
	if err := binding.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	inventory, err := binding.GetWindowsOfflineDiscoveryReport()
	if err != nil || inventory.InstallationCount != 1 {
		t.Fatalf("inventory = %+v err=%v", inventory, err)
	}
	report, err := binding.ProbeWindowsOfflineEVTX(inventory.Installations[0].ID, " system ")
	if err != nil {
		t.Fatal(err)
	}
	if !report.Selection.Selected || report.Selection.Installation.VolumeRef != ref {
		t.Fatalf("selected installation was not revalidated: %+v", report.Selection)
	}
	if discovery.calls != 2 {
		t.Fatalf("offline installation was not re-enumerated, calls=%d", discovery.calls)
	}
	if !stage.called || stage.channel != windowsoffline.EVTXChannelSystem ||
		stage.installation.VolumeRef != ref || stage.installation.WindowsDirectory != "Windows" {
		t.Fatalf("unexpected staging request: %+v", stage)
	}
	if probe.called {
		t.Fatal("Event Log API was invoked without a staged copy")
	}
	if report.Status != windowsoffline.EVTXProbeUnsupported ||
		report.DiskWritesEnabled || report.SourceVolumeWritesEnabled ||
		report.StagingCopyCreated || report.MutationsApplied || report.ToolsInvoked {
		t.Fatalf("unsupported staging did not fail closed: %+v", report)
	}
}

func TestWindowsOfflineDiscoveryBindingRejectsUnlistedEVTXChannel(t *testing.T) {
	discovery := &fakeWindowsOfflineSource{}
	stage := &fakeWindowsOfflineEVTXStagingSource{}
	probe := &fakeWindowsOfflineEVTXProbeSource{}
	binding := NewWindowsOfflineDiscoveryBindingWithEVTXSources(
		discovery, &fakeWindowsOfflineRegistrySource{}, stage, probe,
	)
	if err := binding.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	report, err := binding.ProbeWindowsOfflineEVTX(
		"win-0000000000000000000000000000000000000000000000000000000000000000",
		"Security",
	)
	if err != nil {
		t.Fatal(err)
	}
	if discovery.calls != 0 || stage.called || probe.called {
		t.Fatal("unlisted EVTX channel reached discovery, staging or Event Log")
	}
	if report.Status != windowsoffline.EVTXProbeUnavailable || len(report.Warnings) == 0 {
		t.Fatalf("unlisted channel was not rejected explicitly: %+v", report)
	}
}

func TestWindowsOfflineDiscoveryEVTXRequiresStartup(t *testing.T) {
	binding := NewWindowsOfflineDiscoveryBinding()
	if _, err := binding.ProbeWindowsOfflineEVTX(
		"win-0000000000000000000000000000000000000000000000000000000000000000",
		"System",
	); err != ErrBindingNotStarted {
		t.Fatalf("error = %v, want %v", err, ErrBindingNotStarted)
	}
}
