package diskinventory

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strings"

	"github.com/JavierGrecco/SOPTRAZ/internal/strictjson"
)

const metadataBackupManifestMaxBytes = 64 << 10
const metadataBackupMaxZIPEntries = MBRMetadataBackupMaxEBRs + 2

// LoadMBRMetadataBackupArchive reads and fully validates an exported MBR/EBR
// ZIP. It never extracts archive entries or accesses a disk device.
func LoadMBRMetadataBackupArchive(path string) (MBRMetadataBackup, error) {
	var empty MBRMetadataBackup
	archive, manifestBytes, err := readPartitionMetadataBackupArchive(path, MBRMetadataBackupMaxArchiveBytes)
	if err != nil {
		return empty, fmt.Errorf("%w: %v", ErrMBRMetadataBackupRejected, err)
	}
	var manifest MBRMetadataBackupManifest
	if err := decodeMetadataBackupManifest(manifestBytes, &manifest); err != nil {
		return empty, fmt.Errorf("%w: embedded manifest is invalid: %v", ErrMBRMetadataBackupRejected, err)
	}
	digest := sha256.Sum256(archive)
	backup := MBRMetadataBackup{
		Manifest:      manifest,
		Archive:       archive,
		ArchiveBytes:  uint64(len(archive)),
		ArchiveSHA256: hex.EncodeToString(digest[:]),
	}
	if err := ValidateMBRMetadataBackup(backup); err != nil {
		return empty, err
	}
	return backup, nil
}

// LoadGPTMetadataBackupArchive reads and fully validates an exported GPT ZIP.
// It never extracts archive entries or accesses a disk device.
func LoadGPTMetadataBackupArchive(path string) (GPTMetadataBackup, error) {
	var empty GPTMetadataBackup
	archive, manifestBytes, err := readPartitionMetadataBackupArchive(path, GPTMetadataBackupMaxArchiveBytes)
	if err != nil {
		return empty, fmt.Errorf("%w: %v", ErrGPTMetadataBackupRejected, err)
	}
	var manifest GPTMetadataBackupManifest
	if err := decodeMetadataBackupManifest(manifestBytes, &manifest); err != nil {
		return empty, fmt.Errorf("%w: embedded manifest is invalid: %v", ErrGPTMetadataBackupRejected, err)
	}
	digest := sha256.Sum256(archive)
	backup := GPTMetadataBackup{
		Manifest:      manifest,
		Archive:       archive,
		ArchiveBytes:  uint64(len(archive)),
		ArchiveSHA256: hex.EncodeToString(digest[:]),
	}
	if err := ValidateGPTMetadataBackup(backup); err != nil {
		return empty, err
	}
	return backup, nil
}

// readPartitionMetadataBackupArchive reads one bounded regular file, verifies
// that the opened handle is the same file inspected by Lstat, and reads exactly
// one small embedded manifest. ZIP entries stay in memory; none are extracted.
func readPartitionMetadataBackupArchive(path string, maxArchiveBytes uint64) ([]byte, []byte, error) {
	if strings.TrimSpace(path) == "" || maxArchiveBytes == 0 || maxArchiveBytes > math.MaxInt64 {
		return nil, nil, errors.New("invalid archive path or size limit")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, nil, fmt.Errorf("archive is not accessible: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 ||
		info.Size() <= 0 || uint64(info.Size()) > maxArchiveBytes {
		return nil, nil, errors.New("archive must be a non-empty regular file within the size limit")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, nil, fmt.Errorf("cannot open archive: %w", err)
	}
	defer file.Close()
	openedInfo, err := file.Stat()
	if err != nil || !os.SameFile(info, openedInfo) || !openedInfo.Mode().IsRegular() ||
		openedInfo.Size() != info.Size() {
		return nil, nil, errors.New("archive file identity changed between inspection and open")
	}
	archive, err := io.ReadAll(io.LimitReader(file, int64(maxArchiveBytes)+1))
	if err != nil || uint64(len(archive)) != uint64(info.Size()) || uint64(len(archive)) > maxArchiveBytes {
		return nil, nil, errors.New("archive is truncated, changed while reading, or exceeds the size limit")
	}
	afterInfo, err := file.Stat()
	if err != nil || !os.SameFile(openedInfo, afterInfo) || afterInfo.Size() != info.Size() {
		return nil, nil, errors.New("archive changed while being read")
	}
	reader, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, nil, errors.New("file is not a valid ZIP archive")
	}
	if len(reader.File) == 0 || len(reader.File) > metadataBackupMaxZIPEntries {
		return nil, nil, errors.New("ZIP entry count is outside the supported bound")
	}
	var manifestBytes []byte
	manifestCount := 0
	for _, entry := range reader.File {
		if entry.Name != "manifest.json" {
			continue
		}
		manifestCount++
		if entry.FileInfo().IsDir() || entry.Mode()&os.ModeSymlink != 0 ||
			entry.UncompressedSize64 == 0 || entry.UncompressedSize64 > metadataBackupManifestMaxBytes {
			return nil, nil, errors.New("embedded manifest is not a regular file or exceeds 64 KiB")
		}
		opened, openErr := entry.Open()
		if openErr != nil {
			return nil, nil, errors.New("cannot open embedded manifest")
		}
		manifestBytes, err = io.ReadAll(io.LimitReader(opened, metadataBackupManifestMaxBytes+1))
		closeErr := opened.Close()
		if err != nil || closeErr != nil || len(manifestBytes) == 0 ||
			len(manifestBytes) > metadataBackupManifestMaxBytes {
			return nil, nil, errors.New("embedded manifest is unreadable or exceeds 64 KiB")
		}
	}
	if manifestCount != 1 {
		return nil, nil, errors.New("ZIP must contain exactly one manifest.json")
	}
	return archive, manifestBytes, nil
}

func decodeMetadataBackupManifest(data []byte, destination any) error {
	if _, err := strictjson.Decode(data); err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		return err
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("manifest contains more than one JSON value")
		}
		return err
	}
	return nil
}
