package diskinventory

import (
	"context"
	"math"
	"strings"
	"errors"
	"testing"
)

func volumeBackingFixture() (PhysicalDiskEnumeration, map[uint32]PhysicalDiskPartitionInventory, string) {
	fingerprint := "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	candidate := PhysicalDiskCandidate{
		DiskNumber: 3,
		Device: PhysicalDevice{
			Name: "PhysicalDrive3", DeviceInstanceID: "windows:physicaldrive:3",
			StableID: fingerprint, IdentitySource: "nvme_nguid", CapacityBytes: 64 << 20,
		},
		BusType: 17, IdentityVerified: true, PhysicalBusSupported: true,
	}
	inventory := PhysicalDiskPartitionInventory{
		Device: candidate.Device, BusType: candidate.BusType,
		LogicalSectorSizeBytes: 512, PhysicalSectorSizeBytes: 4096,
		DiskSizeBytes: 64 << 20,
		PartitionTable: PartitionTable{
			Scheme: PartitionSchemeGPT, Status: PartitionTableValid,
			LogicalSectorSizeBytes: 512, DiskSizeBytes: 64 << 20,
			TotalSectors: (64 << 20) / 512,
			Partitions: []PartitionTableEntry{
				{Number: 1, FirstLBA: 2048, LastLBA: 4095, SizeBytes: 1 << 20},
				{Number: 2, FirstLBA: 8192, LastLBA: 12287, SizeBytes: 2 << 20},
			},
		},
		CollectionStatus: CollectionOK, IdentityVerified: true,
		PhysicalBusSupported: true, ReadOnlyHandle: true,
		ExclusiveAccessProven: false, MutationsApplied: false,
	}
	return PhysicalDiskEnumeration{
			CollectionStatus: CollectionOK,
			Disks:            []PhysicalDiskCandidate{candidate},
			Findings:         []Finding{},
		}, map[uint32]PhysicalDiskPartitionInventory{3: inventory},
		"\\\\?\\Volume{01234567-89ab-cdef-0123-456789abcdef}\\"
}

func backingInspector(inventories map[uint32]PhysicalDiskPartitionInventory) func(context.Context, uint32) (PhysicalDiskPartitionInventory, error) {
	return func(_ context.Context, diskNumber uint32) (PhysicalDiskPartitionInventory, error) {
		inventory, ok := inventories[diskNumber]
		if !ok {
			return PhysicalDiskPartitionInventory{}, ErrPhysicalDiskSelectionNotFound
		}
		return inventory, nil
	}
}

func TestCorrelateWindowsVolumeDiskExtentsRequiresExactFullPartition(t *testing.T) {
	enumeration, inventories, volumeRef := volumeBackingFixture()
	extents := []WindowsVolumeDiskExtent{{DiskNumber: 3, StartingOffset: 1 << 20, ExtentLength: 1 << 20}}
	report := CorrelateWindowsVolumeDiskExtents(context.Background(), volumeRef, extents, enumeration, backingInspector(inventories))
	if report.Status != WindowsVolumeBackingCorrelated || !report.CoverageComplete || report.DisksInspected != 1 {
		t.Fatalf("unexpected backing report: %#v", report)
	}
	match := report.Extents[0]
	if match.Status != WindowsVolumeExtentMatchedUnique || match.DiskFingerprint != enumeration.Disks[0].Device.StableID ||
		match.LogicalSectorSizeBytes != 512 || match.PartitionNumber != 1 || match.PartitionFirstLBA != 2048 || match.PartitionLastLBA != 4095 {
		t.Fatalf("unexpected exact partition match: %#v", match)
	}
	if err := ValidateWindowsVolumeBackingReport(report, volumeRef); err != nil {
		t.Fatalf("valid backing report rejected: %v", err)
	}
	if report.PhysicalReadOnlyProven || report.ExclusiveAccessProven || report.MutationsApplied || report.DiskWritesEnabled {
		t.Fatal("volume backing report overclaimed read-only or mutation guarantees")
	}
}

