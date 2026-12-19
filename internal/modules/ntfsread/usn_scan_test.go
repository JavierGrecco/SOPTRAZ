package ntfsread

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"testing"
	"time"
	"unicode/utf16"

	libntfs "github.com/aoiflux/libntfs"
)

type fakeUSNJournal struct {
	data      []byte
	fragments []libntfs.FileFragment
	bytesRead uint64
}

func (journal *fakeUSNJournal) ReadAt(p []byte, offset int64) (int, error) {
	n, err := bytes.NewReader(journal.data).ReadAt(p, offset)
	journal.bytesRead += uint64(n)
	return n, err
}

func (journal *fakeUSNJournal) Size() int64 { return int64(len(journal.data)) }

func (journal *fakeUSNJournal) Fragments() ([]libntfs.FileFragment, error) {
	return append([]libntfs.FileFragment(nil), journal.fragments...), nil
}

func TestValidateUSNOptionsDefaultsAndHardLimits(t *testing.T) {
	options := USNScanOptions{}
	if err := validateUSNOptions(&options); err != nil {
		t.Fatal(err)
	}
	if options.MaxBytes != DefaultUSNMaxBytes || options.MaxRecords != DefaultUSNMaxRecords {
		t.Fatalf("default limits = %d bytes / %d records", options.MaxBytes, options.MaxRecords)
	}
	options.MaxBytes = HardUSNMaxBytes + 1
	if err := validateUSNOptions(&options); err == nil {
		t.Fatal("byte limit above hard maximum was accepted")
	}
	options = USNScanOptions{MaxRecords: HardUSNMaxRecords + 1}
	if err := validateUSNOptions(&options); err == nil {
		t.Fatal("record limit above hard maximum was accepted")
	}
}

func TestScanUSNJournalStreamCarriesRecordAcrossReadChunks(t *testing.T) {
	record := makeUSNTestRecordV2(t, 41, 7, 5, 2, 900, time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC), libntfs.USNReasonFileCreate, "notes.txt")
	data := make([]byte, usnReadChunkBytes+len(record)+16)
	start := usnReadChunkBytes - 16
	copy(data[start:], record)
	journal := &fakeUSNJournal{
		data: data,
		fragments: []libntfs.FileFragment{{
			FileOffset: 0,
			Length:     int64(len(data)),
		}},
	}

	var events []libntfs.USNRecord
	report, err := scanUSNJournalStream(context.Background(), journal, USNScanOptions{
		MaxBytes:   uint64(len(data)),
		MaxRecords: 10,
	}, func(event *libntfs.USNRecord) error {
		events = append(events, *event)
		return nil
	})
	if err != nil {
		t.Fatalf("scanUSNJournalStream() error = %v", err)
	}
	if len(events) != 1 || events[0].Name != "notes.txt" || events[0].USN != 900 {
		t.Fatalf("events = %+v", events)
	}
	if report.BytesRead != uint64(len(data)) || report.RecordsParsed != 1 || report.RecordsEmitted != 1 {
		t.Fatalf("coverage = %+v", report)
	}
	if journal.bytesRead != report.BytesRead {
		t.Fatalf("source read %d bytes, report says %d", journal.bytesRead, report.BytesRead)
	}
}

func TestScanUSNJournalStreamEnforcesByteBudget(t *testing.T) {
	record := makeUSNTestRecordV2(t, 42, 8, 5, 2, 901, time.Now().UTC(), libntfs.USNReasonDataOverwrite, "large.bin")
	data := make([]byte, 3*usnReadChunkBytes)
	copy(data, record)
	journal := &fakeUSNJournal{
		data: data,
		fragments: []libntfs.FileFragment{{
			FileOffset: 0,
			Length:     int64(len(data)),
		}},
	}
	const budget = uint64(1024)

	report, err := scanUSNJournalStream(context.Background(), journal, USNScanOptions{
		MaxBytes:   budget,
		MaxRecords: 10,
	}, func(*libntfs.USNRecord) error { return nil })
	if err != nil {
		t.Fatalf("scanUSNJournalStream() error = %v", err)
	}
	if !report.ByteLimitReached || report.BytesRead != budget || journal.bytesRead != budget {
		t.Fatalf("byte budget not enforced: report=%+v sourceRead=%d", report, journal.bytesRead)
	}
	if report.Status != StatusPartial {
		t.Fatalf("status = %q, want partial", report.Status)
	}
}

