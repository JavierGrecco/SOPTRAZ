package bootmap

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/uefiboot"
)

const (
	testDiskSize   = uint64(10000 * 512)
	testUniqueGUID = "04030201-0605-0807-090a-0b0c0d0e0f10"
)

func TestCollectCorrelatesGPTDevicePathToOnePhysicalPartition(t *testing.T) {
	candidate := testCandidate(0, "a")
	table := diskinventory.PartitionTable{
		Scheme:        diskinventory.PartitionSchemeGPT,
		Status:        diskinventory.PartitionTableValid,
		DiskSizeBytes: testDiskSize,
		TotalSectors:  10000,
		Partitions: []diskinventory.PartitionTableEntry{{
			Number: 1, UniqueGUID: testUniqueGUID, FirstLBA: 2048, LastLBA: 4095,
			TypeLabel: "EFI System Partition", RoleHint: "efi_system_partition_candidate",
		}},
	}
	report := collectWith(t, []diskinventory.PhysicalDiskCandidate{candidate}, map[uint32]diskinventory.PhysicalDiskPartitionInventory{
		0: testInventory(candidate, table),
	}, testFirmware("gpt", 1, 2048, 2048, gptSignatureHashForTest(t)))
	if report.Status != StatusAvailable || len(report.References) != 1 {
		t.Fatalf("unexpected map status or references: %#v", report)
	}
	reference := report.References[0]
	if reference.Status != ReferenceMatchedUnique || len(reference.Matches) != 1 {
		t.Fatalf("GPT path was not uniquely correlated: %#v", reference)
	}
	match := reference.Matches[0]
	if match.DiskFingerprint != candidate.Device.StableID ||
		match.PartitionNumber != 1 ||
		match.PartitionRoleHint != "efi_system_partition_candidate" ||
		reference.EFIPath != "\\EFI\\Microsoft\\Boot\\bootmgfw.efi" {
		t.Fatalf("correlated match lost device/partition/path evidence: %#v", reference)
	}
	if report.MutationsApplied || report.FirmwareReport.MutationsApplied || report.FirmwareReport.FirmwareWritesEnabled {
		t.Fatal("boot map must remain read-only")
	}
}

func TestCollectMarksDuplicateGPTMatchesAmbiguous(t *testing.T) {
	first, second := testCandidate(0, "a"), testCandidate(1, "b")
	table := gptTestTable()
	report := collectWith(t, []diskinventory.PhysicalDiskCandidate{first, second}, map[uint32]diskinventory.PhysicalDiskPartitionInventory{
		0: testInventory(first, table),
		1: testInventory(second, table),
	}, testFirmware("gpt", 1, 2048, 2048, gptSignatureHashForTest(t)))
	if report.Status != StatusPartial || report.References[0].Status != ReferenceAmbiguous ||
		len(report.References[0].Matches) != 2 {
		t.Fatalf("duplicate partition identities must remain ambiguous: %#v", report)
	}
}

func TestCollectDoesNotClaimUniqueMatchFromPartialPartitionTable(t *testing.T) {
	candidate := testCandidate(0, "a")
	table := gptTestTable()
	table.Status = diskinventory.PartitionTablePartial
	report := collectWith(t, []diskinventory.PhysicalDiskCandidate{candidate}, map[uint32]diskinventory.PhysicalDiskPartitionInventory{
		0: testInventory(candidate, table),
	}, testFirmware("gpt", 1, 2048, 2048, gptSignatureHashForTest(t)))
	if report.Status != StatusPartial || report.References[0].Status != ReferenceMatchedObservedIncomplete {
		t.Fatalf("partial table must not yield a unique assertion: %#v", report.References[0])
	}
}

func TestCollectRequiresPostInspectionIdentityAndReadOnlyRevalidation(t *testing.T) {
	candidate := testCandidate(0, "a")
	inventory := testInventory(candidate, gptTestTable())
	inventory.ReadOnlyHandle = false
	report := collectWith(t, []diskinventory.PhysicalDiskCandidate{candidate}, map[uint32]diskinventory.PhysicalDiskPartitionInventory{
		0: inventory,
	}, testFirmware("gpt", 1, 2048, 2048, gptSignatureHashForTest(t)))
	if report.Status != StatusPartial || report.References[0].Status != ReferenceUnresolvedIncomplete ||
		len(report.References[0].Matches) != 0 {
		t.Fatalf("unverified inspection must be excluded: %#v", report)
	}
}

