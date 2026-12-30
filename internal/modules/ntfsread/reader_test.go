package ntfsread

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"testing"
	"time"
	"unicode/utf16"

	libntfs "github.com/aoiflux/libntfs"
)

const (
	testNTFSSectorBytes    = 512
	testNTFSClusterBytes   = 4096
	testNTFSClusters       = 16
	testNTFSMFTCluster     = 4
	testNTFSMFTRecordBytes = 1024
)

type readWriteMemory struct {
	data   []byte
	writes int
}

func (memory *readWriteMemory) ReadAt(buffer []byte, offset int64) (int, error) {
	return bytes.NewReader(memory.data).ReadAt(buffer, offset)
}

func (memory *readWriteMemory) WriteAt(buffer []byte, offset int64) (int, error) {
	memory.writes++
	return 0, errors.New("writes are forbidden in this test")
}

func TestOpenReadOnlyNeverPromotesSourceWriterAndBoundsPartition(t *testing.T) {
	image := makeNTFSFixture(t)
	source := &readWriteMemory{data: image}
	reader, err := OpenReadOnly(source, uint64(len(image)))
	if err != nil {
		t.Fatalf("OpenReadOnly() error = %v", err)
	}
	defer reader.Close()

	if !reader.volume.IsReadOnly() || reader.volume.IsWritable() {
		t.Fatal("NTFS volume must expose the enforced read-only mode")
	}
	if reader.volume.VolumeSize() > uint64(len(image)) {
		t.Fatalf("volume size %d exceeds selected partition %d", reader.volume.VolumeSize(), len(image))
	}
	if source.writes != 0 {
		t.Fatalf("source received %d write calls", source.writes)
	}
	if _, err := OpenReadOnly(bytes.NewReader(image), uint64(len(image)-1)); err == nil {
		t.Fatal("truncated partition boundary unexpectedly opened as NTFS")
	}
}