func TestCorrelateWindowsVolumeDiskExtentsSupportsMultiplePhysicalDisks(t *testing.T) {
	enumeration, inventories, volumeRef := volumeBackingFixture()
	second := enumeration.Disks[0]
	second.DiskNumber = 7
	second.Device.Name = "PhysicalDrive7"
	second.Device.DeviceInstanceID = "windows:physicaldrive:7"
	second.Device.StableID = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	secondInventory := inventories[3]
	secondInventory.Device = second.Device
	enumeration.Disks = append(enumeration.Disks, second)
	inventories[7] = secondInventory
	extents := []WindowsVolumeDiskExtent{
		{DiskNumber: 3, StartingOffset: 1 << 20, ExtentLength: 1 << 20},
		{DiskNumber: 7, StartingOffset: 1 << 20, ExtentLength: 1 << 20},
	}
	report := CorrelateWindowsVolumeDiskExtents(context.Background(), volumeRef, extents, enumeration, backingInspector(inventories))
	if report.Status != WindowsVolumeBackingCorrelated || len(report.Extents) != 2 || report.DisksInspected != 2 {
		t.Fatalf("multi-disk volume was not fully correlated: %#v", report)
	}
	if report.Extents[0].DiskFingerprint == report.Extents[1].DiskFingerprint {
		t.Fatal("multi-disk extents collapsed to one physical identity")
	}
}

func TestCorrelateWindowsVolumeDiskExtentsRejectsPartialPartitionOverlap(t *testing.T) {
	enumeration, inventories, volumeRef := volumeBackingFixture()
	extents := []WindowsVolumeDiskExtent{{DiskNumber: 3, StartingOffset: (1 << 20) + 512, ExtentLength: (1 << 20) - 512}}
	report := CorrelateWindowsVolumeDiskExtents(context.Background(), volumeRef, extents, enumeration, backingInspector(inventories))
	if report.Status != WindowsVolumeBackingPartial || report.CoverageComplete ||
		report.Extents[0].Status != WindowsVolumeExtentUnresolved || report.Extents[0].DiskFingerprint != "" {
		t.Fatalf("partial overlap was incorrectly correlated: %#v", report)
	}
}

func TestCorrelateWindowsVolumeDiskExtentsRejectsIncompleteEnumerationAndIdentityAmbiguity(t *testing.T) {
	enumeration, inventories, volumeRef := volumeBackingFixture()
	enumeration.CollectionStatus = CollectionPartial
	extents := []WindowsVolumeDiskExtent{{DiskNumber: 3, StartingOffset: 1 << 20, ExtentLength: 1 << 20}}
	report := CorrelateWindowsVolumeDiskExtents(context.Background(), volumeRef, extents, enumeration, backingInspector(inventories))
	if report.Status != WindowsVolumeBackingNotCorrelated || len(report.Extents) != 1 || report.Extents[0].DiskFingerprint != "" {
		t.Fatalf("incomplete enumeration was correlated: %#v", report)
	}

	enumeration.CollectionStatus = CollectionOK
	duplicate := enumeration.Disks[0]
	duplicate.DiskNumber = 7
	duplicate.Device.Name = "PhysicalDrive7"
	duplicate.Device.DeviceInstanceID = "windows:physicaldrive:7"
	enumeration.Disks = append(enumeration.Disks, duplicate)
	report = CorrelateWindowsVolumeDiskExtents(context.Background(), volumeRef, extents, enumeration, backingInspector(inventories))
	if report.Status != WindowsVolumeBackingPartial || report.Extents[0].DiskFingerprint != "" {
		t.Fatalf("duplicated physical identity was correlated: %#v", report)
	}
}

