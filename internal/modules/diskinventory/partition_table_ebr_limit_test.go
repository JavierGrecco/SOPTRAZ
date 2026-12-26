package diskinventory

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestPartitionTableMBREBRChainLimitIsExplicit(t *testing.T) {
	build := func(count int) []byte {
		disk := make([]byte, 300*512)
		mbr := disk[:512]
		extended := mbr[446:462]
		extended[4] = 0x0F
		binary.LittleEndian.PutUint32(extended[8:12], 10)
		binary.LittleEndian.PutUint32(extended[12:16], 270)
		mbr[510], mbr[511] = 0x55, 0xAA
		for index := 0; index < count; index++ {
			current := uint64(10 + 2*index)
			ebr := disk[current*512 : (current+1)*512]
			data := ebr[446:462]
			data[4] = 0x83
			binary.LittleEndian.PutUint32(data[8:12], 1)
			binary.LittleEndian.PutUint32(data[12:16], 1)
			if index+1 < count {
				link := ebr[462:478]
				link[4] = 0x0F
				next := current + 2
				binary.LittleEndian.PutUint32(link[8:12], uint32(next-10))
				binary.LittleEndian.PutUint32(link[12:16], uint32(280-next))
			}
			ebr[510], ebr[511] = 0x55, 0xAA
		}
		return disk
	}

	t.Run("exactly 128 EBR sectors is supported", func(t *testing.T) {
		disk := build(partitionMBRMaxEBRCount)
		table, err := ParsePartitionTable(bytes.NewReader(disk), 512, uint64(len(disk)))
		if err != nil {
			t.Fatal(err)
		}
		if table.Status != PartitionTableValid ||
			len(table.MBRLogicalSectorLBAs()) != partitionMBRMaxEBRCount ||
			len(table.Partitions) != partitionMBRMaxEBRCount+1 {
			t.Fatalf("exact EBR chain limit did not parse fully: status=%s ebrs=%d partitions=%d findings=%#v",
				table.Status, len(table.MBRLogicalSectorLBAs()), len(table.Partitions), table.Findings)
		}
	})

	t.Run("129 EBR sectors are blocked rather than truncated", func(t *testing.T) {
		disk := build(partitionMBRMaxEBRCount + 1)
		table, err := ParsePartitionTable(bytes.NewReader(disk), 512, uint64(len(disk)))
		if err != nil {
			t.Fatal(err)
		}
		if table.Status != PartitionTablePartial || len(table.MBRLogicalSectorLBAs()) != 0 ||
			len(table.Partitions) != 1 || len(table.Findings) != 1 ||
			table.Findings[0].Code != "mbr_ebr_chain_invalid" {
			t.Fatalf("over-limit EBR chain was accepted or truncated: %#v", table)
		}
	})
}

