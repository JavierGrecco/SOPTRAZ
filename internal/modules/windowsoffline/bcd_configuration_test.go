package windowsoffline

import (
	"encoding/binary"
	"strings"
	"testing"
	"unicode/utf16"
)

const (
	testBCDBootManagerGUID = "{9dea862c-5cdd-4e70-acc1-f32b344d4795}"
	testBCDLoaderOneGUID   = "{1f3a2b4c-5d6e-4789-8abc-1234567890ab}"
	testBCDLoaderTwoGUID   = "{2a3b4c5d-6e7f-489a-9bcd-2345678901bc}"
)

func buildBCDBootConfigurationFixture() []byte {
	builder := newMetadataHiveBuilder()

	bootDescription := builder.addKey("Description", nil, []uint32{
		builder.addDWordValue("Type", 0x01020002),
	})
	bootAppPath := builder.addKey("12000002", nil, []uint32{
		builder.addStringValue("Element", "\\EFI\\Microsoft\\Boot\\bootmgfw.efi"),
	})
	bootDisplayOrder := builder.addKey("24000001", nil, []uint32{
		builder.addMultiStringValue("Element", []string{testBCDLoaderOneGUID, testBCDLoaderTwoGUID}),
	})
	bootDefault := builder.addKey("23000003", nil, []uint32{
		builder.addStringValue("Element", testBCDLoaderOneGUID),
	})
	bootElements := builder.addKey("Elements", []uint32{bootAppPath, bootDisplayOrder, bootDefault}, nil)
	bootManager := builder.addKey(testBCDBootManagerGUID, []uint32{bootDescription, bootElements}, nil)

	loaderOneDescription := builder.addKey("Description", nil, []uint32{
		builder.addDWordValue("Type", 0x01020003),
	})
	loaderOneLabel := builder.addKey("12000004", nil, []uint32{
		builder.addStringValue("Element", "Windows 11 Pro"),
	})
	loaderOnePath := builder.addKey("12000002", nil, []uint32{
		builder.addStringValue("Element", "\\Windows\\System32\\winload.efi"),
	})
	loaderOneElements := builder.addKey("Elements", []uint32{loaderOneLabel, loaderOnePath}, nil)
	loaderOne := builder.addKey(testBCDLoaderOneGUID, []uint32{loaderOneDescription, loaderOneElements}, nil)

	loaderTwoDescription := builder.addKey("Description", nil, []uint32{
		builder.addDWordValue("Type", 0x01020003),
	})
	loaderTwoLabel := builder.addKey("12000004", nil, []uint32{
		builder.addStringValue("Element", "Windows Recovery"),
	})
	loaderTwoPath := builder.addKey("12000002", nil, []uint32{
		builder.addStringValue("Element", "\\Windows\\System32\\winload.efi"),
	})
	loaderTwoElements := builder.addKey("Elements", []uint32{loaderTwoLabel, loaderTwoPath}, nil)
	loaderTwo := builder.addKey(testBCDLoaderTwoGUID, []uint32{loaderTwoDescription, loaderTwoElements}, nil)

	objects := builder.addKey("Objects", []uint32{bootManager, loaderOne, loaderTwo}, nil)
	root := builder.addKey("ROOT", []uint32{objects}, nil)
	return builder.finish(root)
}

func (builder *metadataHiveBuilder) addMultiStringValue(name string, values []string) uint32 {
	joined := strings.Join(values, "\x00") + "\x00\x00"
	units := utf16.Encode([]rune(joined))
	data := make([]byte, len(units)*2)
	for index, unit := range units {
		binary.LittleEndian.PutUint16(data[index*2:index*2+2], unit)
	}
	dataOffset := builder.addCell(data)
	nameBytes := []byte(name)
	payload := make([]byte, 0x14+len(nameBytes))
	copy(payload[:2], "vk")
	binary.LittleEndian.PutUint16(payload[2:4], uint16(len(nameBytes)))
	binary.LittleEndian.PutUint32(payload[4:8], uint32(len(data)))
	binary.LittleEndian.PutUint32(payload[8:0x0c], dataOffset)
	binary.LittleEndian.PutUint32(payload[0x0c:0x10], registryTypeMultiString)
	binary.LittleEndian.PutUint16(payload[0x10:0x12], 1)
	copy(payload[0x14:], nameBytes)
	return builder.addCell(payload)
}

