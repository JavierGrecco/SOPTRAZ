package diskinventory

import (
	"encoding/binary"
	"fmt"
)

const (
	scsiVPDDeviceIdentificationPage = 0x83
	scsiVPDHeaderSize               = 4
	scsiVPDDescriptorHeaderSize     = 4
)

// SCSIVPD83Report is a metadata-only view of a captured SCSI Device
// Identification VPD page. It deliberately never contains designator bytes:
// those values can identify a LUN, target port, enclosure or virtual device.
type SCSIVPD83Report struct {
	SchemaVersion               string                `json:"schema_version"`
	PageCode                    uint8                 `json:"page_code"`
	PageLength                  uint16                `json:"page_length"`
	DescriptorCount             int                   `json:"descriptor_count"`
	LogicalUnitDesignatorCount  int                   `json:"logical_unit_designator_count"`
	TargetPortDesignatorCount   int                   `json:"target_port_designator_count"`
	TargetDeviceDesignatorCount int                   `json:"target_device_designator_count"`
	Descriptors                 []SCSIVPD83Designator `json:"descriptors"`
	IdentifierValuesRedacted    bool                  `json:"identifier_values_redacted"`
	PhysicalIdentityVerified    bool                  `json:"physical_identity_verified"`
	DeviceOpened                bool                  `json:"device_opened"`
	ToolInvoked                 bool                  `json:"tool_invoked"`
	MutationsApplied            bool                  `json:"mutations_applied"`
	ScopeNote                   string                `json:"scope_note"`
}

// SCSIVPD83Designator preserves the association and descriptor metadata. It
// intentionally omits the raw identifier and does not create stable IDs.
type SCSIVPD83Designator struct {
	Index                   int    `json:"index"`
	AssociationCode         uint8  `json:"association_code"`
	Association             string `json:"association"`
	CodeSetCode             uint8  `json:"code_set_code"`
	CodeSet                 string `json:"code_set"`
	ProtocolIdentifierValid bool   `json:"protocol_identifier_valid"`
	ProtocolIdentifier      *uint8 `json:"protocol_identifier,omitempty"`
	DesignatorTypeCode      uint8  `json:"designator_type_code"`
	DesignatorType          string `json:"designator_type"`
	IdentifierLength        int    `json:"identifier_length"`
	IdentifierValueRedacted bool   `json:"identifier_value_redacted"`
}

