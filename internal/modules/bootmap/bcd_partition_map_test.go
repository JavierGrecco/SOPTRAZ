package bootmap

import (
	"context"
	"errors"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsoffline"
)

const (
	testBCDObjectGUID = "{1f3a2b4c-5d6e-4789-8abc-1234567890ab}"
	testBCDDiskGUID   = "{11111111-2222-3333-4444-555555555555}"
	testBCDPartOne    = "{8e0f2c38-e4ea-47ba-b7fc-9d8c74dccf0b}"
	testBCDPartTwo    = "{02030405-0607-0809-0a0b-0c0d0e0f1011}"
)

func bcdDeviceRef(elementID, diskGUID, partitionGUID string) *windowsoffline.BCDBootDeviceReference {
	deviceType := uint32(6)
	style := uint32(0)
	return &windowsoffline.BCDBootDeviceReference{
		ElementID: elementID, State: windowsoffline.BCDBootConfigurationAvailable,
		DeviceType: &deviceType, DataSizeBytes: 88, RawPartitionStyleCode: &style,
		PartitionScheme: "gpt", DiskGUID: diskGUID, PartitionGUID: partitionGUID,
	}
}

func bcdConfiguration(device, osDevice *windowsoffline.BCDBootDeviceReference) windowsoffline.BCDBootConfigurationReport {
	bootManagerType := uint32(0x10100002)
	loaderType := windowsoffline.BCDBootWindowsOSLoaderObjectType
	return windowsoffline.BCDBootConfigurationReport{
		SchemaVersion: windowsoffline.BCDBootConfigurationSchemaVersion,
		Status:        windowsoffline.BCDBootConfigurationAvailable,
		BootManager: windowsoffline.BCDBootObject{
			ID:    "{9dea862c-5cdd-4e70-acc1-f32b344d4795}",
			State: windowsoffline.BCDObjectAvailable, ObjectType: &bootManagerType,
		},
		DefaultObjectGUID: testBCDObjectGUID,
		DisplayOrder:      []string{testBCDObjectGUID},
		Entries: []windowsoffline.BCDBootObject{{
			ID: testBCDObjectGUID, State: windowsoffline.BCDObjectAvailable,
			ObjectType: &loaderType, Description: "Windows 11 Pro",
			ApplicationPath: "\\Windows\\System32\\winload.efi",
			Device:          device, OSDevice: osDevice,
		}},
		Warnings:         []windowsoffline.BCDBootConfigurationWarning{},
		MutationsApplied: false, DiskWritesEnabled: false, ToolsInvoked: false,
		ScopeNote: "Synthetic BCD configuration; read-only.",
	}
}

func bcdGPTTable() diskinventory.PartitionTable {
	table := gptTestTable()
	table.DiskGUID = "11111111-2222-3333-4444-555555555555"
	table.Partitions[0].UniqueGUID = "8e0f2c38-e4ea-47ba-b7fc-9d8c74dccf0b"
	table.Partitions = append(table.Partitions, diskinventory.PartitionTableEntry{
		Number: 2, UniqueGUID: "02030405-0607-0809-0a0b-0c0d0e0f1011",
		FirstLBA: 4096, LastLBA: 6143, Name: "Windows",
	})
	return table
}

func correlateBCDBootWith(
	configuration windowsoffline.BCDBootConfigurationReport,
	candidates []diskinventory.PhysicalDiskCandidate,
	inventories map[uint32]diskinventory.PhysicalDiskPartitionInventory,
) BCDBootPartitionMapReport {
	enumerate := func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
		return diskinventory.PhysicalDiskEnumeration{
			CollectionStatus: diskinventory.CollectionOK,
			Disks:            candidates, Findings: []diskinventory.Finding{},
		}, nil
	}
	inspect := func(_ context.Context, number uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
		inventory, ok := inventories[number]
		if !ok {
			return diskinventory.PhysicalDiskPartitionInventory{}, errors.New("fixture inventory missing")
		}
		return inventory, nil
	}
	return CorrelateBCDBootConfiguration(context.Background(), &configuration, enumerate, inspect)
}

