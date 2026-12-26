package diskinventory

import (
	"bytes"
	"context"
	"encoding/binary"
	"strings"
	"testing"
)

func makeMBRWithEBRBackupFixture() []byte {
	return makeMBRWithEBRBackupFixtureSector(512)
}

func makeMBRWithEBRBackupFixtureSector(sectorSize int) []byte {
	disk := make([]byte, 100*sectorSize)
	mbr := disk[:sectorSize]
	copy(mbr[440:444], []byte{0x12, 0x34, 0x56, 0x78})
	primary := mbr[446:462]
	primary[4] = 0x07
	putMBRFixtureRange(primary, 1, 10)
	extended := mbr[462:478]
	extended[4] = 0x0F
	putMBRFixtureRange(extended, 20, 61)
	mbr[510], mbr[511] = 0x55, 0xAA

	firstEBR := disk[20*sectorSize : 21*sectorSize]
	firstData := firstEBR[446:462]
	firstData[4] = 0x07
	putMBRFixtureRange(firstData, 1, 8)
	firstLink := firstEBR[462:478]
	firstLink[4] = 0x0F
	putMBRFixtureRange(firstLink, 20, 41)
	firstEBR[510], firstEBR[511] = 0x55, 0xAA

	secondEBR := disk[40*sectorSize : 41*sectorSize]
	secondData := secondEBR[446:462]
	secondData[4] = 0x83
	putMBRFixtureRange(secondData, 1, 8)
	secondEBR[510], secondEBR[511] = 0x55, 0xAA
	return disk
}

func putMBRFixtureRange(entry []byte, start, size uint32) {
	binary.LittleEndian.PutUint32(entry[8:12], start)
	binary.LittleEndian.PutUint32(entry[12:16], size)
}

func mbrBackupFixtureInventory(disk []byte) PhysicalDiskPartitionInventory {
	return mbrBackupFixtureInventorySector(disk, 512)
}

func mbrBackupFixtureInventorySector(disk []byte, sectorSize uint32) PhysicalDiskPartitionInventory {
	table, err := ParsePartitionTable(bytes.NewReader(disk), sectorSize, uint64(len(disk)))
	if err != nil {
		panic(err)
	}
	return PhysicalDiskPartitionInventory{
		Device: PhysicalDevice{
			Name:           "test-virtual-source",
			StableID:       "sha256:" + strings.Repeat("c", 64),
			IdentitySource: "test-fixture",
			CapacityBytes:  uint64(len(disk)),
		},
		BusType:                 17,
		LogicalSectorSizeBytes:  sectorSize,
		PhysicalSectorSizeBytes: sectorSize,
		DiskSizeBytes:           uint64(len(disk)),
		PartitionTable:          table,
		CollectionStatus:        CollectionOK,
		IdentityVerified:        true,
		PhysicalBusSupported:    true,
		ReadOnlyHandle:          true,
		ExclusiveAccessProven:   false,
		MutationsApplied:        false,
		Findings:                []Finding{},
	}
}

func TestBuildAndValidateMBRMetadataBackupPreservesReachableEBRs(t *testing.T) {
	disk := makeMBRWithEBRBackupFixture()
	inventory := mbrBackupFixtureInventory(disk)
	backup, err := BuildMBRMetadataBackup(context.Background(), bytes.NewReader(disk), inventory)
	if err != nil {
		t.Fatal(err)
	}
	if backup.Manifest.PartitionCount != 4 ||
		backup.Manifest.LogicalPartitionCount != 2 ||
		backup.Manifest.EBRCount != 2 ||
		len(backup.Manifest.Regions) != 3 ||
		backup.Manifest.RestoreEnabled || backup.Manifest.DiskWritesEnabled ||
		backup.Manifest.MutationsApplied || backup.Manifest.ExclusiveAccessProven {
		t.Fatalf("unexpected MBR metadata backup manifest: %#v", backup.Manifest)
	}
	if err := ValidateMBRMetadataBackup(backup); err != nil {
		t.Fatalf("valid MBR/EBR archive was rejected: %v", err)
	}
}

