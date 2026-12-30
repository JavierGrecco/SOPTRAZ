package efifs

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"strings"
	"testing"
	"unicode/utf16"
)

const (
	fixtureBytesPerSector   = 512
	fixtureFAT16Sectors     = 5073
	fixtureFAT16Reserved    = 1
	fixtureFAT16Count       = 2
	fixtureFAT16Size        = 20
	fixtureFAT16RootEntries = 512
	fixtureFAT16RootSectors = fixtureFAT16RootEntries * 32 / fixtureBytesPerSector
	fixtureFAT16DataStart   = (fixtureFAT16Reserved + fixtureFAT16Count*fixtureFAT16Size + fixtureFAT16RootSectors) * fixtureBytesPerSector
	fixtureFAT32Sectors     = 66550
	fixtureFAT32Size        = 512
)

func TestInspectEFIPathsFindsWindowsBootManagerAndBCDThroughVFATName(t *testing.T) {
	image := makeFAT16WindowsEFIImage()
	report := InspectEFIPaths(context.Background(), bytes.NewReader(image), uint64(len(image)), []string{`\EFI\Microsoft\Boot\bootmgfw.efi`})
	if report.Status != StatusAvailable || report.FATType != FAT16 {
		t.Fatalf("unexpected FAT16 report: %+v", report)
	}
	if len(report.Artifacts) != 2 {
		t.Fatalf("artifacts = %d, want boot manager plus companion BCD: %#v", len(report.Artifacts), report.Artifacts)
	}
	if report.Artifacts[0].Status != ArtifactPresent ||
		report.Artifacts[0].Role != "windows_boot_manager_candidate" ||
		report.Artifacts[0].SizeBytes != 1024 {
		t.Fatalf("boot manager was not identified: %#v", report.Artifacts[0])
	}
	if report.Artifacts[1].Path != `\EFI\Microsoft\Boot\BCD` ||
		report.Artifacts[1].Status != ArtifactPresent ||
		report.Artifacts[1].Role != "windows_bcd_store_candidate" ||
		report.Artifacts[1].SizeBytes != 4096 {
		t.Fatalf("companion BCD was not identified: %#v", report.Artifacts[1])
	}
	if report.VolumeMounted || report.FilesExecuted || report.MutationsApplied {
		t.Fatal("FAT inspection must not mount, execute, or mutate anything")
	}
}

func TestInspectEFIPathsReportsMissingArtifactWithoutClaimingBootHealth(t *testing.T) {
	image := makeFAT16WindowsEFIImage()
	report := InspectEFIPaths(context.Background(), bytes.NewReader(image), uint64(len(image)), []string{`\EFI\ubuntu\shimx64.efi`})
	if report.Status != StatusAvailable || len(report.Artifacts) != 1 {
		t.Fatalf("unexpected report for missing path: %+v", report)
	}
	if report.Artifacts[0].Status != ArtifactNotFound {
		t.Fatalf("missing artifact status = %q", report.Artifacts[0].Status)
	}
	if !strings.Contains(report.ScopeNote, "no valida por sí sola") {
		t.Fatal("scope note must separate file presence from bootability")
	}
}

func TestInspectEFIPathsRejectsUnsafePathAndDoesNotEscapeVolume(t *testing.T) {
	image := makeFAT16WindowsEFIImage()
	for _, path := range []string{
		"C:\\EFI\\Microsoft\\Boot\\bootmgfw.efi",
		`\EFI\..\Windows\winload.efi`,
		`\EFI\Microsoft:evil\Boot\bootmgfw.efi`,
		"\\EFI\\Microsoft\\Boot\\bad" + string(rune(0)) + ".efi",
	} {
		report := InspectEFIPaths(context.Background(), bytes.NewReader(image), uint64(len(image)), []string{path})
		if len(report.Artifacts) != 0 {
			t.Fatalf("unsafe path %q produced an artifact: %#v", path, report.Artifacts)
		}
		if len(report.Findings) == 0 {
			t.Fatalf("unsafe path %q was not reported", path)
		}
	}
}

