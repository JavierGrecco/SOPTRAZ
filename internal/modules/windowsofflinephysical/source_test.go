package windowsofflinephysical

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsoffline"
)

type fakeDiscoverySource struct {
	snapshot windowsoffline.Snapshot
}

func (source fakeDiscoverySource) Snapshot(context.Context) (windowsoffline.Snapshot, error) {
	return source.snapshot, nil
}

func correlatedBacking(volumeRef, fingerprint string) diskinventory.WindowsVolumeBackingReport {
	return diskinventory.WindowsVolumeBackingReport{
		SchemaVersion:     diskinventory.WindowsVolumeBackingSchemaVersion,
		VolumeRef:         volumeRef,
		Status:            diskinventory.WindowsVolumeBackingCorrelated,
		EnumerationStatus: diskinventory.CollectionOK,
		DisksInspected:    1,
		Extents: []diskinventory.WindowsVolumeBackingExtent{{
			Index:                  0,
			DiskNumber:             2,
			StartingOffset:         1 << 20,
			ExtentLength:           1 << 20,
			Status:                 diskinventory.WindowsVolumeExtentMatchedUnique,
			DiskFingerprint:        fingerprint,
			PartitionScheme:        diskinventory.PartitionSchemeGPT,
			LogicalSectorSizeBytes: 512,
			PartitionNumber:        1,
			PartitionFirstLBA:      2048,
			PartitionLastLBA:       4095,
		}},
		CoverageComplete:       true,
		MutationsApplied:       false,
		DiskWritesEnabled:      false,
		PhysicalReadOnlyProven: false,
		ExclusiveAccessProven:  false,
		ToolsInvoked:           false,
		Findings:               []diskinventory.Finding{},
	}
}

func TestNewSourceAttachesBackingByVolumeGUIDAndRejectsMismatchedReport(t *testing.T) {
	first := "\\\\?\\Volume{01234567-89ab-cdef-0123-456789abcdef}\\"
	second := "\\\\?\\Volume{aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee}\\"
	base := fakeDiscoverySource{snapshot: windowsoffline.Snapshot{
		CollectionStatus: windowsoffline.StatusAvailable,
		Volumes: []windowsoffline.Volume{
			{Ref: first, FileSystem: "NTFS", InspectionStatus: windowsoffline.VolumeAvailable},
			{Ref: second, FileSystem: "NTFS", InspectionStatus: windowsoffline.VolumeAvailable},
		},
	}}
	calls := 0
	source := NewSource(base, func(_ context.Context, refs []string) []diskinventory.WindowsVolumeBackingReport {
		calls++
		if len(refs) != 2 || refs[0] != first || refs[1] != second {
			t.Fatalf("unexpected Volume GUID list: %#v", refs)
		}
		valid := correlatedBacking(first, "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
		mismatched := correlatedBacking("Volume{unexpected}", "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")
		return []diskinventory.WindowsVolumeBackingReport{valid, mismatched}
	})
	snapshot, err := source.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("decorated snapshot failed: %v", err)
	}
	if calls != 1 {
		t.Fatalf("physical backing inspector called %d times, want one", calls)
	}
	if snapshot.CollectionStatus != windowsoffline.StatusPartial {
		t.Fatalf("mismatched backing should downgrade snapshot coverage: %#v", snapshot)
	}
	if len(snapshot.Volumes) != 2 || len(snapshot.Volumes[0].PhysicalBacking) == 0 {
		t.Fatalf("valid Volume GUID backing was not attached: %#v", snapshot.Volumes)
	}
	var retained diskinventory.WindowsVolumeBackingReport
	if err := json.Unmarshal(snapshot.Volumes[0].PhysicalBacking, &retained); err != nil ||
		retained.VolumeRef != first || retained.Status != diskinventory.WindowsVolumeBackingCorrelated {
		t.Fatalf("attached backing did not preserve its exact Volume GUID: %#v err=%v", retained, err)
	}
	if len(snapshot.Volumes[1].PhysicalBacking) != 0 {
		t.Fatalf("report for another Volume GUID was attached: %#v", snapshot.Volumes[1])
	}
	if len(snapshot.Warnings) == 0 || snapshot.Warnings[len(snapshot.Warnings)-1].Code != "windows_volume_backing_report_missing" {
		t.Fatalf("missing backing report was not exposed as a warning: %#v", snapshot.Warnings)
	}
}

func TestNewSourcePreservesPartialBackingAndDoesNotClaimCompleteSnapshot(t *testing.T) {
	volume := "\\\\?\\Volume{01234567-89ab-cdef-0123-456789abcdef}\\"
	base := fakeDiscoverySource{snapshot: windowsoffline.Snapshot{
		CollectionStatus: windowsoffline.StatusAvailable,
		Volumes:          []windowsoffline.Volume{{Ref: volume, FileSystem: "NTFS", InspectionStatus: windowsoffline.VolumeAvailable}},
	}}
	partial := correlatedBacking(volume, "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	partial.Status = diskinventory.WindowsVolumeBackingPartial
	partial.CoverageComplete = false
	partial.Extents[0].Status = diskinventory.WindowsVolumeExtentUnresolved
	partial.Extents[0].DiskFingerprint = ""
	partial.Extents[0].PartitionScheme = ""
	partial.Extents[0].LogicalSectorSizeBytes = 0
	partial.Extents[0].PartitionNumber = 0
	partial.Extents[0].PartitionFirstLBA = 0
	partial.Extents[0].PartitionLastLBA = 0
	source := NewSource(base, func(context.Context, []string) []diskinventory.WindowsVolumeBackingReport {
		return []diskinventory.WindowsVolumeBackingReport{partial}
	})
	snapshot, err := source.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("decorated snapshot failed: %v", err)
	}
	if snapshot.CollectionStatus != windowsoffline.StatusPartial || len(snapshot.Volumes[0].PhysicalBacking) == 0 {
		t.Fatalf("partial extent evidence must be retained but marked partial: %#v", snapshot)
	}
}

func TestNewSourceRejectsDuplicateTopologyReportsForTheSameVolume(t *testing.T) {
	volume := "\\\\?\\Volume{01234567-89ab-cdef-0123-456789abcdef}\\"
	base := fakeDiscoverySource{snapshot: windowsoffline.Snapshot{
		CollectionStatus: windowsoffline.StatusAvailable,
		Volumes:          []windowsoffline.Volume{{Ref: volume, FileSystem: "NTFS", InspectionStatus: windowsoffline.VolumeAvailable}},
	}}
	first := correlatedBacking(volume, "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	second := correlatedBacking(volume, "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")
	source := NewSource(base, func(context.Context, []string) []diskinventory.WindowsVolumeBackingReport {
		return []diskinventory.WindowsVolumeBackingReport{first, second}
	})
	snapshot, err := source.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("decorated snapshot failed: %v", err)
	}
	if len(snapshot.Volumes[0].PhysicalBacking) != 0 || snapshot.CollectionStatus != windowsoffline.StatusPartial {
		t.Fatalf("duplicate backing reports must remain unlinked: %#v", snapshot)
	}
	found := false
	for _, warning := range snapshot.Warnings {
		if warning.Code == "windows_volume_backing_report_ambiguous" {
			found = true
		}
	}
	if !found {
		t.Fatalf("duplicate report warning not emitted: %#v", snapshot.Warnings)
	}
}
