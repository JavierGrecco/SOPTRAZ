package bindings

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/ntfsread"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func physicalDiskTestEnumeration() diskinventory.PhysicalDiskEnumeration {
	return diskinventory.PhysicalDiskEnumeration{
		CollectionStatus: diskinventory.CollectionOK,
		Disks: []diskinventory.PhysicalDiskCandidate{{
			DiskNumber: 2,
			Device: diskinventory.PhysicalDevice{
				Name: "PhysicalDrive2", DeviceInstanceID: "windows:physicaldrive:2",
				StableID:       "sha256:" + strings.Repeat("a", 64),
				IdentitySource: "serial", CapacityBytes: 1 << 40,
			},
			Vendor: "Vendor", Model: "SSD", BusType: 17,
			IdentityVerified: true, PhysicalBusSupported: true,
		}},
		Findings: []diskinventory.Finding{},
	}
}

func physicalDiskTestInventory() diskinventory.PhysicalDiskPartitionInventory {
	candidate := physicalDiskTestEnumeration().Disks[0]
	return diskinventory.PhysicalDiskPartitionInventory{
		Device:                  candidate.Device,
		BusType:                 candidate.BusType,
		LogicalSectorSizeBytes:  512,
		PhysicalSectorSizeBytes: 4096,
		DiskSizeBytes:           candidate.Device.CapacityBytes,
		PartitionTable: diskinventory.PartitionTable{
			Scheme:                 diskinventory.PartitionSchemeGPT,
			Status:                 diskinventory.PartitionTableValid,
			Integrity:              diskinventory.PartitionIntegrityGPTBothCopies,
			LogicalSectorSizeBytes: 512,
			DiskSizeBytes:          candidate.Device.CapacityBytes,
			Partitions: []diskinventory.PartitionTableEntry{{
				Number:     1,
				TypeGUID:   "EBD0A0A2-B9E5-4433-87C0-68B6B72699C7",
				UniqueGUID: "04030201-0605-0807-090a-0b0c0d0e0f10",
				FirstLBA:   2048,
				LastLBA:    4095,
				SizeBytes:  1 << 20,
			}},
			Findings: []diskinventory.Finding{},
		},
		CollectionStatus:      diskinventory.CollectionOK,
		IdentityVerified:      true,
		PhysicalBusSupported:  true,
		ReadOnlyHandle:        true,
		ExclusiveAccessProven: false,
		MutationsApplied:      false,
		Findings:              []diskinventory.Finding{},
	}
}

func startPhysicalDiskBinding(t *testing.T,
	enumerate func(context.Context) (diskinventory.PhysicalDiskEnumeration, error),
	inspect func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error),
) *DiskInventoryBinding {
	t.Helper()
	binding := NewDiskInventoryBindingWithProviders(enumerate, inspect)
	if err := binding.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	return binding
}

func TestDiskInventoryBindingRequiresStartup(t *testing.T) {
	binding := NewDiskInventoryBinding()
	if _, err := binding.GetPhysicalDiskEnumeration(); err != ErrBindingNotStarted {
		t.Fatalf("enumeration error = %v", err)
	}
	if _, err := binding.InspectPhysicalDiskPartitionsByIdentity("sha256:" + strings.Repeat("a", 64)); err != ErrBindingNotStarted {
		t.Fatalf("inspection error = %v", err)
	}
}

func TestDiskInventoryBindingEnumeratesAndInspectsReadOnly(t *testing.T) {
	inspectedNumber := uint32(0)
	enumerate := func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
		return physicalDiskTestEnumeration(), nil
	}
	inspect := func(_ context.Context, number uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
		inspectedNumber = number
		return physicalDiskTestInventory(), nil
	}
	binding := startPhysicalDiskBinding(t, enumerate, inspect)
	report, err := binding.GetPhysicalDiskEnumeration()
	if err != nil || report.CollectionStatus != diskinventory.CollectionOK || len(report.Disks) != 1 {
		t.Fatalf("enumeration=%+v error=%v", report, err)
	}
	partitionReport, err := binding.InspectPhysicalDiskPartitionsByIdentity("sha256:" + strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	if inspectedNumber != 2 || partitionReport.CollectionStatus != diskinventory.CollectionOK ||
		!partitionReport.ReadOnlyHandle || partitionReport.MutationsApplied ||
		partitionReport.ExclusiveAccessProven {
		t.Fatalf("unexpected partition result: number=%d report=%+v", inspectedNumber, partitionReport)
	}
}

func TestDiskInventoryBindingBlocksPartialOrAmbiguousEnumeration(t *testing.T) {
	inspectCalled := false
	enumerate := func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
		report := physicalDiskTestEnumeration()
		report.CollectionStatus = diskinventory.CollectionPartial
		return report, nil
	}
	inspect := func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
		inspectCalled = true
		return physicalDiskTestInventory(), nil
	}
	binding := startPhysicalDiskBinding(t, enumerate, inspect)
	if _, err := binding.InspectPhysicalDiskPartitionsByIdentity("sha256:" + strings.Repeat("a", 64)); !errors.Is(err, diskinventory.ErrPhysicalDiskEnumerationIncomplete) {
		t.Fatalf("error=%v, want incomplete enumeration", err)
	}
	if inspectCalled {
		t.Fatal("partial enumeration reached the disk inspector")
	}
}