// ParseSCSIVPD83 parses a complete binary VPD page 0x83 capture. It validates
// page and descriptor boundaries, preserves each association (logical unit,
// target port or target device) and discards all identifier values.
func ParseSCSIVPD83(data []byte) (SCSIVPD83Report, error) {
	if len(data) < scsiVPDHeaderSize {
		return SCSIVPD83Report{}, fmt.Errorf("SCSI VPD capture is shorter than the 4-byte header")
	}
	if data[1] != scsiVPDDeviceIdentificationPage {
		return SCSIVPD83Report{}, fmt.Errorf("SCSI VPD page code is 0x%02x; expected 0x83", data[1])
	}

	pageLength := binary.BigEndian.Uint16(data[2:4])
	expectedLength := scsiVPDHeaderSize + int(pageLength)
	if len(data) != expectedLength {
		return SCSIVPD83Report{}, fmt.Errorf(
			"SCSI VPD page length declares %d bytes after the header; capture has %d",
			pageLength, len(data)-scsiVPDHeaderSize,
		)
	}

	report := SCSIVPD83Report{
		SchemaVersion:            "1.0.0",
		PageCode:                 scsiVPDDeviceIdentificationPage,
		PageLength:               pageLength,
		Descriptors:              []SCSIVPD83Designator{},
		IdentifierValuesRedacted: true,
		PhysicalIdentityVerified: false,
		DeviceOpened:             false,
		ToolInvoked:              false,
		MutationsApplied:         false,
		ScopeNote: "VPD 0x83 puede describir una unidad lógica (incluido un LUN virtual), un puerto o un dispositivo SCSI. " +
			"El parser conserva esa asociación y no convierte ningún designator en identidad física ni prueba independencia de discos.",
	}

	for offset := scsiVPDHeaderSize; offset < len(data); {
		remaining := len(data) - offset
		if remaining < scsiVPDDescriptorHeaderSize {
			return SCSIVPD83Report{}, fmt.Errorf("truncated SCSI VPD designator header at offset %d", offset)
		}
		descriptor := data[offset : offset+scsiVPDDescriptorHeaderSize]
		identifierLength := int(descriptor[3])
		if identifierLength == 0 {
			return SCSIVPD83Report{}, fmt.Errorf("empty SCSI VPD designator at offset %d", offset)
		}
		if descriptor[1]&0x40 != 0 || descriptor[2] != 0 {
			return SCSIVPD83Report{}, fmt.Errorf("reserved SCSI VPD descriptor bits are nonzero at offset %d", offset)
		}
		if remaining-scsiVPDDescriptorHeaderSize < identifierLength {
			return SCSIVPD83Report{}, fmt.Errorf("SCSI VPD designator overruns the declared page at offset %d", offset)
		}

		codeSet := descriptor[0] & 0x0f
		codeSetName, ok := scsiVPDCodeSetName(codeSet)
		if !ok {
			return SCSIVPD83Report{}, fmt.Errorf("reserved SCSI VPD code set 0x%x at offset %d", codeSet, offset)
		}
		protocolIdentifierValid := descriptor[1]&0x80 != 0
		associationCode := (descriptor[1] >> 4) & 0x03
		association, ok := scsiVPDAssociationName(associationCode)
		if !ok {
			return SCSIVPD83Report{}, fmt.Errorf("reserved SCSI VPD association 0x%x at offset %d", associationCode, offset)
		}
		designatorTypeCode := descriptor[1] & 0x0f
		protocolIdentifier := uint8(descriptor[0] >> 4)
		var protocolIdentifierPointer *uint8
		if protocolIdentifierValid {
			protocolIdentifierPointer = &protocolIdentifier
		}

		report.Descriptors = append(report.Descriptors, SCSIVPD83Designator{
			Index:                   len(report.Descriptors) + 1,
			AssociationCode:         associationCode,
			Association:             association,
			CodeSetCode:             codeSet,
			CodeSet:                 codeSetName,
			ProtocolIdentifierValid: protocolIdentifierValid,
			ProtocolIdentifier:      protocolIdentifierPointer,
			DesignatorTypeCode:      designatorTypeCode,
			DesignatorType:          scsiVPDDesignatorTypeName(designatorTypeCode),
			IdentifierLength:        identifierLength,
			IdentifierValueRedacted: true,
		})
		switch associationCode {
		case 0:
			report.LogicalUnitDesignatorCount++
		case 1:
			report.TargetPortDesignatorCount++
		case 2:
			report.TargetDeviceDesignatorCount++
		}
		report.DescriptorCount++
		offset += scsiVPDDescriptorHeaderSize + identifierLength
	}
	return report, nil
}

func scsiVPDCodeSetName(code uint8) (string, bool) {
	switch code {
	case 1:
		return "binary", true
	case 2:
		return "ASCII", true
	case 3:
		return "UTF-8", true
	default:
		return "", false
	}
}

func scsiVPDAssociationName(code uint8) (string, bool) {
	switch code {
	case 0:
		return "logical_unit", true
	case 1:
		return "target_port", true
	case 2:
		return "target_device", true
	default:
		return "", false
	}
}

func scsiVPDDesignatorTypeName(code uint8) string {
	switch code {
	case 0:
		return "vendor_specific"
	case 1:
		return "t10_vendor_id"
	case 2:
		return "eui64"
	case 3:
		return "naa"
	case 4:
		return "relative_target_port"
	case 5:
		return "target_port_group"
	case 6:
		return "logical_unit_group"
	case 7:
		return "md5_logical_unit_identifier"
	case 8:
		return "scsi_name_string"
	default:
		return "reserved_or_unknown"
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
