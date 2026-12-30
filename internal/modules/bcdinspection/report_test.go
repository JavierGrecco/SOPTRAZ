package bcdinspection

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"
	"unicode/utf16"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsoffline"
)

const (
	testSectorSize      = 512
	testTotalSectors    = 5073
	testReservedSectors = 1
	testFATCount        = 2
	testFATSectors      = 20
	testRootEntries     = 512
	testRootSectors     = testRootEntries * 32 / testSectorSize
	testDataStart       = (testReservedSectors + testFATCount*testFATSectors + testRootSectors) * testSectorSize
)

func TestInspectWindowsBCDStoreAcceptsOnlyStructurallyCleanREGFSnapshot(t *testing.T) {
	hive := makeCleanRegistryHive()
	image := makeFAT16ImageWithBCD(hive)

	report := InspectWindowsBCDStore(nil, bytes.NewReader(image), uint64(len(image)))
	if err := ValidateReport(report); err != nil {
		t.Fatalf("valid BCD report rejected: %v; report=%+v", err, report)
	}
	if report.RegistryHiveStatus != windowsoffline.RegistryHiveClean {
		t.Fatalf("valid hive not reported as structurally clean: %+v", report)
	}
	if report.Status != StatusPartial || report.Configuration == nil || report.Configuration.Status != windowsoffline.BCDBootConfigurationPartial {
		t.Fatalf("a REGF-clean hive without BCD object structure must remain semantically partial: %+v", report)
	}
	if report.FileSizeBytes != uint32(len(hive)) || len(report.SnapshotSHA256) != 64 {
		t.Fatalf("missing BCD size or snapshot digest: %+v", report)
	}
	if report.MutationsApplied || report.DiskWritesEnabled || report.ToolsInvoked {
		t.Fatal("BCD inspection must remain read-only")
	}
}

func TestInspectWindowsBCDStoreKeepsDirtyAndCorruptStatesDistinct(t *testing.T) {
	dirty := makeCleanRegistryHive()
	binary.LittleEndian.PutUint32(dirty[0x08:0x0c], 8)
	binary.LittleEndian.PutUint32(dirty[0x1fc:0x200], registryHiveChecksum(dirty[:4096]))
	dirtyReport := InspectWindowsBCDStore(nil, bytes.NewReader(makeFAT16ImageWithBCD(dirty)), uint64(len(makeFAT16ImageWithBCD(dirty))))
	if dirtyReport.Status != StatusPartial || dirtyReport.RegistryHiveStatus != windowsoffline.RegistryHiveDirtyUnreplayed {
		t.Fatalf("dirty hive state was not preserved: %+v", dirtyReport)
	}

	corrupt := make([]byte, 8192)
	corruptImage := makeFAT16ImageWithBCD(corrupt)
	corruptReport := InspectWindowsBCDStore(nil, bytes.NewReader(corruptImage), uint64(len(corruptImage)))
	if corruptReport.Status != StatusCorrupt || corruptReport.RegistryHiveStatus != windowsoffline.RegistryHiveCorrupt {
		t.Fatalf("invalid REGF data was not distinguished from an unavailable read: %+v", corruptReport)
	}
}

func TestInspectWindowsBCDStoreReportsMissingAndReadFailureWithoutClaimingCorruption(t *testing.T) {
	image := makeFAT16ImageWithBCD(makeCleanRegistryHive())
	dir := fat16Cluster(image, 4)
	for offset := 0; offset < 32; offset++ {
		dir[offset] = 0
	}
	missing := InspectWindowsBCDStore(nil, bytes.NewReader(image), uint64(len(image)))
	if missing.Status != StatusUnavailable || missing.RegistryHiveStatus != windowsoffline.RegistryHiveUnavailable {
		t.Fatalf("missing BCD result = %+v", missing)
	}

	image = makeFAT16ImageWithBCD(makeCleanRegistryHive())
	reader := failingReaderAt{source: bytes.NewReader(image), failAt: testDataStart + 5*testSectorSize}
	failed := InspectWindowsBCDStore(nil, reader, uint64(len(image)))
	if failed.Status != StatusPartial || failed.RegistryHiveStatus != windowsoffline.RegistryHivePartial {
		t.Fatalf("physical read failure was misclassified: %+v", failed)
	}
}