func TestReadBCDBootConfigurationSnapshotParsesAllowlistedBootManagerAndEntries(t *testing.T) {
	snapshot := snapshotFixture(t, buildBCDBootConfigurationFixture())
	defer snapshot.Close()

	report := ReadBCDBootConfigurationSnapshot(snapshot)
	if err := ValidateBCDBootConfigurationReport(report); err != nil {
		t.Fatalf("valid BCD configuration rejected: %v; report=%+v", err, report)
	}
	if report.Status != BCDBootConfigurationAvailable {
		t.Fatalf("configuration status = %q, want available: %+v", report.Status, report)
	}
	if report.BootManager.State != BCDObjectAvailable ||
		report.BootManager.ApplicationPath != "\\EFI\\Microsoft\\Boot\\bootmgfw.efi" {
		t.Fatalf("unexpected Boot Manager metadata: %+v", report.BootManager)
	}
	if report.DefaultObjectGUID != testBCDLoaderOneGUID {
		t.Fatalf("default object = %q, want %q", report.DefaultObjectGUID, testBCDLoaderOneGUID)
	}
	if len(report.DisplayOrder) != 2 || report.DisplayOrder[0] != testBCDLoaderOneGUID || report.DisplayOrder[1] != testBCDLoaderTwoGUID {
		t.Fatalf("unexpected display order: %#v", report.DisplayOrder)
	}
	if len(report.Entries) != 2 ||
		report.Entries[0].Description != "Windows 11 Pro" ||
		report.Entries[0].ApplicationPath != "\\Windows\\System32\\winload.efi" ||
		report.Entries[1].Description != "Windows Recovery" {
		t.Fatalf("unexpected loader entries: %+v", report.Entries)
	}
	if report.MutationsApplied || report.DiskWritesEnabled || report.ToolsInvoked {
		t.Fatal("BCD configuration inspection must remain read-only")
	}
}

func TestReadBCDBootConfigurationSnapshotDoesNotReadDirtyHive(t *testing.T) {
	data := buildBCDBootConfigurationFixture()
	binary.LittleEndian.PutUint32(data[0x08:0x0c], 2)
	binary.LittleEndian.PutUint32(data[0x1fc:0x200], registryHiveBaseBlockChecksum(data[:registryHiveBaseBlockSize]))
	snapshot := snapshotFixture(t, data)
	defer snapshot.Close()

	report := ReadBCDBootConfigurationSnapshot(snapshot)
	if report.Status != BCDBootConfigurationPartial || len(report.Entries) != 0 || report.BootManager.State != BCDObjectMissing {
		t.Fatalf("dirty BCD hive exposed semantic values: %+v", report)
	}
	if len(report.Warnings) == 0 || report.Warnings[0].Code != "bcd_semantic_hive_not_clean" {
		t.Fatalf("dirty hive warning missing: %+v", report.Warnings)
	}
}

func TestReadBCDBootConfigurationSnapshotMarksMissingDisplayOrderReference(t *testing.T) {
	builder := newMetadataHiveBuilder()
	bootDescription := builder.addKey("Description", nil, []uint32{builder.addDWordValue("Type", 0x01020002)})
	displayOrder := builder.addKey("24000001", nil, []uint32{
		builder.addMultiStringValue("Element", []string{testBCDLoaderOneGUID}),
	})
	defaultObject := builder.addKey("23000003", nil, []uint32{
		builder.addStringValue("Element", testBCDLoaderOneGUID),
	})
	elements := builder.addKey("Elements", []uint32{displayOrder, defaultObject}, nil)
	bootManager := builder.addKey(testBCDBootManagerGUID, []uint32{bootDescription, elements}, nil)
	objects := builder.addKey("Objects", []uint32{bootManager}, nil)
	root := builder.addKey("ROOT", []uint32{objects}, nil)

	snapshot := snapshotFixture(t, builder.finish(root))
	defer snapshot.Close()
	report := ReadBCDBootConfigurationSnapshot(snapshot)
	if report.Status != BCDBootConfigurationPartial || len(report.Entries) != 1 || report.Entries[0].State != BCDObjectMissing {
		t.Fatalf("missing DisplayOrder object was not preserved as partial evidence: %+v", report)
	}
	found := false
	for _, warning := range report.Warnings {
		if warning.Code == "bcd_display_order_reference_missing" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing reference warning not found: %+v", report.Warnings)
	}
}

func TestReadBCDBootConfigurationSnapshotMarksMalformedApplicationPathPartial(t *testing.T) {
	builder := newMetadataHiveBuilder()
	bootDescription := builder.addKey("Description", nil, []uint32{builder.addDWordValue("Type", 0x01020002)})
	bootAppPath := builder.addKey("12000002", nil, []uint32{
		builder.addDWordValue("Element", 7),
	})
	displayOrder := builder.addKey("24000001", nil, []uint32{
		builder.addMultiStringValue("Element", []string{}),
	})
	defaultObject := builder.addKey("23000003", nil, []uint32{
		builder.addStringValue("Element", testBCDLoaderOneGUID),
	})
	elements := builder.addKey("Elements", []uint32{bootAppPath, displayOrder, defaultObject}, nil)
	bootManager := builder.addKey(testBCDBootManagerGUID, []uint32{bootDescription, elements}, nil)
	objects := builder.addKey("Objects", []uint32{bootManager}, nil)
	root := builder.addKey("ROOT", []uint32{objects}, nil)

	snapshot := snapshotFixture(t, builder.finish(root))
	defer snapshot.Close()
	report := ReadBCDBootConfigurationSnapshot(snapshot)
	if report.BootManager.State != BCDObjectPartial || report.Status != BCDBootConfigurationPartial {
		t.Fatalf("malformed ApplicationPath was hidden by the available object type: %+v", report)
	}
}

