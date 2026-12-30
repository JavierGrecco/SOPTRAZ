package diskinventory

import (
	"context"
	"testing"
)

func TestEvaluateWindowsRunningSystemDiskRequiresCompleteSinglePhysicalDiskBacking(t *testing.T) {
	enumeration, inventories, volumeRef := volumeBackingFixture()
	backing := CorrelateWindowsVolumeDiskExtents(
		context.Background(),
		volumeRef,
		[]WindowsVolumeDiskExtent{{DiskNumber: 3, StartingOffset: 1 << 20, ExtentLength: 1 << 20}},
		enumeration,
		backingInspector(inventories),
	)
	report := EvaluateWindowsRunningSystemDisk(volumeRef, backing)
	if report.Status != WindowsRunningSystemDiskReady ||
		!report.ReadyForSeparatePhysicalDiskExport ||
		report.SourcePhysicalDiskStableID != enumeration.Disks[0].Device.StableID ||
		report.PhysicalDiskCount != 1 || report.ExtentCount != 1 ||
		report.MutationsApplied || report.DiskWritesEnabled ||
		report.PhysicalReadOnlyProven || report.ExclusiveAccessProven {
		t.Fatalf("unexpected ready system-disk report: %#v", report)
	}
	if err := ValidateWindowsRunningSystemDiskReport(report, volumeRef); err != nil {
		t.Fatalf("valid system-disk report rejected: %v", err)
	}
}

func TestEvaluateWindowsRunningSystemDiskBlocksMultiDiskVolume(t *testing.T) {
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
	backing := CorrelateWindowsVolumeDiskExtents(
		context.Background(),
		volumeRef,
		[]WindowsVolumeDiskExtent{
			{DiskNumber: 3, StartingOffset: 1 << 20, ExtentLength: 1 << 20},
			{DiskNumber: 7, StartingOffset: 1 << 20, ExtentLength: 1 << 20},
		},
		enumeration,
		backingInspector(inventories),
	)
	if backing.Status != WindowsVolumeBackingCorrelated {
		t.Fatalf("fixture should have fully correlated two-disk backing: %#v", backing)
	}
	report := EvaluateWindowsRunningSystemDisk(volumeRef, backing)
	if report.Status != WindowsRunningSystemDiskBlocked ||
		report.ReadyForSeparatePhysicalDiskExport ||
		report.SourcePhysicalDiskStableID != "" ||
		report.PhysicalDiskCount != 2 ||
		len(report.Findings) == 0 {
		t.Fatalf("multi-disk system volume was not blocked: %#v", report)
	}
	if err := ValidateWindowsRunningSystemDiskReport(report, volumeRef); err != nil {
		t.Fatalf("valid blocked report rejected: %v", err)
	}
}

func TestEvaluateWindowsRunningSystemDiskBlocksPartialAndMismatchedReports(t *testing.T) {
	enumeration, inventories, volumeRef := volumeBackingFixture()
	extents := []WindowsVolumeDiskExtent{{DiskNumber: 3, StartingOffset: (1 << 20) + 512, ExtentLength: (1 << 20) - 512}}
	backing := CorrelateWindowsVolumeDiskExtents(context.Background(), volumeRef, extents, enumeration, backingInspector(inventories))
	report := EvaluateWindowsRunningSystemDisk(volumeRef, backing)
	if report.Status != WindowsRunningSystemDiskBlocked ||
		report.ReadyForSeparatePhysicalDiskExport || report.SourcePhysicalDiskStableID != "" {
		t.Fatalf("partial extent match was used as an export source: %#v", report)
	}
	if err := ValidateWindowsRunningSystemDiskReport(report, volumeRef); err != nil {
		t.Fatalf("valid partial report rejected: %v", err)
	}

	backing = CorrelateWindowsVolumeDiskExtents(
		context.Background(), volumeRef,
		[]WindowsVolumeDiskExtent{{DiskNumber: 3, StartingOffset: 1 << 20, ExtentLength: 1 << 20}},
		enumeration, backingInspector(inventories),
	)
	report = EvaluateWindowsRunningSystemDisk(volumeRef, backing)
	mismatched := EvaluateWindowsRunningSystemDisk(volumeRef+"extra", backing)
	if mismatched.Status != WindowsRunningSystemDiskUnavailable ||
		mismatched.ReadyForSeparatePhysicalDiskExport ||
		mismatched.SourcePhysicalDiskStableID != "" {
		t.Fatalf("mismatched Volume GUID report was accepted: %#v", mismatched)
	}
	if err := ValidateWindowsRunningSystemDiskReport(mismatched, volumeRef+"extra"); err != nil {
		t.Fatalf("valid unavailable report rejected: %v", err)
	}
	report.PhysicalDiskCount++
	if err := ValidateWindowsRunningSystemDiskReport(report, volumeRef); err == nil {
		t.Fatal("tampered physical disk count was accepted")
	}
}
