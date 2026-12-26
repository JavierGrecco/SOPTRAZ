package ntfsread

import (
	"bytes"
	"encoding/binary"
	"testing"

	libntfs "github.com/aoiflux/libntfs"
)

type directoryIndexFixtureEntry struct {
	recordNumber uint64
	sequence     uint16
	name         string
	parentSeq    uint16
}

func TestScanDirectoryIndexesWalksActiveI30AndCrossChecksMFT(t *testing.T) {
	image := makeNTFSIndexFixture(t,
		directoryIndexFixtureEntry{recordNumber: 6, sequence: 4, name: "notes.txt", parentSeq: 1},
		directoryIndexFixtureEntry{recordNumber: 8, sequence: 2, name: "stale-parent.txt", parentSeq: 2},
	)
	reader, err := OpenReadOnly(bytes.NewReader(image), uint64(len(image)))
	if err != nil {
		t.Fatalf("OpenReadOnly() error = %v", err)
	}
	defer reader.Close()

	var observed []DirectoryIndexEvidence
	report, err := reader.ScanDirectoryIndexes(t.Context(), IndexScanOptions{}, func(evidence DirectoryIndexEvidence) error {
		observed = append(observed, evidence)
		return nil
	})
	if err != nil {
		t.Fatalf("ScanDirectoryIndexes() error = %v", err)
	}
	if report.Status != StatusAvailable {
		t.Fatalf("index scan status = %q, warnings=%+v", report.Status, report.Warnings)
	}
	if report.MFTRecordsVisited != report.MFTRecordsAdvertised ||
		report.DirectoriesDiscovered != 1 || report.DirectoriesVisited != 1 ||
		report.IndexEntriesVisited != 2 || report.IndexEntriesEmitted != 2 ||
		report.IndexEntriesFromRoot != 2 || report.IndexEntriesFromBlocks != 0 {
		t.Fatalf("unexpected index scan coverage: %+v", report)
	}
	if len(observed) != 2 {
		t.Fatalf("observed %d index entries, want 2", len(observed))
	}

	first := observed[0]
	if first.Source != "ntfs_i30_active_tree" || first.Directory != (FileIdentity{RecordNumber: 5, SequenceNumber: 1}) ||
		first.DirectoryPath != "/" || first.Target != (FileIdentity{RecordNumber: 6, SequenceNumber: 4}) ||
		first.Name != "notes.txt" || first.Namespace != "win32" ||
		!first.ParentMatchesDirectory || first.MFTState != "active_match" ||
		first.TargetType != "file" || first.BlockType != "index_root" || first.BlockVCN != -1 {
		t.Fatalf("first directory index evidence is incorrect: %+v", first)
	}

	second := observed[1]
	if second.Name != "stale-parent.txt" || second.MFTState != "active_match" ||
		second.ParentMatchesDirectory || second.ParentReference != 5 || second.ParentSequence != 2 {
		t.Fatalf("mismatched parent identity was hidden or misreported: %+v", second)
	}
	if report.ParentReferencesMismatch != 1 {
		t.Fatalf("parent mismatch count = %d, want 1", report.ParentReferencesMismatch)
	}
}

func TestScanDirectoryIndexesMarksDamagedMFTRecordsPartialButIgnoresFreeSlots(t *testing.T) {
	image := makeNTFSIndexFixture(t,
		directoryIndexFixtureEntry{recordNumber: 6, sequence: 4, name: "notes.txt", parentSeq: 1},
	)
	// A normal zero-magic MFT slot must not make the directory-index report
	// partial; make a different unused record explicitly damaged.
	mftStart := testNTFSMFTCluster * testNTFSClusterBytes
	damagedRecord := mftStart + testNTFSMFTRecordBytes
	binary.LittleEndian.PutUint32(image[damagedRecord:damagedRecord+4], libntfs.MFTMagicBAAD)

	reader, err := OpenReadOnly(bytes.NewReader(image), uint64(len(image)))
	if err != nil {
		t.Fatalf("OpenReadOnly() error = %v", err)
	}
	defer reader.Close()

	report, err := reader.ScanDirectoryIndexes(t.Context(), IndexScanOptions{}, func(DirectoryIndexEvidence) error {
		return nil
	})
	if err != nil {
		t.Fatalf("ScanDirectoryIndexes() error = %v", err)
	}
	if report.Status != StatusPartial ||
		!hasIndexFinding(report, "ntfs_i30_mft_entry_unparseable") {
		t.Fatalf("damaged MFT record was not reflected in the coverage status: %+v", report)
	}
}