func TestCorrelateWindowsVolumeDiskExtentsRejectsOverlapsDuplicatesAndOverflow(t *testing.T) {
	enumeration, inventories, volumeRef := volumeBackingFixture()
	extents := []WindowsVolumeDiskExtent{
		{DiskNumber: 3, StartingOffset: 1 << 20, ExtentLength: 1 << 20},
		{DiskNumber: 3, StartingOffset: (1 << 20) + 512, ExtentLength: 1 << 20},
	}
	report := CorrelateWindowsVolumeDiskExtents(context.Background(), volumeRef, extents, enumeration, backingInspector(inventories))
	if report.Status != WindowsVolumeBackingPartial || report.CoverageComplete {
		t.Fatalf("overlapping extents were accepted: %#v", report)
	}
	extents = []WindowsVolumeDiskExtent{{DiskNumber: 3, StartingOffset: math.MaxUint64 - 10, ExtentLength: 20}}
	report = CorrelateWindowsVolumeDiskExtents(context.Background(), volumeRef, extents, enumeration, backingInspector(inventories))
	if report.Status != WindowsVolumeBackingPartial || report.Extents[0].DiskFingerprint != "" {
		t.Fatalf("overflowing extent was accepted: %#v", report)
	}
}

func TestCorrelateWindowsVolumeDiskExtentsRequiresReadOnlyRevalidation(t *testing.T) {
	enumeration, inventories, volumeRef := volumeBackingFixture()
	inventory := inventories[3]
	inventory.ReadOnlyHandle = false
	inventories[3] = inventory
	extents := []WindowsVolumeDiskExtent{{DiskNumber: 3, StartingOffset: 1 << 20, ExtentLength: 1 << 20}}
	report := CorrelateWindowsVolumeDiskExtents(context.Background(), volumeRef, extents, enumeration, backingInspector(inventories))
	if report.Status != WindowsVolumeBackingPartial || report.Extents[0].DiskFingerprint != "" {
		t.Fatalf("inspection without read-only handle was accepted: %#v", report)
	}
}

func TestValidateWindowsVolumeBackingReportRejectsFalseCorrelatedClaims(t *testing.T) {
	enumeration, inventories, volumeRef := volumeBackingFixture()
	extents := []WindowsVolumeDiskExtent{{DiskNumber: 3, StartingOffset: 1 << 20, ExtentLength: 1 << 20}}
	report := CorrelateWindowsVolumeDiskExtents(context.Background(), volumeRef, extents, enumeration, backingInspector(inventories))
	report.CoverageComplete = false
	if err := ValidateWindowsVolumeBackingReport(report, volumeRef); err == nil {
		t.Fatal("incomplete coverage claimed as correlated")
	}
	report = CorrelateWindowsVolumeDiskExtents(context.Background(), volumeRef, extents, enumeration, backingInspector(inventories))
	report.VolumeRef = volumeRef + "unexpected"
	if err := ValidateWindowsVolumeBackingReport(report, volumeRef); err == nil {
		t.Fatal("volume reference mismatch was accepted")
	}
}

func TestValidateWindowsVolumeBackingReportRechecksByteToLBAArithmetic(t *testing.T) {
	enumeration, inventories, volumeRef := volumeBackingFixture()
	extents := []WindowsVolumeDiskExtent{{DiskNumber: 3, StartingOffset: 1 << 20, ExtentLength: 1 << 20}}
	report := CorrelateWindowsVolumeDiskExtents(context.Background(), volumeRef, extents, enumeration, backingInspector(inventories))
	report.Extents[0].StartingOffset++
	if err := ValidateWindowsVolumeBackingReport(report, volumeRef); err == nil {
		t.Fatal("byte offset that disagrees with the recorded LBA range was accepted")
	}
	report = CorrelateWindowsVolumeDiskExtents(context.Background(), volumeRef, extents, enumeration, backingInspector(inventories))
	report.Extents[0].LogicalSectorSizeBytes = 1024
	if err := ValidateWindowsVolumeBackingReport(report, volumeRef); err == nil {
		t.Fatal("unsupported logical sector size was accepted")
	}
}

