package ntfsread

import (
	"testing"
	"time"
)

func TestBuildEvidenceReportCorrelatesNTFSSourcesWithoutInventingTime(t *testing.T) {
	standardTime := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	fileNameTime := time.Date(2024, 2, 3, 4, 5, 6, 0, time.UTC)
	usnTime := time.Date(2024, 3, 4, 5, 6, 7, 0, time.UTC)

	input := EvidenceReportInput{
		MFTEntries: []Entry{{
			Identity:  FileIdentity{RecordNumber: 42, SequenceNumber: 7},
			Path:      "/docs/report.txt",
			Name:      "report.txt",
			Type:      "file",
			SizeBytes: 128,
			CreatedAt: &standardTime,
			Names: []NameLink{{
				Name:            "report.txt",
				Namespace:       "win32",
				ParentReference: 5,
				ParentSequence:  2,
				CreatedAt:       &fileNameTime,
			}},
		}},
		MFTReport: &ScanReport{
			Status: StatusAvailable, EntriesVisited: 10, LibraryReadOnly: true,
		},
		IndexEntries: []DirectoryIndexEvidence{{
			Source:        "ntfs_i30_active_tree",
			Directory:     FileIdentity{RecordNumber: 5, SequenceNumber: 2},
			DirectoryPath: "/docs",
			Target:        FileIdentity{RecordNumber: 42, SequenceNumber: 7},
			Name:          "report.txt", Namespace: "win32", ParentReference: 5,
			ParentSequence: 2, ParentMatchesDirectory: true,
			MFTState: "active_match", TargetType: "file",
		}},
		IndexReport: &IndexScanReport{Status: StatusAvailable, IndexEntriesVisited: 1, IndexEntriesEmitted: 1, LibraryReadOnly: true},
		USNEvents: []USNEvent{{
			USN: 900, Timestamp: &usnTime, TimestampAvailable: true,
			File:   USNIdentity{RecordNumber: 42, SequenceNumber: 7},
			Parent: USNIdentity{RecordNumber: 5, SequenceNumber: 2},
			Name:   "report.txt", Reasons: []string{"DATA_EXTEND"},
			CurrentMFTState: "current_match", CurrentPath: "/docs/report.txt",
			ParentMFTState: "current_match",
		}, {
			USN: 901, MajorVersion: 4, TimestampAvailable: false,
			File:            USNIdentity{RecordNumber: 42, SequenceNumber: 7},
			Parent:          USNIdentity{RecordNumber: 5, SequenceNumber: 2},
			CurrentMFTState: "current_match", ParentMFTState: "current_match",
		}},
		USNReport: &USNScanReport{Status: StatusAvailable, RecordsParsed: 2, RecordsEmitted: 2, LibraryReadOnly: true},
		LogRecords: []LogFileEvent{{
			LSN: "18446744073709551614", TransactionID: 8,
			RedoOperation: "UpdateResidentValue", UndoOperation: "UndoUpdateResidentValue",
			Target:         &LogFileTarget{Identity: LogFileIdentity{RecordNumber: 42, SequenceNumber: 7}},
			TargetMFTState: "current_match", CurrentPath: "/docs/report.txt",
			RedoDataBytes: 16, UndoDataBytes: 8,
		}},
		LogReport: &LogFileScanReport{Status: StatusAvailable, RecordsParsed: 1, RecordsEmitted: 1, LibraryReadOnly: true},
		LogTransactions: []LogFileTransaction{{
			ID: 8, FirstLSN: "18446744073709551613", LastLSN: "18446744073709551614",
			RecordCount: 1, Operations: []string{"UpdateResidentValue"}, Committed: true,
			WindowState: "closed_in_window",
		}},
	}

	report := BuildEvidenceReport(input)
	if report.SchemaVersion != "1.0.0" {
		t.Fatalf("schema version = %q", report.SchemaVersion)
	}
	if report.Status != StatusAvailable || !report.LibraryReadOnly || report.DiskWritesEnabled ||
		report.PhysicalReadOnlyProven || report.MutationsApplied {
		t.Fatalf("unexpected safety/status fields: %+v", report)
	}
	if report.Sources["MFT"].RepresentedRecords != 1 ||
		report.Sources["$I30"].RepresentedRecords != 1 ||
		report.Sources["USN"].RepresentedRecords != 2 ||
		report.Sources["$LogFile"].RepresentedRecords != 1 {
		t.Fatalf("source coverage counters are incorrect: %+v", report.Sources)
	}

	var standard, fileName, datedUSN, undatedUSN, logRow, indexRow *EvidenceTimelineRow
	for index := range report.Rows {
		row := &report.Rows[index]
		switch {
		case row.TimestampSource == "$STANDARD_INFORMATION":
			standard = row
		case row.TimestampSource == "$FILE_NAME":
			fileName = row
		case row.Source == "USN" && row.OrderValue == "900":
			datedUSN = row
		case row.Source == "USN" && row.OrderValue == "901":
			undatedUSN = row
		case row.Source == "$LogFile":
			logRow = row
		case row.Source == "$I30":
			indexRow = row
		}
	}
	if standard == nil || standard.Timestamp == nil || !standard.Timestamp.Equal(standardTime) {
		t.Fatalf("$STANDARD_INFORMATION timestamp lost: %+v", standard)
	}
	if fileName == nil || fileName.Timestamp == nil || !fileName.Timestamp.Equal(fileNameTime) {
		t.Fatalf("$FILE_NAME timestamp lost: %+v", fileName)
	}
	if standard.Timestamp.Equal(*fileName.Timestamp) {
		t.Fatal("$STANDARD_INFORMATION and $FILE_NAME timestamps were conflated")
	}
	if datedUSN == nil || datedUSN.TemporalKind != "timestamp" || datedUSN.Timestamp == nil {
		t.Fatalf("USN V2/V3 event did not keep its time: %+v", datedUSN)
	}
	if undatedUSN == nil || undatedUSN.TemporalKind != "usn_order" || undatedUSN.Timestamp != nil {
		t.Fatalf("USN V4 was assigned a time: %+v", undatedUSN)
	}
	if logRow == nil || logRow.TemporalKind != "lsn_order" || logRow.Timestamp != nil ||
		logRow.OrderValue != "18446744073709551614" {
		t.Fatalf("$LogFile LSN was treated as a timestamp or lost precision: %+v", logRow)
	}
	if len(report.LogTransactions) != 1 || !report.LogTransactions[0].Committed ||
		report.LogTransactions[0].LastLSN != "18446744073709551614" {
		t.Fatalf("grouped $LogFile transaction metadata was omitted or changed: %+v", report.LogTransactions)
	}
	if indexRow == nil || indexRow.TemporalKind != "snapshot" || indexRow.Timestamp != nil ||
		indexRow.ParentIdentity == nil || indexRow.ParentIdentity.RecordNumber != 5 {
		t.Fatalf("$I30 relationship was misrepresented: %+v", indexRow)
	}
	if !containsEvidenceSource(standard.RelatedSources, "USN") ||
		!containsEvidenceSource(standard.RelatedSources, "$LogFile") ||
		!containsEvidenceSource(standard.RelatedSources, "$I30") {
		t.Fatalf("MFT row is missing cross-source relationships: %+v", standard.RelatedSources)
	}

	input.USNReport.DiskWritesEnabled = true
	report = BuildEvidenceReport(input)
	if report.LibraryReadOnly || !report.DiskWritesEnabled || report.Status != StatusPartial {
		t.Fatal("one writable/uncertain source must downgrade the combined report and expose that writes are enabled")
	}
	input.USNReport.DiskWritesEnabled = false
	report = BuildEvidenceReport(input)
	if !report.LibraryReadOnly {
		t.Fatal("all collected source reports confirm read-only but the combined report does not")
	}
	if !containsEvidenceSource(indexRow.ParentRelatedSources, "MFT") {
		t.Fatalf("$I30 parent relationship to MFT directory was lost: %+v", indexRow.ParentRelatedSources)
	}

	for index := 1; index < len(report.Rows); index++ {
		left := evidenceTimestamp(report.Rows[index-1])
		right := evidenceTimestamp(report.Rows[index])
		if left == nil && right != nil {
			t.Fatalf("timestamped row appears after untimestamped row: %s then %s", report.Rows[index-1].Key, report.Rows[index].Key)
		}
		if left != nil && right != nil && left.Before(*right) {
			t.Fatalf("timeline is not descending by timestamp: %s before %s", left, right)
		}
	}
}

