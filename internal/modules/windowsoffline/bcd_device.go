package windowsoffline

import (
	"encoding/binary"
	"errors"
	"fmt"
)

const (
	bcdElementDevice                  = "11000001"
	bcdElementOSDevice                = "21000001"
	BCDBootWindowsOSLoaderObjectType  = uint32(0x10200003)
	bcdWindowsOSLoaderObjectType      = BCDBootWindowsOSLoaderObjectType
	bcdRegistryTypeBinary             = uint32(3)
	bcdDeviceTypeQualifiedPartition   = uint32(6)
	bcdQualifiedPartitionDataOffset   = uint32(72)
	bcdQualifiedPartitionElementBytes = 88
	bcdQualifiedPartitionGPTStyleCode = uint32(0)
	maxBCDDeviceElementBytes          = 256
)

// BCDBootDeviceReference exposes only interpreted identifiers, never raw bytes.
type BCDBootDeviceReference struct {
	ElementID             string  `json:"element_id"`
	State                 string  `json:"state"`
	DeviceType            *uint32 `json:"device_type,omitempty"`
	DataSizeBytes         uint32  `json:"data_size_bytes,omitempty"`
	AdditionalOptionsGUID string  `json:"additional_options_guid,omitempty"`
	RawPartitionStyleCode *uint32 `json:"raw_partition_style_code,omitempty"`
	PartitionScheme       string  `json:"partition_scheme,omitempty"`
	DiskGUID              string  `json:"disk_guid,omitempty"`
	PartitionGUID         string  `json:"partition_guid,omitempty"`
}

func readBCDBootDeviceReference(view registryHiveView, guid, elementID string) *BCDBootDeviceReference {
	data, valueType, state, err := readBCDElementData(view, guid, elementID)
	if err != nil || state == "invalid" {
		return &BCDBootDeviceReference{ElementID: elementID, State: BCDObjectPartial}
	}
	if state == "missing" {
		return &BCDBootDeviceReference{ElementID: elementID, State: BCDObjectMissing}
	}
	if state != bcdElementPresent {
		return &BCDBootDeviceReference{ElementID: elementID, State: BCDObjectPartial}
	}
	ref := decodeBCDBootDeviceReference(elementID, valueType, data)
	return &ref
}

// decodeBCDBootDeviceReference interprets only the qualified-partition GPT
// wire form. Unknown styles and device types remain unsupported, never guessed.
func decodeBCDBootDeviceReference(elementID string, valueType uint32, data []byte) BCDBootDeviceReference {
	ref := BCDBootDeviceReference{
		ElementID:     elementID,
		State:         BCDObjectPartial,
		DataSizeBytes: uint32(min(len(data), maxBCDDeviceElementBytes)),
	}
	if elementID != bcdElementDevice && elementID != bcdElementOSDevice {
		return ref
	}
	if valueType != bcdRegistryTypeBinary || len(data) < 20 || len(data) > maxBCDDeviceElementBytes {
		return ref
	}
	deviceType := binary.LittleEndian.Uint32(data[16:20])
	ref.DeviceType = &deviceType
	if len(data) < 32 {
		return ref
	}
	if !bcdByteSliceIsZero(data[:16]) {
		ref.AdditionalOptionsGUID = formatBCDBinaryGUID(data[:16])
	}
	if deviceType != bcdDeviceTypeQualifiedPartition {
		ref.State = BCDBootConfigurationUnsupported
		return ref
	}
	// The 16-byte device header is followed by a 56-byte qualified-partition
	// payload. Reserved fields and the payload offset must match the observed form.
	if len(data) != bcdQualifiedPartitionElementBytes ||
		binary.LittleEndian.Uint32(data[20:24]) != 0 ||
		binary.LittleEndian.Uint32(data[24:28]) != bcdQualifiedPartitionDataOffset ||
		binary.LittleEndian.Uint32(data[28:32]) != 0 ||
		!bcdByteSliceIsZero(data[48:52]) ||
		!bcdByteSliceIsZero(data[72:88]) {
		return ref
	}
	style := binary.LittleEndian.Uint32(data[52:56])
	ref.RawPartitionStyleCode = &style
	if style != bcdQualifiedPartitionGPTStyleCode {
		ref.State = BCDBootConfigurationUnsupported
		return ref
	}
	partitionGUID, partitionOK := bcdBinaryGUID(data[32:48])
	diskGUID, diskOK := bcdBinaryGUID(data[56:72])
	if !partitionOK || !diskOK {
		return ref
	}
	ref.State = BCDBootConfigurationAvailable
	ref.PartitionScheme = "gpt"
	ref.PartitionGUID = partitionGUID
	ref.DiskGUID = diskGUID
	return ref
}

func validateBCDBootDeviceReference(ref *BCDBootDeviceReference, expectedElementID string) error {
	if ref == nil {
		return nil
	}
	if ref.ElementID != expectedElementID ||
		(ref.State != BCDBootConfigurationAvailable && ref.State != BCDObjectMissing &&
			ref.State != BCDObjectPartial && ref.State != BCDBootConfigurationUnsupported) ||
		ref.DataSizeBytes > maxBCDDeviceElementBytes {
		return errors.New("BCD device reference violates its bounded element contract")
	}
	if ref.AdditionalOptionsGUID != "" {
		if _, _, err := normalizeBCDGUID(ref.AdditionalOptionsGUID); err != nil {
			return errors.New("BCD device additional options GUID is invalid")
		}
	}
	if ref.State == BCDBootConfigurationAvailable {
		if ref.DeviceType == nil || *ref.DeviceType != bcdDeviceTypeQualifiedPartition ||
			ref.RawPartitionStyleCode == nil || *ref.RawPartitionStyleCode != bcdQualifiedPartitionGPTStyleCode ||
			ref.PartitionScheme != "gpt" {
			return errors.New("available BCD device reference is not a qualified GPT partition")
		}
		if _, _, err := normalizeBCDGUID(ref.DiskGUID); err != nil {
			return errors.New("BCD device disk GUID is invalid")
		}
		if _, _, err := normalizeBCDGUID(ref.PartitionGUID); err != nil {
			return errors.New("BCD device partition GUID is invalid")
		}
	} else if ref.PartitionScheme != "" || ref.DiskGUID != "" || ref.PartitionGUID != "" {
		return errors.New("unavailable BCD device reference contains interpreted partition identity")
	}
	return nil
}

func bcdBinaryGUID(data []byte) (string, bool) {
	if len(data) != 16 || bcdByteSliceIsZero(data) {
		return "", false
	}
	return formatBCDBinaryGUID(data), true
}

func formatBCDBinaryGUID(data []byte) string {
	if len(data) != 16 {
		return ""
	}
	return fmt.Sprintf(
		"{%08x-%04x-%04x-%02x%02x-%02x%02x%02x%02x%02x%02x}",
		binary.LittleEndian.Uint32(data[0:4]),
		binary.LittleEndian.Uint16(data[4:6]),
		binary.LittleEndian.Uint16(data[6:8]),
		data[8], data[9], data[10], data[11], data[12], data[13], data[14], data[15],
	)
}

func bcdByteSliceIsZero(data []byte) bool {
	for _, value := range data {
		if value != 0 {
			return false
		}
	}
	return true
}
