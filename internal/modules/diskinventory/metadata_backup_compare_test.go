package diskinventory

import (
	"bytes"
	"testing"
)

func metadataBackupComparisonPair(t *testing.T) (MBRMetadataBackup, GPTMetadataBackup) {
	t.Helper()
	mbrDisk := makeMBRWithEBRBackupFixture()
	mbrInventory := mbrBackupFixtureInventory(mbrDisk)
	mbrBackup, err := BuildMBRMetadataBackup(t.Context(), bytes.NewReader(mbrDisk), mbrInventory)
	if err != nil {
		t.Fatal(err)
	}

	gptDisk := makeGPTFixture(512, 100, []partitionFixture{
		{first: 41, last: 48, unique: 0x71, name: "Datos"},
	})
	gptInventory := gptMetadataBackupFixtureInventory(t, gptDisk, 512)
	gptInventory.Device.StableID = mbrInventory.Device.StableID
	gptBackup, err := BuildGPTMetadataBackup(t.Context(), bytes.NewReader(gptDisk), gptInventory)
	if err != nil {
		t.Fatal(err)
	}
	return mbrBackup, gptBackup
}

func TestComparePartitionMetadataBackupsReportsMatchingAndChangedRanges(t *testing.T) {
	mbrBackup, gptBackup := metadataBackupComparisonPair(t)
	comparison, err := ComparePartitionMetadataBackups(mbrBackup, gptBackup)
	if err != nil {
		t.Fatal(err)
	}
	if comparison.Status != "compared" ||
		comparison.SourceStableID != mbrBackup.Manifest.SourceStableID ||
		comparison.DiskSizeBytes != mbrBackup.Manifest.DiskSizeBytes ||
		comparison.LogicalSectorSizeBytes != mbrBackup.Manifest.LogicalSectorSize ||
		comparison.MBRDataPartitionCount != 3 ||
		comparison.MBRLogicalPartitionCount != 2 ||
		comparison.GPTPartitionCount != 1 ||
		comparison.MatchedRangeCount != 1 ||
		len(comparison.RangeMatches) != 1 ||
		len(comparison.MBROnly) != 2 ||
		len(comparison.GPTOnly) != 0 ||
		comparison.LayoutRangesIdentical ||
		comparison.RestoreEnabled || comparison.DiskWritesEnabled {
		t.Fatalf("unexpected MBR/GPT comparison report: %#v", comparison)
	}
	match := comparison.RangeMatches[0]
	if match.MBR.FirstLBA != 41 || match.MBR.LastLBA != 48 ||
		match.GPT.FirstLBA != 41 || match.GPT.LastLBA != 48 ||
		match.MBR.MBRType == 0 || match.GPT.GPTTypeGUID == "" {
		t.Fatalf("matching extent did not retain both partition type descriptions: %#v", match)
	}
	if comparison.CaptureChronology != "mbr_before_gpt" &&
		comparison.CaptureChronology != "gpt_before_mbr" &&
		comparison.CaptureChronology != "same_timestamp" {
		t.Fatalf("unexpected capture chronology: %q", comparison.CaptureChronology)
	}
}

func TestComparePartitionMetadataBackupsRejectsDifferentPhysicalIdentity(t *testing.T) {
	mbrBackup, gptBackup := metadataBackupComparisonPair(t)
	gptBackup.Manifest.SourceStableID = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	gptBackup.Manifest.ExclusiveAccessProven = false
	gptBackup.Archive = nil
	gptBackup.ArchiveBytes = 0
	gptBackup.ArchiveSHA256 = ""
	comparison, err := ComparePartitionMetadataBackups(mbrBackup, gptBackup)
	if err == nil || comparison.Status != "rejected" || comparison.RestoreEnabled || comparison.DiskWritesEnabled {
		t.Fatalf("different source identities were not rejected: comparison=%#v err=%v", comparison, err)
	}
}

func TestComparePartitionMetadataBackupsRejectsDifferentDiskGeometry(t *testing.T) {
	mbrDisk := makeMBRWithEBRBackupFixture()
	mbrInventory := mbrBackupFixtureInventory(mbrDisk)
	mbrBackup, err := BuildMBRMetadataBackup(t.Context(), bytes.NewReader(mbrDisk), mbrInventory)
	if err != nil {
		t.Fatal(err)
	}
	gptDisk := makeGPTFixture(512, 120, []partitionFixture{
		{first: 41, last: 48, unique: 0x72, name: "Datos"},
	})
	gptInventory := gptMetadataBackupFixtureInventory(t, gptDisk, 512)
	gptInventory.Device.StableID = mbrInventory.Device.StableID
	gptBackup, err := BuildGPTMetadataBackup(t.Context(), bytes.NewReader(gptDisk), gptInventory)
	if err != nil {
		t.Fatal(err)
	}
	comparison, err := ComparePartitionMetadataBackups(mbrBackup, gptBackup)
	if err == nil || comparison.Status != "rejected" {
		t.Fatalf("different disk capacities were not rejected: comparison=%#v err=%v", comparison, err)
	}
}

func TestComparePartitionMetadataBackupsRejectsTamperedArchive(t *testing.T) {
	mbrBackup, gptBackup := metadataBackupComparisonPair(t)
	mbrBackup.Archive = append([]byte(nil), mbrBackup.Archive...)
	mbrBackup.Archive[len(mbrBackup.Archive)-1] ^= 0x01
	comparison, err := ComparePartitionMetadataBackups(mbrBackup, gptBackup)
	if err == nil || comparison.Status != "rejected" {
		t.Fatalf("tampered MBR archive was accepted: comparison=%#v err=%v", comparison, err)
	}
}
