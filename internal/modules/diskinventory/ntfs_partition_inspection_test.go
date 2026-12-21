package diskinventory

import (
	"context"
	"strings"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/ntfsread"
)

const ntfsSelectionTestGUID = "04030201-0605-0807-090a-0b0c0d0e0f10"

func validNTFSSelectionFixture() NTFSPartitionSelection {
	return NTFSPartitionSelection{
		DiskFingerprint:          "sha256:" + strings.Repeat("a", 64),
		PartitionScheme:          PartitionSchemeGPT,
		PartitionNumber:          3,
		PartitionFirstLBA:        2048,
		PartitionLastLBA:         4095,
		PartitionSignatureSHA256: gptUniquePartitionGUIDSHA256(ntfsSelectionTestGUID),
	}
}

func TestValidNTFSPartitionSelectionRequiresStableDiskAndExactPartitionIdentity(t *testing.T) {
	selection := validNTFSSelectionFixture()
	if !validNTFSPartitionSelection(selection) {
		t.Fatal("complete stable NTFS partition selection was rejected")
	}
	selection.DiskFingerprint = "PhysicalDrive2"
	if validNTFSPartitionSelection(selection) {
		t.Fatal("transient Windows disk number must not be accepted as a stable identity")
	}
	selection = validNTFSSelectionFixture()
	selection.PartitionSignatureSHA256 = ""
	if validNTFSPartitionSelection(selection) {
		t.Fatal("selection without partition signature must be rejected")
	}
	selection = validNTFSSelectionFixture()
	selection.PartitionLastLBA = selection.PartitionFirstLBA - 1
	if validNTFSPartitionSelection(selection) {
		t.Fatal("reversed LBA range must be rejected")
	}
}

func TestValidateNTFSPartitionInspectionReportEnforcesReadOnlyAndBoundedContract(t *testing.T) {
	report := newNTFSPartitionInspection(validNTFSSelectionFixture())
	if err := ValidateNTFSPartitionInspectionReport(report); err != nil {
		t.Fatalf("valid unavailable report rejected: %v", err)
	}

	mutated := report
	mutated.MutationsApplied = true
	if err := ValidateNTFSPartitionInspectionReport(mutated); err != ErrInvalidNTFSInspectionReport {
		t.Fatalf("mutation-enabled report error = %v", err)
	}

	exclusive := report
	exclusive.ExclusiveAccessProven = true
	if err := ValidateNTFSPartitionInspectionReport(exclusive); err != ErrInvalidNTFSInspectionReport {
		t.Fatalf("exclusive report error = %v", err)
	}

	writer := report
	writer.ScanReport.DiskWritesEnabled = true
	if err := ValidateNTFSPartitionInspectionReport(writer); err != ErrInvalidNTFSInspectionReport {
		t.Fatalf("writer-enabled scan report error = %v", err)
	}

	tooMany := report
	tooMany.Findings = make([]Finding, 65)
	if err := ValidateNTFSPartitionInspectionReport(tooMany); err != ErrInvalidNTFSInspectionReport {
		t.Fatalf("finding overflow error = %v", err)
	}
}

