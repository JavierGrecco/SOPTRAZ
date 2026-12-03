package diskinventory

import (
	"encoding/json"
	"strings"
	"testing"
)

func makeSCSIVPD83Page(descriptors ...[]byte) []byte {
	length := 0
	for _, descriptor := range descriptors {
		length += len(descriptor)
	}
	page := []byte{0x00, 0x83, byte(length >> 8), byte(length)}
	for _, descriptor := range descriptors {
		page = append(page, descriptor...)
	}
	return page
}

func TestParseSCSIVPD83PreservesDescriptorAssociationAndProtocolScope(t *testing.T) {
	logicalUnitNAA := []byte{0x61, 0x83, 0x00, 0x08, 0x50, 0x01, 0x23, 0x45, 0x67, 0x89, 0xab, 0xcd}
	targetPortEUI := []byte{0x61, 0x92, 0x00, 0x08, 0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, 0x88}
	targetDeviceName := []byte{0x03, 0x28, 0x00, 0x07, 's', 'c', 's', 'i', ':', 'x', 'y'}
	raw := makeSCSIVPD83Page(logicalUnitNAA, targetPortEUI, targetDeviceName)

	report, err := ParseSCSIVPD83(raw)
	if err != nil {
		t.Fatal(err)
	}
	if report.PageCode != 0x83 || report.PageLength != 35 || report.DescriptorCount != 3 {
		t.Fatalf("unexpected VPD 0x83 summary: %#v", report)
	}
	if report.LogicalUnitDesignatorCount != 1 || report.TargetPortDesignatorCount != 1 ||
		report.TargetDeviceDesignatorCount != 1 {
		t.Fatalf("association counts were collapsed: %#v", report)
	}
	first, second, third := report.Descriptors[0], report.Descriptors[1], report.Descriptors[2]
	if first.Association != "logical_unit" || first.DesignatorType != "naa" ||
		!first.ProtocolIdentifierValid || first.ProtocolIdentifier == nil || *first.ProtocolIdentifier != 6 ||
		first.CodeSet != "binary" || first.IdentifierLength != 8 {
		t.Fatalf("logical-unit descriptor was not preserved: %#v", first)
	}
	if second.Association != "target_port" || second.DesignatorType != "eui64" ||
		!second.ProtocolIdentifierValid || second.ProtocolIdentifier == nil || *second.ProtocolIdentifier != 6 ||
		second.CodeSet != "binary" {
		t.Fatalf("target-port descriptor was not preserved: %#v", second)
	}
	if third.Association != "target_device" || third.DesignatorType != "scsi_name_string" ||
		third.ProtocolIdentifierValid || third.ProtocolIdentifier != nil || third.CodeSet != "UTF-8" {
		t.Fatalf("target-device descriptor was not preserved: %#v", third)
	}
	if report.PhysicalIdentityVerified || report.DeviceOpened || report.ToolInvoked || report.MutationsApplied {
		t.Fatalf("offline VPD parsing overstated access or physical identity: %#v", report)
	}
	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"500123456789abcd", "1122334455667788", "scsi:xy"} {
		if strings.Contains(string(encoded), secret) {
			t.Fatalf("raw SCSI designator leaked into JSON: %s", encoded)
		}
	}
}

func TestParseSCSIVPD83RejectsMalformedPageAndDescriptorBoundaries(t *testing.T) {
	malformed := [][]byte{
		{0x00, 0x83, 0x00},
		{0x00, 0x80, 0x00, 0x00},
		{0x00, 0x83, 0x00, 0x05, 0x01},
		{0x00, 0x83, 0x00, 0x00, 0x01},
		{0x00, 0x83, 0x00, 0x01, 0x01},
		{0x00, 0x83, 0x00, 0x04, 0x01, 0x03, 0x00, 0x00},
		{0x00, 0x83, 0x00, 0x05, 0x01, 0x03, 0x00, 0x02, 0x11},
		{0x00, 0x83, 0x00, 0x08, 0x01, 0x03, 0x01, 0x04, 0x10, 0x20, 0x30, 0x40},
		{0x00, 0x83, 0x00, 0x08, 0x01, 0x43, 0x00, 0x04, 0x10, 0x20, 0x30, 0x40},
		{0x00, 0x83, 0x00, 0x05, 0x00, 0x03, 0x00, 0x01, 0x11},
		{0x00, 0x83, 0x00, 0x05, 0x01, 0x33, 0x00, 0x01, 0x11},
	}
	for index, raw := range malformed {
		t.Run(string(rune('a'+index)), func(t *testing.T) {
			if _, err := ParseSCSIVPD83(raw); err == nil {
				t.Fatalf("malformed input was accepted: %x", raw)
			}
		})
	}
}

func TestParseSCSIVPD83PreservesUnknownDesignatorCodeWithoutPromotion(t *testing.T) {
	raw := makeSCSIVPD83Page([]byte{0x01, 0x0f, 0x00, 0x01, 0xaa})
	report, err := ParseSCSIVPD83(raw)
	if err != nil {
		t.Fatal(err)
	}
	if report.DescriptorCount != 1 || report.Descriptors[0].DesignatorType != "reserved_or_unknown" ||
		report.PhysicalIdentityVerified {
		t.Fatalf("unknown descriptor was not preserved conservatively: %#v", report)
	}
}

// FuzzParseSCSIVPD83 exercises page-length and descriptor-boundary validation.
// A successful parse must never expose the identifier values from the capture.
func FuzzParseSCSIVPD83(f *testing.F) {
	f.Add([]byte{
		0x00, 0x83, 0x00, 0x0c,
		0x61, 0x83, 0x00, 0x08, 0x50, 0x01, 0x23, 0x45, 0x67, 0x89, 0xab, 0xcd,
	})
	f.Add([]byte{0x00, 0x83, 0x00, 0x00})
	f.Add([]byte{0x00, 0x83, 0x00, 0x05, 0x01})
	f.Add([]byte{0x00, 0x83, 0x00, 0x04, 0x61, 0x83, 0x00, 0x08})
	f.Fuzz(func(t *testing.T, data []byte) {
		report, err := ParseSCSIVPD83(data)
		if err != nil {
			return
		}
		if !report.IdentifierValuesRedacted || report.PhysicalIdentityVerified ||
			report.DeviceOpened || report.ToolInvoked || report.MutationsApplied {
			t.Fatalf("SCSI VPD parser overstated identity or access: %#v", report)
		}
		if report.DescriptorCount != len(report.Descriptors) {
			t.Fatalf("descriptor count mismatch: %#v", report)
		}
		for _, descriptor := range report.Descriptors {
			if !descriptor.IdentifierValueRedacted || descriptor.IdentifierLength < 1 {
				t.Fatalf("descriptor exposed or accepted an empty identifier: %#v", descriptor)
			}
		}
	})
}
