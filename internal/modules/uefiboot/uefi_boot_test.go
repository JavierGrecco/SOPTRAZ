package uefiboot

import (
	"context"
	"encoding/binary"
	"testing"
)

type testSource struct {
	firmwareType string
	variables    map[string][]byte
	errors       map[string]error
}

func (source testSource) FirmwareType(context.Context) (string, error) {
	return source.firmwareType, nil
}

func (source testSource) ReadVariable(_ context.Context, name string) ([]byte, error) {
	if err := source.errors[name]; err != nil {
		return nil, err
	}
	value, exists := source.variables[name]
	if !exists {
		return nil, ErrVariableNotFound
	}
	return append([]byte(nil), value...), nil
}

func TestParseBootOrder(t *testing.T) {
	data := make([]byte, 6)
	binary.LittleEndian.PutUint16(data[0:2], 0x0001)
	binary.LittleEndian.PutUint16(data[2:4], 0x00A4)
	binary.LittleEndian.PutUint16(data[4:6], 0xFFFF)
	got, err := ParseBootOrder(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0] != 1 || got[1] != 0xA4 || got[2] != 0xFFFF {
		t.Fatalf("unexpected boot order: %#v", got)
	}
}

func TestParseBootOrderRejectsMalformedAndDuplicateValues(t *testing.T) {
	for name, data := range map[string][]byte{
		"empty":     {},
		"odd":       {1, 0, 2},
		"duplicate": {1, 0, 1, 0},
		"too many":  make([]byte, MaxBootOptions*2+2),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseBootOrder(data); err == nil {
				t.Fatal("malformed BootOrder accepted")
			}
		})
	}
}

func TestParseLoadOptionRecognizesWindowsBootManagerAndHashesPartitionSignature(t *testing.T) {
	data := buildLoadOption("Windows Boot Manager", `\EFI\Microsoft\Boot\bootmgfw.efi`, 0x02)
	option, err := ParseLoadOption(0x0002, data)
	if err != nil {
		t.Fatal(err)
	}
	if option.Number != "Boot0002" || !option.Active || option.Description != "Windows Boot Manager" {
		t.Fatalf("unexpected option metadata: %#v", option)
	}
	if option.LoaderFamily != "windows_boot_manager" {
		t.Fatalf("loader family = %q", option.LoaderFamily)
	}
	if len(option.DevicePath) != 2 || option.DevicePath[0].Kind != "hard_drive" || option.DevicePath[1].Kind != "file_path" {
		t.Fatalf("unexpected device path: %#v", option.DevicePath)
	}
	partition := option.DevicePath[0]
	if partition.PartitionNumber != 3 || partition.PartitionStartLBA != 2048 || partition.PartitionSizeLBA != 102400 {
		t.Fatalf("unexpected hard-drive node: %#v", partition)
	}
	if partition.PartitionSignatureType != "gpt" || len(partition.PartitionSignatureSHA256) != 64 {
		t.Fatalf("partition signature was not pseudonymized: %#v", partition)
	}
}

func TestParseLoadOptionRecognizesLinuxBootCandidates(t *testing.T) {
	for _, test := range []struct {
		path string
		want string
	}{
		{`\EFI\ubuntu\shimx64.efi`, "linux_bootloader_candidate"},
		{`\EFI\systemd\systemd-bootx64.efi`, "systemd_boot_candidate"},
		{`\EFI\BOOT\BOOTX64.EFI`, "uefi_fallback_candidate"},
	} {
		option, err := ParseLoadOption(1, buildLoadOption("Linux entry", test.path, 0x01))
		if err != nil {
			t.Fatal(err)
		}
		if option.LoaderFamily != test.want {
			t.Fatalf("path %q: loader family = %q, want %q", test.path, option.LoaderFamily, test.want)
		}
	}
}

func TestParseLoadOptionKeepsOptionalDataPresenceWithoutExposingBytes(t *testing.T) {
	data := append(buildLoadOption("Windows Boot Manager", `\EFI\Microsoft\Boot\bootmgfw.efi`, 0x02), 0xAA, 0xBB, 0xCC)
	option, err := ParseLoadOption(4, data)
	if err != nil {
		t.Fatal(err)
	}
	if !option.OptionalDataPresent {
		t.Fatal("optional data presence was not recorded")
	}
	if len(option.DevicePath) != 2 {
		t.Fatalf("optional data changed parsed device path: %#v", option.DevicePath)
	}
}

func TestParseLoadOptionRejectsMalformedLengthsAndPaths(t *testing.T) {
	valid := buildLoadOption("Windows Boot Manager", `\EFI\Microsoft\Boot\bootmgfw.efi`, 0x02)
	truncated := append([]byte(nil), valid...)
	binary.LittleEndian.PutUint16(truncated[4:6], 0xFFFF)
	badEnd := append([]byte(nil), valid...)
	badEnd[len(badEnd)-3] = 0
	badPath := buildLoadOption("Linux entry", `\EFI\..\evil.efi`, 0x01)
	badSignature := buildLoadOption("Windows Boot Manager", `\EFI\Microsoft\Boot\bootmgfw.efi`, 0x02)
	descriptionBytes := (len("Windows Boot Manager") + 1) * 2
	signatureTypeOffset := 6 + descriptionBytes + 41
	badSignature[signatureTypeOffset] = 9

	for name, fixture := range map[string][]byte{
		"truncated device path": truncated,
		"missing end node":      badEnd,
		"unsafe file path":      badPath,
		"unknown signature":     badSignature,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseLoadOption(1, fixture); err == nil {
				t.Fatal("malformed EFI_LOAD_OPTION accepted")
			}
		})
	}
}