func TestScanDirectoryIndexesPreservesMFTSequenceMismatch(t *testing.T) {
	image := makeNTFSIndexFixture(t,
		directoryIndexFixtureEntry{recordNumber: 6, sequence: 3, name: "notes.txt", parentSeq: 1},
	)
	reader, err := OpenReadOnly(bytes.NewReader(image), uint64(len(image)))
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()

	var observed DirectoryIndexEvidence
	report, err := reader.ScanDirectoryIndexes(t.Context(), IndexScanOptions{}, func(evidence DirectoryIndexEvidence) error {
		observed = evidence
		return nil
	})
	if err != nil {
		t.Fatalf("ScanDirectoryIndexes() error = %v", err)
	}
	if report.Status != StatusAvailable {
		t.Fatalf("index scan status = %q, warnings=%+v", report.Status, report.Warnings)
	}
	if observed.MFTState != "sequence_mismatch" || observed.Target != (FileIdentity{RecordNumber: 6, SequenceNumber: 3}) ||
		report.MFTReferencesSequenceMismatch != 1 {
		t.Fatalf("reused MFT record was not preserved as conflicting evidence: evidence=%+v report=%+v", observed, report)
	}
}

func TestScanDirectoryIndexesStopsAtGlobalEntryLimit(t *testing.T) {
	image := makeNTFSIndexFixture(t,
		directoryIndexFixtureEntry{recordNumber: 6, sequence: 4, name: "notes.txt", parentSeq: 1},
		directoryIndexFixtureEntry{recordNumber: 8, sequence: 2, name: "stale-parent.txt", parentSeq: 2},
	)
	reader, err := OpenReadOnly(bytes.NewReader(image), uint64(len(image)))
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()

	emitted := 0
	report, err := reader.ScanDirectoryIndexes(t.Context(), IndexScanOptions{MaxIndexEntries: 1}, func(DirectoryIndexEvidence) error {
		emitted++
		return nil
	})
	if err != nil {
		t.Fatalf("entry limit should return a partial report: %v", err)
	}
	if report.Status != StatusPartial || report.IndexEntriesVisited != 1 ||
		report.IndexEntriesEmitted != 1 || emitted != 1 ||
		!hasIndexFinding(report, "ntfs_i30_entry_limit_reached") {
		t.Fatalf("index scan did not stop at the global entry limit: %+v, emitted=%d", report, emitted)
	}
}

func makeNTFSIndexFixture(t *testing.T, entries ...directoryIndexFixtureEntry) []byte {
	t.Helper()
	if len(entries) == 0 {
		t.Fatal("directory index fixture requires at least one entry")
	}
	image := makeNTFSFixture(t)
	root := makeMFTRecord(t, 5, 1, libntfs.MFTFlagInUse|libntfs.MFTFlagDirectory, ".", 5, 1,
		makeDirectoryIndexRootAttribute(t, entries...),
	)
	start := testNTFSMFTCluster*testNTFSClusterBytes + 5*testNTFSMFTRecordBytes
	copy(image[start:start+testNTFSMFTRecordBytes], root)
	return image
}

func makeDirectoryIndexRootAttribute(t *testing.T, entries ...directoryIndexFixtureEntry) []byte {
	t.Helper()
	var list bytes.Buffer
	for _, entry := range entries {
		key := makeFileNameValue(entry.name, 5, entry.parentSeq)
		entryLength := align8(16 + len(key))
		record := make([]byte, entryLength)
		fileReference := entry.recordNumber | uint64(entry.sequence)<<48
		binary.LittleEndian.PutUint64(record[0:8], fileReference)
		binary.LittleEndian.PutUint16(record[8:10], uint16(entryLength))
		binary.LittleEndian.PutUint16(record[10:12], uint16(len(key)))
		copy(record[16:], key)
		list.Write(record)
	}
	end := make([]byte, 16)
	binary.LittleEndian.PutUint16(end[8:10], uint16(len(end)))
	end[12] = libntfs.IndexFlagLast
	list.Write(end)

	value := make([]byte, 16+16+list.Len())
	binary.LittleEndian.PutUint32(value[0:4], libntfs.AttrTypeFileName)
	binary.LittleEndian.PutUint32(value[4:8], 1) // filename collation
	binary.LittleEndian.PutUint32(value[8:12], 4096)
	value[12] = 8
	binary.LittleEndian.PutUint32(value[16:20], 16)
	binary.LittleEndian.PutUint32(value[20:24], uint32(16+list.Len()))
	binary.LittleEndian.PutUint32(value[24:28], uint32(16+list.Len()))
	copy(value[32:], list.Bytes())
	return makeResidentAttribute(libntfs.AttrTypeIndexRoot, 4, "$I30", value)
}

func hasIndexFinding(report IndexScanReport, code string) bool {
	for _, finding := range report.Warnings {
		if finding.Code == code {
			return true
		}
	}
	return false
}

