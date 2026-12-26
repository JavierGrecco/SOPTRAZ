package cli

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
)

const cliMBRBackupStableID = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

func cliMBRBackupFixture(t *testing.T) diskinventory.MBRMetadataBackup {
	t.Helper()
	const sectorSize = 512
	disk := make([]byte, 100*sectorSize)
	mbr := disk[:sectorSize]
	extended := mbr[446:462]
	extended[4] = 0x0F
	binary.LittleEndian.PutUint32(extended[8:12], 10)
	binary.LittleEndian.PutUint32(extended[12:16], 80)
	mbr[510], mbr[511] = 0x55, 0xAA
	ebr := disk[10*sectorSize : 11*sectorSize]
	logical := ebr[446:462]
	logical[4] = 0x83
	binary.LittleEndian.PutUint32(logical[8:12], 1)
	binary.LittleEndian.PutUint32(logical[12:16], 20)
	ebr[510], ebr[511] = 0x55, 0xAA
	table, err := diskinventory.ParsePartitionTable(bytes.NewReader(disk), sectorSize, uint64(len(disk)))
	if err != nil || table.Status != diskinventory.PartitionTableValid {
		t.Fatalf("invalid MBR fixture: table=%#v err=%v", table, err)
	}
	inventory := diskinventory.PhysicalDiskPartitionInventory{
		Device: diskinventory.PhysicalDevice{
			Name: "test-source", StableID: cliMBRBackupStableID,
			IdentitySource: "fixture", CapacityBytes: uint64(len(disk)),
		},
		BusType: 17, LogicalSectorSizeBytes: sectorSize,
		PhysicalSectorSizeBytes: sectorSize, DiskSizeBytes: uint64(len(disk)),
		PartitionTable: table, CollectionStatus: diskinventory.CollectionOK,
		IdentityVerified: true, PhysicalBusSupported: true, ReadOnlyHandle: true,
		ExclusiveAccessProven: false, MutationsApplied: false,
		Findings: []diskinventory.Finding{},
	}
	backup, err := diskinventory.BuildMBRMetadataBackup(context.Background(), bytes.NewReader(disk), inventory)
	if err != nil {
		t.Fatal(err)
	}
	return backup
}

func partitionBackupArgs(destination string) []string {
	return partitionBackupArgsForScheme(destination, "mbr")
}

func partitionBackupArgsForScheme(destination, scheme string) []string {
	return []string{
		"partition-backup",
		"--scheme", scheme,
		"--select", cliMBRBackupStableID,
		"--destination", destination,
		"--json",
	}
}

func cliTestDiskEnumeration() diskinventory.PhysicalDiskEnumeration {
	return validDiskEnumeration()
}

func TestPartitionBackupCommandExportsVerifiedMBREBRArchive(t *testing.T) {
	backup := cliMBRBackupFixture(t)
	destination := filepath.Join(t.TempDir(), "SOPTRAZ-MBR-EBR.zip")
	enumerationCalls, captureCalls, verifyCalls := 0, 0, 0
	var stdout, stderr bytes.Buffer
	code := runPartitionBackupWithProviders(
		partitionBackupArgs(destination), &stdout, &stderr,
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			enumerationCalls++
			return cliTestDiskEnumeration(), nil
		},
		func(_ context.Context, candidate diskinventory.PhysicalDiskCandidate) (diskinventory.MBRMetadataBackup, error) {
			captureCalls++
			if candidate.Device.StableID != cliMBRBackupStableID || candidate.DiskNumber != 0 {
				t.Fatalf("unexpected selected candidate: %#v", candidate)
			}
			return backup, nil
		},
		nil,
		func(_ context.Context, sourceID, directory string) error {
			verifyCalls++
			if sourceID != cliMBRBackupStableID || directory != filepath.Dir(destination) {
				t.Fatalf("unexpected destination verification: source=%s directory=%s", sourceID, directory)
			}
			return nil
		},
	)
	if code != 0 {
		t.Fatalf("partition-backup code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	if enumerationCalls != 1 || captureCalls != 1 || verifyCalls != 2 {
		t.Fatalf("unexpected provider calls: enumerate=%d capture=%d verify=%d", enumerationCalls, captureCalls, verifyCalls)
	}
	var report partitionMetadataBackupExportReport
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("decode export report: %v; output=%q", err, stdout.String())
	}
	if report.Status != "completed" || report.DestinationPath != destination ||
		!report.DestinationVerifiedDifferentDisk || report.RestoreEnabled || report.DiskWritesEnabled ||
		report.ArchiveSHA256 != backup.ArchiveSHA256 || report.ArchiveBytes != backup.ArchiveBytes ||
		report.Manifest.EBRCount != 1 || report.Manifest.LogicalPartitionCount != 1 {
		t.Fatalf("unexpected partition backup report: %#v", report)
	}
	readBack, err := os.ReadFile(destination)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(readBack, backup.Archive) {
		t.Fatal("CLI archive differs from the validated MBR/EBR ZIP")
	}
}