func TestScanUSNJournalStreamSkipsSparseRetentionGap(t *testing.T) {
	record := makeUSNTestRecordV2(t, 43, 9, 5, 2, 902, time.Now().UTC(), libntfs.USNReasonFileDelete, "old.tmp")
	const sparseBytes = 4096
	data := make([]byte, sparseBytes+len(record))
	copy(data[sparseBytes:], record)
	journal := &fakeUSNJournal{
		data: data,
		fragments: []libntfs.FileFragment{
			{FileOffset: 0, Length: sparseBytes, Sparse: true},
			{FileOffset: sparseBytes, Length: int64(len(record))},
		},
	}

	var names []string
	report, err := scanUSNJournalStream(context.Background(), journal, USNScanOptions{
		MaxBytes:   uint64(len(record)),
		MaxRecords: 10,
	}, func(event *libntfs.USNRecord) error {
		names = append(names, event.Name)
		return nil
	})
	if err != nil {
		t.Fatalf("scanUSNJournalStream() error = %v", err)
	}
	if len(names) != 1 || names[0] != "old.tmp" {
		t.Fatalf("names = %v", names)
	}
	if report.SparseBytesSkipped != sparseBytes || report.FirstAllocatedOffset != sparseBytes {
		t.Fatalf("sparse coverage = %+v", report)
	}
	if report.Status != StatusPartial {
		t.Fatalf("status = %q, want partial due to retention gap", report.Status)
	}
}

func TestScanUSNJournalStreamAppliesTimeWindowButKeepsV4Visible(t *testing.T) {
	before := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	since := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	first := makeUSNTestRecordV2(t, 44, 10, 5, 2, 100, before, libntfs.USNReasonFileCreate, "before.txt")
	second := makeUSNTestRecordV2(t, 45, 11, 5, 2, 200, since, libntfs.USNReasonDataExtend, "after.txt")
	v4 := makeUSNTestRecordV4(46, 12, 5, 2, 300, libntfs.USNReasonDataOverwrite)
	data := append(append(append([]byte{}, first...), second...), v4...)
	journal := &fakeUSNJournal{
		data: data,
		fragments: []libntfs.FileFragment{{
			FileOffset: 0,
			Length:     int64(len(data)),
		}},
	}

	var names []string
	report, err := scanUSNJournalStream(context.Background(), journal, USNScanOptions{
		Since:      since,
		MaxBytes:   uint64(len(data)),
		MaxRecords: 10,
	}, func(event *libntfs.USNRecord) error {
		names = append(names, event.Name)
		return nil
	})
	if err != nil {
		t.Fatalf("scanUSNJournalStream() error = %v", err)
	}
	if len(names) != 2 || names[0] != "after.txt" || names[1] != "" {
		t.Fatalf("filtered names = %q", names)
	}
	if report.RecordsBeforeWindow != 1 || report.RecordsV4 != 1 || report.RecordsWithUnknownTimestamp != 1 {
		t.Fatalf("time/version counters = %+v", report)
	}
}