func TestInspectWindowsBCDStoreRejectsMalformedReportInvariants(t *testing.T) {
	report := Report{
		SchemaVersion:      SchemaVersion,
		Status:             StatusAvailable,
		Path:               WindowsBCDPath,
		FileSizeBytes:      8192,
		SnapshotSHA256:     "",
		RegistryHiveStatus: windowsoffline.RegistryHiveClean,
		Findings:           []Finding{},
	}
	// A valid-looking status without an actual snapshot digest must not pass.
	if err := ValidateReport(report); err == nil {
		t.Fatal("available report without snapshot digest was accepted")
	}
	report = Report{
		SchemaVersion:      SchemaVersion,
		Status:             StatusPartial,
		Path:               WindowsBCDPath,
		RegistryHiveStatus: windowsoffline.RegistryHivePartial,
		Findings:           []Finding{},
	}
	report.DiskWritesEnabled = true
	if err := ValidateReport(report); err == nil {
		t.Fatal("report claiming disk writes was accepted")
	}
}

func makeFAT16ImageWithBCD(content []byte) []byte {
	const totalBytes = testTotalSectors * testSectorSize
	image := make([]byte, totalBytes)
	boot := image[:testSectorSize]
	boot[0], boot[1], boot[2] = 0xEB, 0x3C, 0x90
	copy(boot[3:11], []byte("MSWIN4.1"))
	binary.LittleEndian.PutUint16(boot[11:13], testSectorSize)
	boot[13] = 1
	binary.LittleEndian.PutUint16(boot[14:16], testReservedSectors)
	boot[16] = testFATCount
	binary.LittleEndian.PutUint16(boot[17:19], testRootEntries)
	binary.LittleEndian.PutUint16(boot[19:21], testTotalSectors)
	boot[21] = 0xF8
	binary.LittleEndian.PutUint16(boot[22:24], testFATSectors)
	binary.LittleEndian.PutUint16(boot[24:26], 63)
	binary.LittleEndian.PutUint16(boot[26:28], 255)
	boot[510], boot[511] = 0x55, 0xAA

	clusters := (len(content) + testSectorSize - 1) / testSectorSize
	for copyIndex := 0; copyIndex < testFATCount; copyIndex++ {
		fatStart := (testReservedSectors + copyIndex*testFATSectors) * testSectorSize
		putFAT16(image, fatStart, 0, 0xFFF8)
		putFAT16(image, fatStart, 1, 0xFFFF)
		for _, cluster := range []uint16{2, 3, 4} {
			putFAT16(image, fatStart, cluster, 0xFFFF)
		}
		for index := 0; index < clusters; index++ {
			cluster := uint16(7 + index)
			next := uint16(0xFFFF)
			if index+1 < clusters {
				next = cluster + 1
			}
			putFAT16(image, fatStart, cluster, next)
		}
	}

	rootOffset := (testReservedSectors + testFATCount*testFATSectors) * testSectorSize
	writeFAT16Entry(image[rootOffset:rootOffset+32], []byte("EFI        "), 0x10, 2, 0)
	dirEFI := fat16Cluster(image, 2)
	shortMicrosoft := []byte("MICROS~1   ")
	copy(dirEFI[:32], makeLongNameRecord("Microsoft", shortMicrosoft))
	writeFAT16Entry(dirEFI[32:64], shortMicrosoft, 0x10, 3, 0)
	writeFAT16Entry(fat16Cluster(image, 3)[:32], []byte("BOOT       "), 0x10, 4, 0)
	writeFAT16Entry(fat16Cluster(image, 4)[:32], []byte("BCD        "), 0x20, 7, uint32(len(content)))

	for index := 0; index < clusters; index++ {
		start := index * testSectorSize
		end := min(start+testSectorSize, len(content))
		copy(fat16Cluster(image, uint16(7+index)), content[start:end])
	}
	return image
}

