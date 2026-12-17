package windowsoffline

import (
	"crypto/sha256"
	"fmt"
	"io"
)

// RegistryHiveSnapshot owns a bounded immutable copy of one hive file.
// Its underlying byte slice is intentionally not exposed to callers.
type RegistryHiveSnapshot struct {
	data   []byte
	digest [32]byte
}

// CaptureRegistryHiveSnapshot copies exactly size bytes from a random-access
// source. The caller must ensure the source remains stable during this copy;
// the returned snapshot is independent of the source afterwards.
func CaptureRegistryHiveSnapshot(reader io.ReaderAt, size int64) (*RegistryHiveSnapshot, error) {
	if reader == nil {
		return nil, fmt.Errorf("registry hive snapshot: source is unavailable")
	}
	if !registryHiveSnapshotSizeAllowed(size) {
		return nil, fmt.Errorf("registry hive snapshot: size %d is outside the supported range", size)
	}
	data := make([]byte, int(size))
	n, err := io.ReadFull(io.NewSectionReader(reader, 0, size), data)
	if err != nil {
		return nil, fmt.Errorf("registry hive snapshot: read %d of %d bytes: %w", n, size, err)
	}
	return &RegistryHiveSnapshot{
		data:   data,
		digest: sha256.Sum256(data),
	}, nil
}

// Inspect returns a structural report without exposing or mutating snapshot bytes.
func (snapshot *RegistryHiveSnapshot) Inspect() RegistryHiveInspection {
	if snapshot == nil {
		return RegistryHiveInspection{
			SchemaVersion: RegistryHiveSchemaVersion,
			Status:        RegistryHiveUnavailable,
			Warnings:      []Warning{{Code: "registry_hive_snapshot_unavailable", Message: "No hay una captura inmutable disponible para inspeccionar."}},
		}
	}
	return InspectRegistryHiveSnapshot(snapshot.data)
}

// Size returns the exact number of bytes captured.
func (snapshot *RegistryHiveSnapshot) Size() int64 {
	if snapshot == nil {
		return 0
	}
	return int64(len(snapshot.data))
}

// VerifiedSHA256 returns the digest of the owned snapshot. The boolean is false
// for a nil snapshot; the digest does not imply the source was stable during capture.
func (snapshot *RegistryHiveSnapshot) VerifiedSHA256() ([32]byte, bool) {
	if snapshot == nil {
		return [32]byte{}, false
	}
	return snapshot.digest, true
}