func TestInspectEFIPathsRecognizesFAT32(t *testing.T) {
	image := makeFAT32EmptyVolume()
	report := InspectEFIPaths(context.Background(), bytes.NewReader(image), uint64(len(image)), []string{`\EFI\BOOT\BOOTX64.EFI`})
	if report.Status != StatusAvailable || report.FATType != FAT32 || report.ClusterCount != 65525 {
		t.Fatalf("FAT32 was not identified correctly: status=%s type=%s clusters=%d", report.Status, report.FATType, report.ClusterCount)
	}
	if len(report.Artifacts) != 1 || report.Artifacts[0].Status != ArtifactNotFound {
		t.Fatalf("unexpected FAT32 path result: %#v", report.Artifacts)
	}
}

func TestInspectEFIPathsRejectsFAT12AndMalformedBPB(t *testing.T) {
	image := makeFAT16WindowsEFIImage()
	binary.LittleEndian.PutUint16(image[19:21], 4000)
	report := InspectEFIPaths(context.Background(), bytes.NewReader(image), uint64(len(image)), []string{`\EFI\BOOT\BOOTX64.EFI`})
	if report.Status != StatusUnsupported {
		t.Fatalf("FAT12 status = %q, want unsupported", report.Status)
	}

	image = makeFAT16WindowsEFIImage()
	image[13] = 3
	report = InspectEFIPaths(context.Background(), bytes.NewReader(image), uint64(len(image)), []string{`\EFI\BOOT\BOOTX64.EFI`})
	if report.Status != StatusCorrupt {
		t.Fatalf("malformed BPB status = %q, want corrupt", report.Status)
	}
}

func TestInspectEFIPathsRejectsTruncatedFileClusterChain(t *testing.T) {
	image := makeFAT16WindowsEFIImage()
	setFAT16Entry(image, 5, 0xFFFF)
	report := InspectEFIPaths(context.Background(), bytes.NewReader(image), uint64(len(image)), []string{`\EFI\Microsoft\Boot\bootmgfw.efi`})
	if report.Status != StatusPartial || len(report.Artifacts) == 0 ||
		report.Artifacts[0].Status != ArtifactCorrupt {
		t.Fatalf("truncated boot-manager chain was not rejected: %+v", report)
	}
}

func TestInspectEFIPathsDetectsAmbiguousDirectoryName(t *testing.T) {
	image := makeFAT16WindowsEFIImage()
	dir := fat16Cluster(image, 2)
	shortAlias := []byte("MICROS~2   ")
	offset := 64
	copy(dir[offset:offset+32], makeLFNRecord("Microsoft", shortAlias))
	writeFAT16DirectoryEntry(dir[offset+32:offset+64], shortAlias, 0x10, 3, 0)
	report := InspectEFIPaths(context.Background(), bytes.NewReader(image), uint64(len(image)), []string{`\EFI\Microsoft\Boot\bootmgfw.efi`})
	if report.Status != StatusPartial || report.Artifacts[0].Status != ArtifactAmbiguous {
		t.Fatalf("duplicate long directory names were not left ambiguous: %+v", report)
	}
}

func TestInspectEFIPathsHonorsCancellationAndPathCountBound(t *testing.T) {
	image := makeFAT16WindowsEFIImage()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	report := InspectEFIPaths(ctx, bytes.NewReader(image), uint64(len(image)), []string{`\EFI\Microsoft\Boot\bootmgfw.efi`})
	if report.Status != StatusPartial {
		t.Fatalf("canceled inspection status = %q", report.Status)
	}
	paths := make([]string, maxRequestedPaths+1)
	for index := range paths {
		paths[index] = `\EFI\Missing\file.efi`
	}
	report = InspectEFIPaths(context.Background(), bytes.NewReader(image), uint64(len(image)), paths)
	if len(report.Artifacts) > maxRequestedPaths*2 || len(report.Findings) == 0 || report.Status != StatusPartial {
		t.Fatalf("path limit was not enforced: artifacts=%d findings=%d status=%s", len(report.Artifacts), len(report.Findings), report.Status)
	}
}

