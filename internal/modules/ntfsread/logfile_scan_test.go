package ntfsread

import (
	"context"
	"errors"
	"reflect"
	"testing"

	libntfs "github.com/aoiflux/libntfs"
)

func TestValidateLogFileOptionsDefaultsAndHardLimits(t *testing.T) {
	options := LogFileScanOptions{}
	if err := validateLogFileOptions(&options); err != nil {
		t.Fatal(err)
	}
	if options.MaxBytes != DefaultLogFileMaxBytes || options.MaxRecords != DefaultLogFileMaxRecords {
		t.Fatalf("defaults = %+v", options)
	}
	options.MaxBytes = HardLogFileMaxBytes + 1
	if err := validateLogFileOptions(&options); err == nil {
		t.Fatal("byte budget above hard maximum was accepted")
	}
	options = LogFileScanOptions{MaxRecords: HardLogFileMaxRecords + 1}
	if err := validateLogFileOptions(&options); err == nil {
		t.Fatal("record limit above hard maximum was accepted")
	}
	if err := validateLogFileOptions(nil); err == nil {
		t.Fatal("nil options were accepted")
	}
}

func TestSupportedLogPageSize(t *testing.T) {
	cases := []struct {
		size uint32
		want bool
	}{
		{size: 4096, want: true},
		{size: 8192, want: true},
		{size: 65536, want: true},
		{size: 512, want: false},
		{size: 6000, want: false},
		{size: 128 << 10, want: false},
		{size: 0, want: false},
	}
	for _, test := range cases {
		if got := supportedLogPageSize(test.size); got != test.want {
			t.Errorf("supportedLogPageSize(%d) = %t, want %t", test.size, got, test.want)
		}
	}
}

func TestCollectBoundedLogRecordsStopsAtLimit(t *testing.T) {
	records := []*libntfs.LogRecord{
		{LSN: 10, RecordType: libntfs.LogRecordTypeClient, TransactionID: 1},
		{LSN: 20, RecordType: libntfs.LogRecordTypeClient, TransactionID: 1},
		{LSN: 30, RecordType: libntfs.LogRecordTypeClient, TransactionID: 2},
	}
	var callbacks int
	walk := func(ctx context.Context, emit func(*libntfs.LogRecord) error) error {
		for _, record := range records {
			callbacks++
			if err := emit(record); err != nil {
				return err
			}
		}
		return nil
	}
	got, report, err := collectBoundedLogRecords(context.Background(), 2, walk)
	if err != nil {
		t.Fatalf("collectBoundedLogRecords() error = %v", err)
	}
	if len(got) != 2 || report.parsed != 2 || !report.limitReached || callbacks != 2 {
		t.Fatalf("records=%d report=%+v callbacks=%d", len(got), report, callbacks)
	}
}

func TestCollectBoundedLogRecordsHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	walk := func(ctx context.Context, emit func(*libntfs.LogRecord) error) error {
		return emit(&libntfs.LogRecord{LSN: 1, RecordType: libntfs.LogRecordTypeClient})
	}
	records, report, err := collectBoundedLogRecords(ctx, 10, walk)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if len(records) != 0 || report.parsed != 0 {
		t.Fatalf("cancelled collection retained records: %d %+v", len(records), report)
	}
}