func TestScanDirectoryIndexesRecoversResidualRootSlackWithinBudget(t *testing.T) {
	image := makeNTFSFixture(t)
	root := makeMFTRecord(t, 5, 1, libntfs.MFTFlagInUse|libntfs.MFTFlagDirectory, ".", 5, 1,
		makeDirectoryIndexRootAttributeWithResidual(t,
			[]directoryIndexFixtureEntry{
				{recordNumber: 6, sequence: 4, name: "notes.txt", parentSeq: 1},
			},
			[]directoryIndexFixtureEntry{
				{recordNumber: 7, sequence: 8, name: "lost-note-old-name.txt", parentSeq: 1},
			},
		),
	)
	start := testNTFSMFTCluster*testNTFSClusterBytes + 5*testNTFSMFTRecordBytes
	copy(image[start:start+testNTFSMFTRecordBytes], root)

	reader, err := OpenReadOnly(bytes.NewReader(image), uint64(len(image)))
	if err != nil {
		t.Fatalf("OpenReadOnly() error = %v", err)
	}
	defer reader.Close()

	var observed []DirectoryIndexEvidence
	report, err := reader.ScanDirectoryIndexes(t.Context(), IndexScanOptions{}, func(evidence DirectoryIndexEvidence) error {
		observed = append(observed, evidence)
		return nil
	})
	if err != nil {
		t.Fatalf("ScanDirectoryIndexes() error = %v", err)
	}
	if report.Status != StatusAvailable {
		t.Fatalf("residual index scan status = %q, warnings=%+v", report.Status, report.Warnings)
	}
	if !report.ResidualEnabled || report.ResidualDirectoriesVisited != 1 ||
		report.ResidualDirectoriesSkipped != 0 || report.ResidualEntriesVisited != 1 ||
		report.ResidualEntriesEmitted != 1 || report.IndexEntriesFromResidual != 1 ||
		report.MFTReferencesInactive != 1 {
		t.Fatalf("residual scan counters are inconsistent: %+v", report)
	}

	var residual *DirectoryIndexEvidence
	for index := range observed {
		if observed[index].Residual {
			residual = &observed[index]
			break
		}
	}
	if residual == nil {
		t.Fatalf("residual $I30 name was not emitted; observed=%+v", observed)
	}
	if residual.Source != "ntfs_i30_residual_space" ||
		residual.Name != "lost-note-old-name.txt" ||
		residual.Target != (FileIdentity{RecordNumber: 7, SequenceNumber: 8}) ||
		residual.MFTState != "inactive" ||
		!residual.ParentMatchesDirectory ||
		residual.ParentReference != 5 || residual.ParentSequence != 1 ||
		residual.BlockType != "residual_index_space" || residual.BlockVCN != -2 {
		t.Fatalf("residual root slack evidence is incorrect: %+v", residual)
	}
}

func TestScanDirectoryIndexesRejectsExcessiveResidualAllocationBudget(t *testing.T) {
	image := makeNTFSIndexFixture(t,
		directoryIndexFixtureEntry{recordNumber: 6, sequence: 4, name: "notes.txt", parentSeq: 1},
	)
	reader, err := OpenReadOnly(bytes.NewReader(image), uint64(len(image)))
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()

	report, err := reader.ScanDirectoryIndexes(t.Context(), IndexScanOptions{
		MaxResidualIndexAllocationBytes: HardMaxResidualIndexAllocationBytes + 1,
	}, func(DirectoryIndexEvidence) error { return nil })
	if err != nil {
		t.Fatalf("invalid residual allocation budget should return a report: %v", err)
	}
	if report.Status != StatusUnsupported || !hasIndexFinding(report, "ntfs_i30_residual_limit_invalid") {
		t.Fatalf("excessive residual allocation budget was not rejected: %+v", report)
	}
}

func makeDirectoryIndexRootAttributeWithResidual(
	t *testing.T,
	activeEntries []directoryIndexFixtureEntry,
	residualEntries []directoryIndexFixtureEntry,
) []byte {
	t.Helper()
	attribute := makeDirectoryIndexRootAttribute(t, activeEntries...)
	valueLength := int(binary.LittleEndian.Uint32(attribute[16:20]))
	valueOffset := int(binary.LittleEndian.Uint16(attribute[20:22]))
	value := append([]byte(nil), attribute[valueOffset:valueOffset+valueLength]...)

	var residual bytes.Buffer
	for _, entry := range residualEntries {
		key := makeFileNameValue(entry.name, 5, entry.parentSeq)
		entryLength := align8(16 + len(key))
		record := make([]byte, entryLength)
		fileReference := entry.recordNumber | uint64(entry.sequence)<<48
		binary.LittleEndian.PutUint64(record[0:8], fileReference)
		binary.LittleEndian.PutUint16(record[8:10], uint16(entryLength))
		binary.LittleEndian.PutUint16(record[10:12], uint16(len(key)))
		copy(record[16:], key)
		residual.Write(record)
	}

	oldAllocation := binary.LittleEndian.Uint32(value[24:28])
	binary.LittleEndian.PutUint32(value[24:28], oldAllocation+uint32(residual.Len()))
	value = append(value, residual.Bytes()...)
	return makeResidentAttribute(libntfs.AttrTypeIndexRoot, 4, "$I30", value)
}
