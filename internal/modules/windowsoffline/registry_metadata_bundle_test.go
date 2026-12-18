package windowsoffline

import (
	"context"
	"errors"
	"testing"
)

type registryMetadataBundleSource struct {
	snapshots        map[string]*RegistryHiveSnapshot
	errors           map[string]error
	calls            []string
	cancelAfterFirst context.CancelFunc
}

func (source *registryMetadataBundleSource) CaptureRegistryHiveSnapshot(
	_ context.Context,
	_ Installation,
	hive string,
) (*RegistryHiveSnapshot, error) {
	source.calls = append(source.calls, hive)
	if err := source.errors[hive]; err != nil {
		return nil, err
	}
	snapshot := source.snapshots[hive]
	if len(source.calls) == 1 && source.cancelAfterFirst != nil {
		source.cancelAfterFirst()
	}
	return snapshot, nil
}

func TestReadSelectedRegistryMetadataBundleReadsBothAllowlists(t *testing.T) {
	discovery, installation, selectionID := selectedMetadataFixtures()
	source := &registryMetadataBundleSource{snapshots: map[string]*RegistryHiveSnapshot{
		"SOFTWARE": snapshotFixture(t, buildSoftwareMetadataFixture()),
		"SYSTEM":   snapshotFixture(t, buildSystemMetadataFixture()),
	}}
	report := ReadSelectedRegistryMetadataBundle(context.Background(), discovery, source, selectionID)
	if !report.Selection.Selected || report.Status != RegistryMetadataAvailable {
		t.Fatalf("unexpected bundle status: %+v", report)
	}
	if len(source.calls) != 2 || source.calls[0] != "SOFTWARE" || source.calls[1] != "SYSTEM" {
		t.Fatalf("hive acquisition order = %v", source.calls)
	}
	if report.Selection.Installation.VolumeRef != installation.VolumeRef ||
		report.Selection.Installation.WindowsDirectory != installation.WindowsDirectory {
		t.Fatalf("bundle selection changed: %+v", report.Selection)
	}
	product, ok := metadataField(report.Software, "ProductName")
	if !ok || product.State != RegistryMetadataPresent || product.StringValue != "Windows 11 Pro" {
		t.Fatalf("SOFTWARE allowlist field missing: %+v", product)
	}
	current, ok := metadataField(report.System, "Current")
	if !ok || current.State != RegistryMetadataPresent || current.DWordValue == nil || *current.DWordValue != 1 {
		t.Fatalf("SYSTEM allowlist field missing: %+v", current)
	}
	if report.MutationsApplied || report.DiskWritesEnabled || report.ToolsInvoked ||
		report.Software.MutationsApplied || report.System.MutationsApplied {
		t.Fatal("bundle must remain strictly read-only")
	}
	for hive, snapshot := range source.snapshots {
		if snapshot.Size() != 0 {
			t.Errorf("%s snapshot retained %d bytes after report", hive, snapshot.Size())
		}
		if _, ok := snapshot.VerifiedSHA256(); ok {
			t.Errorf("%s snapshot retained digest after report", hive)
		}
	}
}

func TestReadSelectedRegistryMetadataBundleKeepsDirtyHiveNotReadAndOtherHiveAvailable(t *testing.T) {
	discovery, _, selectionID := selectedMetadataFixtures()
	dirty := buildSoftwareMetadataFixture()
	dirty[0x08]++
	source := &registryMetadataBundleSource{snapshots: map[string]*RegistryHiveSnapshot{
		"SOFTWARE": snapshotFixture(t, dirty),
		"SYSTEM":   snapshotFixture(t, buildSystemMetadataFixture()),
	}}
	report := ReadSelectedRegistryMetadataBundle(context.Background(), discovery, source, selectionID)
	if report.Status != RegistryMetadataPartial || report.Software.StructuralStatus != RegistryHiveDirtyUnreplayed {
		t.Fatalf("dirty SOFTWARE hive did not produce partial bundle: %+v", report)
	}
	for _, field := range report.Software.Fields {
		if field.State != RegistryMetadataNotRead {
			t.Errorf("dirty SOFTWARE exposed %s: %+v", field.Name, field)
		}
	}
	if report.System.Status != RegistryMetadataAvailable {
		t.Fatalf("valid SYSTEM hive should remain available: %+v", report.System)
	}
}

