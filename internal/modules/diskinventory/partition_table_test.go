package diskinventory

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"hash/crc32"
	"io"
	"testing"
)

type partitionFixture struct {
	first, last uint64
	unique      byte
	name        string
}

func makeGPTFixture(sector uint32, sectors uint64, parts []partitionFixture) []byte {
	const count, size = 8, 128
	disk := make([]byte, int(uint64(sector)*sectors))
	mbr := disk[:512]
	entry := mbr[partitionMBRPartitionOffset : partitionMBRPartitionOffset+partitionMBRPartitionBytes]
	entry[4] = 0xEE
	protective := sectors - 1
	if protective > uint64(^uint32(0)) {
		protective = uint64(^uint32(0))
	}
	binary.LittleEndian.PutUint32(entry[8:12], 1)
	binary.LittleEndian.PutUint32(entry[12:16], uint32(protective))
	mbr[510], mbr[511] = 0x55, 0xAA

	array := make([]byte, count*size)
	for i, p := range parts {
		row := array[i*size : (i+1)*size]
		writeFixtureGUID(row[:16], 0x28)
		writeFixtureGUID(row[16:32], p.unique)
		binary.LittleEndian.PutUint64(row[32:40], p.first)
		binary.LittleEndian.PutUint64(row[40:48], p.last)
		for j, r := range []rune(p.name) {
			if j >= 36 {
				break
			}
			binary.LittleEndian.PutUint16(row[56+j*2:], uint16(r))
		}
	}
	crc := crc32.ChecksumIEEE(array)
	primaryEntries, backupEntries := uint64(2), sectors-3
	copy(disk[primaryEntries*uint64(sector):], array)
	copy(disk[backupEntries*uint64(sector):], array)
	diskGUID := make([]byte, 16)
	writeFixtureGUID(diskGUID, 0x11)
	firstUsable, lastUsable := uint64(34), sectors-4
	writeFixtureHeader(disk[uint64(sector):uint64(2)*uint64(sector)], sector, 1, sectors-1, firstUsable, lastUsable, diskGUID, primaryEntries, count, size, crc)
	backupOffset := (sectors - 1) * uint64(sector)
	writeFixtureHeader(disk[backupOffset:backupOffset+uint64(sector)], sector, sectors-1, 1, firstUsable, lastUsable, diskGUID, backupEntries, count, size, crc)
	return disk
}

func writeFixtureHeader(dst []byte, sector uint32, current, backup, first, last uint64, guid []byte, entries uint64, count, size uint32, arrayCRC uint32) {
	copy(dst[:8], partitionGPTSignature)
	binary.LittleEndian.PutUint32(dst[8:12], 0x00010000)
	binary.LittleEndian.PutUint32(dst[12:16], 92)
	binary.LittleEndian.PutUint64(dst[24:32], current)
	binary.LittleEndian.PutUint64(dst[32:40], backup)
	binary.LittleEndian.PutUint64(dst[40:48], first)
	binary.LittleEndian.PutUint64(dst[48:56], last)
	copy(dst[56:72], guid)
	binary.LittleEndian.PutUint64(dst[72:80], entries)
	binary.LittleEndian.PutUint32(dst[80:84], count)
	binary.LittleEndian.PutUint32(dst[84:88], size)
	binary.LittleEndian.PutUint32(dst[88:92], arrayCRC)
	binary.LittleEndian.PutUint32(dst[16:20], crc32.ChecksumIEEE(dst[:92]))
}

func writeFixtureGUID(dst []byte, seed byte) {
	for i := range dst {
		dst[i] = seed + byte(i)
	}
}