func TestDiskInventoryBindingPreservesIdentityRevalidationFailureAsPartial(t *testing.T) {
	enumerate := func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
		return physicalDiskTestEnumeration(), nil
	}
	inspect := func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
		report := physicalDiskTestInventory()
		report.Device.StableID = "sha256:" + strings.Repeat("b", 64)
		return report, nil
	}
	binding := startPhysicalDiskBinding(t, enumerate, inspect)
	report, err := binding.InspectPhysicalDiskPartitionsByIdentity("sha256:" + strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	if report.CollectionStatus != diskinventory.CollectionPartial || report.IdentityVerified ||
		len(report.Findings) != 1 || report.Findings[0].Code != "windows_disk_selection_revalidation_failed" {
		t.Fatalf("identity mismatch was not blocked: %+v", report)
	}
}

func TestDiskInventoryBindingNTFSPreviewUsesFreshPartitionIdentity(t *testing.T) {
	binding := startPhysicalDiskBinding(
		t,
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			return physicalDiskTestEnumeration(), nil
		},
		func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
			return physicalDiskTestInventory(), nil
		},
	)
	called := false
	binding.inspectNTFS = func(
		_ context.Context,
		selection diskinventory.NTFSPartitionSelection,
		options ntfsread.ScanOptions,
		emit diskinventory.NTFSInspectionEmitter,
		indexEmit diskinventory.NTFSIndexInspectionEmitter,
	) (diskinventory.NTFSPartitionInspection, error) {
		called = true
		if selection.DiskFingerprint != "sha256:"+strings.Repeat("a", 64) ||
			selection.PartitionScheme != diskinventory.PartitionSchemeGPT ||
			selection.PartitionNumber != 1 || selection.PartitionFirstLBA != 2048 ||
			selection.PartitionLastLBA != 4095 || len(selection.PartitionSignatureSHA256) != 64 ||
			!options.IncludeIndexes || !options.IncludeDeleted {
			t.Fatalf("unexpected physical NTFS selection/options: %+v %+v", selection, options)
		}
		if err := emit(ntfsread.Entry{Path: "/Windows", Type: "directory"}); err != nil {
			t.Fatal(err)
		}
		if err := indexEmit(ntfsread.DirectoryIndexEvidence{DirectoryPath: "/", Name: "Windows"}); err != nil {
			t.Fatal(err)
		}
		return diskinventory.NTFSPartitionInspection{
			Status:            diskinventory.NTFSInspectionUnavailable,
			DiskFingerprint:   selection.DiskFingerprint,
			PartitionScheme:   selection.PartitionScheme,
			PartitionNumber:   selection.PartitionNumber,
			PartitionFirstLBA: selection.PartitionFirstLBA,
			PartitionLastLBA:  selection.PartitionLastLBA,
			ScanReport: ntfsread.ScanReport{
				SchemaVersion:       ntfsread.SchemaVersion,
				Status:              ntfsread.StatusUnavailable,
				Filesystem:          "NTFS",
				ChangeJournalStatus: "unknown",
				LibraryReadOnly:     true,
				Warnings:            []ntfsread.Finding{},
			},
			ReadOnlyHandle:         false,
			ExclusiveAccessProven:  false,
			MutationsApplied:       false,
			PhysicalReadOnlyProven: false,
			Findings:               []diskinventory.Finding{},
		}, nil
	}
	preview, err := binding.InspectPhysicalDiskPartitionNTFSByIdentity(
		"sha256:"+strings.Repeat("a", 64), 1, 2048, 4095,
	)
	if err != nil {
		t.Fatal(err)
	}
	if !called || len(preview.Entries) != 1 || len(preview.IndexEntries) != 1 ||
		preview.Entries[0].Path != "/Windows" || preview.IndexEntries[0].Name != "Windows" {
		t.Fatalf("unexpected NTFS preview: called=%t preview=%+v", called, preview)
	}
}

func TestDiskInventoryBindingNTFSPreviewRejectsUnknownPartitionBeforeNTFSOpen(t *testing.T) {
	binding := startPhysicalDiskBinding(
		t,
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			return physicalDiskTestEnumeration(), nil
		},
		func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
			return physicalDiskTestInventory(), nil
		},
	)
	called := false
	binding.inspectNTFS = func(context.Context, diskinventory.NTFSPartitionSelection, ntfsread.ScanOptions, diskinventory.NTFSInspectionEmitter, diskinventory.NTFSIndexInspectionEmitter) (diskinventory.NTFSPartitionInspection, error) {
		called = true
		return diskinventory.NTFSPartitionInspection{}, nil
	}
	if _, err := binding.InspectPhysicalDiskPartitionNTFSByIdentity("sha256:"+strings.Repeat("a", 64), 9, 9000, 9999); err == nil {
		t.Fatal("unknown partition was accepted")
	}
	if called {
		t.Fatal("unknown partition reached NTFS provider")
	}
}