func TestCollectRejectsZeroPartitionSignaturesAsUnresolvable(t *testing.T) {
	for _, test := range []struct {
		name string
		kind string
		size int
	}{
		{name: "zero GPT unique GUID", kind: "gpt", size: 16},
		{name: "zero MBR disk signature", kind: "mbr", size: 4},
	} {
		t.Run(test.name, func(t *testing.T) {
			zeroDigest := sha256.Sum256(make([]byte, test.size))
			candidate := testCandidate(0, "a")
			report := collectWith(t, []diskinventory.PhysicalDiskCandidate{candidate}, map[uint32]diskinventory.PhysicalDiskPartitionInventory{
				0: testInventory(candidate, gptTestTable()),
			}, testFirmware(test.kind, 1, 2048, 2048, hex.EncodeToString(zeroDigest[:])))
			if report.References[0].Status != ReferenceUnresolvable {
				t.Fatalf("zero %s identity was treated as a resolvable reference: %s", test.kind, report.References[0].Status)
			}
		})
	}
}

func TestCollectRejectsMalformedSignatureHashAsUnresolvable(t *testing.T) {
	candidate := testCandidate(0, "a")
	report := collectWith(t, []diskinventory.PhysicalDiskCandidate{candidate}, map[uint32]diskinventory.PhysicalDiskPartitionInventory{
		0: testInventory(candidate, gptTestTable()),
	}, testFirmware("gpt", 1, 2048, 2048, "not-a-sha256"))
	if report.References[0].Status != ReferenceUnresolvable {
		t.Fatalf("malformed signature digest should be unresolvable, got %s", report.References[0].Status)
	}
}

func TestCollectRequiresMatchingPartitionRangeEvenWithMatchingGUID(t *testing.T) {
	candidate := testCandidate(0, "a")
	report := collectWith(t, []diskinventory.PhysicalDiskCandidate{candidate}, map[uint32]diskinventory.PhysicalDiskPartitionInventory{
		0: testInventory(candidate, gptTestTable()),
	}, testFirmware("gpt", 1, 2049, 2048, gptSignatureHashForTest(t)))
	if report.References[0].Status != ReferenceMetadataMismatch || len(report.References[0].Matches) != 0 {
		t.Fatalf("GUID alone must not override a partition range mismatch: %#v", report.References[0])
	}
}

func TestCollectReportsNotFoundOnlyAfterCompleteEnumeration(t *testing.T) {
	candidate := testCandidate(0, "a")
	otherSignature := sha256.Sum256([]byte("different partition GUID"))
	report := collectWith(t, []diskinventory.PhysicalDiskCandidate{candidate}, map[uint32]diskinventory.PhysicalDiskPartitionInventory{
		0: testInventory(candidate, gptTestTable()),
	}, testFirmware("gpt", 1, 2048, 2048, hex.EncodeToString(otherSignature[:])))
	if report.Status != StatusAvailable || report.References[0].Status != ReferenceNotFound {
		t.Fatalf("not-found requires a complete disk scan: %#v", report)
	}
}

func TestCollectDoesNotDeclareNotFoundForPartialDiskEnumeration(t *testing.T) {
	firmware := testFirmware("gpt", 1, 2048, 2048, gptSignatureHashForTest(t))
	enumerate := func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
		return diskinventory.PhysicalDiskEnumeration{CollectionStatus: diskinventory.CollectionPartial}, nil
	}
	report := Collect(context.Background(), firmware, enumerate, func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
		t.Fatal("partial enumeration must not authorize disk inspection")
		return diskinventory.PhysicalDiskPartitionInventory{}, nil
	})
	if report.Status != StatusPartial || report.References[0].Status != ReferenceUnresolvedIncomplete {
		t.Fatalf("partial enumeration incorrectly resolved reference: %#v", report)
	}
}

func TestCollectCorrelatesMBRDevicePathWithoutExposingRawSignature(t *testing.T) {
	candidate := testCandidate(0, "a")
	rawSignature := []byte{0x12, 0x34, 0x56, 0x78}
	disk := make([]byte, testDiskSize)
	copy(disk[440:444], rawSignature)
	entry := disk[446:462]
	entry[4] = 0x07
	binary.LittleEndian.PutUint32(entry[8:12], 1)
	binary.LittleEndian.PutUint32(entry[12:16], 10)
	disk[510], disk[511] = 0x55, 0xAA
	table, err := diskinventory.ParsePartitionTable(bytes.NewReader(disk), 512, uint64(len(disk)))
	if err != nil {
		t.Fatal(err)
	}
	signature := sha256.Sum256(rawSignature)
	report := collectWith(t, []diskinventory.PhysicalDiskCandidate{candidate}, map[uint32]diskinventory.PhysicalDiskPartitionInventory{
		0: testInventory(candidate, table),
	}, testFirmware("mbr", 1, 1, 10, hex.EncodeToString(signature[:])))
	if report.Status != StatusAvailable || report.References[0].Status != ReferenceMatchedUnique ||
		len(report.References[0].Matches) != 1 {
		t.Fatalf("MBR device path was not correlated: %#v", report)
	}
	if bytes.Contains(mustJSON(t, table), rawSignature) {
		t.Fatal("raw MBR signature leaked into serialized partition table")
	}
}