func TestBuildEvidenceReportMarksMissingAndTruncatedSourcesPartial(t *testing.T) {
	report := BuildEvidenceReport(EvidenceReportInput{
		MFTEntries: []Entry{{Identity: FileIdentity{RecordNumber: 9, SequenceNumber: 1}}},
		MFTReport: &ScanReport{
			Status: StatusAvailable, EntriesVisited: 100, MFTRecordsUnreported: 10,
		},
		MFTTruncated: true,
	})
	if report.Status != StatusPartial {
		t.Fatalf("status = %q, want partial", report.Status)
	}
	if report.Sources["MFT"].Status != StatusPartial || !report.Sources["MFT"].Truncated {
		t.Fatalf("MFT truncation was hidden: %+v", report.Sources["MFT"])
	}
	parsedButMalformed := BuildEvidenceReport(EvidenceReportInput{
		MFTEntries: []Entry{{Identity: FileIdentity{RecordNumber: 1, SequenceNumber: 1}}},
		MFTReport:  &ScanReport{Status: StatusAvailable, EntriesVisited: 10, MFTRecordsUnparsed: 2, LibraryReadOnly: true},
	})
	if parsedButMalformed.Sources["MFT"].Truncated {
		t.Fatal("unparsed MFT slots are not necessarily output truncation")
	}
	if parsedButMalformed.Sources["MFT"].Status != StatusPartial || parsedButMalformed.Status != StatusPartial {
		t.Fatal("unparsed MFT slots must downgrade the corresponding source and combined report")
	}
	for _, name := range []string{"$I30", "USN", "$LogFile"} {
		if report.Sources[name].Status != "not_collected" {
			t.Fatalf("%s status = %q, want not_collected", name, report.Sources[name].Status)
		}
	}
}

func containsEvidenceSource(values []string, expected string) bool {
	for _, value := range values {
		if value == expected {
			return true
		}
	}
	return false
}
