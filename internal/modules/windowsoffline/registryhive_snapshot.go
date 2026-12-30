package windowsoffline

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
)

// RegistryHiveSnapshot owns a bounded immutable copy of one hive file.
// Its underlying byte slice is intentionally not exposed to callers. Call
// Close after parsing to wipe the owned bytes and digest from this object.
type RegistryHiveSnapshot struct {
	data   []byte
	digest [32]byte
}

// CaptureRegistryHiveSnapshot copies exactly size bytes from a random-access
// source. The caller must ensure the source remains stable during this copy;
// the returned snapshot is independent of the source afterwards.
func CaptureRegistryHiveSnapshot(reader io.ReaderAt, size int64) (*RegistryHiveSnapshot, error) {
	return captureRegistryHiveSnapshotContext(context.Background(), reader, size)
}

// captureRegistryHiveSnapshotContext reads in bounded chunks so cancellation is
// observed between reads. The caller remains responsible for source stability.
func captureRegistryHiveSnapshotContext(ctx context.Context, reader io.ReaderAt, size int64) (*RegistryHiveSnapshot, error) {
	if reader == nil {
		return nil, fmt.Errorf("registry hive snapshot: source is unavailable")
	}
	if !registryHiveSnapshotSizeAllowed(size) {
		return nil, fmt.Errorf("registry hive snapshot: size %d is outside the supported range", size)
	}
	if ctx == nil {
		ctx = context.Background()
	}

	data := make([]byte, int(size))
	digest := sha256.New()
	const chunkSize = 1 << 20
	for offset := int64(0); offset < size; {
		if err := ctx.Err(); err != nil {
			clear(data)
			return nil, fmt.Errorf("registry hive snapshot: capture interrupted: %w", err)
		}
		length := int64(chunkSize)
		if remaining := size - offset; remaining < length {
			length = remaining
		}
		chunk := data[int(offset):int(offset+length)]
		n, err := io.ReadFull(io.NewSectionReader(reader, offset, length), chunk)
		if err != nil {
			clear(data)
			return nil, fmt.Errorf("registry hive snapshot: read %d of %d bytes: %w", offset+int64(n), size, err)
		}
		if _, err := digest.Write(chunk); err != nil {
			clear(data)
			return nil, fmt.Errorf("registry hive snapshot: digest update failed: %w", err)
		}
		offset += length
	}
	if err := ctx.Err(); err != nil {
		clear(data)
		return nil, fmt.Errorf("registry hive snapshot: capture interrupted: %w", err)
	}
	var sum [32]byte
	copy(sum[:], digest.Sum(nil))
	return &RegistryHiveSnapshot{data: data, digest: sum}, nil
}

// Inspect returns a structural report without exposing or mutating snapshot bytes.
func (snapshot *RegistryHiveSnapshot) Inspect() RegistryHiveInspection {
	if snapshot == nil || len(snapshot.data) == 0 {
		return RegistryHiveInspection{
			SchemaVersion: RegistryHiveSchemaVersion,
			Status:        RegistryHiveUnavailable,
			Warnings:      []Warning{{Code: "registry_hive_snapshot_unavailable", Message: "No hay una captura inmutable disponible para inspeccionar."}},
		}
	}
	return InspectRegistryHiveSnapshot(snapshot.data)
}

// Close wipes the snapshot's owned bytes and digest. It is idempotent. This
// clears this buffer only; it is not a process-wide or forensic memory erase.
func (snapshot *RegistryHiveSnapshot) Close() {
	if snapshot == nil {
		return
	}
	clear(snapshot.data)
	snapshot.data = nil
	clear(snapshot.digest[:])
}

// Size returns the exact number of bytes captured. A closed snapshot has size 0.
func (snapshot *RegistryHiveSnapshot) Size() int64 {
	if snapshot == nil {
		return 0
	}
	return int64(len(snapshot.data))
}

// VerifiedSHA256 returns the digest of the owned snapshot. The boolean is false
// for a nil snapshot; the digest does not imply the source was stable during capture.
func (snapshot *RegistryHiveSnapshot) VerifiedSHA256() ([32]byte, bool) {
	if snapshot == nil || len(snapshot.data) == 0 {
		return [32]byte{}, false
	}
	return snapshot.digest, true
}