func TestParseLoadOptionRejectsUnpairedSurrogate(t *testing.T) {
	data := buildLoadOption("Windows Boot Manager", `\EFI\Microsoft\Boot\bootmgfw.efi`, 0x02)
	data[6] = 0x00
	data[7] = 0xD8
	if _, err := ParseLoadOption(1, data); err == nil {
		t.Fatal("unpaired UTF-16 surrogate accepted")
	}
}

func TestCollectUEFIBootReportIsReadOnlyAndKeepsMissingOptionsPartial(t *testing.T) {
	order := make([]byte, 4)
	binary.LittleEndian.PutUint16(order[0:2], 0x0001)
	binary.LittleEndian.PutUint16(order[2:4], 0x0002)
	current := []byte{0x01, 0x00}
	source := testSource{
		firmwareType: FirmwareUEFI,
		variables: map[string][]byte{
			"BootOrder":   order,
			"BootCurrent": current,
			"Boot0001":    buildLoadOption("Windows Boot Manager", `\EFI\Microsoft\Boot\bootmgfw.efi`, 2),
		},
	}
	report := Collect(context.Background(), source)
	if report.Status != StatusPartial {
		t.Fatalf("status = %q, want partial for missing Boot0002", report.Status)
	}
	if report.BootCurrent != "Boot0001" || len(report.BootOrder) != 2 || len(report.Options) != 1 {
		t.Fatalf("unexpected collected report: %#v", report)
	}
	if report.MutationsApplied || report.FirmwareWritesEnabled {
		t.Fatal("UEFI inventory must never mutate firmware")
	}
	if report.Findings[0].Code != "uefi_boot_option_missing" {
		t.Fatalf("unexpected findings: %#v", report.Findings)
	}
}

func TestCollectUEFIBootReportMarksBIOSUnsupported(t *testing.T) {
	report := Collect(context.Background(), testSource{firmwareType: FirmwareBIOS})
	if report.Status != StatusUnsupported || report.FirmwareType != FirmwareBIOS {
		t.Fatalf("unexpected BIOS report: %#v", report)
	}
}

func TestCollectUEFIBootReportMarksDeniedNVRAMAccessPartial(t *testing.T) {
	source := testSource{
		firmwareType: FirmwareUEFI,
		errors:       map[string]error{"BootOrder": ErrVariableAccessDenied},
	}
	report := Collect(context.Background(), source)
	if report.Status != StatusPartial || len(report.Findings) == 0 {
		t.Fatalf("unexpected access-denied report: %#v", report)
	}
	if report.MutationsApplied || report.FirmwareWritesEnabled {
		t.Fatal("access-denied report must remain read-only")
	}
}

func buildLoadOption(description, path string, signatureType byte) []byte {
	descriptionUnits := make([]uint16, 0, len(description)+1)
	for _, value := range description {
		descriptionUnits = append(descriptionUnits, uint16(value))
	}
	descriptionUnits = append(descriptionUnits, 0)
	descriptionBytes := make([]byte, len(descriptionUnits)*2)
	for index, unit := range descriptionUnits {
		binary.LittleEndian.PutUint16(descriptionBytes[index*2:index*2+2], unit)
	}

	fileUnits := make([]uint16, 0, len(path)+1)
	for _, value := range path {
		fileUnits = append(fileUnits, uint16(value))
	}
	fileUnits = append(fileUnits, 0)
	filePayload := make([]byte, len(fileUnits)*2)
	for index, unit := range fileUnits {
		binary.LittleEndian.PutUint16(filePayload[index*2:index*2+2], unit)
	}

	hardDrive := make([]byte, 42)
	hardDrive[0], hardDrive[1] = 0x04, 0x01
	binary.LittleEndian.PutUint16(hardDrive[2:4], uint16(len(hardDrive)))
	binary.LittleEndian.PutUint32(hardDrive[4:8], 3)
	binary.LittleEndian.PutUint64(hardDrive[8:16], 2048)
	binary.LittleEndian.PutUint64(hardDrive[16:24], 102400)
	for index := 0; index < 16; index++ {
		hardDrive[24+index] = byte(index + 1)
	}
	mbrType := byte(2)
	if signatureType == 1 {
		mbrType = 1
	}
	hardDrive[40], hardDrive[41] = mbrType, signatureType

	fileNode := make([]byte, 4+len(filePayload))
	fileNode[0], fileNode[1] = 0x04, 0x04
	binary.LittleEndian.PutUint16(fileNode[2:4], uint16(len(fileNode)))
	copy(fileNode[4:], filePayload)

	end := []byte{0x7F, 0xFF, 4, 0}
	devicePath := append(append(append([]byte{}, hardDrive...), fileNode...), end...)
	result := make([]byte, 6+len(descriptionBytes)+len(devicePath))
	binary.LittleEndian.PutUint32(result[0:4], 1)
	binary.LittleEndian.PutUint16(result[4:6], uint16(len(devicePath)))
	copy(result[6:], descriptionBytes)
	copy(result[6+len(descriptionBytes):], devicePath)
	return result
}