func TestPartitionBackupCommandRefusesExistingDestination(t *testing.T) {
	backup := cliMBRBackupFixture(t)
	destination := filepath.Join(t.TempDir(), "existing.zip")
	original := []byte("existing data")
	if err := os.WriteFile(destination, original, 0o600); err != nil {
		t.Fatal(err)
	}
	verifyCalls := 0
	var stdout, stderr bytes.Buffer
	code := runPartitionBackupWithProviders(
		partitionBackupArgs(destination), &stdout, &stderr,
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) { return cliTestDiskEnumeration(), nil },
		func(context.Context, diskinventory.PhysicalDiskCandidate) (diskinventory.MBRMetadataBackup, error) { return backup, nil },
		nil,
		func(context.Context, string, string) error { verifyCalls++; return nil },
	)
	if code != 1 || verifyCalls != 1 {
		t.Fatalf("existing destination should be refused, code=%d verify=%d stderr=%q", code, verifyCalls, stderr.String())
	}
	readBack, err := os.ReadFile(destination)
	if err != nil || !bytes.Equal(readBack, original) {
		t.Fatalf("existing destination was modified: bytes=%q err=%v", readBack, err)
	}
}

func TestPartitionBackupCommandBlocksSamePhysicalDisk(t *testing.T) {
	backup := cliMBRBackupFixture(t)
	destination := filepath.Join(t.TempDir(), "unsafe.zip")
	var stdout, stderr bytes.Buffer
	code := runPartitionBackupWithProviders(
		partitionBackupArgs(destination), &stdout, &stderr,
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) { return cliTestDiskEnumeration(), nil },
		func(context.Context, diskinventory.PhysicalDiskCandidate) (diskinventory.MBRMetadataBackup, error) { return backup, nil },
		nil,
		func(context.Context, string, string) error { return diskinventory.ErrExportDestinationSameDisk },
	)
	if code != 1 || !strings.Contains(stderr.String(), diskinventory.ErrExportDestinationSameDisk.Error()) {
		t.Fatalf("same-disk destination was not blocked: code=%d stderr=%q", code, stderr.String())
	}
	if _, err := os.Stat(destination); !os.IsNotExist(err) {
		t.Fatalf("unsafe destination file should not exist: %v", err)
	}
}

func TestPartitionBackupCommandRejectsInvalidArgumentsBeforeEnumeration(t *testing.T) {
	called := false
	enumerate := func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
		called = true
		return cliTestDiskEnumeration(), nil
	}
	capture := func(context.Context, diskinventory.PhysicalDiskCandidate) (diskinventory.MBRMetadataBackup, error) {
		t.Fatal("invalid args must not capture metadata")
		return diskinventory.MBRMetadataBackup{}, nil
	}
	verify := func(context.Context, string, string) error {
		t.Fatal("invalid args must not verify a destination")
		return nil
	}
	cases := [][]string{
		{"partition-backup"},
		{"partition-backup", "--scheme", "raw", "--select", cliMBRBackupStableID, "--destination", "/tmp/out.zip"},
		{"partition-backup", "--scheme", "mbr", "--select", "PhysicalDrive0", "--destination", "/tmp/out.zip"},
		{"partition-backup", "--scheme", "mbr", "--select", cliMBRBackupStableID, "--destination", "relative.zip"},
		{"partition-backup", "--scheme", "mbr", "--select", cliMBRBackupStableID, "--destination", "/tmp/out.zip", "--force"},
	}
	for _, args := range cases {
		called = false
		var stdout, stderr bytes.Buffer
		if code := runPartitionBackupWithProviders(args, &stdout, &stderr, enumerate, capture, nil, verify); code != 2 {
			t.Errorf("args=%v code=%d, want 2; stderr=%q", args, code, stderr.String())
		}
		if called {
			t.Errorf("invalid args triggered physical enumeration: %v", args)
		}
	}
}

func TestPartitionBackupCommandRejectsCapturedArchiveForDifferentSource(t *testing.T) {
	backup := cliMBRBackupFixture(t)
	backup.Manifest.SourceStableID = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	destination := filepath.Join(t.TempDir(), "wrong-source.zip")
	var stdout, stderr bytes.Buffer
	verifyCalls := 0
	code := runPartitionBackupWithProviders(
		partitionBackupArgs(destination), &stdout, &stderr,
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) { return cliTestDiskEnumeration(), nil },
		func(context.Context, diskinventory.PhysicalDiskCandidate) (diskinventory.MBRMetadataBackup, error) { return backup, nil },
		func(context.Context, string, string) error { verifyCalls++; return nil },
	)
	if code != 1 || verifyCalls != 0 || !strings.Contains(stderr.String(), "no pertenece a la identidad seleccionada") {
		t.Fatalf("backup source mismatch was not blocked: code=%d verify=%d stderr=%q", code, verifyCalls, stderr.String())
	}
	if _, err := os.Stat(destination); !os.IsNotExist(err) {
		t.Fatalf("wrong-source backup file should not exist: %v", err)
	}
}
