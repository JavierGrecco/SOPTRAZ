package windowsoffline

import (
	"encoding/binary"
	"testing"
)

func (builder *metadataHiveBuilder) addBinaryValue(name string, value []byte) uint32 {
	dataOffset := builder.addCell(value)
	nameBytes := []byte(name)
	payload := make([]byte, 0x14+len(nameBytes))
	copy(payload[:2], "vk")
	binary.LittleEndian.PutUint16(payload[2:4], uint16(len(nameBytes)))
	binary.LittleEndian.PutUint32(payload[4:8], uint32(len(value)))
	binary.LittleEndian.PutUint32(payload[8:0x0c], dataOffset)
	binary.LittleEndian.PutUint32(payload[0x0c:0x10], bcdRegistryTypeBinary)
	binary.LittleEndian.PutUint16(payload[0x10:0x12], 1)
	copy(payload[0x14:], nameBytes)
	return builder.addCell(payload)
}

func testBCDGPTDevice(partitionGUID, diskGUID, optionsGUID [16]byte) []byte {
	data := make([]byte, bcdQualifiedPartitionElementBytes)
	copy(data[:16], optionsGUID[:])
	binary.LittleEndian.PutUint32(data[16:20], bcdDeviceTypeQualifiedPartition)
	binary.LittleEndian.PutUint32(data[24:28], bcdQualifiedPartitionDataOffset)
	binary.LittleEndian.PutUint32(data[52:56], bcdQualifiedPartitionGPTStyleCode)
	copy(data[32:48], partitionGUID[:])
	copy(data[56:72], diskGUID[:])
	return data
}

func TestDecodeBCDBootDeviceReferenceQualifiedGPT(t *testing.T) {
	partitionGUID := [16]byte{0x38, 0x2c, 0x0f, 0x8e, 0xea, 0xe4, 0xba, 0x47, 0xb7, 0xfc, 0x9d, 0x8c, 0x74, 0xdc, 0xcf, 0x0b}
	diskGUID := [16]byte{0xa9, 0x94, 0x23, 0x0b, 0x5e, 0x09, 0x7d, 0x48, 0x8d, 0x48, 0x71, 0x9e, 0xcd, 0x4d, 0x78, 0xca}
	optionsGUID := [16]byte{0x22, 0x22, 0x11, 0x11, 0x33, 0x33, 0x44, 0x44, 0x55, 0x55, 0x66, 0x66, 0x77, 0x77, 0x88, 0x88}
	ref := decodeBCDBootDeviceReference(bcdElementDevice, bcdRegistryTypeBinary, testBCDGPTDevice(partitionGUID, diskGUID, optionsGUID))
	if ref.State != BCDBootConfigurationAvailable || ref.PartitionScheme != "gpt" ||
		ref.RawPartitionStyleCode == nil || *ref.RawPartitionStyleCode != bcdQualifiedPartitionGPTStyleCode ||
		ref.PartitionGUID != "{8e0f2c38-e4ea-47ba-b7fc-9d8c74dccf0b}" ||
		ref.DiskGUID != "{0b2394a9-095e-487d-8d48-719ecd4d78ca}" ||
		ref.AdditionalOptionsGUID != "{11112222-3333-4444-5555-666677778888}" {
		t.Fatalf("unexpected decoded GPT device reference: %+v", ref)
	}
	if err := validateBCDBootDeviceReference(&ref, bcdElementDevice); err != nil {
		t.Fatalf("decoded GPT reference failed boundary validation: %v", err)
	}
}

func TestDecodeBCDBootDeviceReferenceLeavesOtherEncodingsUnparsed(t *testing.T) {
	partitionGUID := [16]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	diskGUID := [16]byte{16, 15, 14, 13, 12, 11, 10, 9, 8, 7, 6, 5, 4, 3, 2, 1}
	valid := testBCDGPTDevice(partitionGUID, diskGUID, [16]byte{})
	mbrStyle := append([]byte(nil), valid...)
	binary.LittleEndian.PutUint32(mbrStyle[52:56], 1)
	if ref := decodeBCDBootDeviceReference(bcdElementDevice, bcdRegistryTypeBinary, mbrStyle); ref.State != BCDBootConfigurationUnsupported || ref.PartitionScheme != "" || ref.DiskGUID != "" || ref.PartitionGUID != "" {
		t.Fatalf("raw BCD tabletype=1 (MBR) was interpreted as GPT: %+v", ref)
	}
	other := append([]byte(nil), valid...)
	binary.LittleEndian.PutUint32(other[16:20], 5)
	if ref := decodeBCDBootDeviceReference(bcdElementDevice, bcdRegistryTypeBinary, other); ref.State != BCDBootConfigurationUnsupported {
		t.Fatalf("other device type was interpreted: %+v", ref)
	}
	badReserved := append([]byte(nil), valid...)
	badReserved[50] = 1
	if ref := decodeBCDBootDeviceReference(bcdElementDevice, bcdRegistryTypeBinary, badReserved); ref.State != BCDObjectPartial {
		t.Fatalf("nonzero reserved field was accepted: %+v", ref)
	}
	badOffset := append([]byte(nil), valid...)
	binary.LittleEndian.PutUint32(badOffset[24:28], 71)
	if ref := decodeBCDBootDeviceReference(bcdElementDevice, bcdRegistryTypeBinary, badOffset); ref.State != BCDObjectPartial {
		t.Fatalf("wrong data offset was accepted: %+v", ref)
	}
	if ref := decodeBCDBootDeviceReference(bcdElementDevice, registryTypeDWord, valid); ref.State != BCDObjectPartial {
		t.Fatalf("non-binary registry type was accepted: %+v", ref)
	}
	if ref := decodeBCDBootDeviceReference(bcdElementOSDevice, bcdRegistryTypeBinary, valid[:60]); ref.State != BCDObjectPartial {
		t.Fatalf("truncated qualified partition was accepted: %+v", ref)
	}
}

func FuzzDecodeBCDBootDeviceReference(f *testing.F) {
	seed := testBCDGPTDevice(
		[16]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16},
		[16]byte{16, 15, 14, 13, 12, 11, 10, 9, 8, 7, 6, 5, 4, 3, 2, 1},
		[16]byte{},
	)
	f.Add(seed, uint32(bcdRegistryTypeBinary))
	f.Add([]byte("not a BCD device"), uint32(bcdRegistryTypeBinary))
	f.Fuzz(func(t *testing.T, data []byte, valueType uint32) {
		if len(data) > 1024 {
			return
		}
		ref := decodeBCDBootDeviceReference(bcdElementDevice, valueType, data)
		if ref.State != BCDBootConfigurationAvailable && ref.State != BCDObjectPartial && ref.State != BCDBootConfigurationUnsupported {
			t.Fatalf("unexpected decoded state: %+v", ref)
		}
		if err := validateBCDBootDeviceReference(&ref, bcdElementDevice); err != nil {
			t.Fatalf("decoder produced an invalid typed reference: %v; ref=%+v", err, ref)
		}
	})
}
