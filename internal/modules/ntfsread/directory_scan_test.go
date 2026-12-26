package ntfsread

import (
	"bytes"
	"context"
	"errors"
	"testing"

	libntfs "github.com/aoiflux/libntfs"
)

func TestScanDirectoryPaginatesVerifiedActiveChildren(t *testing.T) {
	image := makeNTFSIndexFixture(t,
		directoryIndexFixtureEntry{recordNumber: 6, sequence: 4, name: "notes.txt", parentSeq: 1},
		directoryIndexFixtureEntry{recordNumber: 8, sequence: 2, name: "other.txt", parentSeq: 1},
	)
	other := makeMFTRecord(t, 8, 2, libntfs.MFTFlagInUse, "other.txt", 5, 1,
		makeResidentAttribute(libntfs.AttrTypeData, 2, "", []byte("second file")),
	)
	start := testNTFSMFTCluster*testNTFSClusterBytes + 8*testNTFSMFTRecordBytes
	copy(image[start:start+testNTFSMFTRecordBytes], other)

	reader, err := OpenReadOnly(bytes.NewReader(image), uint64(len(image)))
	if err != nil {
		t.Fatalf("OpenReadOnly() error = %v", err)
	}
	defer reader.Close()

	var first []Entry
	firstReport, err := reader.ScanDirectory(t.Context(), FileIdentity{RecordNumber: 5, SequenceNumber: 1}, DirectoryScanOptions{Limit: 1}, func(entry Entry) error {
		first = append(first, entry)
		return nil
	})
	if err != nil {
		t.Fatalf("first ScanDirectory() error = %v", err)
	}
	if firstReport.Status != StatusAvailable || firstReport.DirectoryPath != "/" ||
		firstReport.EntriesEmitted != 1 || !firstReport.HasMore ||
		firstReport.NextOffset != 1 || len(first) != 1 {
		t.Fatalf("unexpected first page: report=%+v entries=%+v", firstReport, first)
	}
	if first[0].Path != "/notes.txt" || first[0].Identity != (FileIdentity{RecordNumber: 6, SequenceNumber: 4}) ||
		first[0].PathStatus != "directory_index_active_match" || first[0].ParentReference != 5 ||
		first[0].ParentSequence != 1 || first[0].Deleted {
		t.Fatalf("first directory entry was not identity-checked: %+v", first[0])
	}

	var second []Entry
	secondReport, err := reader.ScanDirectory(t.Context(), FileIdentity{RecordNumber: 5, SequenceNumber: 1}, DirectoryScanOptions{
		Offset: firstReport.NextOffset, Limit: 1,
	}, func(entry Entry) error {
		second = append(second, entry)
		return nil
	})
	if err != nil {
		t.Fatalf("second ScanDirectory() error = %v", err)
	}
	if secondReport.Status != StatusAvailable || secondReport.EntriesEmitted != 1 ||
		secondReport.HasMore || secondReport.NextOffset != 2 || len(second) != 1 ||
		second[0].Path != "/other.txt" || second[0].Identity.RecordNumber != 8 {
		t.Fatalf("unexpected second page: report=%+v entries=%+v", secondReport, second)
	}
}

func TestScanDirectoryRejectsReusedDirectoryAndStaleParents(t *testing.T) {
	image := makeNTFSIndexFixture(t,
		directoryIndexFixtureEntry{recordNumber: 6, sequence: 4, name: "notes.txt", parentSeq: 1},
		directoryIndexFixtureEntry{recordNumber: 8, sequence: 2, name: "stale-parent.txt", parentSeq: 2},
	)
	reader, err := OpenReadOnly(bytes.NewReader(image), uint64(len(image)))
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()

	_, err = reader.ScanDirectory(t.Context(), FileIdentity{RecordNumber: 5, SequenceNumber: 2}, DirectoryScanOptions{}, func(Entry) error {
		return nil
	})
	if !errors.Is(err, ErrDirectoryIdentityInvalid) {
		t.Fatalf("reused directory sequence error = %v", err)
	}

	var entries []Entry
	report, err := reader.ScanDirectory(t.Context(), FileIdentity{RecordNumber: 5, SequenceNumber: 1}, DirectoryScanOptions{Limit: 20}, func(entry Entry) error {
		entries = append(entries, entry)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != StatusAvailable || report.ParentMismatches != 1 || len(entries) != 1 ||
		entries[0].Path != "/notes.txt" {
		t.Fatalf("stale parent index entry was not excluded: report=%+v entries=%+v", report, entries)
	}
}

func TestScanDirectoryRejectsUnboundedPageAndHonorsCancellation(t *testing.T) {
	image := makeNTFSFixture(t)
	reader, err := OpenReadOnly(bytes.NewReader(image), uint64(len(image)))
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()

	_, err = reader.ScanDirectory(t.Context(), FileIdentity{RecordNumber: 5, SequenceNumber: 1}, DirectoryScanOptions{
		Offset: MaxDirectoryOffset + 1,
	}, func(Entry) error { return nil })
	if !errors.Is(err, ErrDirectoryOptionsInvalid) {
		t.Fatalf("unbounded offset error = %v", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	report, err := reader.ScanDirectory(ctx, FileIdentity{RecordNumber: 5, SequenceNumber: 1}, DirectoryScanOptions{}, func(Entry) error { return nil })
	if !errors.Is(err, context.Canceled) || report.Status != StatusPartial {
		t.Fatalf("cancelled directory scan report=%+v error=%v", report, err)
	}
}