func TestCorrelateWindowsVolumeDiskExtentsInspectsOneDiskOnceForMultiplePartitions(t *testing.T) {
	enumeration, inventories, volumeRef := volumeBackingFixture()
	extents := []WindowsVolumeDiskExtent{
		{DiskNumber: 3, StartingOffset: 1 << 20, ExtentLength: 1 << 20},
		{DiskNumber: 3, StartingOffset: 4 << 20, ExtentLength: 2 << 20},
	}
	calls := 0
	inspect := func(ctx context.Context, diskNumber uint32) (PhysicalDiskPartitionInventory, error) {
		calls++
		return backingInspector(inventories)(ctx, diskNumber)
	}
	report := CorrelateWindowsVolumeDiskExtents(context.Background(), volumeRef, extents, enumeration, inspect)
	if report.Status != WindowsVolumeBackingCorrelated || report.DisksInspected != 1 || calls != 1 {
		t.Fatalf("one disk was inspected more than once for its volume extents: calls=%d report=%#v", calls, report)
	}
	if report.Extents[0].PartitionNumber != 1 || report.Extents[1].PartitionNumber != 2 {
		t.Fatalf("volume extents did not preserve their separate partition mappings: %#v", report.Extents)
	}
}

func TestValidateWindowsVolumeBackingReportRejectsOverlappingCorrelatedRanges(t *testing.T) {
	_, _, volumeRef := volumeBackingFixture()
	fingerprint := "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	report := newWindowsVolumeBackingReport(volumeRef)
	report.Status = WindowsVolumeBackingCorrelated
	report.EnumerationStatus = CollectionOK
	report.DisksInspected = 1
	report.CoverageComplete = true
	report.Extents = []WindowsVolumeBackingExtent{
		{
			Index: 0, DiskNumber: 3, StartingOffset: 1 << 20, ExtentLength: 1 << 20,
			Status: WindowsVolumeExtentMatchedUnique, DiskFingerprint: fingerprint,
			PartitionScheme: PartitionSchemeGPT, LogicalSectorSizeBytes: 512,
			PartitionNumber: 1, PartitionFirstLBA: 2048, PartitionLastLBA: 4095,
		},
		{
			Index: 1, DiskNumber: 3, StartingOffset: (1 << 20) + 512, ExtentLength: 4095 * 512,
			Status: WindowsVolumeExtentMatchedUnique, DiskFingerprint: fingerprint,
			PartitionScheme: PartitionSchemeGPT, LogicalSectorSizeBytes: 512,
			PartitionNumber: 2, PartitionFirstLBA: 2049, PartitionLastLBA: 6143,
		},
	}
	if err := ValidateWindowsVolumeBackingReport(report, volumeRef); err == nil {
		t.Fatal("overlapping physical extent ranges were accepted as correlated")
	}
}

func TestCorrelateWindowsVolumeDiskExtentsIgnoresOverflowingPreviousRangeDuringOverlapCheck(t *testing.T) {
	enumeration, inventories, volumeRef := volumeBackingFixture()
	extents := []WindowsVolumeDiskExtent{
		{DiskNumber: 3, StartingOffset: math.MaxUint64 - 10, ExtentLength: 20},
		{DiskNumber: 3, StartingOffset: 1 << 20, ExtentLength: 1 << 20},
	}
	report := CorrelateWindowsVolumeDiskExtents(context.Background(), volumeRef, extents, enumeration, backingInspector(inventories))
	if report.Status != WindowsVolumeBackingPartial || report.CoverageComplete {
		t.Fatalf("invalid previous extent must keep the report partial: %#v", report)
	}
	if report.Extents[0].Status != WindowsVolumeExtentUnresolved ||
		report.Extents[0].DiskFingerprint != "" {
		t.Fatalf("overflowing extent retained a physical match: %#v", report.Extents[0])
	}
	if report.Extents[1].Status != WindowsVolumeExtentMatchedUnique ||
		report.Extents[1].PartitionNumber != 1 {
		t.Fatalf("valid later extent did not retain its exact partition match: %#v", report.Extents[1])
	}
}


