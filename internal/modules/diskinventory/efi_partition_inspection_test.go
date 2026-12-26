package diskinventory

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/bcdinspection"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/efifs"
)

const efiSelectionTestGUID = "04030201-0605-0807-090a-0b0c0d0e0f10"

func TestValidEFIFileSystemSelectionRequiresStableDiskAndNonzeroSignature(t *testing.T) {
	signature := gptUniquePartitionGUIDSHA256(efiSelectionTestGUID)
	selection := EFIFileSystemSelection{
		DiskFingerprint:          "sha256:" + strings.Repeat("a", 64),
		PartitionScheme:          PartitionSchemeGPT,
		PartitionNumber:          1,
		PartitionFirstLBA:        2048,
		PartitionLastLBA:         4095,
		PartitionSignatureSHA256: signature,
	}
	if !validEFIFileSystemSelection(selection) {
		t.Fatal("valid GPT partition selection was rejected")
	}
	selection.DiskFingerprint = "PhysicalDrive0"
	if validEFIFileSystemSelection(selection) {
		t.Fatal("transient disk number was accepted as a stable physical identity")
	}
	selection.DiskFingerprint = "sha256:" + strings.Repeat("a", 64)
	zero := make([]byte, 16)
	zeroDigest := sha256.Sum256(zero)
	selection.PartitionSignatureSHA256 = hex.EncodeToString(zeroDigest[:])
	if validEFIFileSystemSelection(selection) {
		t.Fatal("zero GPT partition GUID digest must not be resolvable")
	}
}

func TestMatchEFIFileSystemPartitionRequiresExactGPTSignatureAndRange(t *testing.T) {
	table := PartitionTable{
		Scheme:        PartitionSchemeGPT,
		Status:        PartitionTableValid,
		DiskSizeBytes: 10000 * 512,
		TotalSectors:  10000,
		Partitions: []PartitionTableEntry{{
			Number:     1,
			UniqueGUID: efiSelectionTestGUID,
			FirstLBA:   2048,
			LastLBA:    4095,
		}},
	}
	selection := EFIFileSystemSelection{
		DiskFingerprint:          "sha256:" + strings.Repeat("b", 64),
		PartitionScheme:          PartitionSchemeGPT,
		PartitionNumber:          1,
		PartitionFirstLBA:        2048,
		PartitionLastLBA:         4095,
		PartitionSignatureSHA256: gptUniquePartitionGUIDSHA256(efiSelectionTestGUID),
	}
	entry, offset, size, err := matchEFIFileSystemPartition(table, 512, selection)
	if err != nil {
		t.Fatalf("matching GPT partition rejected: %v", err)
	}
	if entry.Number != 1 || offset != 2048*512 || size != 2048*512 {
		t.Fatalf("unexpected matched GPT partition range: entry=%+v offset=%d size=%d", entry, offset, size)
	}

	selection.PartitionFirstLBA++
	if _, _, _, err := matchEFIFileSystemPartition(table, 512, selection); !errors.Is(err, ErrEFIFileSystemPartitionMismatch) {
		t.Fatalf("LBA mismatch error = %v, want partition mismatch", err)
	}
	selection.PartitionFirstLBA = 2048
	zeroDigest := sha256.Sum256(make([]byte, 16))
	selection.PartitionSignatureSHA256 = hex.EncodeToString(zeroDigest[:])
	if _, _, _, err := matchEFIFileSystemPartition(table, 512, selection); !errors.Is(err, ErrInvalidEFIFileSystemSelection) {
		t.Fatalf("invalid signature error = %v, want invalid selection", err)
	}
}

func TestMatchEFIFileSystemPartitionUsesMBRDiskSignatureFingerprint(t *testing.T) {
	const diskBytes = 100 * 512
	image := make([]byte, diskBytes)
	copy(image[440:444], []byte{0x12, 0x34, 0x56, 0x78})
	entry := image[446:462]
	entry[4] = 0x07
	binary.LittleEndian.PutUint32(entry[8:12], 1)
	binary.LittleEndian.PutUint32(entry[12:16], 20)
	image[510], image[511] = 0x55, 0xAA
	table, err := ParsePartitionTable(bytes.NewReader(image), 512, diskBytes)
	if err != nil {
		t.Fatalf("ParsePartitionTable() error = %v", err)
	}
	selection := EFIFileSystemSelection{
		DiskFingerprint:          "sha256:" + strings.Repeat("c", 64),
		PartitionScheme:          PartitionSchemeMBR,
		PartitionNumber:          1,
		PartitionFirstLBA:        1,
		PartitionLastLBA:         20,
		PartitionSignatureSHA256: table.MBRDiskSignatureSHA256(),
	}
	partition, offset, size, err := matchEFIFileSystemPartition(table, 512, selection)
	if err != nil {
		t.Fatalf("matching MBR partition rejected: %v", err)
	}
	if partition.MBRType != 0x07 || offset != 512 || size != 20*512 {
		t.Fatalf("unexpected MBR partition match: %+v offset=%d size=%d", partition, offset, size)
	}
}

