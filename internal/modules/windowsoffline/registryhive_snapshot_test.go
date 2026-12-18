package windowsoffline

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"io"
	"testing"
)

type registryHiveFailIfRead struct{}

func (registryHiveFailIfRead) ReadAt([]byte, int64) (int, error) {
	panic("reader must not be accessed when size is rejected")
}

type registryHiveShortSnapshotReader struct {
	data []byte
}

func (reader registryHiveShortSnapshotReader) ReadAt(buffer []byte, offset int64) (int, error) {
	if offset < 0 || offset >= int64(len(reader.data)) {
		return 0, io.EOF
	}
	n := copy(buffer, reader.data[offset:])
	if n < len(buffer) {
		return n, io.EOF
	}
	return n, nil
}

func TestCaptureRegistryHiveSnapshotOwnsImmutableCopyAndDigest(t *testing.T) {
	data := registryHiveFixture()
	originalDigest := sha256.Sum256(data)
	snapshot, err := CaptureRegistryHiveSnapshot(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Size() != int64(len(data)) {
		t.Fatalf("snapshot size = %d, want %d", snapshot.Size(), len(data))
	}
	digest, verified := snapshot.VerifiedSHA256()
	if !verified || digest != originalDigest {
		t.Fatalf("verified digest = %x/%t, want %x/true", digest, verified, originalDigest)
	}

	data[0] = 'x'
	if report := snapshot.Inspect(); report.Status != RegistryHiveClean {
		t.Fatalf("mutating the source changed the owned snapshot: %+v", report)
	}
	if digestAfter, ok := snapshot.VerifiedSHA256(); !ok || digestAfter != originalDigest {
		t.Fatal("snapshot digest changed after its source buffer was mutated")
	}
}

func TestCaptureRegistryHiveSnapshotRejectsUnavailableAndOutOfRangeSources(t *testing.T) {
	if _, err := CaptureRegistryHiveSnapshot(nil, registryHiveBaseBlockSize); err == nil {
		t.Fatal("nil source accepted")
	}
	for _, size := range []int64{0, registryHiveBaseBlockSize - 1, registryHiveMaxBytes + 1} {
		if _, err := CaptureRegistryHiveSnapshot(registryHiveFailIfRead{}, size); err == nil {
			t.Errorf("invalid source size %d accepted", size)
		}
	}
}

func TestCaptureRegistryHiveSnapshotRejectsShortReads(t *testing.T) {
	data := registryHiveFixture()
	reader := registryHiveShortSnapshotReader{data: data[:len(data)-1]}
	if _, err := CaptureRegistryHiveSnapshot(reader, int64(len(data))); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("short source error = %v, want unexpected EOF", err)
	}
}

func TestNilRegistryHiveSnapshotFailsClosed(t *testing.T) {
	var snapshot *RegistryHiveSnapshot
	if report := snapshot.Inspect(); report.Status != RegistryHiveUnavailable || len(report.Warnings) == 0 {
		t.Fatalf("nil snapshot did not fail closed: %+v", report)
	}
	if _, ok := snapshot.VerifiedSHA256(); ok {
		t.Fatal("nil snapshot advertised a verified digest")
	}
}

func TestRegistryHiveSnapshotCloseWipesOwnedBytesAndDigest(t *testing.T) {
	data := registryHiveFixture()
	snapshot, err := CaptureRegistryHiveSnapshot(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	ownedBytes := snapshot.data
	if len(ownedBytes) == 0 {
		t.Fatal("fixture snapshot unexpectedly empty")
	}
	if _, ok := snapshot.VerifiedSHA256(); !ok {
		t.Fatal("digest unavailable before Close")
	}
	snapshot.Close()
	if snapshot.Size() != 0 || snapshot.data != nil {
		t.Fatalf("snapshot retained data: size=%d", snapshot.Size())
	}
	for i, value := range ownedBytes {
		if value != 0 {
			t.Fatalf("owned byte %d not cleared", i)
		}
	}
	if snapshot.digest != ([32]byte{}) {
		t.Fatal("digest not cleared")
	}
	if _, ok := snapshot.VerifiedSHA256(); ok {
		t.Fatal("closed snapshot still advertises digest")
	}
	if report := snapshot.Inspect(); report.Status != RegistryHiveUnavailable {
		t.Fatalf("closed snapshot did not fail closed: %+v", report)
	}
	snapshot.Close()
}