func TestValidateNTFSPartitionInspectionReportRequiresConsistentMFTCoverage(t *testing.T) {
	report := newNTFSPartitionInspection(validNTFSSelectionFixture())
	report.Status = NTFSInspectionAvailable
	report.ReadOnlyHandle = true
	report.ScanReport.Status = ntfsread.StatusAvailable
	report.ScanReport.MFTRecordsAdvertised = 9
	report.ScanReport.MFTRecordsAddressable = 12
	report.ScanReport.EntriesVisited = 9
	report.ScanReport.EntriesParsed = 5
	report.ScanReport.MFTRecordsUnparsed = 4
	report.ScanReport.MaxEntries = 100
	report.ScanReport.MFTDataRunsValid = true
	if err := ValidateNTFSPartitionInspectionReport(report); err != nil {
		t.Fatalf("consistent available MFT report rejected: %v", err)
	}

	badCapacity := report
	badCapacity.ScanReport.MFTRecordsAddressable = 8
	if err := ValidateNTFSPartitionInspectionReport(badCapacity); err != ErrInvalidNTFSInspectionReport {
		t.Fatalf("logical MFT size beyond addressable capacity accepted: %v", err)
	}

	badCoverage := report
	badCoverage.ScanReport.MFTRecordsUnreported = 1
	if err := ValidateNTFSPartitionInspectionReport(badCoverage); err != ErrInvalidNTFSInspectionReport {
		t.Fatalf("available report with unreported MFT records accepted: %v", err)
	}

	badParseCount := report
	badParseCount.ScanReport.MFTRecordsUnparsed = 3
	if err := ValidateNTFSPartitionInspectionReport(badParseCount); err != ErrInvalidNTFSInspectionReport {
		t.Fatalf("inconsistent parsed/unparsed counters accepted: %v", err)
	}

	badStatus := report
	badStatus.ScanReport.Status = ntfsread.StatusPartial
	if err := ValidateNTFSPartitionInspectionReport(badStatus); err != ErrInvalidNTFSInspectionReport {
		t.Fatalf("outer available status with partial scan accepted: %v", err)
	}
}

func TestDowngradeNTFSInspectionKeepsRevalidationFailureVisible(t *testing.T) {
	report := newNTFSPartitionInspection(validNTFSSelectionFixture())
	report.Status = NTFSInspectionAvailable
	report.ScanReport.Status = ntfsread.StatusAvailable
	downgradeNTFSPartitionInspection(&report, "revalidation_failed", "disk changed")
	if report.Status != NTFSInspectionPartial || report.ScanReport.Status != ntfsread.StatusPartial {
		t.Fatalf("report was not downgraded: %+v", report)
	}
	if len(report.Findings) != 1 || report.Findings[0].Code != "revalidation_failed" {
		t.Fatalf("unexpected inspection findings: %+v", report.Findings)
	}
	if len(report.ScanReport.Warnings) != 1 ||
		report.ScanReport.Warnings[0].Code != "ntfs_partition_post_read_revalidation_failed" {
		t.Fatalf("missing NTFS scan revalidation warning: %+v", report.ScanReport.Warnings)
	}
}

func TestNTFSStreamCopyReportRequiresHashAndReadOnlyHandleOnlyWhenAvailable(t *testing.T) {
	selection := validNTFSSelectionFixture()
	report := newNTFSStreamCopyReport(selection, ntfsread.FileIdentity{RecordNumber: 6, SequenceNumber: 4}, "")
	if err := ValidateNTFSStreamCopyReport(report); err != nil {
		t.Fatalf("unavailable report without a physical handle should validate: %v", err)
	}
	report.Status = NTFSInspectionAvailable
	report.ReadOnlyHandle = true
	report.BytesCopied = 15
	report.SHA256 = strings.Repeat("a", 64)
	if err := ValidateNTFSStreamCopyReport(report); err != nil {
		t.Fatalf("available read-only copy report rejected: %v", err)
	}
	empty := report
	empty.BytesCopied = 0
	if err := ValidateNTFSStreamCopyReport(empty); err != nil {
		t.Fatalf("verified empty-file copy report rejected: %v", err)
	}
	report.MutationsApplied = true
	if err := ValidateNTFSStreamCopyReport(report); err != ErrInvalidNTFSInspectionReport {
		t.Fatalf("write-enabled copy report error = %v", err)
	}
}


func TestInspectPhysicalPartitionNTFSRequiresSeparateIndexEmitter(t *testing.T) {
	_, err := InspectPhysicalPartitionNTFS(
		context.Background(),
		validNTFSSelectionFixture(),
		ntfsread.ScanOptions{IncludeIndexes: true},
		func(ntfsread.Entry) error { return nil },
	)
	if err == nil || !strings.Contains(err.Error(), "index scan emitter is required") {
		t.Fatalf("missing $I30 emitter was not rejected before native access: %v", err)
	}
}
