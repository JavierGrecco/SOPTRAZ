package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/contracts"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
)

type fakePhysicalDiskPartitionInspector struct {
	report diskinventory.PhysicalDiskPartitionInventory
	err    error
	called bool
	number uint32
}

func (inspector *fakePhysicalDiskPartitionInspector) Inspect(_ context.Context, number uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
	inspector.called = true
	inspector.number = number
	return inspector.report, inspector.err
}

func validPhysicalDiskPartitionInventory() diskinventory.PhysicalDiskPartitionInventory {
	return diskinventory.PhysicalDiskPartitionInventory{
		Device: diskinventory.PhysicalDevice{
			Name: "PhysicalDrive2", DeviceInstanceID: "windows:physicaldrive:2",
			StableID:       "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			IdentitySource: "serial", CapacityBytes: 1 << 40,
		},
		BusType: 17, LogicalSectorSizeBytes: 512, PhysicalSectorSizeBytes: 4096,
		DiskSizeBytes: 1 << 40,
		PartitionTable: diskinventory.PartitionTable{
			Scheme: diskinventory.PartitionSchemeGPT, Status: diskinventory.PartitionTableValid,
			Integrity:              diskinventory.PartitionIntegrityGPTBothCopies,
			LogicalSectorSizeBytes: 512, DiskSizeBytes: 1 << 40, TotalSectors: 1 << 31,
			DiskGUID:           "11111111-2222-3333-4444-555555555555",
			BackupHeaderStatus: "valid", PrimaryHeaderStatus: "valid",
			BackupEntriesChecked: true, BackupEntriesMatch: true,
			Partitions: []diskinventory.PartitionTableEntry{{
				Number: 1, TypeGUID: "c12a7328-f81f-11d2-ba4b-00a0c93ec93b",
				UniqueGUID: "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee",
				FirstLBA:   2048, LastLBA: 534527, SizeBytes: 272629760,
				TypeLabel: "EFI System Partition", RoleHint: "efi_system_partition_candidate",
				RoleEvidence: "gpt_type_guid",
			}},
			Findings: []diskinventory.Finding{},
		},
		CollectionStatus: diskinventory.CollectionOK,
		IdentityVerified: true, PhysicalBusSupported: true, ReadOnlyHandle: true,
		ExclusiveAccessProven: false, MutationsApplied: false, Findings: []diskinventory.Finding{{
			Code: "windows_read_only_shared_handle_not_exclusive", Severity: "warning",
			Message: "El acceso de lectura no demuestra exclusividad.",
		}},
	}
}

func runDiskPartitionsTest(args []string, inspector *fakePhysicalDiskPartitionInspector, stdout, stderr *bytes.Buffer) int {
	return runDiskPartitionsWithInspector(args, stdout, stderr, inspector.Inspect)
}

func TestDiskPartitionsCommandEmitsContractValidatedJSON(t *testing.T) {
	inspector := &fakePhysicalDiskPartitionInspector{report: validPhysicalDiskPartitionInventory()}
	var stdout, stderr bytes.Buffer
	code := runDiskPartitionsTest([]string{"disk-partitions", "--number", "2", "--json"}, inspector, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("code=%d stderr=%q", code, stderr.String())
	}
	if !inspector.called || inspector.number != 2 {
		t.Fatalf("unexpected inspector call: %#v", inspector)
	}
	var decoded diskinventory.PhysicalDiskPartitionInventory
	if err := json.Unmarshal(stdout.Bytes(), &decoded); err != nil {
		t.Fatalf("invalid inventory JSON: %v", err)
	}
	if err := contracts.ValidateDocument("disk-partitions-inventory", bytes.TrimSpace(stdout.Bytes())); err != nil {
		t.Fatalf("inventory contract invalid: %v", err)
	}
}

func TestDiskPartitionsCommandReturnsPartialEvidenceWithFailureExit(t *testing.T) {
	report := validPhysicalDiskPartitionInventory()
	report.CollectionStatus = diskinventory.CollectionPartial
	report.PartitionTable.Status = diskinventory.PartitionTablePartial
	inspector := &fakePhysicalDiskPartitionInspector{report: report}
	var stdout, stderr bytes.Buffer
	code := runDiskPartitionsTest([]string{"disk-partitions", "--number", "2"}, inspector, &stdout, &stderr)
	if code != 1 || !strings.Contains(stdout.String(), "PARCIAL") {
		t.Fatalf("partial evidence not preserved: code=%d output=%q", code, stdout.String())
	}
}

func TestDiskPartitionsCommandRejectsBadArgumentsBeforeInspection(t *testing.T) {
	cases := [][]string{
		{"disk-partitions"},
		{"disk-partitions", "--number"},
		{"disk-partitions", "--number", "-1"},
		{"disk-partitions", "--number", "+1"},
		{"disk-partitions", "--number", "4096"},
		{"disk-partitions", "--number", "1", "--number", "2"},
		{"disk-partitions", "--number", "1", "--json", "--json"},
		{"disk-partitions", "--number", "1", "--execute"},
	}
	for _, args := range cases {
		inspector := &fakePhysicalDiskPartitionInspector{report: validPhysicalDiskPartitionInventory()}
		var stdout, stderr bytes.Buffer
		if code := runDiskPartitionsTest(args, inspector, &stdout, &stderr); code != 2 {
			t.Errorf("args=%v code=%d, want 2", args, code)
		}
		if inspector.called {
			t.Errorf("invalid args reached disk inspector: %v", args)
		}
	}
}

func TestDiskPartitionsCommandReportsUnsupportedPlatform(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := runDiskPartitionsWithInspector(
		[]string{"disk-partitions", "--number", "0"},
		&stdout, &stderr,
		func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
			return diskinventory.PhysicalDiskPartitionInventory{}, diskinventory.ErrSourceUnsupported
		},
	)
	if code != 1 || !strings.Contains(stderr.String(), "solo en Windows") {
		t.Fatalf("unsupported platform not explained: code=%d stderr=%q", code, stderr.String())
	}
}

func TestDiskPartitionsCommandReportsAdapterError(t *testing.T) {
	inspector := &fakePhysicalDiskPartitionInspector{err: errors.New("fixture failure")}
	var stdout, stderr bytes.Buffer
	code := runDiskPartitionsTest([]string{"disk-partitions", "--number", "0"}, inspector, &stdout, &stderr)
	if code != 1 || !strings.Contains(stderr.String(), "fixture failure") {
		t.Fatalf("adapter failure not reported: code=%d stderr=%q", code, stderr.String())
	}
}