func TestValidateWindowsSeparatePartitionVolumeBackings(t *testing.T) {
	enumeration, inventories, sourceRef := volumeBackingFixture()
	destinationRef := strings.Replace(sourceRef, "01234567", "aaaaaaaa", 1)
	source := CorrelateWindowsVolumeDiskExtents(
		context.Background(), sourceRef,
		[]WindowsVolumeDiskExtent{{DiskNumber: 3, StartingOffset: 1 << 20, ExtentLength: 1 << 20}},
		enumeration, backingInspector(inventories),
	)
	destination := CorrelateWindowsVolumeDiskExtents(
		context.Background(), destinationRef,
		[]WindowsVolumeDiskExtent{{DiskNumber: 3, StartingOffset: 4 << 20, ExtentLength: 2 << 20}},
		enumeration, backingInspector(inventories),
	)
	if err := ValidateWindowsSeparatePartitionVolumeBackings(sourceRef, source, destinationRef, destination,
		enumeration.Disks[0].Device.StableID); err != nil {
		t.Fatalf("distinct partition on the same disk was rejected: %v", err)
	}
}

func TestValidateWindowsSeparatePartitionVolumeBackingsRejectsSameVolumeAndSamePartition(t *testing.T) {
	enumeration, inventories, sourceRef := volumeBackingFixture()
	destinationRef := strings.Replace(sourceRef, "01234567", "aaaaaaaa", 1)
	source := CorrelateWindowsVolumeDiskExtents(
		context.Background(), sourceRef,
		[]WindowsVolumeDiskExtent{{DiskNumber: 3, StartingOffset: 1 << 20, ExtentLength: 1 << 20}},
		enumeration, backingInspector(inventories),
	)
	samePartition := CorrelateWindowsVolumeDiskExtents(
		context.Background(), destinationRef,
		[]WindowsVolumeDiskExtent{{DiskNumber: 3, StartingOffset: 1 << 20, ExtentLength: 1 << 20}},
		enumeration, backingInspector(inventories),
	)
	stableID := enumeration.Disks[0].Device.StableID
	if err := ValidateWindowsSeparatePartitionVolumeBackings(sourceRef, source, sourceRef, samePartition, stableID); !errors.Is(err, ErrWindowsVolumePartitionNotSeparate) {
		t.Fatalf("same volume was not rejected: %v", err)
	}
	if err := ValidateWindowsSeparatePartitionVolumeBackings(sourceRef, source, destinationRef, samePartition, stableID); !errors.Is(err, ErrWindowsVolumePartitionNotSeparate) {
		t.Fatalf("same physical partition with another volume reference was not rejected: %v", err)
	}
}

func TestValidateWindowsSeparatePartitionVolumeBackingsRejectsOtherDisk(t *testing.T) {
	enumeration, inventories, sourceRef := volumeBackingFixture()
	destinationRef := strings.Replace(sourceRef, "01234567", "aaaaaaaa", 1)
	source := CorrelateWindowsVolumeDiskExtents(
		context.Background(), sourceRef,
		[]WindowsVolumeDiskExtent{{DiskNumber: 3, StartingOffset: 1 << 20, ExtentLength: 1 << 20}},
		enumeration, backingInspector(inventories),
	)
	second := enumeration.Disks[0]
	second.DiskNumber = 7
	second.Device.Name = "PhysicalDrive7"
	second.Device.DeviceInstanceID = "windows:physicaldrive:7"
	second.Device.StableID = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	secondInventory := inventories[3]
	secondInventory.Device = second.Device
	multiEnumeration := enumeration
	multiEnumeration.Disks = append(append([]PhysicalDiskCandidate(nil), enumeration.Disks...), second)
	multiInventories := map[uint32]PhysicalDiskPartitionInventory{3: inventories[3], 7: secondInventory}
	destination := CorrelateWindowsVolumeDiskExtents(
		context.Background(), destinationRef,
		[]WindowsVolumeDiskExtent{{DiskNumber: 7, StartingOffset: 4 << 20, ExtentLength: 2 << 20}},
		multiEnumeration, backingInspector(multiInventories),
	)
	if err := ValidateWindowsSeparatePartitionVolumeBackings(sourceRef, source, destinationRef, destination,
		enumeration.Disks[0].Device.StableID); !errors.Is(err, ErrWindowsVolumePartitionNotSameDisk) {
		t.Fatalf("destination on another disk was not rejected: %v", err)
	}
}
