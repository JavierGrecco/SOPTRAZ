package windowsoffline

import (
	"context"
	"errors"
	"testing"
)

type fakeRegistryHiveSnapshotSource struct {
	snapshot     *RegistryHiveSnapshot
	err          error
	called       bool
	installation Installation
	hive         string
}

func (source *fakeRegistryHiveSnapshotSource) CaptureRegistryHiveSnapshot(
	_ context.Context,
	installation Installation,
	hive string,
) (*RegistryHiveSnapshot, error) {
	source.called = true
	source.installation = installation
	source.hive = hive
	return source.snapshot, source.err
}

func selectedMetadataFixtures() (*fakeSource, Installation, string) {
	installation := Installation{
		VolumeRef: testVolumeRef, WindowsDirectory: "Windows",
		SystemHivePresent: true, SoftwareHivePresent: true,
		KernelImagePresent: true, CoreLibraryPresent: true,
	}
	discovery := &fakeSource{snapshot: Snapshot{
		CollectionStatus: StatusAvailable,
		InspectedVolumes: 1,
		Volumes: []Volume{{
			Ref: testVolumeRef, FileSystem: "NTFS",
			InspectionStatus: VolumeAvailable,
		}},
		Installations: []Installation{installation},
	}}
	return discovery, installation, stableInstallationID(installation)
}

func TestReadSelectedRegistryMetadataRevalidatesAndCapturesAllowlistedHive(t *testing.T) {
	discovery, installation, selectionID := selectedMetadataFixtures()
	snapshot := snapshotFixture(t, buildSoftwareMetadataFixture())
	source := &fakeRegistryHiveSnapshotSource{snapshot: snapshot}

	report := ReadSelectedRegistryMetadata(context.Background(), discovery, source, selectionID, "SOFTWARE")
	if !discovery.called || !source.called {
		t.Fatal("installation discovery or hive capture was skipped")
	}
	if !report.Selection.Selected || report.Status != RegistryMetadataAvailable {
		t.Fatalf("selection or metadata status unexpected: %+v", report)
	}
	if source.installation.VolumeRef != installation.VolumeRef ||
		source.installation.WindowsDirectory != installation.WindowsDirectory ||
		source.hive != "SOFTWARE" {
		t.Fatalf("capture source received unexpected selection: %+v / %q", source.installation, source.hive)
	}
	if report.Metadata.SnapshotSHA256 == "" || report.MutationsApplied || report.DiskWritesEnabled || report.ToolsInvoked {
		t.Fatalf("report missing evidence or violates read-only contract: %+v", report)
	}
	if snapshot.Size() != 0 {
		t.Fatalf("consumed snapshot retained %d bytes", snapshot.Size())
	}
	if _, ok := snapshot.VerifiedSHA256(); ok {
		t.Fatal("consumed snapshot retained digest")
	}
}

func TestReadSelectedRegistryMetadataDoesNotCaptureStaleSelection(t *testing.T) {
	discovery, _, selectionID := selectedMetadataFixtures()
	discovery.snapshot.Installations = nil
	source := &fakeRegistryHiveSnapshotSource{snapshot: snapshotFixture(t, buildSoftwareMetadataFixture())}

	report := ReadSelectedRegistryMetadata(context.Background(), discovery, source, selectionID, "SOFTWARE")
	if source.called || report.Selection.Selected || report.Status != RegistryMetadataUnavailable {
		t.Fatalf("stale selection triggered a hive capture: %+v", report)
	}
}

func TestReadSelectedRegistryMetadataKeepsUnsupportedSourceExplicit(t *testing.T) {
	discovery, _, selectionID := selectedMetadataFixtures()
	source := &fakeRegistryHiveSnapshotSource{err: ErrRegistryHiveSnapshotUnsupported}

	report := ReadSelectedRegistryMetadata(context.Background(), discovery, source, selectionID, "SOFTWARE")
	if !source.called || report.Status != RegistryMetadataUnsupported {
		t.Fatalf("unsupported source was disguised as an empty hive: %+v", report)
	}
}

func TestReadSelectedRegistryMetadataFailsClosedWhenCaptureIsCanceled(t *testing.T) {
	discovery, _, selectionID := selectedMetadataFixtures()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	source := &fakeRegistryHiveSnapshotSource{snapshot: snapshotFixture(t, buildSoftwareMetadataFixture())}

	report := ReadSelectedRegistryMetadata(ctx, discovery, source, selectionID, "SOFTWARE")
	if source.called || report.Selection.Selected || report.Status != RegistryMetadataUnavailable {
		t.Fatalf("canceled selection proceeded to capture: %+v", report)
	}
}

func TestReadSelectedRegistryMetadataReportsCaptureFailureWithoutFallback(t *testing.T) {
	discovery, _, selectionID := selectedMetadataFixtures()
	source := &fakeRegistryHiveSnapshotSource{err: errors.New("native open denied")}

	report := ReadSelectedRegistryMetadata(context.Background(), discovery, source, selectionID, "SYSTEM")
	if !source.called || report.Status != RegistryMetadataUnavailable || len(report.Warnings) == 0 {
		t.Fatalf("capture failure was not surfaced safely: %+v", report)
	}
	if report.Metadata.StructuralStatus != RegistryHiveUnavailable {
		t.Fatalf("failed capture must not be reported as a clean hive: %+v", report.Metadata)
	}
}
