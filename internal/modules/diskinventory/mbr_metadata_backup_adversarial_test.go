package diskinventory

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"testing"
	"time"
)

type mbrBackupTestArchiveEntry struct {
	name string
	data []byte
}

func readMBRBackupArchiveEntries(t *testing.T, backup MBRMetadataBackup) []mbrBackupTestArchiveEntry {
	t.Helper()
	reader, err := zip.NewReader(bytes.NewReader(backup.Archive), int64(len(backup.Archive)))
	if err != nil {
		t.Fatalf("open source MBR backup ZIP: %v", err)
	}
	entries := make([]mbrBackupTestArchiveEntry, 0, len(reader.File))
	for _, file := range reader.File {
		stream, openErr := file.Open()
		if openErr != nil {
			t.Fatalf("open ZIP entry %q: %v", file.Name, openErr)
		}
		data, readErr := io.ReadAll(stream)
		closeErr := stream.Close()
		if readErr != nil || closeErr != nil {
			t.Fatalf("read ZIP entry %q: read=%v close=%v", file.Name, readErr, closeErr)
		}
		entries = append(entries, mbrBackupTestArchiveEntry{name: file.Name, data: data})
	}
	return entries
}

func rewriteMBRBackupArchive(t *testing.T, backup *MBRMetadataBackup, entries []mbrBackupTestArchiveEntry) {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for _, item := range entries {
		header := &zip.FileHeader{Name: item.name, Method: zip.Store}
		header.SetModTime(zipEpochForTest())
		header.SetMode(0o600)
		stream, err := writer.CreateHeader(header)
		if err != nil {
			t.Fatalf("create ZIP entry %q: %v", item.name, err)
		}
		if _, err := stream.Write(item.data); err != nil {
			t.Fatalf("write ZIP entry %q: %v", item.name, err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close rewritten MBR backup ZIP: %v", err)
	}
	backup.Archive = append([]byte(nil), buffer.Bytes()...)
	backup.ArchiveBytes = uint64(len(backup.Archive))
	digest := sha256.Sum256(backup.Archive)
	backup.ArchiveSHA256 = hex.EncodeToString(digest[:])
}

func zipEpochForTest() time.Time {
	return time.Date(1980, time.January, 1, 0, 0, 0, 0, time.UTC)
}

func TestValidateMBRMetadataBackupRejectsAdversarialZIPEntries(t *testing.T) {
	cases := []struct {
		name   string
		mutate func([]mbrBackupTestArchiveEntry) []mbrBackupTestArchiveEntry
	}{
		{
			name: "duplicate manifest entry",
			mutate: func(entries []mbrBackupTestArchiveEntry) []mbrBackupTestArchiveEntry {
				for _, entry := range entries {
					if entry.name == "manifest.json" {
						return append(entries, mbrBackupTestArchiveEntry{name: entry.name, data: append([]byte(nil), entry.data...)})
					}
				}
				return entries
			},
		},
		{
			name: "path traversal entry",
			mutate: func(entries []mbrBackupTestArchiveEntry) []mbrBackupTestArchiveEntry {
				return append(entries, mbrBackupTestArchiveEntry{name: "../escape.bin", data: []byte("not a disk region")})
			},
		},
		{
			name: "unreferenced entry",
			mutate: func(entries []mbrBackupTestArchiveEntry) []mbrBackupTestArchiveEntry {
				return append(entries, mbrBackupTestArchiveEntry{name: "notes.txt", data: []byte("unreferenced")})
			},
		},
		{
			name: "raw region digest mismatch",
			mutate: func(entries []mbrBackupTestArchiveEntry) []mbrBackupTestArchiveEntry {
				for index := range entries {
					if entries[index].name == "raw/ebr/0001.bin" {
						entries[index].data = append([]byte(nil), entries[index].data...)
						entries[index].data[100] ^= 0x80
						break
					}
				}
				return entries
			},
		},
		{
			name: "embedded manifest differs from caller manifest",
			mutate: func(entries []mbrBackupTestArchiveEntry) []mbrBackupTestArchiveEntry {
				for index := range entries {
					if entries[index].name == "manifest.json" {
						entries[index].data = bytes.Replace(
							entries[index].data,
							[]byte("mbr_ebr_metadata_preservation"),
							[]byte("mbr_ebr_metadata_preservatiox"),
							1,
						)
						break
					}
				}
				return entries
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			disk := makeMBRWithEBRBackupFixture()
			backup, err := BuildMBRMetadataBackup(context.Background(), bytes.NewReader(disk), mbrBackupFixtureInventory(disk))
			if err != nil {
				t.Fatal(err)
			}
			entries := tc.mutate(readMBRBackupArchiveEntries(t, backup))
			rewriteMBRBackupArchive(t, &backup, entries)
			if err := ValidateMBRMetadataBackup(backup); err == nil {
				t.Fatal("adversarial ZIP archive was accepted")
			}
		})
	}
}

type mbrBackupCallbackReaderAt struct {
	data      []byte
	readCalls int
	onRead    func(int)
}

func (reader *mbrBackupCallbackReaderAt) ReadAt(destination []byte, offset int64) (int, error) {
	count, err := bytes.NewReader(reader.data).ReadAt(destination, offset)
	reader.readCalls++
	if reader.onRead != nil {
		reader.onRead(reader.readCalls)
	}
	return count, err
}

func TestBuildMBRMetadataBackupRejectsSectorMutationDuringCapture(t *testing.T) {
	disk := makeMBRWithEBRBackupFixture()
	inventory := mbrBackupFixtureInventory(disk)
	reader := &mbrBackupCallbackReaderAt{
		data: disk,
		onRead: func(readCalls int) {
			// Initial parse consumes three reads; the next three read MBR + both EBRs.
			// Change an uninterpreted byte after the final captured EBR has been copied.
			if readCalls == 6 {
				disk[40*512+100] ^= 0x80
			}
		},
	}
	if _, err := BuildMBRMetadataBackup(context.Background(), reader, inventory); err == nil ||
		!errors.Is(err, ErrMBRMetadataBackupRejected) {
		t.Fatalf("concurrent metadata-sector mutation was not rejected: %v", err)
	}
}

func TestBuildMBRMetadataBackupHonorsCancellationDuringCapture(t *testing.T) {
	disk := makeMBRWithEBRBackupFixture()
	inventory := mbrBackupFixtureInventory(disk)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reader := &mbrBackupCallbackReaderAt{
		data: disk,
		onRead: func(readCalls int) {
			// The initial map parse uses three sector reads. Cancel after the
			// MBR capture read so the first EBR capture must stop before reading.
			if readCalls == 4 {
				cancel()
			}
		},
	}
	if _, err := BuildMBRMetadataBackup(ctx, reader, inventory); !errors.Is(err, context.Canceled) {
		t.Fatalf("capture did not stop on cancellation: %v", err)
	}
	if reader.readCalls != 4 {
		t.Fatalf("capture continued reading after cancellation: read calls=%d", reader.readCalls)
	}
}