func TestScanMFTReportsPathsDeletedMetadataAndAlternateStreams(t *testing.T) {
	image := makeNTFSFixture(t)
	reader, err := OpenReadOnly(bytes.NewReader(image), uint64(len(image)))
	if err != nil {
		t.Fatalf("OpenReadOnly() error = %v", err)
	}
	defer reader.Close()

	found := map[string]Entry{}
	report, err := reader.Scan(context.Background(), ScanOptions{
		IncludeDeleted: true,
		IncludeStreams: true,
	}, func(entry Entry) error {
		found[entry.Path] = entry
		return nil
	})
	if err != nil {
		t.Fatalf("Scan() error = %v", err)
	}
	if report.Status != StatusAvailable {
		t.Fatalf("scan status = %q, warnings=%+v", report.Status, report.Warnings)
	}
	if !report.MFTDataRunsValid || report.MFTRecordsAdvertised != 9 ||
		report.MFTRecordsAddressable != 12 || report.EntriesVisited != 9 ||
		report.EntriesParsed+report.MFTRecordsUnparsed != report.EntriesVisited ||
		report.MFTRecordsUnreported != 0 {
		t.Fatalf("MFT coverage counters are inconsistent: %+v", report)
	}
	if report.InactiveMFTRecordsObserved == 0 || report.DeletedEntriesObserved != 1 {
		t.Fatalf("inactive MFT records and deleted metadata candidates were conflated: %+v", report)
	}
	live, ok := found["/notes.txt"]
	if !ok {
		t.Fatalf("live file path not reconstructed; found=%v", mapKeys(found))
	}
	if live.Identity.RecordNumber != 6 || live.Identity.SequenceNumber != 4 {
		t.Fatalf("live file identity = %+v", live.Identity)
	}
	if live.ParentReference != 5 || live.ParentSequence != 1 {
		t.Fatalf("parent identity = %d/%d, want 5/1", live.ParentReference, live.ParentSequence)
	}
	if live.SizeBytes != uint64(len("hello from NTFS")) {
		t.Fatalf("file size = %d", live.SizeBytes)
	}
	wantStandard := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	standardTimes := []*time.Time{live.CreatedAt, live.ModifiedAt, live.MFTChangedAt, live.AccessedAt}
	for index, got := range standardTimes {
		if got == nil || !got.Equal(wantStandard) {
			t.Fatalf("$STANDARD_INFORMATION timestamp %d = %v, want %s", index, got, wantStandard.Format(time.RFC3339))
		}
	}
	if len(live.Names) != 1 {
		t.Fatalf("$FILE_NAME links = %d, want 1: %+v", len(live.Names), live.Names)
	}
	wantFileNameBase := time.Date(2024, 2, 3, 4, 5, 6, 0, time.UTC)
	fileNameTimes := []*time.Time{
		live.Names[0].CreatedAt,
		live.Names[0].ModifiedAt,
		live.Names[0].MFTChangedAt,
		live.Names[0].AccessedAt,
	}
	for index, got := range fileNameTimes {
		want := wantFileNameBase.Add(time.Duration(index) * time.Hour)
		if got == nil || !got.Equal(want) {
			t.Fatalf("$FILE_NAME timestamp %d = %v, want %s", index, got, want.Format(time.RFC3339))
		}
	}
	if live.CreatedAt.Equal(*live.Names[0].CreatedAt) {
		t.Fatal("$STANDARD_INFORMATION and $FILE_NAME timestamps were incorrectly conflated")
	}
	var unnamed, alternate bool
	for _, stream := range live.Streams {
		switch stream.Name {
		case "":
			unnamed = stream.Readability == "readable" && stream.SizeBytes == uint64(len("hello from NTFS"))
		case "Zone.Identifier":
			alternate = stream.Readability == "readable" && stream.SizeBytes > 0
		}
	}
	if !unnamed || !alternate {
		t.Fatalf("default stream or ADS missing/unreadable: %+v", live.Streams)
	}

	deleted, ok := found["/$ORPHAN/7"]
	if !ok {
		t.Fatalf("deleted orphan metadata not retained; found=%v", mapKeys(found))
	}
	if !deleted.Deleted {
		t.Fatal("deleted MFT entry was not marked deleted")
	}
	for _, stream := range deleted.Streams {
		if stream.Readability != "not_attempted_deleted_metadata_only" {
			t.Fatalf("deleted content was incorrectly marked readable: %+v", stream)
		}
	}

	staleParent, ok := found["/$ORPHAN/8"]
	if !ok {
		t.Fatalf("entry with reused parent sequence must be reported as orphaned; found=%v", mapKeys(found))
	}
	if staleParent.PathStatus != "orphaned" || staleParent.ParentReference != 5 || staleParent.ParentSequence != 2 {
		t.Fatalf("stale parent entry was misclassified: %+v", staleParent)
	}
	var staleFinding bool
	for _, finding := range staleParent.Warnings {
		if finding.Code == "ntfs_parent_reference_stale" {
			staleFinding = true
		}
	}
	if !staleFinding {
		t.Fatalf("stale parent sequence did not produce an explicit finding: %+v", staleParent.Warnings)
	}
	if report.AlternateStreamsObserved == 0 || report.DeletedEntriesObserved == 0 ||
		report.OrphanedEntriesObserved < 2 {
		t.Fatalf("scan counters omit ADS/deleted/orphan entries: %+v", report)
	}
}

