package diskinventory

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func buildEBRValidationDisk(extendedType, linkType byte) []byte {
	const sectorSize = 512
	disk := make([]byte, 128*sectorSize)
	mbr := disk[:sectorSize]
	extended := mbr[partitionMBRPartitionOffset : partitionMBRPartitionOffset+partitionMBRPartitionBytes]
	extended[4] = extendedType
	binary.LittleEndian.PutUint32(extended[8:12], 10)
	binary.LittleEndian.PutUint32(extended[12:16], 90)
	mbr[partitionMBRSignatureOffset], mbr[partitionMBRSignatureOffset+1] = 0x55, 0xAA

	firstEBR := disk[10*sectorSize : 11*sectorSize]
	firstData := firstEBR[partitionMBRPartitionOffset : partitionMBRPartitionOffset+partitionMBRPartitionBytes]
	firstData[4] = 0x83
	binary.LittleEndian.PutUint32(firstData[8:12], 1)
	binary.LittleEndian.PutUint32(firstData[12:16], 10)
	firstLink := firstEBR[partitionMBRPartitionOffset+partitionMBRPartitionBytes : partitionMBRPartitionOffset+2*partitionMBRPartitionBytes]
	firstLink[4] = linkType
	binary.LittleEndian.PutUint32(firstLink[8:12], 30) // Relative to the extended partition base (LBA 10).
	binary.LittleEndian.PutUint32(firstLink[12:16], 50)
	firstEBR[partitionMBRSignatureOffset], firstEBR[partitionMBRSignatureOffset+1] = 0x55, 0xAA

	secondEBR := disk[40*sectorSize : 41*sectorSize]
	secondData := secondEBR[partitionMBRPartitionOffset : partitionMBRPartitionOffset+partitionMBRPartitionBytes]
	secondData[4] = 0x83
	binary.LittleEndian.PutUint32(secondData[8:12], 1) // Relative to this EBR (LBA 40).
	binary.LittleEndian.PutUint32(secondData[12:16], 10)
	secondEBR[partitionMBRSignatureOffset], secondEBR[partitionMBRSignatureOffset+1] = 0x55, 0xAA
	return disk
}

func parseEBRValidationDisk(t *testing.T, disk []byte) PartitionTable {
	t.Helper()
	table, err := ParsePartitionTable(bytes.NewReader(disk), 512, uint64(len(disk)))
	if err != nil {
		t.Fatal(err)
	}
	return table
}

func TestPartitionTableMBRSupportsEveryExtendedTypeCodeAndEBRLinkVariant(t *testing.T) {
	for _, extendedType := range []byte{0x05, 0x0F, 0x85} {
		for _, linkType := range []byte{0x05, 0x0F, 0x85} {
			t.Run(string([]byte{extendedType, linkType}), func(t *testing.T) {
				table := parseEBRValidationDisk(t, buildEBRValidationDisk(extendedType, linkType))
				if table.Status != PartitionTableValid || len(table.MBRLogicalSectorLBAs()) != 2 ||
					len(table.Partitions) != 3 {
					t.Fatalf("valid extended-type combination was not enumerated: %#v", table)
				}
				if table.Partitions[1].FirstLBA != 11 || table.Partitions[2].FirstLBA != 41 {
					t.Fatalf("relative EBR offsets were not interpreted against their correct bases: %#v", table.Partitions)
				}
			})
		}
	}
}

func TestPartitionTableMBRBlocksMultipleExtendedContainers(t *testing.T) {
	disk := make([]byte, 128*512)
	mbr := disk[:512]
	for index, start := range []uint32{10, 60} {
		entry := mbr[partitionMBRPartitionOffset+index*partitionMBRPartitionBytes : partitionMBRPartitionOffset+(index+1)*partitionMBRPartitionBytes]
		entry[4] = 0x0F
		binary.LittleEndian.PutUint32(entry[8:12], start)
		binary.LittleEndian.PutUint32(entry[12:16], 30)
	}
	mbr[partitionMBRSignatureOffset], mbr[partitionMBRSignatureOffset+1] = 0x55, 0xAA

	table := parseEBRValidationDisk(t, disk)
	if table.Status != PartitionTablePartial || len(table.Partitions) != 2 ||
		len(table.Findings) != 1 ||
		table.Findings[0].Code != "mbr_multiple_extended_partitions_not_enumerated" ||
		len(table.MBRLogicalSectorLBAs()) != 0 {
		t.Fatalf("multiple extended containers were not fail-closed: %#v", table)
	}
}

func TestPartitionTableMBRBlocksEBRSectorInsideLogicalDataRange(t *testing.T) {
	disk := buildEBRValidationDisk(0x0F, 0x0F)
	firstEBR := disk[10*512 : 11*512]
	firstData := firstEBR[partitionMBRPartitionOffset : partitionMBRPartitionOffset+partitionMBRPartitionBytes]
	binary.LittleEndian.PutUint32(firstData[12:16], 40) // Logical data covers the next EBR at LBA 40.

	table := parseEBRValidationDisk(t, disk)
	if table.Status != PartitionTablePartial || len(table.Partitions) != 1 ||
		len(table.Findings) != 1 ||
		table.Findings[0].Code != "mbr_ebr_sector_inside_logical_partition" ||
		len(table.MBRLogicalSectorLBAs()) != 0 {
		t.Fatalf("EBR embedded in a logical data range was accepted: %#v", table)
	}
}

