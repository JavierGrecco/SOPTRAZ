package bindings

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/ntfsread"
)

func TestBuildNTFSEvidenceReportUsesStrictBoundedJSON(t *testing.T) {
	input := ntfsread.EvidenceReportInput{
		MFTEntries: []ntfsread.Entry{},
		MFTReport: &ntfsread.ScanReport{
			Status:            ntfsread.StatusAvailable,
			LibraryReadOnly:   true,
			DiskWritesEnabled: false,
			Warnings:          []ntfsread.Finding{},
		},
		IndexEntries:    []ntfsread.DirectoryIndexEvidence{},
		USNEvents:       []ntfsread.USNEvent{},
		LogRecords:      []ntfsread.LogFileEvent{},
		LogTransactions: []ntfsread.LogFileTransaction{},
	}
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatalf("marshal report input: %v", err)
	}
	result, err := (&DiskInventoryBinding{}).BuildNTFSEvidenceReport(string(raw))
	if err != nil {
		t.Fatalf("BuildNTFSEvidenceReport() error = %v", err)
	}
	var report ntfsread.EvidenceReport
	if err := json.Unmarshal([]byte(result), &report); err != nil {
		t.Fatalf("decode report output: %v", err)
	}
	if report.SchemaVersion != ntfsread.EvidenceReportSchemaVersion ||
		report.Status != ntfsread.StatusPartial ||
		!report.LibraryReadOnly ||
		report.DiskWritesEnabled ||
		report.PhysicalReadOnlyProven ||
		report.MutationsApplied {
		t.Fatalf("unexpected normalized report: %+v", report)
	}
	if report.LogTransactions == nil {
		t.Fatal("empty log transaction list must serialize as an array, not null")
	}
}

func TestBuildNTFSEvidenceReportRejectsAmbiguousAndOversizedJSON(t *testing.T) {
	binding := &DiskInventoryBinding{}
	for _, raw := range []string{
		`{"mft_entries":[],"mft_entries":[]}`,
		strings.Repeat(" ", physicalNTFSEvidenceInputMaxBytes+1),
		"",
	} {
		if _, err := binding.BuildNTFSEvidenceReport(raw); err == nil {
			t.Fatal("expected malformed, duplicate-key, empty or oversized input to be rejected")
		}
	}
	if _, err := (*DiskInventoryBinding)(nil).BuildNTFSEvidenceReport(`{}`); err == nil {
		t.Fatal("nil binding receiver should be rejected")
	}
}