func TestCorrelateBCDBootConfigurationMapsDeviceAndOSDeviceIndependently(t *testing.T) {
	candidate := testCandidate(0, "a")
	report := correlateBCDBootWith(
		bcdConfiguration(
			bcdDeviceRef("11000001", testBCDDiskGUID, testBCDPartOne),
			bcdDeviceRef("21000001", testBCDDiskGUID, testBCDPartTwo),
		),
		[]diskinventory.PhysicalDiskCandidate{candidate},
		map[uint32]diskinventory.PhysicalDiskPartitionInventory{0: testInventory(candidate, bcdGPTTable())},
	)
	if report.Status != StatusAvailable || len(report.References) != 2 {
		t.Fatalf("unexpected BCD partition map: %+v", report)
	}
	device, osDevice := report.References[0], report.References[1]
	if device.Role != BCDBootPartitionRoleDevice || device.Status != ReferenceMatchedUnique ||
		osDevice.Role != BCDBootPartitionRoleOSDevice || osDevice.Status != ReferenceMatchedUnique {
		t.Fatalf("Device / OSDevice roles or statuses collapsed: %+v", report.References)
	}
	if device.Matches[0].PartitionNumber != 1 || osDevice.Matches[0].PartitionNumber != 2 ||
		device.Matches[0].DiskFingerprint != candidate.Device.StableID ||
		osDevice.Matches[0].DiskFingerprint != candidate.Device.StableID {
		t.Fatalf("references did not map independently to their partition GUIDs: %+v", report.References)
	}
	if err := ValidateBCDBootPartitionMapReport(report); err != nil {
		t.Fatalf("valid BCD partition map rejected: %v", err)
	}
	if report.MutationsApplied {
		t.Fatal("BCD physical correlation must remain read-only")
	}
}


func TestCorrelateBCDBootConfigurationMapsDeviceAndOSDeviceToDifferentDisks(t *testing.T) {
	loaderDisk := testCandidate(0, "a")
	windowsDisk := testCandidate(1, "b")
	loaderTable := bcdGPTTable()
	loaderTable.Partitions = loaderTable.Partitions[:1]

	windowsTable := bcdGPTTable()
	windowsTable.DiskGUID = "22222222-3333-4444-5555-666666666666"
	windowsTable.Partitions = []diskinventory.PartitionTableEntry{{
		Number: 1, UniqueGUID: "02030405-0607-0809-0a0b-0c0d0e0f1011",
		FirstLBA: 2048, LastLBA: 4095, Name: "Windows",
	}}

	report := correlateBCDBootWith(
		bcdConfiguration(
			bcdDeviceRef("11000001", testBCDDiskGUID, testBCDPartOne),
			bcdDeviceRef("21000001", "{22222222-3333-4444-5555-666666666666}", testBCDPartTwo),
		),
		[]diskinventory.PhysicalDiskCandidate{loaderDisk, windowsDisk},
		map[uint32]diskinventory.PhysicalDiskPartitionInventory{
			0: testInventory(loaderDisk, loaderTable),
			1: testInventory(windowsDisk, windowsTable),
		},
	)
	if report.Status != StatusAvailable || len(report.References) != 2 {
		t.Fatalf("unexpected cross-disk BCD map: %+v", report)
	}
	device, osDevice := report.References[0], report.References[1]
	if device.Status != ReferenceMatchedUnique || osDevice.Status != ReferenceMatchedUnique ||
		device.Matches[0].DiskNumber != 0 || osDevice.Matches[0].DiskNumber != 1 ||
		device.Matches[0].DiskFingerprint == osDevice.Matches[0].DiskFingerprint {
		t.Fatalf("Device and OSDevice were not resolved to distinct physical disks: %+v", report.References)
	}
}

