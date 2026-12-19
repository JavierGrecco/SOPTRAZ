package bindings

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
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
			Partitions:             []diskinventory.PartitionTableEntry{},
			Findings:               []diskinventory.Finding{},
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