func FuzzInspectEFIPaths(f *testing.F) {
	f.Add([]byte{})
	f.Add(makeFAT16WindowsEFIImage())
	f.Fuzz(func(t *testing.T, image []byte) {
		if len(image) > 8<<20 {
			t.Skip()
		}
		report := InspectEFIPaths(context.Background(), bytes.NewReader(image), uint64(len(image)), []string{`\EFI\Microsoft\Boot\bootmgfw.efi`})
		if len(report.Artifacts) > 2 || report.VolumeMounted || report.FilesExecuted || report.MutationsApplied {
			t.Fatal("FAT parser exceeded output bounds or reported forbidden operations")
		}
	})
}

func makeFAT16WindowsEFIImage() []byte {
	totalSectors := fixtureFAT16Sectors
	image := make([]byte, totalSectors*fixtureBytesPerSector)
	boot := image[:fixtureBytesPerSector]
	boot[0], boot[1], boot[2] = 0xEB, 0x3C, 0x90
	copy(boot[3:11], []byte("MSWIN4.1"))
	binary.LittleEndian.PutUint16(boot[11:13], fixtureBytesPerSector)
	boot[13] = 1
	binary.LittleEndian.PutUint16(boot[14:16], fixtureFAT16Reserved)
	boot[16] = fixtureFAT16Count
	binary.LittleEndian.PutUint16(boot[17:19], fixtureFAT16RootEntries)
	binary.LittleEndian.PutUint16(boot[19:21], uint16(totalSectors))
	boot[21] = 0xF8
	binary.LittleEndian.PutUint16(boot[22:24], fixtureFAT16Size)
	binary.LittleEndian.PutUint16(boot[24:26], 63)
	binary.LittleEndian.PutUint16(boot[26:28], 255)
	boot[510], boot[511] = 0x55, 0xAA

	for _, copyIndex := range []int{0, 1} {
		fatOffset := (fixtureFAT16Reserved + copyIndex*fixtureFAT16Size) * fixtureBytesPerSector
		setFAT16EntryAt(image, fatOffset, 0, 0xFFF8)
		setFAT16EntryAt(image, fatOffset, 1, 0xFFFF)
		for _, cluster := range []uint16{2, 3, 4, 6, 14} {
			setFAT16EntryAt(image, fatOffset, cluster, 0xFFFF)
		}
		setFAT16EntryAt(image, fatOffset, 5, 6)
		for cluster := uint16(7); cluster < 14; cluster++ {
			setFAT16EntryAt(image, fatOffset, cluster, cluster+1)
		}
	}
	rootOffset := (fixtureFAT16Reserved + fixtureFAT16Count*fixtureFAT16Size) * fixtureBytesPerSector
	root := image[rootOffset : rootOffset+fixtureFAT16RootEntries*32]
	writeFAT16DirectoryEntry(root[:32], []byte("EFI        "), 0x10, 2, 0)

	dirEFI := fat16Cluster(image, 2)
	shortMicrosoft := []byte("MICROS~1   ")
	copy(dirEFI[:32], makeLFNRecord("Microsoft", shortMicrosoft))
	writeFAT16DirectoryEntry(dirEFI[32:64], shortMicrosoft, 0x10, 3, 0)

	dirMicrosoft := fat16Cluster(image, 3)
	writeFAT16DirectoryEntry(dirMicrosoft[:32], []byte("BOOT       "), 0x10, 4, 0)

	dirBoot := fat16Cluster(image, 4)
	writeFAT16DirectoryEntry(dirBoot[:32], []byte("BOOTMGFWEFI"), 0x20, 5, 1024)
	writeFAT16DirectoryEntry(dirBoot[32:64], []byte("BCD        "), 0x20, 7, 4096)
	return image
}