func TestPartitionTableGPTChecksBothCopiesAnd4Kn(t *testing.T) {
	for _, sector := range []uint32{512, 4096} {
		disk := makeGPTFixture(sector, 100, []partitionFixture{{first: 34, last: 40, unique: 0x31, name: "Datos"}})
		table, err := ParsePartitionTable(bytes.NewReader(disk), sector, uint64(len(disk)))
		if err != nil {
			t.Fatal(err)
		}
		if table.Scheme != PartitionSchemeGPT || table.Status != PartitionTableValid ||
			table.Integrity != PartitionIntegrityGPTBothCopies || !table.BackupEntriesChecked || !table.BackupEntriesMatch {
			t.Fatalf("GPT copies not fully verified: %#v", table)
		}
		if len(table.Partitions) != 1 || table.Partitions[0].SizeBytes != 7*uint64(sector) || table.Partitions[0].Name != "Datos" {
			t.Fatalf("unexpected GPT partition: %#v", table.Partitions)
		}
	}
}

func TestPartitionTableGPTUsesBackupOnlyAsPartialEvidence(t *testing.T) {
	disk := makeGPTFixture(512, 100, []partitionFixture{{first: 34, last: 40, unique: 0x31}})
	disk[512+16] ^= 0x80
	table, err := ParsePartitionTable(bytes.NewReader(disk), 512, uint64(len(disk)))
	if err != nil {
		t.Fatal(err)
	}
	if table.Status != PartitionTablePartial || table.PrimaryHeaderStatus != "invalid" ||
		table.BackupHeaderStatus != "valid" || table.Integrity != PartitionIntegrityGPTBackupOnly || len(table.Partitions) != 1 {
		t.Fatalf("backup-only evidence not marked partial: %#v", table)
	}
}

func TestPartitionTableGPTRejectsCorruptionDisagreementAndOverlap(t *testing.T) {
	disk := makeGPTFixture(512, 100, []partitionFixture{{first: 34, last: 40, unique: 0x31}})
	disk[512+16] ^= 0x80
	disk[99*512+16] ^= 0x80
	if _, err := ParsePartitionTable(bytes.NewReader(disk), 512, uint64(len(disk))); err == nil {
		t.Fatal("both corrupt GPT copies were accepted")
	}
	overlap := makeGPTFixture(512, 100, []partitionFixture{
		{first: 34, last: 40, unique: 0x31}, {first: 40, last: 45, unique: 0x51},
	})
	if _, err := ParsePartitionTable(bytes.NewReader(overlap), 512, uint64(len(overlap))); err == nil {
		t.Fatal("overlapping GPT entries were accepted")
	}
}

func TestPartitionTableGPTReportsCopyDisagreement(t *testing.T) {
	disk := makeGPTFixture(512, 100, []partitionFixture{{first: 34, last: 40, unique: 0x31}})
	entries := append([]byte(nil), disk[2*512:2*512+8*128]...)
	binary.LittleEndian.PutUint64(entries[40:48], 41)
	arrayCRC := crc32.ChecksumIEEE(entries)
	backupEntries := uint64(97)
	copy(disk[backupEntries*512:], entries)
	header := disk[99*512 : 100*512]
	binary.LittleEndian.PutUint32(header[88:92], arrayCRC)
	binary.LittleEndian.PutUint32(header[16:20], 0)
	binary.LittleEndian.PutUint32(header[16:20], crc32.ChecksumIEEE(header[:92]))
	table, err := ParsePartitionTable(bytes.NewReader(disk), 512, uint64(len(disk)))
	if err != nil {
		t.Fatal(err)
	}
	if table.Status != PartitionTablePartial || table.BackupEntriesMatch || table.Partitions[0].LastLBA != 40 {
		t.Fatalf("GPT disagreement not surfaced: %#v", table)
	}
}