func TestGPTGUIDFingerprintReversesEFIByteOrder(t *testing.T) {
	got := gptUniqueGUIDSHA256(testUniqueGUID)
	raw, err := hex.DecodeString("0102030405060708090a0b0c0d0e0f10")
	if err != nil {
		t.Fatal(err)
	}
	expected := sha256.Sum256(raw)
	if got != hex.EncodeToString(expected[:]) {
		t.Fatalf("GUID fingerprint = %s, want %x", got, expected)
	}
}

func collectWith(
	t *testing.T,
	candidates []diskinventory.PhysicalDiskCandidate,
	inventories map[uint32]diskinventory.PhysicalDiskPartitionInventory,
	firmware uefiboot.Report,
) Report {
	t.Helper()
	enumerate := func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
		return diskinventory.PhysicalDiskEnumeration{
			CollectionStatus: diskinventory.CollectionOK,
			Disks:            candidates,
			Findings:         []diskinventory.Finding{},
		}, nil
	}
	inspect := func(_ context.Context, number uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
		inventory, ok := inventories[number]
		if !ok {
			t.Fatalf("unexpected disk inspection request for %d", number)
		}
		return inventory, nil
	}
	return Collect(context.Background(), firmware, enumerate, inspect)
}

func testCandidate(number uint32, suffix string) diskinventory.PhysicalDiskCandidate {
	return diskinventory.PhysicalDiskCandidate{
		DiskNumber: number,
		Device: diskinventory.PhysicalDevice{
			Name:             "PhysicalDrive" + strconv.FormatUint(uint64(number), 10),
			DeviceInstanceID: "PCI\\VEN_TEST\\" + suffix,
			StableID:         "sha256:" + strings.Repeat(suffix, 64),
			IdentitySource:   "windows_storage_descriptor",
			CapacityBytes:    testDiskSize,
		},
		Vendor:               "TEST",
		Model:                "SOPTRAZ Fixture Disk",
		BusType:              17,
		IdentityVerified:     true,
		PhysicalBusSupported: true,
	}
}

func testInventory(candidate diskinventory.PhysicalDiskCandidate, table diskinventory.PartitionTable) diskinventory.PhysicalDiskPartitionInventory {
	return diskinventory.PhysicalDiskPartitionInventory{
		Device:                  candidate.Device,
		BusType:                 candidate.BusType,
		LogicalSectorSizeBytes:  512,
		PhysicalSectorSizeBytes: 512,
		DiskSizeBytes:           candidate.Device.CapacityBytes,
		PartitionTable:          table,
		CollectionStatus:        diskinventory.CollectionOK,
		IdentityVerified:        true,
		PhysicalBusSupported:    true,
		ReadOnlyHandle:          true,
		ExclusiveAccessProven:   false,
		MutationsApplied:        false,
		Findings:                []diskinventory.Finding{},
	}
}

func gptTestTable() diskinventory.PartitionTable {
	return diskinventory.PartitionTable{
		Scheme:        diskinventory.PartitionSchemeGPT,
		Status:        diskinventory.PartitionTableValid,
		DiskSizeBytes: testDiskSize,
		TotalSectors:  10000,
		Partitions: []diskinventory.PartitionTableEntry{{
			Number:     1,
			UniqueGUID: testUniqueGUID,
			FirstLBA:   2048,
			LastLBA:    4095,
			TypeLabel:  "EFI System Partition",
			RoleHint:   "efi_system_partition_candidate",
			Name:       "EFI",
		}},
	}
}

func testFirmware(signatureType string, partitionNumber uint32, start, size uint64, signature string) uefiboot.Report {
	return uefiboot.Report{
		Status:       uefiboot.StatusAvailable,
		FirmwareType: uefiboot.FirmwareUEFI,
		BootCurrent:  "Boot0001",
		Options: []uefiboot.BootOption{{
			Number:       "Boot0001",
			Active:       true,
			Description:  "Windows Boot Manager",
			LoaderFamily: "windows_boot_manager",
			DevicePath: []uefiboot.DevicePathNode{
				{Instance: 0, Kind: "hard_drive", PartitionNumber: partitionNumber, PartitionStartLBA: start, PartitionSizeLBA: size, PartitionSignatureType: signatureType, PartitionSignatureSHA256: signature},
				{Instance: 0, Kind: "file_path", Path: "\\EFI\\Microsoft\\Boot\\bootmgfw.efi"},
			},
		}},
		MutationsApplied:      false,
		FirmwareWritesEnabled: false,
	}
}

func gptSignatureHashForTest(t *testing.T) string {
	t.Helper()
	raw, err := hex.DecodeString("0102030405060708090a0b0c0d0e0f10")
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:])
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}