func makeCleanRegistryHive() []byte {
	const baseSize = 4096
	const binSize = 4096
	data := make([]byte, baseSize+binSize)
	copy(data[:4], "regf")
	binary.LittleEndian.PutUint32(data[0x04:0x08], 7)
	binary.LittleEndian.PutUint32(data[0x08:0x0c], 7)
	binary.LittleEndian.PutUint32(data[0x14:0x18], 1)
	binary.LittleEndian.PutUint32(data[0x18:0x1c], 5)
	binary.LittleEndian.PutUint32(data[0x1c:0x20], 0)
	binary.LittleEndian.PutUint32(data[0x20:0x24], 1)
	binary.LittleEndian.PutUint32(data[0x24:0x28], 32)
	binary.LittleEndian.PutUint32(data[0x28:0x2c], binSize)
	binary.LittleEndian.PutUint32(data[0x2c:0x30], 1)

	bin := data[baseSize:]
	copy(bin[:4], "hbin")
	binary.LittleEndian.PutUint32(bin[4:8], 0)
	binary.LittleEndian.PutUint32(bin[8:12], binSize)

	const allocatedCellSize = 88
	root := bin[32:]
	allocatedSize := int32(allocatedCellSize)
	binary.LittleEndian.PutUint32(root[:4], uint32(-allocatedSize))
	payload := root[4:]
	copy(payload[:2], "nk")
	binary.LittleEndian.PutUint16(payload[2:4], 0x20)
	binary.LittleEndian.PutUint32(payload[0x1c:0x20], 0xffffffff)
	binary.LittleEndian.PutUint32(payload[0x28:0x2c], 0xffffffff)
	binary.LittleEndian.PutUint16(payload[0x48:0x4a], 4)
	copy(payload[0x4c:0x50], "ROOT")
	free := bin[32+allocatedCellSize:]
	binary.LittleEndian.PutUint32(free[:4], uint32(binSize-32-allocatedCellSize))
	binary.LittleEndian.PutUint32(data[0x1fc:0x200], registryHiveChecksum(data[:baseSize]))
	return data
}

func registryHiveChecksum(base []byte) uint32 {
	var checksum uint32
	for offset := 0; offset < 0x1fc; offset += 4 {
		checksum ^= binary.LittleEndian.Uint32(base[offset : offset+4])
	}
	switch checksum {
	case 0:
		return 1
	case 0xffffffff:
		return 0xfffffffe
	default:
		return checksum
	}
}

func putFAT16(image []byte, fatStart int, cluster, value uint16) {
	offset := fatStart + int(cluster)*2
	binary.LittleEndian.PutUint16(image[offset:offset+2], value)
}

func fat16Cluster(image []byte, cluster uint16) []byte {
	offset := testDataStart + int(cluster-2)*testSectorSize
	return image[offset : offset+testSectorSize]
}

func writeFAT16Entry(destination []byte, name []byte, attributes byte, cluster uint16, size uint32) {
	copy(destination[:11], name)
	destination[11] = attributes
	binary.LittleEndian.PutUint16(destination[26:28], cluster)
	binary.LittleEndian.PutUint32(destination[28:32], size)
}

type failingReaderAt struct {
	source *bytes.Reader
	failAt int64
}

func (reader failingReaderAt) ReadAt(buffer []byte, offset int64) (int, error) {
	if offset >= reader.failAt {
		return 0, errors.New("injected storage read failure")
	}
	return reader.source.ReadAt(buffer, offset)
}

func makeLongNameRecord(name string, shortName []byte) []byte {
	record := bytes.Repeat([]byte{0xFF}, 32)
	record[0] = 0x41
	record[11] = 0x0F
	record[12] = 0
	record[13] = longNameChecksum(shortName)
	record[26], record[27] = 0, 0
	units := append(utf16.Encode([]rune(name)), 0)
	for len(units) < 13 {
		units = append(units, 0xFFFF)
	}
	index := 0
	for _, span := range [][2]int{{1, 11}, {14, 26}, {28, 32}} {
		for offset := span[0]; offset < span[1]; offset += 2 {
			binary.LittleEndian.PutUint16(record[offset:offset+2], units[index])
			index++
		}
	}
	return record
}

func longNameChecksum(shortName []byte) byte {
	var checksum byte
	for _, value := range shortName {
		checksum = ((checksum & 1) << 7) + (checksum >> 1) + value
	}
	return checksum
}