func TestBuildMBRMetadataBackupRejectsPartialEBRChain(t *testing.T) {
	disk := makeMBRWithEBRBackupFixture()
	disk[40*512+510] = 0
	disk[40*512+511] = 0
	inventory := mbrBackupFixtureInventory(disk)
	if inventory.PartitionTable.Status != PartitionTablePartial {
		t.Fatalf("fixture should have partial EBR chain: %#v", inventory.PartitionTable)
	}
	inventory.CollectionStatus = CollectionPartial
	if _, err := BuildMBRMetadataBackup(context.Background(), bytes.NewReader(disk), inventory); err == nil {
		t.Fatal("partial EBR chain was accepted for preservation")
	}
}

func TestValidateMBRMetadataBackupRejectsArchiveTampering(t *testing.T) {
	disk := makeMBRWithEBRBackupFixture()
	backup, err := BuildMBRMetadataBackup(context.Background(), bytes.NewReader(disk), mbrBackupFixtureInventory(disk))
	if err != nil {
		t.Fatal(err)
	}
	backup.Archive[len(backup.Archive)-1] ^= 0x40
	if err := ValidateMBRMetadataBackup(backup); err == nil {
		t.Fatal("archive tampering was accepted")
	}
}

func TestVerifyMBRMetadataRestoreOnDisposableVirtualDisk(t *testing.T) {
	source := makeMBRWithEBRBackupFixture()
	backup, err := BuildMBRMetadataBackup(context.Background(), bytes.NewReader(source), mbrBackupFixtureInventory(source))
	if err != nil {
		t.Fatal(err)
	}
	target, err := NewDisposableVirtualDiskImage(make([]byte, len(source)), 512)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := target.Close(); err != nil {
			t.Errorf("close disposable image: %v", err)
		}
	}()
	result, err := VerifyMBRMetadataBackupRestoreOnVirtualDisk(backup, target)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "verified" || !result.DisposableRawImageFile ||
		!result.BackupValidated || !result.RestoreAttempted ||
		result.RestoredRegionCount != 3 || result.RestoredPartitionCount != 4 ||
		!result.RestoredPartitionTableValid || !result.RestoreVerified ||
		result.PhysicalDiskWritesEnabled {
		t.Fatalf("unexpected disposable restore verification: %#v", result)
	}
	restored, err := ParsePartitionTable(bytes.NewReader(target.Snapshot()), 512, uint64(len(source)))
	if err != nil || restored.Status != PartitionTableValid || len(restored.MBRLogicalSectorLBAs()) != 2 {
		t.Fatalf("restored virtual table is invalid: table=%#v error=%v", restored, err)
	}
}

func TestVerifyMBRMetadataRestoreRollsBackPartialVirtualWrite(t *testing.T) {
	source := makeMBRWithEBRBackupFixture()
	backup, err := BuildMBRMetadataBackup(context.Background(), bytes.NewReader(source), mbrBackupFixtureInventory(source))
	if err != nil {
		t.Fatal(err)
	}
	targetBytes := bytes.Repeat([]byte{0xA5}, len(source))
	target, err := NewDisposableVirtualDiskImage(targetBytes, 512)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := target.Close(); err != nil {
			t.Errorf("close disposable image: %v", err)
		}
	}()
	before := target.Snapshot()
	target.failWriteNumber = 2 // MBR sector succeeds; first EBR write fails halfway.
	result, err := VerifyMBRMetadataBackupRestoreOnVirtualDisk(backup, target)
	if err == nil {
		t.Fatal("injected virtual write failure was accepted")
	}
	if result.Status != "rolled_back" || !result.RollbackAttempted ||
		!result.RollbackVerified || result.RestoreVerified ||
		result.PhysicalDiskWritesEnabled {
		t.Fatalf("rollback result is not verified: %#v error=%v", result, err)
	}
	if !bytes.Equal(target.Snapshot(), before) {
		t.Fatal("rollback did not restore the original disposable image bytes")
	}
}