func TestMatchEFIFileSystemPartitionRejectsPartialTablesAndWrongSchemes(t *testing.T) {
	table := PartitionTable{
		Scheme:        PartitionSchemeGPT,
		Status:        PartitionTablePartial,
		DiskSizeBytes: 10000 * 512,
		TotalSectors:  10000,
		Partitions: []PartitionTableEntry{{
			Number: 1, UniqueGUID: efiSelectionTestGUID, FirstLBA: 2048, LastLBA: 4095,
		}},
	}
	selection := EFIFileSystemSelection{
		DiskFingerprint:          "sha256:" + strings.Repeat("d", 64),
		PartitionScheme:          PartitionSchemeGPT,
		PartitionNumber:          1,
		PartitionFirstLBA:        2048,
		PartitionLastLBA:         4095,
		PartitionSignatureSHA256: gptUniquePartitionGUIDSHA256(efiSelectionTestGUID),
	}
	if _, _, _, err := matchEFIFileSystemPartition(table, 512, selection); !errors.Is(err, ErrInvalidEFIFileSystemSelection) {
		t.Fatalf("partial table error = %v, want invalid selection evidence", err)
	}
	table.Status = PartitionTableValid
	selection.PartitionScheme = PartitionSchemeMBR
	if _, _, _, err := matchEFIFileSystemPartition(table, 512, selection); !errors.Is(err, ErrEFIFileSystemPartitionMismatch) {
		t.Fatalf("wrong partition scheme error = %v, want mismatch", err)
	}
}

func TestBoundedPartitionReaderAtCannotEscapeSelectedRange(t *testing.T) {
	source := bytes.NewReader([]byte("0123456789"))
	reader := boundedPartitionReaderAt{source: source, start: 2, length: 5}
	buffer := make([]byte, 3)
	n, err := reader.ReadAt(buffer, 1)
	if err != nil || n != 3 || string(buffer) != "345" {
		t.Fatalf("bounded read = %q, n=%d, err=%v", buffer, n, err)
	}
	if _, err := reader.ReadAt(make([]byte, 2), 4); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("partition overrun error = %v, want unexpected EOF", err)
	}
	if _, err := (boundedPartitionReaderAt{source: source, start: ^uint64(0), length: 2}).ReadAt([]byte{1}, 1); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("absolute offset overflow error = %v, want unexpected EOF", err)
	}
}

func TestGPTUniquePartitionGUIDSHA256UsesEFIByteOrder(t *testing.T) {
	got := gptUniquePartitionGUIDSHA256(efiSelectionTestGUID)
	raw, err := hex.DecodeString("0102030405060708090a0b0c0d0e0f10")
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(raw)
	if got != hex.EncodeToString(digest[:]) {
		t.Fatalf("GUID digest = %s, want %x", got, digest)
	}
}

func TestDowngradeEFIInspectionDegradesEvidenceWithoutExceedingContractBounds(t *testing.T) {
	report := EFIFileSystemInspection{
		Status:           EFIInspectionAvailable,
		MutationsApplied: false,
		Findings:         []Finding{},
		FilesystemReport: efifs.Report{
			Status: efifs.StatusAvailable,
			Artifacts: []efifs.Artifact{
				{Path: "\\EFI\\bootx64.efi", Status: efifs.ArtifactPresent},
				{Path: "\\EFI\\missing.efi", Status: efifs.ArtifactNotFound},
				{Path: "\\EFI\\bad.efi", Status: efifs.ArtifactCorrupt},
				{Path: "\\EFI\\ambiguous.efi", Status: efifs.ArtifactAmbiguous},
			},
			Findings: make([]efifs.Finding, 64),
		},
	}
	downgradeEFIInspection(&report, "revalidation_failed", "identity changed")
	downgradeEFIInspection(&report, "revalidation_failed", "identity changed")
	if report.Status != EFIInspectionPartial || report.FilesystemReport.Status != efifs.StatusPartial {
		t.Fatalf("inspection was not downgraded: %+v", report)
	}
	want := []string{
		efifs.ArtifactPresentObservedIncomplete,
		efifs.ArtifactNotFoundIncomplete,
		efifs.ArtifactUnresolvable,
		efifs.ArtifactAmbiguous,
	}
	for index, expected := range want {
		if report.FilesystemReport.Artifacts[index].Status != expected {
			t.Fatalf("artifact %d status = %q, want %q", index, report.FilesystemReport.Artifacts[index].Status, expected)
		}
	}
	if len(report.FilesystemReport.Findings) != 64 {
		t.Fatalf("filesystem findings = %d, want capped at 64", len(report.FilesystemReport.Findings))
	}
	if len(report.Findings) != 1 || report.Findings[0].Code != "revalidation_failed" {
		t.Fatalf("revalidation finding was duplicated: %#v", report.Findings)
	}
	if report.MutationsApplied || report.FilesystemReport.MutationsApplied ||
		report.FilesystemReport.VolumeMounted || report.FilesystemReport.FilesExecuted {
		t.Fatal("downgrade must preserve no-write/no-mount/no-execution assertions")
	}
}