func TestReadSelectedRegistryMetadataBundleRejectsStaleSelectionBeforeCapture(t *testing.T) {
	discovery, _, selectionID := selectedMetadataFixtures()
	discovery.snapshot.Installations = nil
	source := &registryMetadataBundleSource{snapshots: map[string]*RegistryHiveSnapshot{
		"SOFTWARE": snapshotFixture(t, buildSoftwareMetadataFixture()),
		"SYSTEM":   snapshotFixture(t, buildSystemMetadataFixture()),
	}}
	report := ReadSelectedRegistryMetadataBundle(context.Background(), discovery, source, selectionID)
	if report.Selection.Selected || report.Status != RegistryMetadataUnavailable || len(source.calls) != 0 {
		t.Fatalf("stale selection reached hive reader: %+v calls=%v", report, source.calls)
	}
}

func TestReadSelectedRegistryMetadataBundleReportsOneHiveFailureWithoutFallback(t *testing.T) {
	discovery, _, selectionID := selectedMetadataFixtures()
	source := &registryMetadataBundleSource{
		snapshots: map[string]*RegistryHiveSnapshot{
			"SYSTEM": snapshotFixture(t, buildSystemMetadataFixture()),
		},
		errors: map[string]error{"SOFTWARE": errors.New("file access denied")},
	}
	report := ReadSelectedRegistryMetadataBundle(context.Background(), discovery, source, selectionID)
	if report.Status != RegistryMetadataPartial || report.Software.Status != RegistryMetadataUnavailable ||
		report.System.Status != RegistryMetadataAvailable {
		t.Fatalf("one hive failure should preserve the independently valid report: %+v", report)
	}
	if report.Software.SnapshotSHA256 != "" || report.Software.StructuralStatus != RegistryHiveUnavailable {
		t.Fatalf("failed hive was reported as captured: %+v", report.Software)
	}
}

func TestReadSelectedRegistryMetadataBundleReportsUnsupportedPlatform(t *testing.T) {
	discovery, _, selectionID := selectedMetadataFixtures()
	source := &registryMetadataBundleSource{errors: map[string]error{
		"SOFTWARE": ErrRegistryHiveSnapshotUnsupported,
		"SYSTEM":   ErrRegistryHiveSnapshotUnsupported,
	}}
	report := ReadSelectedRegistryMetadataBundle(context.Background(), discovery, source, selectionID)
	if report.Status != RegistryMetadataUnsupported ||
		report.Software.Status != RegistryMetadataUnsupported ||
		report.System.Status != RegistryMetadataUnsupported {
		t.Fatalf("unsupported platform was disguised: %+v", report)
	}
}

func TestReadSelectedRegistryMetadataBundleStopsAfterCancellationBetweenHives(t *testing.T) {
	discovery, _, selectionID := selectedMetadataFixtures()
	ctx, cancel := context.WithCancel(context.Background())
	source := &registryMetadataBundleSource{
		snapshots: map[string]*RegistryHiveSnapshot{
			"SOFTWARE": snapshotFixture(t, buildSoftwareMetadataFixture()),
			"SYSTEM":   snapshotFixture(t, buildSystemMetadataFixture()),
		},
		cancelAfterFirst: cancel,
	}

	report := ReadSelectedRegistryMetadataBundle(ctx, discovery, source, selectionID)
	if report.Software.Status != RegistryMetadataAvailable {
		t.Fatalf("first hive should retain its completed result: %+v", report.Software)
	}
	if report.System.Status != RegistryMetadataUnavailable {
		t.Fatalf("second hive should report interruption: %+v", report.System)
	}
	if len(source.calls) != 1 || source.calls[0] != "SOFTWARE" {
		t.Fatalf("canceled bundle continued opening hives: %v", source.calls)
	}
	if report.Status != RegistryMetadataPartial {
		t.Fatalf("canceled partial bundle status = %q, want partial", report.Status)
	}
	if source.snapshots["SOFTWARE"].Size() != 0 {
		t.Fatal("completed SOFTWARE snapshot was not wiped after parsing")
	}
	for _, warning := range report.System.Warnings {
		if warning.Code == "registry_metadata_capture_interrupted" {
			return
		}
	}
	t.Fatalf("second hive interruption warning missing: %+v", report.System.Warnings)
}