func TestPartitionTableMBRBlocksMalformedEBRSlotsAndLinks(t *testing.T) {
	cases := []struct {
		name   string
		mutate func([]byte)
	}{
		{
			name: "reserved third partition slot",
			mutate: func(disk []byte) {
				entry := disk[10*512+partitionMBRPartitionOffset+2*partitionMBRPartitionBytes:]
				entry[4] = 0x83
			},
		},
		{
			name: "link points to a non-extended type",
			mutate: func(disk []byte) {
				disk[10*512+partitionMBRPartitionOffset+partitionMBRPartitionBytes+4] = 0x83
			},
		},
		{
			name: "link has a nonzero boot indicator",
			mutate: func(disk []byte) {
				disk[10*512+partitionMBRPartitionOffset+partitionMBRPartitionBytes] = 0x80
			},
		},
		{
			name: "link range escapes extended container",
			mutate: func(disk []byte) {
				link := disk[10*512+partitionMBRPartitionOffset+partitionMBRPartitionBytes:]
				binary.LittleEndian.PutUint32(link[8:12], 90)
			},
		},
		{
			name: "logical data has invalid boot indicator",
			mutate: func(disk []byte) {
				disk[10*512+partitionMBRPartitionOffset] = 0x01
			},
		},
		{
			name: "linked EBR sector has invalid signature",
			mutate: func(disk []byte) {
				disk[40*512+partitionMBRSignatureOffset] = 0
				disk[40*512+partitionMBRSignatureOffset+1] = 0
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			disk := buildEBRValidationDisk(0x0F, 0x0F)
			tc.mutate(disk)
			table := parseEBRValidationDisk(t, disk)
			if table.Status != PartitionTablePartial || len(table.MBRLogicalSectorLBAs()) != 0 ||
				len(table.Partitions) != 1 || len(table.Findings) != 1 ||
				table.Findings[0].Code != "mbr_ebr_chain_invalid" {
				t.Fatalf("malformed EBR structure was not blocked: %#v", table)
			}
		})
	}
}

func FuzzPartitionTableMBREBRChainNeverPanics(f *testing.F) {
	valid := buildEBRValidationDisk(0x0F, 0x0F)
	f.Add(valid)
	f.Add(make([]byte, 128*512))
	f.Add(bytes.Repeat([]byte{0xFF}, 512))

	f.Fuzz(func(t *testing.T, image []byte) {
		if len(image) < 3*512 || len(image) > 2<<20 {
			t.Skip()
		}
		image = append([]byte(nil), image...)
		image[partitionMBRSignatureOffset] = 0x55
		image[partitionMBRSignatureOffset+1] = 0xAA
		_, _ = ParsePartitionTable(bytes.NewReader(image), 512, uint64(len(image)))
	})
}

func TestPartitionTableMBRRejectsEmptyEBRSlotsWithResidualFields(t *testing.T) {
	cases := []struct {
		name   string
		mutate func([]byte)
	}{
		{
			name: "empty data slot retains a relative start",
			mutate: func(disk []byte) {
				entry := disk[10*512+partitionMBRPartitionOffset : 10*512+partitionMBRPartitionOffset+partitionMBRPartitionBytes]
				entry[4] = 0
			},
		},
		{
			name: "empty link slot retains a range",
			mutate: func(disk []byte) {
				entry := disk[10*512+partitionMBRPartitionOffset+partitionMBRPartitionBytes : 10*512+partitionMBRPartitionOffset+2*partitionMBRPartitionBytes]
				entry[4] = 0
			},
		},
		{
			name: "fourth reserved slot is nonzero",
			mutate: func(disk []byte) {
				entry := disk[10*512+partitionMBRPartitionOffset+3*partitionMBRPartitionBytes:]
				entry[4] = 0x83
			},
		},
		{
			name: "zero relative logical data offset",
			mutate: func(disk []byte) {
				entry := disk[10*512+partitionMBRPartitionOffset : 10*512+partitionMBRPartitionOffset+partitionMBRPartitionBytes]
				binary.LittleEndian.PutUint32(entry[8:12], 0)
			},
		},
		{
			name: "zero relative EBR link offset",
			mutate: func(disk []byte) {
				entry := disk[10*512+partitionMBRPartitionOffset+partitionMBRPartitionBytes : 10*512+partitionMBRPartitionOffset+2*partitionMBRPartitionBytes]
				binary.LittleEndian.PutUint32(entry[8:12], 0)
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			disk := buildEBRValidationDisk(0x0F, 0x0F)
			tc.mutate(disk)
			table := parseEBRValidationDisk(t, disk)
			if table.Status != PartitionTablePartial || len(table.MBRLogicalSectorLBAs()) != 0 ||
				len(table.Partitions) != 1 || len(table.Findings) != 1 ||
				table.Findings[0].Code != "mbr_ebr_chain_invalid" {
				t.Fatalf("malformed empty/reserved EBR slot was accepted: %#v", table)
			}
		})
	}
}
