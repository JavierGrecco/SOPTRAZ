package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/contracts"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/partitionplan"
)

func partitionPlanTestInventory() diskinventory.PhysicalDiskPartitionInventory {
	inventory := validPhysicalDiskPartitionInventory()
	inventory.PartitionTable.Partitions = append(inventory.PartitionTable.Partitions, diskinventory.PartitionTableEntry{
		Number:       2,
		TypeGUID:     "ebd0a0a2-b9e5-4433-87c0-68b6b72699c7",
		UniqueGUID:   "bbbbbbbb-cccc-dddd-eeee-ffffffffffff",
		FirstLBA:     600000,
		LastLBA:      700000,
		SizeBytes:    100001 * 512,
		TypeLabel:    "Microsoft Basic Data",
		RoleHint:     "microsoft_basic_data_candidate",
		RoleEvidence: "gpt_type_guid",
	})
	return inventory
}

func partitionPlanArgs() []string {
	return []string{
		"partition-plan",
		"--select", "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		"--start-lba", "536576",
		"--size-bytes", "16777216",
		"--type", partitionplan.TypeWindowsData,
		"--json",
	}
}

func runPartitionPlanTest(
	t *testing.T,
	args []string,
	inventory diskinventory.PhysicalDiskPartitionInventory,
	enumeration diskinventory.PhysicalDiskEnumeration,
	stdout, stderr *bytes.Buffer,
) int {
	return runPartitionPlanWithProviders(
		args, stdout, stderr,
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			return enumeration, nil
		},
		func(_ context.Context, number uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
			if number != 2 {
				t.Fatalf("inspected disk number %d, want 2", number)
			}
			return inventory, nil
		},
	)
}

func TestPartitionPlanCommandEmitsContractValidatedDryRun(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := runPartitionPlanTest(t, partitionPlanArgs(), partitionPlanTestInventory(), validSelectionEnumeration(), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("partition-plan code=%d stderr=%q", code, stderr.String())
	}
	if err := contracts.ValidateDocument("partition-plan", stdout.Bytes()); err != nil {
		t.Fatalf("partition plan contract invalid: %v\n%s", err, stdout.String())
	}
	var plan partitionplan.Plan
	if err := json.Unmarshal(stdout.Bytes(), &plan); err != nil {
		t.Fatalf("decode partition plan: %v", err)
	}
	if plan.Status != partitionplan.StatusReview || plan.PlannedPartition == nil ||
		plan.PlannedPartition.FirstLBA != 536576 || plan.PlannedPartition.SizeBytes != 16<<20 {
		t.Fatalf("unexpected partition preview: %#v", plan)
	}
	if !plan.IdentityVerified || !plan.InventoryFresh ||
		plan.ExecutionEnabled || plan.DiskWritesEnabled || plan.MutationsApplied {
		t.Fatalf("partition plan enabled or overstated an action: %#v", plan)
	}
}

func TestPartitionPlanCommandBlocksPartialAndChangedInventory(t *testing.T) {
	cases := []struct {
		name string
		edit func(*diskinventory.PhysicalDiskPartitionInventory)
		code string
	}{
		{
			name: "partial partition table",
			edit: func(inventory *diskinventory.PhysicalDiskPartitionInventory) {
				inventory.PartitionTable.Status = diskinventory.PartitionTablePartial
			},
			code: "inventory_incomplete",
		},
		{
			name: "changed selected identity",
			edit: func(inventory *diskinventory.PhysicalDiskPartitionInventory) {
				inventory.Device.StableID = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
			},
			code: "target_identity_mismatch",
		},
		{
			name: "physical bus changed after disk selection",
			edit: func(inventory *diskinventory.PhysicalDiskPartitionInventory) {
				inventory.BusType++
			},
			code: "disk_selection_revalidation_failed",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			inventory := partitionPlanTestInventory()
			tc.edit(&inventory)
			var stdout, stderr bytes.Buffer
			code := runPartitionPlanTest(t, partitionPlanArgs(), inventory, validSelectionEnumeration(), &stdout, &stderr)
			if code != 1 {
				t.Fatalf("unsafe inventory should return failure, got %d; stderr=%q", code, stderr.String())
			}
			var plan partitionplan.Plan
			if err := json.Unmarshal(stdout.Bytes(), &plan); err != nil {
				t.Fatalf("decode blocked plan: %v; output=%q", err, stdout.String())
			}
			found := false
			for _, finding := range plan.Findings {
				if finding.Code == tc.code {
					found = true
				}
			}
			if !found || plan.ExecutionEnabled || plan.MutationsApplied {
				t.Fatalf("expected blocker %q: %#v", tc.code, plan)
			}
			if tc.code == "disk_selection_revalidation_failed" &&
				(plan.PlannedPartition != nil || plan.FreeGap != nil || len(plan.After) != len(plan.Before)) {
				t.Fatalf("revalidation failure retained a proposed partition: %#v", plan)
			}
		})
	}
}

func TestPartitionPlanCommandRejectsMalformedArgumentsBeforeEnumeration(t *testing.T) {
	called := false
	enumerate := func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
		called = true
		return validSelectionEnumeration(), nil
	}
	inspect := func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
		t.Fatal("invalid arguments must not inspect a disk")
		return diskinventory.PhysicalDiskPartitionInventory{}, nil
	}
	cases := [][]string{
		{"partition-plan"},
		{"partition-plan", "--select", "PhysicalDrive2", "--start-lba", "2048", "--size-bytes", "4096", "--type", "windows-data"},
		{"partition-plan", "--select", "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "--start-lba", "-1", "--size-bytes", "4096", "--type", "windows-data"},
		{"partition-plan", "--select", "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "--start-lba", "2048", "--size-bytes", "4096", "--type", "shell"},
		{"partition-plan", "--select", "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "--start-lba", "2048", "--size-bytes", "4096", "--type", "windows-data", "--execute"},
	}
	for _, args := range cases {
		called = false
		var stdout, stderr bytes.Buffer
		if code := runPartitionPlanWithProviders(args, &stdout, &stderr, enumerate, inspect); code != 2 {
			t.Errorf("args=%v code=%d, want 2; stderr=%q", args, code, stderr.String())
		}
		if called {
			t.Errorf("invalid args triggered enumeration: %v", args)
		}
	}
}

func TestPartitionPlanTextOutputExplainsDisabledExecution(t *testing.T) {
	plan := partitionplan.Build(partitionplan.Request{
		Operation:                  partitionplan.OperationCreate,
		TargetStableID:             "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		ExpectedDiskGUID:           "11111111-2222-3333-4444-555555555555",
		ExpectedDiskSizeBytes:      1 << 40,
		ExpectedLogicalSectorBytes: 512,
		StartLBA:                   536576, SizeBytes: 16 << 20,
		PartitionType: partitionplan.TypeWindowsData,
	}, partitionPlanTestInventory(), true)
	var stdout bytes.Buffer
	writePartitionPlanText(&stdout, plan)
	for _, expected := range []string{"DRY RUN", "Ejecución: no", "filesystem: no creado", "no se crea, elimina ni formatea"} {
		if !strings.Contains(strings.ToLower(stdout.String()), strings.ToLower(expected)) {
			t.Errorf("partition plan text omitted %q: %s", expected, stdout.String())
		}
	}
}
