package cli

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"hash/crc32"
	"os"
	"path/filepath"
	"strconv"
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
	var report struct {
		Status                           string                                  `json:"status"`
		Scheme                           string                                  `json:"scheme"`
		Manifest                         diskinventory.MBRMetadataBackupManifest `json:"manifest"`
		ArchiveBytes                     uint64                                  `json:"archive_bytes"`
		ArchiveSHA256                    string                                  `json:"archive_sha256"`
		DestinationPath                  string                                  `json:"destination_path"`
		DestinationVerifiedDifferentDisk bool                                    `json:"destination_verified_different_disk"`
		RestoreEnabled                   bool                                    `json:"restore_enabled"`
		DiskWritesEnabled                bool                                    `json:"disk_writes_enabled"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("decode export report: %v; output=%q", err, stdout.String())
	}
	if report.Status != "completed" || report.Scheme != "mbr" || report.DestinationPath != destination ||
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
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			return cliTestDiskEnumeration(), nil
		},
		func(context.Context, diskinventory.PhysicalDiskCandidate) (diskinventory.MBRMetadataBackup, error) {
			return backup, nil
		},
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
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			return cliTestDiskEnumeration(), nil
		},
		func(context.Context, diskinventory.PhysicalDiskCandidate) (diskinventory.MBRMetadataBackup, error) {
			return backup, nil
		},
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
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			return cliTestDiskEnumeration(), nil
		},
		func(context.Context, diskinventory.PhysicalDiskCandidate) (diskinventory.MBRMetadataBackup, error) {
			return backup, nil
		},
		nil,
		func(context.Context, string, string) error { verifyCalls++; return nil },
	)
	if code != 1 || verifyCalls != 0 || !strings.Contains(stderr.String(), "no pertenece a la identidad seleccionada") {
		t.Fatalf("backup source mismatch was not blocked: code=%d verify=%d stderr=%q", code, verifyCalls, stderr.String())
	}
	if _, err := os.Stat(destination); !os.IsNotExist(err) {
		t.Fatalf("wrong-source backup file should not exist: %v", err)
	}
}

func cliEncodeGPTGUID(t *testing.T, value string) []byte {
	t.Helper()
	parts := strings.Split(value, "-")
	if len(parts) != 5 {
		t.Fatalf("invalid GUID fixture: %q", value)
	}
	first, err := strconv.ParseUint(parts[0], 16, 32)
	if err != nil {
		t.Fatal(err)
	}
	second, err := strconv.ParseUint(parts[1], 16, 16)
	if err != nil {
		t.Fatal(err)
	}
	third, err := strconv.ParseUint(parts[2], 16, 16)
	if err != nil {
		t.Fatal(err)
	}
	tail, err := hex.DecodeString(parts[3] + parts[4])
	if err != nil || len(tail) != 8 {
		t.Fatalf("invalid GUID fixture tail: %q", value)
	}
	encoded := make([]byte, 16)
	binary.LittleEndian.PutUint32(encoded[0:4], uint32(first))
	binary.LittleEndian.PutUint16(encoded[4:6], uint16(second))
	binary.LittleEndian.PutUint16(encoded[6:8], uint16(third))
	copy(encoded[8:16], tail)
	return encoded
}

func cliBuildGPTHeader(t *testing.T, current, backup, entriesLBA uint64, entriesCRC uint32) []byte {
	t.Helper()
	header := make([]byte, 512)
	copy(header[:8], []byte("EFI PART"))
	binary.LittleEndian.PutUint32(header[8:12], 0x00010000)
	binary.LittleEndian.PutUint32(header[12:16], 92)
	binary.LittleEndian.PutUint64(header[24:32], current)
	binary.LittleEndian.PutUint64(header[32:40], backup)
	binary.LittleEndian.PutUint64(header[40:48], 34)
	binary.LittleEndian.PutUint64(header[48:56], 96)
	copy(header[56:72], cliEncodeGPTGUID(t, "11111111-2222-3333-4444-555555555555"))
	binary.LittleEndian.PutUint64(header[72:80], entriesLBA)
	binary.LittleEndian.PutUint32(header[80:84], 8)
	binary.LittleEndian.PutUint32(header[84:88], 128)
	binary.LittleEndian.PutUint32(header[88:92], entriesCRC)
	binary.LittleEndian.PutUint32(header[16:20], crc32.ChecksumIEEE(header[:92]))
	return header
}

func cliGPTBackupFixture(t *testing.T) diskinventory.GPTMetadataBackup {
	t.Helper()
	const sectorSize = 512
	disk := make([]byte, 100*sectorSize)
	mbr := disk[:sectorSize]
	protective := mbr[446:462]
	protective[4] = 0xEE
	binary.LittleEndian.PutUint32(protective[8:12], 1)
	binary.LittleEndian.PutUint32(protective[12:16], 99)
	mbr[510], mbr[511] = 0x55, 0xAA

	entries := make([]byte, 8*128)
	copy(entries[0:16], cliEncodeGPTGUID(t, "ebd0a0a2-b9e5-4433-87c0-68b6b72699c7"))
	copy(entries[16:32], cliEncodeGPTGUID(t, "bbbbbbbb-cccc-dddd-eeee-ffffffffffff"))
	binary.LittleEndian.PutUint64(entries[32:40], 34)
	binary.LittleEndian.PutUint64(entries[40:48], 40)
	entriesCRC := crc32.ChecksumIEEE(entries)
	copy(disk[2*sectorSize:4*sectorSize], entries)
	copy(disk[97*sectorSize:99*sectorSize], entries)
	copy(disk[1*sectorSize:2*sectorSize], cliBuildGPTHeader(t, 1, 99, 2, entriesCRC))
	copy(disk[99*sectorSize:100*sectorSize], cliBuildGPTHeader(t, 99, 1, 97, entriesCRC))

	table, err := diskinventory.ParsePartitionTable(bytes.NewReader(disk), sectorSize, uint64(len(disk)))
	if err != nil || table.Status != diskinventory.PartitionTableValid ||
		table.Integrity != diskinventory.PartitionIntegrityGPTBothCopies {
		t.Fatalf("invalid GPT fixture: table=%#v err=%v", table, err)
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
	backup, err := diskinventory.BuildGPTMetadataBackup(context.Background(), bytes.NewReader(disk), inventory)
	if err != nil {
		t.Fatal(err)
	}
	return backup
}

func TestPartitionBackupCommandExportsVerifiedGPTArchive(t *testing.T) {
	backup := cliGPTBackupFixture(t)
	destination := filepath.Join(t.TempDir(), "SOPTRAZ-GPT.zip")
	verifyCalls, captureCalls := 0, 0
	var stdout, stderr bytes.Buffer
	code := runPartitionBackupWithProviders(
		partitionBackupArgsForScheme(destination, "gpt"), &stdout, &stderr,
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			return cliTestDiskEnumeration(), nil
		},
		nil,
		func(_ context.Context, candidate diskinventory.PhysicalDiskCandidate) (diskinventory.GPTMetadataBackup, error) {
			captureCalls++
			if candidate.Device.StableID != cliMBRBackupStableID || candidate.DiskNumber != 0 {
				t.Fatalf("unexpected GPT source candidate: %#v", candidate)
			}
			return backup, nil
		},
		func(_ context.Context, sourceID, directory string) error {
			verifyCalls++
			if sourceID != cliMBRBackupStableID || directory != filepath.Dir(destination) {
				t.Fatalf("unexpected GPT destination verification: %s %s", sourceID, directory)
			}
			return nil
		},
	)
	if code != 0 {
		t.Fatalf("GPT partition-backup code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	if captureCalls != 1 || verifyCalls != 2 {
		t.Fatalf("unexpected GPT provider calls: capture=%d verify=%d", captureCalls, verifyCalls)
	}
	var report struct {
		Status                           string                                  `json:"status"`
		Scheme                           string                                  `json:"scheme"`
		Manifest                         diskinventory.GPTMetadataBackupManifest `json:"manifest"`
		ArchiveBytes                     uint64                                  `json:"archive_bytes"`
		ArchiveSHA256                    string                                  `json:"archive_sha256"`
		DestinationPath                  string                                  `json:"destination_path"`
		DestinationVerifiedDifferentDisk bool                                    `json:"destination_verified_different_disk"`
		RestoreEnabled                   bool                                    `json:"restore_enabled"`
		DiskWritesEnabled                bool                                    `json:"disk_writes_enabled"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("decode GPT export report: %v; output=%q", err, stdout.String())
	}
	if report.Status != "completed" || report.Scheme != "gpt" ||
		report.Manifest.PartitionCount != 1 || len(report.Manifest.Regions) != 5 ||
		report.ArchiveSHA256 != backup.ArchiveSHA256 || report.ArchiveBytes != backup.ArchiveBytes ||
		!report.DestinationVerifiedDifferentDisk || report.RestoreEnabled || report.DiskWritesEnabled {
		t.Fatalf("unexpected GPT CLI export report: %#v", report)
	}
	readBack, err := os.ReadFile(destination)
	if err != nil || !bytes.Equal(readBack, backup.Archive) {
		t.Fatalf("GPT archive read-back mismatch: err=%v", err)
	}
}
