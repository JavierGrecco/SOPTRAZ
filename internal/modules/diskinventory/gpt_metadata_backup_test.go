package diskinventory

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
	"testing"
)

func gptMetadataBackupFixtureInventory(t *testing.T, disk []byte, sector uint32) PhysicalDiskPartitionInventory {
	t.Helper()
	table, err := ParsePartitionTable(bytes.NewReader(disk), sector, uint64(len(disk)))
	if err != nil {
		t.Fatal(err)
	}
	return PhysicalDiskPartitionInventory{
		Device: PhysicalDevice{
			Name:           "PhysicalDriveTest",
			StableID:       "sha256:" + strings.Repeat("a", 64),
			IdentitySource: "serial",
			CapacityBytes:  uint64(len(disk)),
		},
		BusType:                 17,
		LogicalSectorSizeBytes:  sector,
		PhysicalSectorSizeBytes: sector,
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

func TestBuildGPTMetadataBackupCapturesBothCopiesAndVerifiesArchive(t *testing.T) {
	for _, sector := range []uint32{512, 4096} {
		t.Run(strconv.FormatUint(uint64(sector), 10)+"-byte-sectors", func(t *testing.T) {
			disk := makeGPTFixture(sector, 100, []partitionFixture{{first: 34, last: 40, unique: 0x31, name: "Datos"}})
			inventory := gptMetadataBackupFixtureInventory(t, disk, sector)
			backup, err := BuildGPTMetadataBackup(context.Background(), bytes.NewReader(disk), inventory)
			if err != nil {
				t.Fatal(err)
			}
			if backup.ArchiveBytes == 0 || uint64(len(backup.Archive)) != backup.ArchiveBytes ||
				backup.Manifest.SchemaVersion != GPTMetadataBackupSchemaVersion ||
				backup.Manifest.GPTIntegrity != PartitionIntegrityGPTBothCopies ||
				len(backup.Manifest.Regions) != 5 ||
				!backup.Manifest.ReadOnlySource || backup.Manifest.RestoreEnabled ||
				backup.Manifest.DiskWritesEnabled || backup.Manifest.MutationsApplied ||
				backup.Manifest.ExclusiveAccessProven {
				t.Fatalf("unexpected GPT backup report: %#v", backup)
			}
			archiveDigest := sha256.Sum256(backup.Archive)
			if backup.ArchiveSHA256 != hex.EncodeToString(archiveDigest[:]) {
				t.Fatal("archive digest does not match the ZIP bytes")
			}

			reader, err := zip.NewReader(bytes.NewReader(backup.Archive), int64(len(backup.Archive)))
			if err != nil {
				t.Fatal(err)
			}
			files := make(map[string][]byte, len(reader.File))
			for _, file := range reader.File {
				opened, openErr := file.Open()
				if openErr != nil {
					t.Fatal(openErr)
				}
				data, readErr := io.ReadAll(io.LimitReader(opened, GPTMetadataBackupMaxArchiveBytes+1))
				closeErr := opened.Close()
				if readErr != nil || closeErr != nil {
					t.Fatalf("read archive entry %s: read=%v close=%v", file.Name, readErr, closeErr)
				}
				files[file.Name] = data
			}
			var manifest GPTMetadataBackupManifest
			if err := json.Unmarshal(files["manifest.json"], &manifest); err != nil {
				t.Fatalf("decode manifest: %v", err)
			}
			if manifest.SourceStableID != inventory.Device.StableID ||
				manifest.DiskGUID != inventory.PartitionTable.DiskGUID ||
				manifest.DiskSizeBytes != uint64(len(disk)) ||
				manifest.LogicalSectorSize != sector ||
				manifest.RestoreEnabled || manifest.DiskWritesEnabled {
				t.Fatalf("manifest identity or write gates are wrong: %#v", manifest)
			}

			for _, region := range manifest.Regions {
				raw, ok := files[region.ArchivePath]
				if !ok {
					t.Fatalf("archive is missing region %q", region.ArchivePath)
				}
				if uint64(len(raw)) != region.CapturedBytes ||
					region.StartLBA*uint64(sector)+region.CapturedBytes > uint64(len(disk)) {
					t.Fatalf("region %q has invalid bounds or size: %#v", region.Name, region)
				}
				expected := disk[region.StartLBA*uint64(sector) : region.StartLBA*uint64(sector)+region.CapturedBytes]
				if !bytes.Equal(raw, expected) {
					t.Fatalf("region %q does not preserve the original disk bytes", region.Name)
				}
				digest := sha256.Sum256(raw)
				if region.SHA256 != hex.EncodeToString(digest[:]) {
					t.Fatalf("region %q SHA-256 is incorrect", region.Name)
				}
			}
			if len(files) != 6 {
				t.Fatalf("archive contains %d files, want manifest plus 5 metadata regions", len(files))
			}
		})
	}
}

func TestValidateGPTMetadataBackupRejectsTamperedManifestRangesAndRawHeaders(t *testing.T) {
	disk := makeGPTFixture(512, 100, []partitionFixture{{first: 34, last: 40, unique: 0x31}})
	inventory := gptMetadataBackupFixtureInventory(t, disk, 512)
	original, err := BuildGPTMetadataBackup(context.Background(), bytes.NewReader(disk), inventory)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("primary header LBA changed but manifest hashes recomputed", func(t *testing.T) {
		backup := cloneGPTMetadataBackup(original)
		for index := range backup.Manifest.Regions {
			if backup.Manifest.Regions[index].Name == "primary_header" {
				backup.Manifest.Regions[index].StartLBA = 2
			}
		}
		backup = rewriteGPTMetadataBackupArchiveForTest(t, backup)
		if err := ValidateGPTMetadataBackup(backup); !errors.Is(err, ErrGPTMetadataBackupRejected) {
			t.Fatalf("tampered region location error = %v, want rejected", err)
		}
	})

	t.Run("primary header CRC changed and manifest hashes recomputed", func(t *testing.T) {
		backup := cloneGPTMetadataBackup(original)
		backup = mutateGPTMetadataBackupRegionForTest(t, backup, "primary_header", func(raw []byte) {
			raw[16] ^= 0x80
		})
		if err := ValidateGPTMetadataBackup(backup); !errors.Is(err, ErrGPTMetadataBackupRejected) {
			t.Fatalf("tampered header CRC error = %v, want rejected", err)
		}
	})

	t.Run("partition count in manifest disagrees with parsed GPT", func(t *testing.T) {
		backup := cloneGPTMetadataBackup(original)
		backup.Manifest.PartitionCount++
		backup = rewriteGPTMetadataBackupArchiveForTest(t, backup)
		if err := ValidateGPTMetadataBackup(backup); !errors.Is(err, ErrGPTMetadataBackupRejected) {
			t.Fatalf("manifest partition count mismatch error = %v, want rejected", err)
		}
	})

	t.Run("entry array altered and manifest hashes recomputed", func(t *testing.T) {
		backup := cloneGPTMetadataBackup(original)
		backup = mutateGPTMetadataBackupRegionForTest(t, backup, "primary_entries", func(raw []byte) {
			raw[32] ^= 0x01
		})
		if err := ValidateGPTMetadataBackup(backup); !errors.Is(err, ErrGPTMetadataBackupRejected) {
			t.Fatalf("tampered entry array error = %v, want rejected", err)
		}
	})

	t.Run("unsupported GPT revision with hashes recomputed", func(t *testing.T) {
		backup := cloneGPTMetadataBackup(original)
		backup = mutateGPTMetadataBackupRegionForTest(t, backup, "primary_header", func(raw []byte) {
			binary.LittleEndian.PutUint32(raw[8:12], 0x00020000)
		})
		if err := ValidateGPTMetadataBackup(backup); !errors.Is(err, ErrGPTMetadataBackupRejected) {
			t.Fatalf("unsupported GPT revision error = %v, want rejected", err)
		}
	})

	t.Run("hybrid protective MBR with hashes recomputed", func(t *testing.T) {
		backup := cloneGPTMetadataBackup(original)
		backup = mutateGPTMetadataBackupRegionForTest(t, backup, "protective_mbr", func(raw []byte) {
			entry := raw[partitionMBRPartitionOffset+partitionMBRPartitionBytes : partitionMBRPartitionOffset+2*partitionMBRPartitionBytes]
			entry[4] = 0x07
			binary.LittleEndian.PutUint32(entry[8:12], 34)
			binary.LittleEndian.PutUint32(entry[12:16], 10)
		})
		if err := ValidateGPTMetadataBackup(backup); !errors.Is(err, ErrGPTMetadataBackupRejected) {
			t.Fatalf("hybrid protective MBR error = %v, want rejected", err)
		}
	})
}

func cloneGPTMetadataBackup(source GPTMetadataBackup) GPTMetadataBackup {
	clone := source
	clone.Archive = append([]byte(nil), source.Archive...)
	clone.Manifest.Regions = append([]GPTMetadataBackupRegion(nil), source.Manifest.Regions...)
	return clone
}

func mutateGPTMetadataBackupRegionForTest(
	t *testing.T,
	backup GPTMetadataBackup,
	regionName string,
	mutate func([]byte),
) GPTMetadataBackup {
	t.Helper()
	reader, err := zip.NewReader(bytes.NewReader(backup.Archive), int64(len(backup.Archive)))
	if err != nil {
		t.Fatal(err)
	}
	files := make(map[string][]byte, len(reader.File))
	for _, file := range reader.File {
		opened, openErr := file.Open()
		if openErr != nil {
			t.Fatal(openErr)
		}
		data, readErr := io.ReadAll(opened)
		closeErr := opened.Close()
		if readErr != nil || closeErr != nil {
			t.Fatalf("read source archive %q: %v / %v", file.Name, readErr, closeErr)
		}
		files[file.Name] = data
	}
	found := false
	for index := range backup.Manifest.Regions {
		region := &backup.Manifest.Regions[index]
		if region.Name != regionName {
			continue
		}
		data := files[region.ArchivePath]
		mutate(data)
		digest := sha256.Sum256(data)
		region.SHA256 = hex.EncodeToString(digest[:])
		files[region.ArchivePath] = data
		found = true
		break
	}
	if !found {
		t.Fatalf("region %q not found", regionName)
	}
	return rebuildGPTMetadataBackupArchiveForTest(t, backup, files)
}

func rewriteGPTMetadataBackupArchiveForTest(t *testing.T, backup GPTMetadataBackup) GPTMetadataBackup {
	t.Helper()
	reader, err := zip.NewReader(bytes.NewReader(backup.Archive), int64(len(backup.Archive)))
	if err != nil {
		t.Fatal(err)
	}
	files := make(map[string][]byte, len(reader.File))
	for _, file := range reader.File {
		opened, openErr := file.Open()
		if openErr != nil {
			t.Fatal(openErr)
		}
		data, readErr := io.ReadAll(opened)
		closeErr := opened.Close()
		if readErr != nil || closeErr != nil {
			t.Fatalf("read source archive %q: %v / %v", file.Name, readErr, closeErr)
		}
		files[file.Name] = data
	}
	return rebuildGPTMetadataBackupArchiveForTest(t, backup, files)
}

func rebuildGPTMetadataBackupArchiveForTest(
	t *testing.T,
	backup GPTMetadataBackup,
	files map[string][]byte,
) GPTMetadataBackup {
	t.Helper()
	manifestBytes, err := json.MarshalIndent(backup.Manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	files["manifest.json"] = manifestBytes
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for name, data := range files {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	backup.Archive = append([]byte(nil), buffer.Bytes()...)
	backup.ArchiveBytes = uint64(len(backup.Archive))
	digest := sha256.Sum256(backup.Archive)
	backup.ArchiveSHA256 = hex.EncodeToString(digest[:])
	return backup
}

func TestBuildGPTMetadataBackupRejectsUnverifiedInventories(t *testing.T) {
	disk := makeGPTFixture(512, 100, []partitionFixture{{first: 34, last: 40, unique: 0x31}})
	base := gptMetadataBackupFixtureInventory(t, disk, 512)
	cases := []struct {
		name string
		edit func(*PhysicalDiskPartitionInventory)
	}{
		{name: "identity not verified", edit: func(v *PhysicalDiskPartitionInventory) { v.IdentityVerified = false }},
		{name: "bus not supported", edit: func(v *PhysicalDiskPartitionInventory) { v.PhysicalBusSupported = false }},
		{name: "not a read only handle", edit: func(v *PhysicalDiskPartitionInventory) { v.ReadOnlyHandle = false }},
		{name: "mutation reported", edit: func(v *PhysicalDiskPartitionInventory) { v.MutationsApplied = true }},
		{name: "partial inventory", edit: func(v *PhysicalDiskPartitionInventory) { v.CollectionStatus = CollectionPartial }},
		{name: "GPT copies disagree", edit: func(v *PhysicalDiskPartitionInventory) { v.PartitionTable.BackupEntriesMatch = false }},
		{name: "GPT not verified", edit: func(v *PhysicalDiskPartitionInventory) { v.PartitionTable.Integrity = PartitionIntegrityGPTPrimaryOnly }},
		{name: "MBR instead of GPT", edit: func(v *PhysicalDiskPartitionInventory) { v.PartitionTable.Scheme = PartitionSchemeMBR }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			inventory := base
			tc.edit(&inventory)
			if _, err := BuildGPTMetadataBackup(context.Background(), bytes.NewReader(disk), inventory); !errors.Is(err, ErrGPTMetadataBackupRejected) {
				t.Fatalf("backup error = %v, want ErrGPTMetadataBackupRejected", err)
			}
		})
	}
}

func TestBuildGPTMetadataBackupRejectsCorruptAndChangedDiskBytes(t *testing.T) {
	disk := makeGPTFixture(512, 100, []partitionFixture{{first: 34, last: 40, unique: 0x31}})
	inventory := gptMetadataBackupFixtureInventory(t, disk, 512)

	corrupt := append([]byte(nil), disk...)
	corrupt[99*512+20] ^= 0x40
	if _, err := BuildGPTMetadataBackup(context.Background(), bytes.NewReader(corrupt), inventory); !errors.Is(err, ErrGPTMetadataBackupRejected) {
		t.Fatalf("corrupt backup header error = %v, want rejected", err)
	}

	changing := &changingGPTMetadataReader{data: append([]byte(nil), disk...), mutateOnRead: 10}
	if _, err := BuildGPTMetadataBackup(context.Background(), changing, inventory); !errors.Is(err, ErrGPTMetadataBackupRejected) {
		t.Fatalf("changing disk error = %v, want rejected", err)
	}
}

func TestBuildGPTMetadataBackupHonorsCancellation(t *testing.T) {
	disk := makeGPTFixture(512, 100, []partitionFixture{{first: 34, last: 40, unique: 0x31}})
	inventory := gptMetadataBackupFixtureInventory(t, disk, 512)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := BuildGPTMetadataBackup(ctx, bytes.NewReader(disk), inventory); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled backup error = %v", err)
	}
}

type changingGPTMetadataReader struct {
	data         []byte
	reads        int
	mutateOnRead int
}

func (reader *changingGPTMetadataReader) ReadAt(buffer []byte, offset int64) (int, error) {
	reader.reads++
	if offset < 0 || offset >= int64(len(reader.data)) {
		return 0, io.EOF
	}
	n := copy(buffer, reader.data[offset:])
	if reader.reads == reader.mutateOnRead {
		reader.data[99*512+24] ^= 0x01
	}
	if n != len(buffer) {
		return n, io.EOF
	}
	return n, nil
}