func TestScanReportsFragmentationAndReparseClassificationWithoutTargetPath(t *testing.T) {
	image := makeNTFSFixture(t)
	reparseValue, err := libntfs.EncodeSymlinkReparse("hidden-private-target", "safe-display-name", true)
	if err != nil {
		t.Fatalf("EncodeSymlinkReparse() error = %v", err)
	}
	fileRecord := makeMFTRecord(t, 6, 4, libntfs.MFTFlagInUse, "notes.txt", 5, 1,
		makeResidentAttribute(libntfs.AttrTypeData, 2, "", []byte("hello from NTFS")),
		makeResidentAttribute(libntfs.AttrTypeData, 3, "Zone.Identifier", []byte("[ZoneTransfer]\r\nZoneId=3\r\n")),
		makeResidentAttribute(libntfs.AttrTypeReparsePoint, 4, "", reparseValue),
	)
	mftStart := testNTFSMFTCluster * testNTFSClusterBytes
	start := mftStart + 6*testNTFSMFTRecordBytes
	copy(image[start:start+testNTFSMFTRecordBytes], fileRecord)

	reader, err := OpenReadOnly(bytes.NewReader(image), uint64(len(image)))
	if err != nil {
		t.Fatalf("OpenReadOnly() error = %v", err)
	}
	defer reader.Close()

	var found Entry
	report, err := reader.Scan(context.Background(), ScanOptions{IncludeStreams: true}, func(entry Entry) error {
		if entry.Path == "/notes.txt" {
			found = entry
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Scan() error = %v", err)
	}
	if report.Status != StatusAvailable {
		t.Fatalf("scan status = %q, warnings=%+v", report.Status, report.Warnings)
	}

	if found.ReparsePoint == nil {
		t.Fatal("reparse point classification was not reported")
	}
	if found.ReparsePoint.TagName != "SYMLINK" ||
		found.ReparsePoint.TagValue != libntfs.ReparsePointSymlink ||
		!found.ReparsePoint.MicrosoftOwned ||
		!found.ReparsePoint.Relative ||
		!found.ReparsePoint.TargetAvailable {
		t.Fatalf("reparse point classification = %+v", found.ReparsePoint)
	}

	var defaultStream, alternateStream *Stream
	for index := range found.Streams {
		stream := &found.Streams[index]
		switch stream.Name {
		case "":
			defaultStream = stream
		case "Zone.Identifier":
			alternateStream = stream
		}
	}
	if defaultStream == nil || alternateStream == nil {
		t.Fatalf("expected default and ADS stream evidence: %+v", found.Streams)
	}
	for _, stream := range []*Stream{defaultStream, alternateStream} {
		if !stream.FragmentationAvailable {
			t.Fatalf("fragmentation layout unavailable for stream %q", stream.Name)
		}
		if stream.Fragmented || stream.AllocatedExtentCount != 0 ||
			stream.SparseExtentCount != 0 || stream.ResidentExtentCount != 1 {
			t.Fatalf("resident stream layout is inconsistent: %+v", stream)
		}
	}

	encoded, err := json.Marshal(found)
	if err != nil {
		t.Fatalf("json.Marshal(entry) error = %v", err)
	}
	if bytes.Contains(encoded, []byte("hidden-private-target")) ||
		bytes.Contains(encoded, []byte("safe-display-name")) {
		t.Fatalf("reparse target names must not cross the report boundary: %s", encoded)
	}
}

func TestScanStopsBeforeReadingMFTWhenDataRunsAreInvalid(t *testing.T) {
	image := makeNTFSFixture(t)
	mftStart := testNTFSMFTCluster * testNTFSClusterBytes
	mftRecord := image[mftStart : mftStart+testNTFSMFTRecordBytes]
	attributeOffset := int(binary.LittleEndian.Uint16(mftRecord[20:22]))
	runHeader := -1
	for attributeOffset+8 <= len(mftRecord) {
		attributeType := binary.LittleEndian.Uint32(mftRecord[attributeOffset : attributeOffset+4])
		if attributeType == libntfs.AttrTypeEnd {
			break
		}
		attributeLength := int(binary.LittleEndian.Uint32(mftRecord[attributeOffset+4 : attributeOffset+8]))
		if attributeLength < 8 || attributeOffset+attributeLength > len(mftRecord) {
			t.Fatalf("invalid fixture attribute at offset %d with length %d", attributeOffset, attributeLength)
		}
		if attributeType == libntfs.AttrTypeData && mftRecord[attributeOffset+8] == 1 {
			dataRunOffset := int(binary.LittleEndian.Uint16(mftRecord[attributeOffset+32 : attributeOffset+34]))
			runHeader = mftStart + attributeOffset + dataRunOffset
			break
		}
		attributeOffset += attributeLength
	}
	if runHeader < 0 || image[runHeader] != 0x11 {
		t.Fatalf("non-resident $MFT data run was not found at the expected offset: %d", runHeader)
	}
	// The first run now points beyond the last cluster in this volume.
	image[runHeader+2] = byte(testNTFSClusters + 8)

	reader, err := OpenReadOnly(bytes.NewReader(image), uint64(len(image)))
	if err != nil {
		t.Fatalf("OpenReadOnly() should preserve a tolerant volume with a bad MFT run list: %v", err)
	}
	defer reader.Close()
	if reader.volume.MFTDataRunsError() == nil {
		t.Fatal("fixture should have an out-of-volume $MFT data run")
	}

	emitted := 0
	report, err := reader.Scan(context.Background(), ScanOptions{}, func(Entry) error {
		emitted++
		return nil
	})
	if err != nil {
		t.Fatalf("invalid MFT runs should produce a partial report, not continue or fail unexpectedly: %v", err)
	}
	if report.Status != StatusPartial || report.MFTDataRunsValid ||
		report.EntriesVisited != 0 || emitted != 0 {
		t.Fatalf("scan did not fail closed on invalid MFT runs: %+v, emitted=%d", report, emitted)
	}
	if !hasScanFinding(report, "ntfs_mft_data_runs_invalid") {
		t.Fatalf("missing invalid MFT run-list finding: %+v", report.Warnings)
	}
}

func hasScanFinding(report ScanReport, code string) bool {
	for _, finding := range report.Warnings {
		if finding.Code == code {
			return true
		}
	}
	return false
}

func TestScanHonorsEntryLimitAndCancellation(t *testing.T) {
	image := makeNTFSFixture(t)
	reader, err := OpenReadOnly(bytes.NewReader(image), uint64(len(image)))
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()

	report, err := reader.Scan(context.Background(), ScanOptions{
		MaxEntries:     2,
		IncludeDeleted: true,
	}, func(Entry) error { return nil })
	if err != nil {
		t.Fatalf("limit should return a partial report, not an unexpected error: %v", err)
	}
	if report.Status != StatusPartial {
		t.Fatalf("limit status = %q, want partial", report.Status)
	}
	if report.EntriesVisited != 2 {
		t.Fatalf("entries visited = %d, want 2", report.EntriesVisited)
	}
	if report.MFTRecordsUnreported != report.MFTRecordsAdvertised-2 {
		t.Fatalf("unreported MFT count = %d, advertised=%d", report.MFTRecordsUnreported, report.MFTRecordsAdvertised)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	cancelled, err := reader.Scan(ctx, ScanOptions{}, func(Entry) error { return nil })
	if !errors.Is(err, context.Canceled) || cancelled.Status != StatusPartial {
		t.Fatalf("cancel result = status %q, error %v", cancelled.Status, err)
	}
}

func TestScanEarlyStopReportsRemainingLogicalMFTRecords(t *testing.T) {
	image := makeNTFSFixture(t)
	reader, err := OpenReadOnly(bytes.NewReader(image), uint64(len(image)))
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()

	ctx, cancel := context.WithCancel(context.Background())
	report, scanErr := reader.Scan(ctx, ScanOptions{IncludeDeleted: true}, func(Entry) error {
		cancel()
		return nil
	})
	if !errors.Is(scanErr, context.Canceled) {
		t.Fatalf("scan error = %v, want context.Canceled", scanErr)
	}
	if report.Status != StatusPartial || report.EntriesVisited != 1 ||
		report.MFTRecordsUnreported != report.MFTRecordsAdvertised-1 {
		t.Fatalf("cancelled scan lost remaining MFT coverage: %+v", report)
	}

	report, scanErr = reader.Scan(context.Background(), ScanOptions{IncludeDeleted: true}, func(Entry) error {
		return errors.New("output sink unavailable")
	})
	if scanErr == nil {
		t.Fatal("output error should stop the scan")
	}
	if report.Status != StatusPartial || report.EntriesVisited != 1 ||
		report.MFTRecordsUnreported != report.MFTRecordsAdvertised-1 {
		t.Fatalf("output failure lost remaining MFT coverage: %+v", report)
	}
}

func TestCopyStreamIsChunkedBoundedAndVerifiesSequence(t *testing.T) {
	image := makeNTFSFixture(t)
	reader, err := OpenReadOnly(bytes.NewReader(image), uint64(len(image)))
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()

	var output bytes.Buffer
	copied, digest, err := reader.CopyStream(context.Background(),
		FileIdentity{RecordNumber: 6, SequenceNumber: 4}, "",
		&output, 1024,
	)
	if err != nil {
		t.Fatalf("CopyStream() error = %v", err)
	}
	if copied != uint64(output.Len()) || string(output.Bytes()) != "hello from NTFS" || len(digest) != 64 {
		t.Fatalf("copied=%d digest=%q output=%q", copied, digest, output.Bytes())
	}

	if _, _, err := reader.CopyStream(context.Background(),
		FileIdentity{RecordNumber: 6, SequenceNumber: 3}, "",
		io.Discard, 1024,
	); !errors.Is(err, ErrIdentityChanged) {
		t.Fatalf("wrong sequence error = %v, want ErrIdentityChanged", err)
	}
	if _, _, err := reader.CopyStream(context.Background(),
		FileIdentity{RecordNumber: 6, SequenceNumber: 4}, "",
		io.Discard, 4,
	); !errors.Is(err, ErrCopyLimit) {
		t.Fatalf("copy limit error = %v, want ErrCopyLimit", err)
	}
	if _, _, err := reader.CopyStream(context.Background(),
		FileIdentity{RecordNumber: 6, SequenceNumber: 4}, "Zone.Identifier",
		io.Discard, 1024,
	); err != nil {
		t.Fatalf("copy alternate data stream: %v", err)
	}
}

func mapKeys(values map[string]Entry) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	return keys
}

func makeNTFSFixture(t *testing.T) []byte {
	t.Helper()
	root := makeMFTRecord(t, 5, 1, libntfs.MFTFlagInUse|libntfs.MFTFlagDirectory, ".", 5, 1)
	file := makeMFTRecord(t, 6, 4, libntfs.MFTFlagInUse, "notes.txt", 5, 1,
		makeResidentAttribute(libntfs.AttrTypeData, 2, "", []byte("hello from NTFS")),
		makeResidentAttribute(libntfs.AttrTypeData, 3, "Zone.Identifier", []byte("[ZoneTransfer]\r\nZoneId=3\r\n")),
	)
	deleted := makeMFTRecord(t, 7, 8, 0, "lost-note.txt", 900, 2,
		makeResidentAttribute(libntfs.AttrTypeData, 2, "", []byte("deleted content is metadata only")),
	)

	const mftClusters = uint64(3)
	mft := makeMFTRecord(t, 0, 1, libntfs.MFTFlagInUse, "$MFT", 5, 1,
		makeNonResidentMFTDataAttributeWithRealSize(mftClusters, uint64(testNTFSMFTCluster), uint32(testNTFSClusterBytes), 9*testNTFSMFTRecordBytes),
	)
	image := make([]byte, testNTFSClusters*testNTFSClusterBytes)
	boot := image[:testNTFSSectorBytes]
	boot[0], boot[1], boot[2] = 0xEB, 0x52, 0x90
	copy(boot[3:11], []byte("NTFS    "))
	binary.LittleEndian.PutUint16(boot[11:13], testNTFSSectorBytes)
	boot[13] = testNTFSClusterBytes / testNTFSSectorBytes
	binary.LittleEndian.PutUint64(boot[40:48], uint64(len(image)/testNTFSSectorBytes))
	binary.LittleEndian.PutUint64(boot[48:56], testNTFSMFTCluster)
	binary.LittleEndian.PutUint64(boot[56:64], testNTFSMFTCluster)
	boot[64] = 0xF6
	boot[68] = 0xF4
	binary.LittleEndian.PutUint64(boot[72:80], 0x1234567890ABCDEF)
	binary.LittleEndian.PutUint16(boot[510:512], 0xAA55)

	mftStart := testNTFSMFTCluster * testNTFSClusterBytes
	putRecord := func(number int, record []byte) {
		start := mftStart + number*testNTFSMFTRecordBytes
		copy(image[start:start+testNTFSMFTRecordBytes], record)
	}
	putRecord(0, mft)
	putRecord(5, root)
	putRecord(6, file)
	putRecord(7, deleted)
	staleParent := makeMFTRecord(t, 8, 2, libntfs.MFTFlagInUse, "stale-parent.txt", 5, 2,
		makeResidentAttribute(libntfs.AttrTypeData, 2, "", []byte("parent sequence deliberately mismatched")),
	)
	putRecord(8, staleParent)
	return image
}

func makeMFTRecord(
	t *testing.T,
	recordNumber uint32,
	sequence uint16,
	flags uint16,
	name string,
	parent uint64,
	parentSequence uint16,
	extra ...[]byte,
) []byte {
	t.Helper()
	const recordSize = testNTFSMFTRecordBytes
	const usaOffset = 48
	usaSize := uint16(recordSize/512) + 1
	firstAttribute := align8(usaOffset + int(usaSize)*2)
	record := make([]byte, recordSize)

	standard := make([]byte, 72)
	timestamp := uint64(libntfs.TimeToNTFSTime(time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)))
	for offset := 0; offset < 32; offset += 8 {
		binary.LittleEndian.PutUint64(standard[offset:offset+8], timestamp)
	}
	binary.LittleEndian.PutUint32(standard[32:36], 0x20)
	attributes := [][]byte{
		makeResidentAttribute(libntfs.AttrTypeStandardInfo, 0, "", standard),
		makeResidentAttribute(libntfs.AttrTypeFileName, 1, "", makeFileNameValue(name, parent, parentSequence)),
	}
	attributes = append(attributes, extra...)
	offset := firstAttribute
	for _, attribute := range attributes {
		copy(record[offset:], attribute)
		offset += len(attribute)
	}
	binary.LittleEndian.PutUint32(record[offset:offset+4], 0xFFFFFFFF)
	usedSize := align8(offset + 4)

	binary.LittleEndian.PutUint32(record[0:4], libntfs.MFTMagicFILE)
	binary.LittleEndian.PutUint16(record[4:6], usaOffset)
	binary.LittleEndian.PutUint16(record[6:8], usaSize)
	binary.LittleEndian.PutUint64(record[8:16], 0x1122334455667788)
	binary.LittleEndian.PutUint16(record[16:18], sequence)
	binary.LittleEndian.PutUint16(record[18:20], 1)
	binary.LittleEndian.PutUint16(record[20:22], uint16(firstAttribute))
	binary.LittleEndian.PutUint16(record[22:24], flags)
	binary.LittleEndian.PutUint32(record[24:28], uint32(usedSize))
	binary.LittleEndian.PutUint32(record[28:32], recordSize)
	binary.LittleEndian.PutUint64(record[32:40], 0)
	binary.LittleEndian.PutUint16(record[40:42], uint16(len(attributes)))
	binary.LittleEndian.PutUint32(record[44:48], recordNumber)

	const usn = 0x0A0B
	binary.LittleEndian.PutUint16(record[usaOffset:usaOffset+2], usn)
	for index := 0; index < int(usaSize)-1; index++ {
		sectorEnd := (index+1)*512 - 2
		binary.LittleEndian.PutUint16(record[usaOffset+2+index*2:usaOffset+4+index*2],
			binary.LittleEndian.Uint16(record[sectorEnd:sectorEnd+2]))
		binary.LittleEndian.PutUint16(record[sectorEnd:sectorEnd+2], usn)
	}
	return record
}

func makeFileNameValue(name string, parent uint64, parentSequence uint16) []byte {
	units := utf16.Encode([]rune(name))
	value := make([]byte, 66+len(units)*2)
	value[0] = byte(parent)
	value[1] = byte(parent >> 8)
	value[2] = byte(parent >> 16)
	value[3] = byte(parent >> 24)
	value[4] = byte(parent >> 32)
	value[5] = byte(parent >> 40)
	binary.LittleEndian.PutUint16(value[6:8], parentSequence)
	fileNameTime := time.Date(2024, 2, 3, 4, 5, 6, 0, time.UTC)
	for index := 0; index < 4; index++ {
		timestamp := uint64(libntfs.TimeToNTFSTime(fileNameTime.Add(time.Duration(index) * time.Hour)))
		binary.LittleEndian.PutUint64(value[8+index*8:16+index*8], timestamp)
	}
	binary.LittleEndian.PutUint64(value[40:48], 4096)
	binary.LittleEndian.PutUint64(value[48:56], 4096)
	binary.LittleEndian.PutUint32(value[56:60], 0x20)
	value[64] = byte(len(units))
	value[65] = libntfs.NamespaceWin32
	for index, unit := range units {
		binary.LittleEndian.PutUint16(value[66+index*2:68+index*2], unit)
	}
	return value
}

func makeResidentAttribute(attrType uint32, id uint16, name string, value []byte) []byte {
	nameUnits := utf16.Encode([]rune(name))
	nameOffset := libntfs.ResidentAttributeHeaderSize
	nameBytes := len(nameUnits) * 2
	valueOffset := nameOffset
	if len(nameUnits) > 0 {
		valueOffset = align8(nameOffset + nameBytes)
	}
	length := align8(valueOffset + len(value))
	attribute := make([]byte, length)
	binary.LittleEndian.PutUint32(attribute[0:4], attrType)
	binary.LittleEndian.PutUint32(attribute[4:8], uint32(length))
	attribute[8] = 0
	attribute[9] = byte(len(nameUnits))
	if len(nameUnits) > 0 {
		binary.LittleEndian.PutUint16(attribute[10:12], uint16(nameOffset))
	}
	binary.LittleEndian.PutUint16(attribute[14:16], id)
	binary.LittleEndian.PutUint32(attribute[16:20], uint32(len(value)))
	binary.LittleEndian.PutUint16(attribute[20:22], uint16(valueOffset))
	for index, unit := range nameUnits {
		binary.LittleEndian.PutUint16(attribute[nameOffset+index*2:nameOffset+index*2+2], unit)
	}
	copy(attribute[valueOffset:], value)
	return attribute
}

func makeNonResidentMFTDataAttribute(clusters, startCluster uint64, clusterBytes uint32) []byte {
	size := clusters * uint64(clusterBytes)
	return makeNonResidentMFTDataAttributeWithRealSize(clusters, startCluster, clusterBytes, size)
}

func makeNonResidentMFTDataAttributeWithRealSize(
	clusters, startCluster uint64,
	clusterBytes uint32,
	realSize uint64,
) []byte {
	run := []byte{0x11, byte(clusters), byte(startCluster), 0}
	const dataRunOffset = 64
	length := align8(dataRunOffset + len(run))
	attribute := make([]byte, length)
	binary.LittleEndian.PutUint32(attribute[0:4], libntfs.AttrTypeData)
	binary.LittleEndian.PutUint32(attribute[4:8], uint32(length))
	attribute[8] = 1
	binary.LittleEndian.PutUint16(attribute[14:16], 2)
	binary.LittleEndian.PutUint64(attribute[16:24], 0)
	binary.LittleEndian.PutUint64(attribute[24:32], clusters-1)
	binary.LittleEndian.PutUint16(attribute[32:34], dataRunOffset)
	allocatedSize := clusters * uint64(clusterBytes)
	binary.LittleEndian.PutUint64(attribute[40:48], allocatedSize)
	binary.LittleEndian.PutUint64(attribute[48:56], realSize)
	binary.LittleEndian.PutUint64(attribute[56:64], realSize)
	copy(attribute[dataRunOffset:], run)
	return attribute
}

func align8(value int) int { return (value + 7) &^ 7 }

func TestReaderCloseIsReported(t *testing.T) {
	image := makeNTFSFixture(t)
	reader, err := OpenReadOnly(bytes.NewReader(image), uint64(len(image)))
	if err != nil {
		t.Fatal(err)
	}
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.Scan(context.Background(), ScanOptions{}, func(Entry) error { return nil }); !errors.Is(err, ErrReaderClosed) {
		t.Fatalf("scan after Close error = %v", err)
	}
	if err := reader.Close(); !errors.Is(err, ErrReaderClosed) {
		t.Fatalf("second Close error = %v", err)
	}
}

var _ io.ReaderAt = (*readWriteMemory)(nil)
var _ io.WriterAt = (*readWriteMemory)(nil)

func TestNTFSReportExposesCapabilitiesAndChangeJournalState(t *testing.T) {
	image := makeNTFSFixture(t)
	reader, err := OpenReadOnly(bytes.NewReader(image), uint64(len(image)))
	if err != nil {
		t.Fatalf("OpenReadOnly() error = %v", err)
	}
	defer reader.Close()
	report := reader.newScanReport(ScanOptions{})
	if !report.Capabilities.UnicodeNames || !report.Capabilities.HardLinks ||
		!report.Capabilities.AlternateDataStreams || !report.Capabilities.Journaled ||
		!report.Capabilities.SecurityDescriptors {
		t.Fatalf("capabilities not exposed: %+v", report.Capabilities)
	}
	switch report.ChangeJournalStatus {
	case "present", "absent", "empty_or_sparse", "unknown":
	default:
		t.Fatalf("unexpected journal state %q", report.ChangeJournalStatus)
	}
	if report.StrictValidation || report.IncludeLinuxMetadata || report.DiskWritesEnabled || report.PhysicalReadOnlyProven {
		t.Fatalf("unexpected report flags: %+v", report)
	}
}

func TestOpenReadOnlyWithOptionsStrictRemainsReadOnly(t *testing.T) {
	image := makeNTFSFixture(t)
	source := &readWriteMemory{data: image}
	reader, err := OpenReadOnlyWithOptions(source, uint64(len(image)), OpenOptions{Strict: true})
	if err != nil {
		t.Fatalf("OpenReadOnlyWithOptions(strict) error = %v", err)
	}
	defer reader.Close()
	if !reader.strictValidation || !reader.volume.IsReadOnly() || reader.volume.IsWritable() || source.writes != 0 {
		t.Fatalf("strict reader is not read-only: strict=%t readonly=%t writable=%t writes=%d",
			reader.strictValidation, reader.volume.IsReadOnly(), reader.volume.IsWritable(), source.writes)
	}
	if !reader.newScanReport(ScanOptions{}).StrictValidation {
		t.Fatal("strict mode not reported")
	}
}

func TestSummarizeWSLLinuxMetadataNormalizesFieldsAndSource(t *testing.T) {
	accessed := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	modified, changed := accessed.Add(time.Minute), accessed.Add(2*time.Minute)
	got := summarizeWSLLinuxMetadata(&libntfs.LinuxAttributes{
		Version: 1, Mode: 0o100755, UID: 1001, GID: 1002, DeviceID: 42,
		AccessTime: accessed, ModifyTime: modified, ChangeTime: changed,
	})
	if got == nil || got.Source != "wsl2_lxattrb" || got.ModeString != "-rwxr-xr-x" ||
		got.FileType != "regular" || got.Permissions != 0o755 || got.UID != 1001 ||
		got.GID != 1002 || got.DeviceID != 42 || got.AccessedAt == nil ||
		!got.AccessedAt.Equal(accessed) || got.ModifiedAt == nil || !got.ModifiedAt.Equal(modified) ||
		got.ChangedAt == nil || !got.ChangedAt.Equal(changed) {
		t.Fatalf("unexpected WSL metadata: %+v", got)
	}
	legacy := summarizeWSLLinuxMetadata(&libntfs.LinuxAttributes{Mode: 0o100644, FromLegacyAttributes: true})
	if legacy == nil || legacy.Source != "wsl1_legacy_attributes" {
		t.Fatalf("legacy metadata source lost: %+v", legacy)
	}
}

// CopyStream must reject deleted MFT records even when their former $DATA
// bytes remain physically readable.
func TestCopyStreamRejectsDeletedMFTEntryBeforeWriting(t *testing.T) {
	image := makeNTFSFixture(t)
	reader, err := OpenReadOnly(bytes.NewReader(image), uint64(len(image)))
	if err != nil {
		t.Fatalf("OpenReadOnly() error = %v", err)
	}
	defer reader.Close()

	var destination bytes.Buffer
	copied, digest, err := reader.CopyStream(
		context.Background(),
		FileIdentity{RecordNumber: 7, SequenceNumber: 8},
		"",
		&destination,
		1024,
	)
	if !errors.Is(err, ErrFileNotActive) || copied != 0 || digest != "" || destination.Len() != 0 {
		t.Fatalf("deleted stream copy = (%d, %q, %v), output=%q; want inactive refusal without bytes",
			copied, digest, err, destination.Bytes())
	}
}

// CopyStream must not interpret a directory record as an exportable file.
func TestCopyStreamRejectsDirectoryMFTEntryBeforeWriting(t *testing.T) {
	image := makeNTFSFixture(t)
	reader, err := OpenReadOnly(bytes.NewReader(image), uint64(len(image)))
	if err != nil {
		t.Fatalf("OpenReadOnly() error = %v", err)
	}
	defer reader.Close()

	var destination bytes.Buffer
	copied, digest, err := reader.CopyStream(
		context.Background(),
		FileIdentity{RecordNumber: 5, SequenceNumber: 1},
		"",
		&destination,
		1024,
	)
	if !errors.Is(err, ErrNotRegularFile) || copied != 0 || digest != "" || destination.Len() != 0 {
		t.Fatalf("directory stream copy = (%d, %q, %v), output=%q; want directory refusal without bytes",
			copied, digest, err, destination.Bytes())
	}
}