func makeFAT32EmptyVolume() []byte {
	totalSectors := fixtureFAT32Sectors
	image := make([]byte, totalSectors*fixtureBytesPerSector)
	boot := image[:fixtureBytesPerSector]
	boot[0], boot[1], boot[2] = 0xEB, 0x58, 0x90
	copy(boot[3:11], []byte("MSWIN4.1"))
	binary.LittleEndian.PutUint16(boot[11:13], fixtureBytesPerSector)
	boot[13] = 1
	binary.LittleEndian.PutUint16(boot[14:16], 1)
	boot[16] = 2
	boot[21] = 0xF8
	binary.LittleEndian.PutUint32(boot[32:36], uint32(totalSectors))
	binary.LittleEndian.PutUint32(boot[36:40], fixtureFAT32Size)
	binary.LittleEndian.PutUint16(boot[40:42], 0)
	binary.LittleEndian.PutUint16(boot[42:44], 0)
	binary.LittleEndian.PutUint32(boot[44:48], 2)
	boot[510], boot[511] = 0x55, 0xAA
	fatOffset := fixtureBytesPerSector
	binary.LittleEndian.PutUint32(image[fatOffset:fatOffset+4], 0x0FFFFFF8)
	binary.LittleEndian.PutUint32(image[fatOffset+4:fatOffset+8], 0xFFFFFFFF)
	binary.LittleEndian.PutUint32(image[fatOffset+8:fatOffset+12], 0x0FFFFFFF)
	fatBytes := fixtureFAT32Size * fixtureBytesPerSector
	secondFATOffset := fatOffset + fatBytes
	copy(image[secondFATOffset:secondFATOffset+fatBytes], image[fatOffset:fatOffset+fatBytes])
	return image
}

func setFAT16Entry(image []byte, cluster, value uint16) {
	firstFATOffset := fixtureFAT16Reserved * fixtureBytesPerSector
	secondFATOffset := (fixtureFAT16Reserved + fixtureFAT16Size) * fixtureBytesPerSector
	setFAT16EntryAt(image, firstFATOffset, cluster, value)
	setFAT16EntryAt(image, secondFATOffset, cluster, value)
}

func setFAT16EntryAt(image []byte, fatOffset int, cluster, value uint16) {
	offset := fatOffset + int(cluster)*2
	binary.LittleEndian.PutUint16(image[offset:offset+2], value)
}

func fat16Cluster(image []byte, cluster uint16) []byte {
	offset := fixtureFAT16DataStart + int(cluster-2)*fixtureBytesPerSector
	return image[offset : offset+fixtureBytesPerSector]
}

func writeFAT16DirectoryEntry(destination []byte, shortName []byte, attributes byte, cluster uint16, size uint32) {
	copy(destination[:11], shortName)
	destination[11] = attributes
	binary.LittleEndian.PutUint16(destination[26:28], cluster)
	binary.LittleEndian.PutUint32(destination[28:32], size)
}

func makeLFNRecord(name string, shortName []byte) []byte {
	record := bytes.Repeat([]byte{0xFF}, 32)
	record[0] = 0x41
	record[11] = 0x0F
	record[12] = 0
	record[13] = lfnChecksum(shortName)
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

func TestInspectEFIPathsDistinguishesDiskReadFailureFromFilesystemCorruption(t *testing.T) {
	image := makeFAT16WindowsEFIImage()
	reader := failAtReaderAt{
		source: bytes.NewReader(image),
		failAt: fixtureFAT16DataStart,
	}
	report := InspectEFIPaths(context.Background(), reader, uint64(len(image)), []string{`\EFI\Microsoft\Boot\bootmgfw.efi`})
	if report.Status != StatusPartial || len(report.Artifacts) != 2 {
		t.Fatalf("read failure was not preserved as incomplete evidence for Boot Manager and BCD: %+v", report)
	}
	for _, artifact := range report.Artifacts {
		if artifact.Status != ArtifactNotFoundIncomplete {
			t.Fatalf("read failure status = %q for %s, want incomplete", artifact.Status, artifact.Path)
		}
	}
	for _, finding := range report.Findings {
		if finding.Code == "efi_filesystem_invalid" {
			t.Fatal("an I/O failure must not be reported as filesystem corruption")
		}
	}
}

type failAtReaderAt struct {
	source *bytes.Reader
	failAt int64
}

func (reader failAtReaderAt) ReadAt(buffer []byte, offset int64) (int, error) {
	if offset >= reader.failAt {
		return 0, errors.New("synthetic media read failure")
	}
	return reader.source.ReadAt(buffer, offset)
}