func TestPartitionTableMBRAndExtendedPartition(t *testing.T) {
	disk := make([]byte, 100*512)
	mbr := disk[:512]
	mbrDiskSignature := []byte{0x12, 0x34, 0x56, 0x78}
	copy(mbr[440:444], mbrDiskSignature)
	primary := mbr[446:462]
	primary[4] = 0x07
	binary.LittleEndian.PutUint32(primary[8:12], 1)
	binary.LittleEndian.PutUint32(primary[12:16], 10)
	extended := mbr[462:478]
	extended[4] = 0x0F
	binary.LittleEndian.PutUint32(extended[8:12], 20)
	binary.LittleEndian.PutUint32(extended[12:16], 61)
	mbr[510], mbr[511] = 0x55, 0xAA

	firstEBR := disk[20*512 : 21*512]
	firstData := firstEBR[446:462]
	firstData[4] = 0x07
	binary.LittleEndian.PutUint32(firstData[8:12], 1)
	binary.LittleEndian.PutUint32(firstData[12:16], 8)
	firstLink := firstEBR[462:478]
	firstLink[4] = 0x0F
	binary.LittleEndian.PutUint32(firstLink[8:12], 20)
	binary.LittleEndian.PutUint32(firstLink[12:16], 41)
	firstEBR[510], firstEBR[511] = 0x55, 0xAA

	secondEBR := disk[40*512 : 41*512]
	secondData := secondEBR[446:462]
	secondData[4] = 0x83
	binary.LittleEndian.PutUint32(secondData[8:12], 1)
	binary.LittleEndian.PutUint32(secondData[12:16], 8)
	secondEBR[510], secondEBR[511] = 0x55, 0xAA

	table, err := ParsePartitionTable(bytes.NewReader(disk), 512, uint64(len(disk)))
	if err != nil {
		t.Fatal(err)
	}
	if table.Scheme != PartitionSchemeMBR || table.Status != PartitionTableValid ||
		table.Integrity != PartitionIntegrityMBRStructural || len(table.Partitions) != 4 {
		t.Fatalf("unexpected MBR result: %#v", table)
	}
	expectedSignatureHash := sha256.Sum256(mbrDiskSignature)
	if table.MBRDiskSignatureSHA256() != hex.EncodeToString(expectedSignatureHash[:]) {
		t.Fatal("MBR disk signature fingerprint was not captured")
	}
	if table.Partitions[0].TypeLabel != "HPFS/NTFS/exFAT (MBR 0x07)" ||
		table.Partitions[0].RoleHint != "microsoft_basic_data_candidate" ||
		table.Partitions[0].RoleEvidence != "mbr_type_code" {
		t.Fatalf("MBR type classification missing from parsed table: %#v", table.Partitions[0])
	}
	if !table.Partitions[1].IsExtended || table.Partitions[2].Number != 5 ||
		!table.Partitions[2].IsLogical || table.Partitions[2].ParentNumber != 2 ||
		table.Partitions[2].FirstLBA != 21 || table.Partitions[3].Number != 6 ||
		table.Partitions[3].MBRType != 0x83 || table.Partitions[3].FirstLBA != 41 {
		t.Fatalf("logical EBR partitions were not enumerated correctly: %#v", table.Partitions)
	}
	gotEBRs := table.MBRLogicalSectorLBAs()
	if len(gotEBRs) != 2 || gotEBRs[0] != 20 || gotEBRs[1] != 40 {
		t.Fatalf("unexpected EBR chain sectors: %#v", gotEBRs)
	}
	gotEBRs[0] = 999
	if table.MBRLogicalSectorLBAs()[0] != 20 {
		t.Fatal("EBR sector accessor exposed mutable internal state")
	}
}