func TestReadBCDBootConfigurationSnapshotRejectsWrongDisplayOrderRegistryType(t *testing.T) {
	builder := newMetadataHiveBuilder()
	bootDescription := builder.addKey("Description", nil, []uint32{builder.addDWordValue("Type", 0x01020002)})
	displayOrder := builder.addKey("24000001", nil, []uint32{
		builder.addStringValue("Element", testBCDLoaderOneGUID),
	})
	defaultObject := builder.addKey("23000003", nil, []uint32{
		builder.addStringValue("Element", testBCDLoaderOneGUID),
	})
	elements := builder.addKey("Elements", []uint32{displayOrder, defaultObject}, nil)
	bootManager := builder.addKey(testBCDBootManagerGUID, []uint32{bootDescription, elements}, nil)
	objects := builder.addKey("Objects", []uint32{bootManager}, nil)
	root := builder.addKey("ROOT", []uint32{objects}, nil)

	snapshot := snapshotFixture(t, builder.finish(root))
	defer snapshot.Close()
	report := ReadBCDBootConfigurationSnapshot(snapshot)
	if report.Status != BCDBootConfigurationPartial || len(report.DisplayOrder) != 0 {
		t.Fatalf("wrong registry type must not be decoded as DisplayOrder: %+v", report)
	}
}

func buildBCDBootDefaultReferenceFixture(defaultGUID string, includeDefaultObject bool) []byte {
	builder := newMetadataHiveBuilder()

	bootDescription := builder.addKey("Description", nil, []uint32{
		builder.addDWordValue("Type", 0x01020002),
	})
	bootAppPath := builder.addKey("12000002", nil, []uint32{
		builder.addStringValue("Element", "bootmgfw.efi"),
	})
	bootDisplayOrder := builder.addKey("24000001", nil, []uint32{
		builder.addMultiStringValue("Element", []string{testBCDLoaderOneGUID}),
	})
	bootDefault := builder.addKey("23000003", nil, []uint32{
		builder.addStringValue("Element", defaultGUID),
	})
	bootElements := builder.addKey("Elements", []uint32{bootAppPath, bootDisplayOrder, bootDefault}, nil)
	bootManager := builder.addKey(testBCDBootManagerGUID, []uint32{bootDescription, bootElements}, nil)

	addLoader := func(guid, description string) uint32 {
		loaderDescription := builder.addKey("Description", nil, []uint32{
			builder.addDWordValue("Type", 0x01020003),
		})
		loaderLabel := builder.addKey("12000004", nil, []uint32{
			builder.addStringValue("Element", description),
		})
		loaderPath := builder.addKey("12000002", nil, []uint32{
			builder.addStringValue("Element", "winload.efi"),
		})
		loaderElements := builder.addKey("Elements", []uint32{loaderLabel, loaderPath}, nil)
		return builder.addKey(guid, []uint32{loaderDescription, loaderElements}, nil)
	}

	loaderOne := addLoader(testBCDLoaderOneGUID, "Windows 11 Pro")
	objectKeys := []uint32{bootManager, loaderOne}
	if includeDefaultObject {
		objectKeys = append(objectKeys, addLoader(testBCDLoaderTwoGUID, "Windows Recovery"))
	}
	objects := builder.addKey("Objects", objectKeys, nil)
	root := builder.addKey("ROOT", []uint32{objects}, nil)
	return builder.finish(root)
}

func TestReadBCDBootConfigurationSnapshotValidatesDefaultObjectReferenceIndependently(t *testing.T) {
	t.Run("missing default object", func(t *testing.T) {
		snapshot := snapshotFixture(t, buildBCDBootDefaultReferenceFixture(testBCDLoaderTwoGUID, false))
		defer snapshot.Close()

		report := ReadBCDBootConfigurationSnapshot(snapshot)
		if report.Status != BCDBootConfigurationPartial || report.DefaultObjectGUID != testBCDLoaderTwoGUID {
			t.Fatalf("missing DefaultObject target was not preserved as partial evidence: %+v", report)
		}
		found := false
		for _, warning := range report.Warnings {
			if warning.Code == "bcd_default_object_reference_missing" {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing DefaultObject warning not found: %+v", report.Warnings)
		}
	})

	t.Run("valid default object outside display order", func(t *testing.T) {
		snapshot := snapshotFixture(t, buildBCDBootDefaultReferenceFixture(testBCDLoaderTwoGUID, true))
		defer snapshot.Close()

		report := ReadBCDBootConfigurationSnapshot(snapshot)
		if report.Status != BCDBootConfigurationAvailable {
			t.Fatalf("a valid DefaultObject outside DisplayOrder must remain available: %+v", report)
		}
		if len(report.DisplayOrder) != 1 || len(report.Entries) != 1 || report.DefaultObjectGUID != testBCDLoaderTwoGUID {
			t.Fatalf("unexpected independent DefaultObject evidence: %+v", report)
		}
		for _, warning := range report.Warnings {
			if warning.Code == "bcd_default_object_reference_missing" || warning.Code == "bcd_default_object_unreadable" {
				t.Fatalf("valid DefaultObject generated a reference warning: %+v", report.Warnings)
			}
		}
	})
}