func TestValidateEFIFileSystemInspectionReportEnforcesReadOnlyAndOutputBounds(t *testing.T) {
	valid := newEFIFileSystemInspection(EFIFileSystemSelection{})
	if err := ValidateEFIFileSystemInspectionReport(valid); err != nil {
		t.Fatalf("valid unavailable report rejected: %v", err)
	}

	mounted := valid
	mounted.FilesystemReport.VolumeMounted = true
	if err := ValidateEFIFileSystemInspectionReport(mounted); err != ErrInvalidEFIFileSystemReport {
		t.Fatalf("mounted report error = %v, want invalid report", err)
	}

	exclusive := valid
	exclusive.ExclusiveAccessProven = true
	if err := ValidateEFIFileSystemInspectionReport(exclusive); err != ErrInvalidEFIFileSystemReport {
		t.Fatalf("exclusive access report error = %v, want invalid report", err)
	}

	tooManyFindings := valid
	tooManyFindings.Findings = make([]Finding, 65)
	if err := ValidateEFIFileSystemInspectionReport(tooManyFindings); err != ErrInvalidEFIFileSystemReport {
		t.Fatalf("finding overflow error = %v, want invalid report", err)
	}

	tooManyArtifacts := valid
	tooManyArtifacts.FilesystemReport.Artifacts = make([]efifs.Artifact, 257)
	if err := ValidateEFIFileSystemInspectionReport(tooManyArtifacts); err != ErrInvalidEFIFileSystemReport {
		t.Fatalf("artifact overflow error = %v, want invalid report", err)
	}
}

func TestValidateEFIFileSystemInspectionReportEnforcesBCDReadOnlyContract(t *testing.T) {
	report := newEFIFileSystemInspection(EFIFileSystemSelection{})
	report.BCDStoreReport = &bcdinspection.Report{
		SchemaVersion:      bcdinspection.SchemaVersion,
		Status:             bcdinspection.StatusPartial,
		Path:               bcdinspection.WindowsBCDPath,
		RegistryHiveStatus: "partial",
		Findings:           []bcdinspection.Finding{},
		MutationsApplied:   false,
		DiskWritesEnabled:  false,
		ToolsInvoked:       false,
		ScopeNote:          "Estructura REGF parcial; no se interpreta el contenido BCD.",
	}
	if err := ValidateEFIFileSystemInspectionReport(report); err != nil {
		t.Fatalf("valid partial BCD report rejected: %v", err)
	}
	report.BCDStoreReport.DiskWritesEnabled = true
	if err := ValidateEFIFileSystemInspectionReport(report); err != ErrInvalidEFIFileSystemReport {
		t.Fatalf("BCD write-enabled report error = %v, want invalid report", err)
	}
}


func TestPartitionSignatureSHA256UsesExactGPTAndMBRPartitions(t *testing.T) {
	gptDisk := makeGPTFixture(512, 10000, []partitionFixture{{first: 2048, last: 4095, unique: 0x44, name: "Windows"}})
	gptTable, err := ParsePartitionTable(bytes.NewReader(gptDisk), 512, uint64(len(gptDisk)))
	if err != nil {
		t.Fatalf("ParsePartitionTable(GPT) error: %v", err)
	}
	gptPartition := gptTable.Partitions[0]
	gptSignature, err := PartitionSignatureSHA256(gptTable, gptPartition)
	if err != nil || gptSignature != gptUniquePartitionGUIDSHA256(gptPartition.UniqueGUID) {
		t.Fatalf("GPT partition signature = %q err=%v", gptSignature, err)
	}
	if _, err := PartitionSignatureSHA256(gptTable, PartitionTableEntry{
		Number: gptPartition.Number, FirstLBA: gptPartition.FirstLBA + 1,
		LastLBA: gptPartition.LastLBA, UniqueGUID: gptPartition.UniqueGUID,
	}); err == nil {
		t.Fatal("GPT signature helper accepted a partition range absent from the validated table")
	}

	const diskSize = 100 * 512
	mbrDisk := make([]byte, diskSize)
	copy(mbrDisk[440:444], []byte{0x12, 0x34, 0x56, 0x78})
	entry := mbrDisk[446:462]
	entry[4] = 0x07
	binary.LittleEndian.PutUint32(entry[8:12], 1)
	binary.LittleEndian.PutUint32(entry[12:16], 20)
	mbrDisk[510], mbrDisk[511] = 0x55, 0xAA
	mbrTable, err := ParsePartitionTable(bytes.NewReader(mbrDisk), 512, diskSize)
	if err != nil {
		t.Fatalf("ParsePartitionTable(MBR) error: %v", err)
	}
	mbrPartition := mbrTable.Partitions[0]
	mbrSignature, err := PartitionSignatureSHA256(mbrTable, mbrPartition)
	if err != nil || mbrSignature != mbrTable.MBRDiskSignatureSHA256() {
		t.Fatalf("MBR partition signature = %q err=%v", mbrSignature, err)
	}
}