func TestScanUSNJournalStreamStopsAtRecordLimit(t *testing.T) {
	first := makeUSNTestRecordV2(t, 47, 13, 5, 2, 400, time.Now().UTC(), libntfs.USNReasonFileCreate, "one.txt")
	second := makeUSNTestRecordV2(t, 48, 14, 5, 2, 500, time.Now().UTC(), libntfs.USNReasonFileCreate, "two.txt")
	data := append(append([]byte{}, first...), second...)
	journal := &fakeUSNJournal{
		data: data,
		fragments: []libntfs.FileFragment{{
			FileOffset: 0,
			Length:     int64(len(data)),
		}},
	}

	var emitted int
	report, err := scanUSNJournalStream(context.Background(), journal, USNScanOptions{
		MaxBytes:   uint64(len(data)),
		MaxRecords: 1,
	}, func(*libntfs.USNRecord) error {
		emitted++
		return nil
	})
	if !errors.Is(err, errUSNRecordLimit) || !report.RecordLimitReached || report.RecordsParsed != 1 || emitted != 1 {
		t.Fatalf("limit result report=%+v emitted=%d err=%v", report, emitted, err)
	}
}

func TestScanUSNJournalStreamRejectsFragmentOutsideJournal(t *testing.T) {
	journal := &fakeUSNJournal{
		data: make([]byte, 32),
		fragments: []libntfs.FileFragment{{
			FileOffset: 16,
			Length:     32,
		}},
	}
	report, err := scanUSNJournalStream(context.Background(), journal, USNScanOptions{
		MaxBytes:   32,
		MaxRecords: 10,
	}, func(*libntfs.USNRecord) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != StatusPartial || report.BytesRead != 0 {
		t.Fatalf("invalid fragment was not rejected: %+v", report)
	}
}

func makeUSNTestRecordV2(
	t *testing.T,
	recordNumber uint64,
	sequence uint16,
	parentNumber uint64,
	parentSequence uint16,
	usn int64,
	stamp time.Time,
	reason uint32,
	name string,
) []byte {
	t.Helper()
	nameUnits := utf16.Encode([]rune(name))
	length := (libntfs.USNRecordV2HeaderSize + len(nameUnits)*2 + 7) &^ 7
	buf := make([]byte, length)
	binary.LittleEndian.PutUint32(buf[0:4], uint32(length))
	binary.LittleEndian.PutUint16(buf[4:6], 2)
	binary.LittleEndian.PutUint16(buf[6:8], 0)
	binary.LittleEndian.PutUint64(buf[8:16], uint64(sequence)<<48|recordNumber)
	binary.LittleEndian.PutUint64(buf[16:24], uint64(parentSequence)<<48|parentNumber)
	binary.LittleEndian.PutUint64(buf[24:32], uint64(usn))
	binary.LittleEndian.PutUint64(buf[32:40], libntfs.TimeToNTFSTime(stamp))
	binary.LittleEndian.PutUint32(buf[40:44], reason)
	binary.LittleEndian.PutUint32(buf[52:56], 0x20)
	binary.LittleEndian.PutUint16(buf[56:58], uint16(len(nameUnits)*2))
	binary.LittleEndian.PutUint16(buf[58:60], libntfs.USNRecordV2HeaderSize)
	for index, unit := range nameUnits {
		binary.LittleEndian.PutUint16(buf[60+index*2:62+index*2], unit)
	}
	return buf
}

func makeUSNTestRecordV4(
	recordNumber uint64,
	sequence uint16,
	parentNumber uint64,
	parentSequence uint16,
	usn int64,
	reason uint32,
) []byte {
	buf := make([]byte, libntfs.USNRecordV4HeaderSize)
	binary.LittleEndian.PutUint32(buf[0:4], uint32(len(buf)))
	binary.LittleEndian.PutUint16(buf[4:6], 4)
	binary.LittleEndian.PutUint16(buf[6:8], 0)
	binary.LittleEndian.PutUint64(buf[8:16], uint64(sequence)<<48|recordNumber)
	binary.LittleEndian.PutUint64(buf[24:32], uint64(parentSequence)<<48|parentNumber)
	binary.LittleEndian.PutUint64(buf[40:48], uint64(usn))
	binary.LittleEndian.PutUint32(buf[48:52], reason)
	return buf
}

var _ io.ReaderAt = (*fakeUSNJournal)(nil)