func TestCorrelateBCDBootConfigurationPartialBCDDoesNotClaimUniqueMatches(t *testing.T) {
	candidate := testCandidate(0, "a")
	configuration := bcdConfiguration(
		bcdDeviceRef("11000001", testBCDDiskGUID, testBCDPartOne),
		bcdDeviceRef("21000001", testBCDDiskGUID, testBCDPartTwo),
	)
	configuration.Status = windowsoffline.BCDBootConfigurationPartial
	report := correlateBCDBootWith(configuration, []diskinventory.PhysicalDiskCandidate{candidate},
		map[uint32]diskinventory.PhysicalDiskPartitionInventory{0: testInventory(candidate, bcdGPTTable())})
	if report.Status != StatusPartial ||
		report.References[0].Status != ReferenceMatchedObservedIncomplete ||
		report.References[1].Status != ReferenceMatchedObservedIncomplete {
		t.Fatalf("partial BCD configuration produced a unique assertion: %+v", report)
	}
}

func TestCorrelateBCDBootConfigurationCapsDuplicateProviderMatches(t *testing.T) {
	candidate := testCandidate(0, "a")
	table := bcdGPTTable()
	for i := 0; i < MaxDisksInspected+8; i++ {
		table.Partitions = append(table.Partitions, diskinventory.PartitionTableEntry{
			Number: uint32(i + 3), UniqueGUID: "8e0f2c38-e4ea-47ba-b7fc-9d8c74dccf0b",
			FirstLBA: uint64(7000 + i*2), LastLBA: uint64(7001 + i*2),
		})
	}
	report := correlateBCDBootWith(
		bcdConfiguration(
			bcdDeviceRef("11000001", testBCDDiskGUID, testBCDPartOne),
			bcdDeviceRef("21000001", testBCDDiskGUID, testBCDPartTwo),
		),
		[]diskinventory.PhysicalDiskCandidate{candidate},
		map[uint32]diskinventory.PhysicalDiskPartitionInventory{0: testInventory(candidate, table)},
	)
	if report.References[0].Status != ReferenceAmbiguous ||
		len(report.References[0].Matches) != MaxDisksInspected {
		t.Fatalf("duplicate provider matches were not bounded and marked ambiguous: %+v", report.References[0])
	}
}
func TestCorrelateBCDBootConfigurationMarksClonedGPTIdentitiesAmbiguous(t *testing.T) {
	first, second := testCandidate(0, "a"), testCandidate(1, "b")
	table := bcdGPTTable()
	report := correlateBCDBootWith(
		bcdConfiguration(
			bcdDeviceRef("11000001", testBCDDiskGUID, testBCDPartOne),
			bcdDeviceRef("21000001", testBCDDiskGUID, testBCDPartTwo),
		),
		[]diskinventory.PhysicalDiskCandidate{first, second},
		map[uint32]diskinventory.PhysicalDiskPartitionInventory{
			0: testInventory(first, table), 1: testInventory(second, table),
		},
	)
	if report.Status != StatusPartial || report.References[0].Status != ReferenceAmbiguous ||
		report.References[1].Status != ReferenceAmbiguous || len(report.References[0].Matches) != 2 {
		t.Fatalf("cloned GPT identities must remain ambiguous: %+v", report.References)
	}
}

func TestCorrelateBCDBootConfigurationDoesNotClaimUniqueMatchOnPartialTable(t *testing.T) {
	candidate := testCandidate(0, "a")
	table := bcdGPTTable()
	table.Status = diskinventory.PartitionTablePartial
	report := correlateBCDBootWith(
		bcdConfiguration(
			bcdDeviceRef("11000001", testBCDDiskGUID, testBCDPartOne),
			bcdDeviceRef("21000001", testBCDDiskGUID, testBCDPartTwo),
		),
		[]diskinventory.PhysicalDiskCandidate{candidate},
		map[uint32]diskinventory.PhysicalDiskPartitionInventory{0: testInventory(candidate, table)},
	)
	if report.Status != StatusPartial || report.References[0].Status != ReferenceMatchedObservedIncomplete {
		t.Fatalf("partial table produced a unique assertion: %+v", report.References)
	}
}