func TestVerifyMBRMetadataRestoreReportsUnverifiedRollbackFailure(t *testing.T) {
	source := makeMBRWithEBRBackupFixture()
	backup, err := BuildMBRMetadataBackup(context.Background(), bytes.NewReader(source), mbrBackupFixtureInventory(source))
	if err != nil {
		t.Fatal(err)
	}
	targetBytes := bytes.Repeat([]byte{0x5A}, len(source))
	target, err := NewDisposableVirtualDiskImage(targetBytes, 512)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := target.Close(); err != nil {
			t.Errorf("close disposable image: %v", err)
		}
	}()
	target.failWriteNumber = 2
	target.failRollback = true
	result, err := VerifyMBRMetadataBackupRestoreOnVirtualDisk(backup, target)
	if err == nil {
		t.Fatal("injected restore and rollback failures were accepted")
	}
	if result.Status != "rollback_unverified" || !result.RollbackAttempted ||
		result.RollbackVerified || result.RestoreVerified ||
		result.PhysicalDiskWritesEnabled {
		t.Fatalf("rollback failure was not reported fail-closed: %#v error=%v", result, err)
	}
}
 
func TestBuildAndValidateMBRMetadataBackupOn4KnDisk(t *testing.T) {
	const sectorSize = uint32(4096)
	disk := makeMBRWithEBRBackupFixtureSector(int(sectorSize))
	inventory := mbrBackupFixtureInventorySector(disk, sectorSize)
	backup, err := BuildMBRMetadataBackup(context.Background(), bytes.NewReader(disk), inventory)
	if err != nil {
		t.Fatal(err)
	}
	if backup.Manifest.LogicalSectorSize != sectorSize ||
		backup.Manifest.EBRCount != 2 ||
		backup.Manifest.Regions[0].CapturedBytes != uint64(sectorSize) {
		t.Fatalf("4Kn geometry or EBR metadata was not preserved: %#v", backup.Manifest)
	}
	if err := ValidateMBRMetadataBackup(backup); err != nil {
		t.Fatalf("4Kn MBR/EBR backup did not validate: %v", err)
	}
}

func TestBuildAndValidateMBRMetadataBackupAllowsEmptyExtendedPartition(t *testing.T) {
	disk := make([]byte, 100*512)
	mbr := disk[:512]
	extended := mbr[446:462]
	extended[4] = 0x0F
	putMBRFixtureRange(extended, 20, 80)
	mbr[510], mbr[511] = 0x55, 0xAA
	inventory := mbrBackupFixtureInventory(disk)
	if inventory.PartitionTable.Status != PartitionTableValid ||
		len(inventory.PartitionTable.MBRLogicalSectorLBAs()) != 0 {
		t.Fatalf("empty extended partition should form a valid empty EBR chain: %#v", inventory.PartitionTable)
	}
	backup, err := BuildMBRMetadataBackup(context.Background(), bytes.NewReader(disk), inventory)
	if err != nil {
		t.Fatal(err)
	}
	if backup.Manifest.EBRCount != 0 || backup.Manifest.LogicalPartitionCount != 0 ||
		len(backup.Manifest.Regions) != 1 {
		t.Fatalf("empty EBR chain should preserve only the MBR sector: %#v", backup.Manifest)
	}
	if err := ValidateMBRMetadataBackup(backup); err != nil {
		t.Fatalf("empty extended partition backup did not validate: %v", err)
	}
}

func TestValidateMBRMetadataBackupRejectsManifestRangeTampering(t *testing.T) {
	disk := makeMBRWithEBRBackupFixture()
	backup, err := BuildMBRMetadataBackup(context.Background(), bytes.NewReader(disk), mbrBackupFixtureInventory(disk))
	if err != nil {
		t.Fatal(err)
	}
	backup.Manifest.Regions[1].StartLBA++
	if err := ValidateMBRMetadataBackup(backup); err == nil {
		t.Fatal("manifest range tampering was accepted")
	}
}

func TestBuildMBRMetadataBackupHonorsCancellationBeforeCapture(t *testing.T) {
	disk := makeMBRWithEBRBackupFixture()
	inventory := mbrBackupFixtureInventory(disk)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := BuildMBRMetadataBackup(ctx, bytes.NewReader(disk), inventory); err == nil {
		t.Fatal("cancelled metadata capture was accepted")
	}
}

