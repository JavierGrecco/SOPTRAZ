package partitionplan

import (
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
)

const testStableID = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
const testDiskGUID = "11111111-2222-3333-4444-555555555555"

func validInventory(sector uint32) diskinventory.PhysicalDiskPartitionInventory {
	const diskSectors = uint64(1 << 20)
	diskSize := diskSectors * uint64(sector)
	firstEnd := uint64(534527)
	secondStart := uint64(600000)
	secondEnd := uint64(700000)
	if sector == 4096 {
		firstEnd = 65535
		secondStart = 75000
		secondEnd = 100000
	}
	return diskinventory.PhysicalDiskPartitionInventory{
		Device: diskinventory.PhysicalDevice{
			Name: "PhysicalDrive2", DeviceInstanceID: "windows:physicaldrive:2",
			StableID: testStableID, IdentitySource: "serial", CapacityBytes: diskSize,
		},
		LogicalSectorSizeBytes:  sector,
		PhysicalSectorSizeBytes: 4096,
		DiskSizeBytes:           diskSize,
		PartitionTable: diskinventory.PartitionTable{
			Scheme:                 diskinventory.PartitionSchemeGPT,
			Status:                 diskinventory.PartitionTableValid,
			Integrity:              diskinventory.PartitionIntegrityGPTBothCopies,
			LogicalSectorSizeBytes: sector,
			DiskSizeBytes:          diskSize,
			TotalSectors:           diskSectors,
			DiskGUID:               testDiskGUID,
			PrimaryHeaderStatus:    "valid",
			BackupHeaderStatus:     "valid",
			BackupEntriesChecked:   true,
			BackupEntriesMatch:     true,
			Partitions: []diskinventory.PartitionTableEntry{
				{
					Number:     1,
					TypeGUID:   "c12a7328-f81f-11d2-ba4b-00a0c93ec93b",
					UniqueGUID: "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee",
					FirstLBA:   2048, LastLBA: firstEnd,
					SizeBytes: (firstEnd - 2048 + 1) * uint64(sector),
					TypeLabel: "EFI System Partition",
					RoleHint:  "efi_system_partition_candidate",
				},
				{
					Number:     2,
					TypeGUID:   "ebd0a0a2-b9e5-4433-87c0-68b6b72699c7",
					UniqueGUID: "bbbbbbbb-cccc-dddd-eeee-ffffffffffff",
					FirstLBA:   secondStart, LastLBA: secondEnd,
					SizeBytes: (secondEnd - secondStart + 1) * uint64(sector),
					TypeLabel: "Microsoft Basic Data",
					RoleHint:  "microsoft_basic_data_candidate",
				},
			},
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

func validRequest(inventory diskinventory.PhysicalDiskPartitionInventory) Request {
	return Request{
		Operation:                  OperationCreate,
		TargetStableID:             inventory.Device.StableID,
		ExpectedDiskGUID:           inventory.PartitionTable.DiskGUID,
		ExpectedDiskSizeBytes:      inventory.DiskSizeBytes,
		ExpectedLogicalSectorBytes: inventory.LogicalSectorSizeBytes,
		StartLBA:                   536576,
		SizeBytes:                  16 << 20,
		PartitionType:              TypeWindowsData,
	}
}

func hasFinding(plan Plan, code string) bool {
	for _, finding := range plan.Findings {
		if finding.Code == code {
			return true
		}
	}
	return false
}

func TestBuildCreatesReviewOnlyWindowsDataPartitionInInteriorGap(t *testing.T) {
	inventory := validInventory(512)
	request := validRequest(inventory)
	plan := Build(request, inventory, true)
	if plan.Status != StatusReview {
		t.Fatalf("status = %q, want %q; findings=%#v", plan.Status, StatusReview, plan.Findings)
	}
	if plan.PlannedPartition == nil || plan.FreeGap == nil {
		t.Fatalf("valid request did not produce a preview: %#v", plan)
	}
	planned := plan.PlannedPartition
	if planned.FirstLBA != request.StartLBA || planned.SizeBytes != request.SizeBytes ||
		planned.LastLBA != request.StartLBA+request.SizeBytes/512-1 ||
		planned.TypeGUID != WindowsBasicDataGUID || planned.EntrySlotAssigned ||
		planned.FilesystemState != "not_created" {
		t.Fatalf("unexpected proposed partition: %#v", planned)
	}
	if plan.FreeGap.FirstLBA != 534528 || plan.FreeGap.LastLBA != 599999 {
		t.Fatalf("unexpected surrounding free gap: %#v", plan.FreeGap)
	}
	if len(plan.Before) != 2 || len(plan.After) != 3 ||
		!plan.After[1].IsNew || plan.After[1].FirstLBA != planned.FirstLBA {
		t.Fatalf("before/after layout diff is inconsistent: before=%#v after=%#v", plan.Before, plan.After)
	}
	if !plan.IdentityVerified || !plan.InventoryFresh || plan.ExecutionEnabled ||
		plan.DiskWritesEnabled || plan.MutationsApplied || plan.ExclusiveAccessProven {
		t.Fatalf("plan overstated guarantees or enabled a mutation: %#v", plan)
	}
	if !hasFinding(plan, "execution_disabled") || !hasFinding(plan, "exclusive_access_not_proven") {
		t.Fatalf("plan omitted mandatory safety findings: %#v", plan.Findings)
	}
}

func TestBuildSupportsFourKnAlignmentAndLinuxFilesystemType(t *testing.T) {
	inventory := validInventory(4096)
	request := validRequest(inventory)
	request.StartLBA = 65792 // 256-sector (1 MiB) alignment on a 4Kn disk.
	request.SizeBytes = 32 << 20
	request.PartitionType = TypeLinuxFilesystem
	plan := Build(request, inventory, true)
	if plan.Status != StatusReview || plan.PlannedPartition == nil {
		t.Fatalf("4Kn Linux data preview failed: %#v", plan)
	}
	if plan.PlannedPartition.TypeGUID != LinuxFilesystemGUID ||
		plan.PlannedPartition.RoleHint != "linux_filesystem_candidate" ||
		plan.PlannedPartition.LastLBA != 73983 {
		t.Fatalf("unexpected 4Kn Linux partition proposal: %#v", plan.PlannedPartition)
	}
}

func TestBuildRejectsMisalignmentAndRangesOutsideInteriorGap(t *testing.T) {
	inventory := validInventory(512)
	cases := []struct {
		name string
		edit func(*Request)
	}{
		{"misaligned start", func(r *Request) { r.StartLBA++ }},
		{"not sector aligned size", func(r *Request) { r.SizeBytes++ }},
		{"crosses next partition", func(r *Request) { r.SizeBytes = 64 << 20 }},
		{"disk edge gap is not accepted", func(r *Request) { r.StartLBA = 2048; r.SizeBytes = 16 << 20 }},
		{"unknown type", func(r *Request) { r.PartitionType = "efi-system" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			request := validRequest(inventory)
			tc.edit(&request)
			plan := Build(request, inventory, true)
			if plan.Status != StatusBlocked || plan.PlannedPartition != nil ||
				!hasFinding(plan, "requested_region_not_in_verified_gap") {
				t.Fatalf("unsafe region was not blocked: %#v", plan)
			}
		})
	}
}

func TestBuildRejectsStaleIdentityGeometryAndIncompleteGPT(t *testing.T) {
	cases := []struct {
		name string
		edit func(*Request, *diskinventory.PhysicalDiskPartitionInventory)
		want string
	}{
		{"target fingerprint mismatch", func(r *Request, _ *diskinventory.PhysicalDiskPartitionInventory) {
			r.TargetStableID = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
		}, "target_identity_mismatch"},
		{"disk guid changed", func(r *Request, _ *diskinventory.PhysicalDiskPartitionInventory) {
			r.ExpectedDiskGUID = "22222222-3333-4444-5555-666666666666"
		}, "disk_guid_changed"},
		{"capacity changed", func(r *Request, _ *diskinventory.PhysicalDiskPartitionInventory) { r.ExpectedDiskSizeBytes-- }, "disk_capacity_changed"},
		{"identity not verified", func(_ *Request, i *diskinventory.PhysicalDiskPartitionInventory) { i.IdentityVerified = false }, "physical_identity_unverified"},
		{"shared or unsafe read handle", func(_ *Request, i *diskinventory.PhysicalDiskPartitionInventory) { i.ReadOnlyHandle = false }, "read_only_handle_missing"},
		{"GPT backup copies differ", func(_ *Request, i *diskinventory.PhysicalDiskPartitionInventory) {
			i.PartitionTable.BackupEntriesMatch = false
		}, "gpt_dual_copy_verification_required"},
		{"GPT status partial", func(_ *Request, i *diskinventory.PhysicalDiskPartitionInventory) {
			i.PartitionTable.Status = diskinventory.PartitionTablePartial
		}, "inventory_incomplete"},
		{"not fresh", func(_ *Request, _ *diskinventory.PhysicalDiskPartitionInventory) {}, "inventory_not_fresh"},
		{"MBR is out of scope", func(_ *Request, i *diskinventory.PhysicalDiskPartitionInventory) {
			i.PartitionTable.Scheme = diskinventory.PartitionSchemeMBR
		}, "gpt_dual_copy_verification_required"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			inventory := validInventory(512)
			request := validRequest(inventory)
			tc.edit(&request, &inventory)
			fresh := tc.name != "not fresh"
			plan := Build(request, inventory, fresh)
			if plan.Status != StatusBlocked || !hasFinding(plan, tc.want) {
				t.Fatalf("expected blocker %q: %#v", tc.want, plan)
			}
		})
	}
}

func TestBuildRejectsOverlappingOrOutOfBoundsExistingLayout(t *testing.T) {
	inventory := validInventory(512)
	inventory.PartitionTable.Partitions[1].FirstLBA = inventory.PartitionTable.Partitions[0].LastLBA
	inventory.PartitionTable.Partitions[1].SizeBytes =
		(inventory.PartitionTable.Partitions[1].LastLBA - inventory.PartitionTable.Partitions[1].FirstLBA + 1) * 512
	plan := Build(validRequest(inventory), inventory, true)
	if plan.Status != StatusBlocked || !hasFinding(plan, "partition_layout_invalid") {
		t.Fatalf("overlapping source layout was accepted: %#v", plan)
	}
}

func TestBuildRejectsInvalidGPTIdentityMetadata(t *testing.T) {
	cases := []struct {
		name string
		edit func(*diskinventory.PartitionTableEntry, *diskinventory.PartitionTableEntry)
	}{
		{
			name: "duplicate partition number",
			edit: func(first, second *diskinventory.PartitionTableEntry) { second.Number = first.Number },
		},
		{
			name: "zero partition number",
			edit: func(first, _ *diskinventory.PartitionTableEntry) { first.Number = 0 },
		},
		{
			name: "partition number exceeds GPT parser limit",
			edit: func(first, _ *diskinventory.PartitionTableEntry) { first.Number = MaxPartitions + 1 },
		},
		{
			name: "invalid type GUID",
			edit: func(first, _ *diskinventory.PartitionTableEntry) { first.TypeGUID = "not-a-guid" },
		},
		{
			name: "zero unique GUID",
			edit: func(first, _ *diskinventory.PartitionTableEntry) {
				first.UniqueGUID = "00000000-0000-0000-0000-000000000000"
			},
		},
		{
			name: "duplicate unique GUID",
			edit: func(first, second *diskinventory.PartitionTableEntry) { second.UniqueGUID = first.UniqueGUID },
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			inventory := validInventory(512)
			tc.edit(&inventory.PartitionTable.Partitions[0], &inventory.PartitionTable.Partitions[1])
			plan := Build(validRequest(inventory), inventory, true)
			if plan.Status != StatusBlocked || !hasFinding(plan, "partition_layout_invalid") ||
				plan.PlannedPartition != nil || plan.FreeGap != nil {
				t.Fatalf("invalid GPT identity metadata was accepted: %#v", plan)
			}
		})
	}
}

func TestBuildKeepsDeleteAndFormatBlocked(t *testing.T) {
	inventory := validInventory(512)
	for _, operation := range []string{OperationDelete, OperationFormat} {
		request := validRequest(inventory)
		request.Operation = operation
		plan := Build(request, inventory, true)
		if plan.Status != StatusBlocked || !hasFinding(plan, "operation_not_available") ||
			plan.ExecutionEnabled || plan.MutationsApplied {
			t.Fatalf("%s should remain blocked: %#v", operation, plan)
		}
	}
}