func TestCorrelateBCDBootConfigurationRequiresReadOnlyIdentityRevalidation(t *testing.T) {
	candidate := testCandidate(0, "a")
	inventory := testInventory(candidate, bcdGPTTable())
	inventory.ReadOnlyHandle = false
	report := correlateBCDBootWith(
		bcdConfiguration(
			bcdDeviceRef("11000001", testBCDDiskGUID, testBCDPartOne),
			bcdDeviceRef("21000001", testBCDDiskGUID, testBCDPartTwo),
		),
		[]diskinventory.PhysicalDiskCandidate{candidate},
		map[uint32]diskinventory.PhysicalDiskPartitionInventory{0: inventory},
	)
	if report.Status != StatusPartial || report.References[0].Status != ReferenceUnresolvedIncomplete ||
		len(report.References[0].Matches) != 0 {
		t.Fatalf("non-read-only inventory contributed a BCD match: %+v", report.References)
	}
}

func TestCorrelateBCDBootConfigurationDistinguishesMismatchFromMissingPair(t *testing.T) {
	candidate := testCandidate(0, "a")
	configuration := bcdConfiguration(
		bcdDeviceRef("11000001", "{aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee}", testBCDPartOne),
		bcdDeviceRef("21000001", testBCDDiskGUID, "{aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee}"),
	)
	report := correlateBCDBootWith(configuration, []diskinventory.PhysicalDiskCandidate{candidate},
		map[uint32]diskinventory.PhysicalDiskPartitionInventory{0: testInventory(candidate, bcdGPTTable())})
	if report.References[0].Status != ReferenceMetadataMismatch || report.References[1].Status != ReferenceMetadataMismatch {
		t.Fatalf("GUIDs observed separately but not as declared pairs should remain metadata mismatches: %+v", report.References)
	}
}

func TestCorrelateBCDBootConfigurationDoesNotDeclareNotFoundOnPartialEnumeration(t *testing.T) {
	configuration := bcdConfiguration(
		bcdDeviceRef("11000001", testBCDDiskGUID, testBCDPartOne),
		bcdDeviceRef("21000001", testBCDDiskGUID, testBCDPartTwo),
	)
	enumerate := func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
		return diskinventory.PhysicalDiskEnumeration{CollectionStatus: diskinventory.CollectionPartial}, nil
	}
	report := CorrelateBCDBootConfiguration(context.Background(), &configuration, enumerate,
		func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
			t.Fatal("partial enumeration must not inspect disks")
			return diskinventory.PhysicalDiskPartitionInventory{}, nil
		})
	if report.Status != StatusPartial || report.References[0].Status != ReferenceUnresolvedIncomplete {
		t.Fatalf("partial enumeration was reported as conclusive: %+v", report.References)
	}
}

func TestCorrelateBCDBootConfigurationLeavesUnsupportedAndMissingElementsUnresolved(t *testing.T) {
	candidate := testCandidate(0, "a")
	otherDeviceType := uint32(5)
	unsupported := &windowsoffline.BCDBootDeviceReference{
		ElementID: "11000001", State: windowsoffline.BCDBootConfigurationUnsupported,
		DeviceType: &otherDeviceType, DataSizeBytes: 88,
	}
	missing := &windowsoffline.BCDBootDeviceReference{ElementID: "21000001", State: windowsoffline.BCDObjectMissing}
	report := correlateBCDBootWith(
		bcdConfiguration(unsupported, missing),
		[]diskinventory.PhysicalDiskCandidate{candidate},
		map[uint32]diskinventory.PhysicalDiskPartitionInventory{0: testInventory(candidate, bcdGPTTable())},
	)
	if report.References[0].Status != ReferenceUnresolvable || report.References[1].Status != ReferenceUnresolvable {
		t.Fatalf("unsupported/missing BCD elements received a physical match: %+v", report.References)
	}
}

func TestCorrelateBCDBootConfigurationRejectsMalformedSemanticReport(t *testing.T) {
	configuration := bcdConfiguration(
		bcdDeviceRef("11000001", testBCDDiskGUID, testBCDPartOne),
		bcdDeviceRef("21000001", testBCDDiskGUID, testBCDPartTwo),
	)
	configuration.MutationsApplied = true
	report := CorrelateBCDBootConfiguration(context.Background(), &configuration, nil, nil)
	if report.Status != StatusPartial || report.DisksInspected != 0 {
		t.Fatalf("mutating BCD report must not be correlated: %+v", report)
	}
}
