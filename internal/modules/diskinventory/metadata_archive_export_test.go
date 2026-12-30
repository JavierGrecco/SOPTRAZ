package diskinventory

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func metadataExportFixture(t *testing.T) (string, []byte, uint64, string) {
	t.Helper()
	stableID := "sha256:" + strings.Repeat("a", 64)
	archive := []byte("SOPTRAZ metadata archive fixture")
	digest := sha256.Sum256(archive)
	return stableID, archive, uint64(len(archive)), hex.EncodeToString(digest[:])
}

func TestExportVerifiedMetadataArchiveToDifferentDiskVerifiesAndReadsBack(t *testing.T) {
	stableID, archive, archiveBytes, digest := metadataExportFixture(t)
	destination := filepath.Join(t.TempDir(), "metadata.zip")
	verifyCalls := 0
	path, err := ExportVerifiedMetadataArchiveToDifferentDisk(
		context.Background(), stableID, archive, archiveBytes, digest,
		destination,
		func(_ context.Context, suppliedStableID, directory string) error {
			verifyCalls++
			if suppliedStableID != stableID || directory != filepath.Dir(destination) {
				t.Fatalf("unexpected verifier args: stableID=%q directory=%q", suppliedStableID, directory)
			}
			return nil
		},
		"test metadata",
	)
	if err != nil {
		t.Fatal(err)
	}
	if path != destination || verifyCalls != 2 {
		t.Fatalf("unexpected export result: path=%q verifyCalls=%d", path, verifyCalls)
	}
	readBack, err := os.ReadFile(destination)
	if err != nil || !bytes.Equal(readBack, archive) {
		t.Fatalf("read-back mismatch: bytes=%q err=%v", readBack, err)
	}
	info, err := os.Stat(destination)
	if err != nil {
		t.Fatal(err)
	}
	if !info.Mode().IsRegular() {
		t.Fatalf("export target is not a regular file: %v", info.Mode())
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("Unix export permissions = %v, want 0600", info.Mode().Perm())
	}
}

func TestExportVerifiedMetadataArchiveToDifferentDiskNeverOverwrites(t *testing.T) {
	stableID, archive, archiveBytes, digest := metadataExportFixture(t)
	destination := filepath.Join(t.TempDir(), "existing.zip")
	original := []byte("keep existing technician file")
	if err := os.WriteFile(destination, original, 0o600); err != nil {
		t.Fatal(err)
	}
	verifyCalls := 0
	if _, err := ExportVerifiedMetadataArchiveToDifferentDisk(
		context.Background(), stableID, archive, archiveBytes, digest,
		destination,
		func(context.Context, string, string) error {
			verifyCalls++
			return nil
		},
		"test metadata",
	); err == nil {
		t.Fatal("existing destination was overwritten")
	}
	readBack, err := os.ReadFile(destination)
	if err != nil || !bytes.Equal(readBack, original) {
		t.Fatalf("existing file was modified: bytes=%q err=%v", readBack, err)
	}
	if verifyCalls != 1 {
		t.Fatalf("pre-write destination check count = %d, want 1", verifyCalls)
	}
}

func TestExportVerifiedMetadataArchiveToDifferentDiskRemovesPartialAfterPostCheckFailure(t *testing.T) {
	stableID, archive, archiveBytes, digest := metadataExportFixture(t)
	destination := filepath.Join(t.TempDir(), "partial.zip")
	verifyCalls := 0
	if _, err := ExportVerifiedMetadataArchiveToDifferentDisk(
		context.Background(), stableID, archive, archiveBytes, digest,
		destination,
		func(context.Context, string, string) error {
			verifyCalls++
			if verifyCalls == 2 {
				return ErrExportDestinationUnverified
			}
			return nil
		},
		"test metadata",
	); !errors.Is(err, ErrExportDestinationUnverified) {
		t.Fatalf("post-write destination error = %v, want ErrExportDestinationUnverified", err)
	}
	if _, err := os.Stat(destination); !os.IsNotExist(err) {
		t.Fatalf("partial archive was not removed: %v", err)
	}
	if verifyCalls != 2 {
		t.Fatalf("destination verification count = %d, want 2", verifyCalls)
	}
}

func TestExportVerifiedMetadataArchiveToDifferentDiskRejectsInvalidInputsBeforeVerification(t *testing.T) {
	stableID, archive, archiveBytes, digest := metadataExportFixture(t)
	verifyCalls := 0
	verify := func(context.Context, string, string) error {
		verifyCalls++
		return nil
	}
	cases := []struct {
		name         string
		stableID     string
		archive      []byte
		archiveBytes uint64
		digest       string
		destination  string
	}{
		{name: "invalid fingerprint", stableID: "sha256:bad", archive: archive, archiveBytes: archiveBytes, digest: digest, destination: filepath.Join(t.TempDir(), "a.zip")},
		{name: "size mismatch", stableID: stableID, archive: archive, archiveBytes: archiveBytes + 1, digest: digest, destination: filepath.Join(t.TempDir(), "b.zip")},
		{name: "digest mismatch", stableID: stableID, archive: archive, archiveBytes: archiveBytes, digest: strings.Repeat("0", 64), destination: filepath.Join(t.TempDir(), "c.zip")},
		{name: "empty destination", stableID: stableID, archive: archive, archiveBytes: archiveBytes, digest: digest, destination: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ExportVerifiedMetadataArchiveToDifferentDisk(
				context.Background(), tc.stableID, tc.archive, tc.archiveBytes,
				tc.digest, tc.destination, verify, "test metadata",
			); err == nil {
				t.Fatal("invalid export input was accepted")
			}
		})
	}
	if verifyCalls != 0 {
		t.Fatalf("invalid inputs triggered destination verification %d times", verifyCalls)
	}
}