func TestPartitionTableMBRMarksInvalidEBRChainsPartial(t *testing.T) {
	disk := make([]byte, 100*512)
	mbr := disk[:512]
	extended := mbr[446:462]
	extended[4] = 0x0F
	binary.LittleEndian.PutUint32(extended[8:12], 10)
	binary.LittleEndian.PutUint32(extended[12:16], 80)
	mbr[510], mbr[511] = 0x55, 0xAA
	ebr := disk[10*512 : 11*512]
	data := ebr[446:462]
	data[4] = 0x07
	binary.LittleEndian.PutUint32(data[8:12], 1)
	binary.LittleEndian.PutUint32(data[12:16], 10)
	link := ebr[462:478]
	link[4] = 0x0F
	binary.LittleEndian.PutUint32(link[8:12], 10)
	binary.LittleEndian.PutUint32(link[12:16], 50)
	ebr[510], ebr[511] = 0x55, 0xAA
	secondEBR := disk[20*512 : 21*512]
	secondLink := secondEBR[462:478]
	secondLink[4] = 0x0F
	binary.LittleEndian.PutUint32(secondLink[8:12], 10)
	binary.LittleEndian.PutUint32(secondLink[12:16], 50)
	secondEBR[510], secondEBR[511] = 0x55, 0xAA

	table, err := ParsePartitionTable(bytes.NewReader(disk), 512, uint64(len(disk)))
	if err != nil {
		t.Fatal(err)
	}
	if table.Status != PartitionTablePartial || len(table.Partitions) != 1 ||
		len(table.Findings) != 1 || table.Findings[0].Code != "mbr_ebr_chain_invalid" {
		t.Fatalf("cyclic EBR chain was not blocked: %#v", table)
	}
}

func TestPartitionTableMBRRejectsLogicalPartitionEscapingExtendedContainer(t *testing.T) {
	disk := make([]byte, 100*512)
	mbr := disk[:512]
	extended := mbr[446:462]
	extended[4] = 0x0F
	binary.LittleEndian.PutUint32(extended[8:12], 10)
	binary.LittleEndian.PutUint32(extended[12:16], 20)
	mbr[510], mbr[511] = 0x55, 0xAA
	ebr := disk[10*512 : 11*512]
	data := ebr[446:462]
	data[4] = 0x07
	binary.LittleEndian.PutUint32(data[8:12], 1)
	binary.LittleEndian.PutUint32(data[12:16], 30)
	ebr[510], ebr[511] = 0x55, 0xAA
	table, err := ParsePartitionTable(bytes.NewReader(disk), 512, uint64(len(disk)))
	if err != nil {
		t.Fatal(err)
	}
	if table.Status != PartitionTablePartial || len(table.Partitions) != 1 ||
		table.Findings[0].Code != "mbr_ebr_chain_invalid" {
		t.Fatalf("out-of-container logical partition was accepted: %#v", table)
	}
}

func TestPartitionTableRejectsHybridOverlapAndBadGeometry(t *testing.T) {
	hybrid := makeGPTFixture(512, 100, nil)
	extra := hybrid[462:478]
	extra[4] = 0x07
	binary.LittleEndian.PutUint32(extra[8:12], 34)
	binary.LittleEndian.PutUint32(extra[12:16], 10)
	if _, err := ParsePartitionTable(bytes.NewReader(hybrid), 512, uint64(len(hybrid))); err == nil {
		t.Fatal("hybrid MBR/GPT layout was accepted")
	}
	mbr := make([]byte, 100*512)
	mbr[510], mbr[511] = 0x55, 0xAA
	if _, err := ParsePartitionTable(bytes.NewReader(mbr), 2048, uint64(len(mbr))); err == nil {
		t.Fatal("unsupported sector size was accepted")
	}
	if _, err := ParsePartitionTable(bytes.NewReader(mbr), 512, uint64(len(mbr)-1)); err == nil {
		t.Fatal("unaligned disk geometry was accepted")
	}
}

type partitionShortReaderAt struct{ data []byte }

func (r partitionShortReaderAt) ReadAt(dst []byte, off int64) (int, error) {
	if off < 0 || off >= int64(len(r.data)) {
		return 0, io.EOF
	}
	n := copy(dst[:len(dst)/2], r.data[off:])
	return n, io.EOF
}

func TestPartitionTableRejectsShortRead(t *testing.T) {
	disk := makeGPTFixture(512, 100, []partitionFixture{{first: 34, last: 40, unique: 0x31}})
	if _, err := ParsePartitionTable(partitionShortReaderAt{disk}, 512, uint64(len(disk))); err == nil {
		t.Fatal("short read was accepted")
	}
}