func TestMakeLogFileEventDoesNotExposeRedoOrUndoPayload(t *testing.T) {
	record := &libntfs.LogRecord{
		LSN:               0xFEDCBA9876543210,
		ClientPreviousLSN: 0x8000000000000001,
		ClientUndoNextLSN: 0x8000000000000002,
		RecordType:        libntfs.LogRecordTypeClient,
		TransactionID:     44,
		RedoOperation:     libntfs.LogOpUpdateResidentValue,
		UndoOperation:     libntfs.LogOpUpdateNonResidentValue,
		TargetAttribute:   0x70,
		TargetVCN:         -5,
		RedoData:          []byte{1, 2, 3, 4},
		UndoData:          []byte{5, 6, 7},
		LCNs:              []uint64{10, 11},
	}
	entry := libntfs.LogOpenAttributeEntry{
		Offset:         0x70,
		InUse:          true,
		AttributeType:  0x80,
		RecordNumber:   55,
		SequenceNumber: 9,
		OpenLSN:        0x100,
		Name:           "named-stream",
	}
	event := makeLogFileEvent(record, map[uint32]libntfs.LogOpenAttributeEntry{0x70: entry})
	if event.LSN != "18364758544493064720" {
		t.Fatalf("LSN lost precision or was not string encoded: %q", event.LSN)
	}
	if event.ClientPreviousLSN != "9223372036854775809" || event.ClientUndoNextLSN != "9223372036854775810" {
		t.Fatalf("client LSN links lost precision: %+v", event)
	}
	if event.RedoDataBytes != 4 || event.UndoDataBytes != 3 || event.TouchedClusterCount != 2 {
		t.Fatalf("payload metadata = %+v", event)
	}
	if event.Target == nil || event.Target.Identity.RecordNumber != 55 ||
		event.Target.Identity.SequenceNumber != 9 || event.Target.AttributeName != "named-stream" {
		t.Fatalf("attribute table target not resolved: %+v", event.Target)
	}
	if event.TargetVCN != "-5" {
		t.Fatalf("TargetVCN = %q, want -5", event.TargetVCN)
	}
	value := reflect.ValueOf(event)
	for _, field := range []string{"RedoData", "UndoData", "Payload", "Raw"} {
		if value.FieldByName(field).IsValid() {
			t.Fatalf("event exposes forbidden payload field %q", field)
		}
	}
}

func TestLogTransactionWindowState(t *testing.T) {
	cases := []struct {
		name        string
		transaction libntfs.LogTransaction
		want        string
	}{
		{name: "forgotten", transaction: libntfs.LogTransaction{Forgotten: true}, want: "closed_in_window"},
		{name: "committed", transaction: libntfs.LogTransaction{Committed: true}, want: "closed_in_window"},
		{name: "truncated at circular edge", transaction: libntfs.LogTransaction{}, want: "open_at_window_edge"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if got := logTransactionWindowState(test.transaction); got != test.want {
				t.Fatalf("state = %q, want %q", got, test.want)
			}
		})
	}
}


func TestValidateLogFileFragmentsTilesTheWholeStream(t *testing.T) {
	fragments := []libntfs.FileFragment{
		{FileOffset: 0, Length: 4096},
		{FileOffset: 4096, Length: 2048, Sparse: true},
		{FileOffset: 6144, Length: 4096},
	}
	sparseBytes, sparseRegions, err := validateLogFileFragments(fragments, 10240)
	if err != nil {
		t.Fatalf("validateLogFileFragments() error = %v", err)
	}
	if sparseBytes != 2048 || sparseRegions != 1 {
		t.Fatalf("sparse coverage = %d bytes / %d regions", sparseBytes, sparseRegions)
	}
}

func TestValidateLogFileFragmentsRejectsIncompleteMaps(t *testing.T) {
	cases := []struct {
		name      string
		fragments []libntfs.FileFragment
		size      int64
	}{
		{name: "missing", fragments: nil, size: 4096},
		{name: "gap", fragments: []libntfs.FileFragment{{FileOffset: 0, Length: 1024}, {FileOffset: 2048, Length: 2048}}, size: 4096},
		{name: "overlap", fragments: []libntfs.FileFragment{{FileOffset: 0, Length: 2048}, {FileOffset: 1024, Length: 3072}}, size: 4096},
		{name: "out of bounds", fragments: []libntfs.FileFragment{{FileOffset: 0, Length: 8192}}, size: 4096},
		{name: "tail missing", fragments: []libntfs.FileFragment{{FileOffset: 0, Length: 2048}}, size: 4096},
		{name: "negative length", fragments: []libntfs.FileFragment{{FileOffset: 0, Length: -1}}, size: 4096},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if _, _, err := validateLogFileFragments(test.fragments, test.size); err == nil {
				t.Fatal("invalid fragment map was accepted")
			}
		})
	}
}
