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
