package diskinventory

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

var (
	ErrExportDestinationUnverified = errors.New("physical export destination could not be verified")
	ErrExportDestinationSameDisk   = errors.New("physical export destination is on the source disk")
)

// ExportVerifiedMetadataArchiveToDifferentDisk writes a validated metadata
// archive to a new file on a separately verified physical disk. The caller
// supplies a platform-native verifier that must independently resolve source
// and destination physical media on every invocation.
func ExportVerifiedMetadataArchiveToDifferentDisk(
	ctx context.Context,
	sourceStableID string,
	archive []byte,
	archiveBytes uint64,
	archiveSHA256 string,
	destinationPath string,
	verifyDestination func(context.Context, string, string) error,
	label string,
) (string, error) {
	if ctx == nil || verifyDestination == nil ||
		!ValidPhysicalDiskFingerprint(sourceStableID) ||
		len(archive) == 0 || uint64(len(archive)) != archiveBytes ||
		strings.TrimSpace(destinationPath) == "" || !filepath.IsAbs(destinationPath) {
		return "", errors.New("archive, context or export selection does not satisfy the contract")
	}
	archiveDigest := sha256.Sum256(archive)
	if hex.EncodeToString(archiveDigest[:]) != archiveSHA256 {
		return "", fmt.Errorf("in-memory SHA-256 for %s does not match", label)
	}
	absPath, err := filepath.Abs(destinationPath)
	if err != nil || filepath.Base(absPath) == "." || filepath.Base(absPath) == string(filepath.Separator) {
		return "", fmt.Errorf("destination path for %s is invalid", label)
	}
	destinationDirectory := filepath.Dir(absPath)
	directoryInfo, err := os.Lstat(destinationDirectory)
	if err != nil || !directoryInfo.IsDir() || directoryInfo.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("export destination is not a verifiable local directory")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := verifyDestination(ctx, sourceStableID, destinationDirectory); err != nil {
		return "", err
	}
	destination, err := os.OpenFile(absPath, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", fmt.Errorf("cannot create a new %s file without overwriting: %w", label, err)
	}
	createdInfo, statErr := destination.Stat()
	if statErr != nil {
		_ = destination.Close()
		_ = os.Remove(absPath)
		return "", errors.New("cannot inspect newly created export file")
	}
	removePartial := true
	defer func() {
		_ = destination.Close()
		if removePartial {
			if currentInfo, currentErr := os.Stat(absPath); currentErr == nil && os.SameFile(createdInfo, currentInfo) {
				_ = os.Remove(absPath)
			}
		}
	}()
	if !createdInfo.Mode().IsRegular() {
		return "", errors.New("new export target is not a regular file")
	}
	written, err := io.Copy(destination, bytes.NewReader(archive))
	if err != nil || written < 0 || uint64(written) != archiveBytes {
		return "", fmt.Errorf("cannot write the complete %s archive", label)
	}
	if err := destination.Sync(); err != nil {
		return "", fmt.Errorf("cannot sync %s archive: %w", label, err)
	}
	fileInfo, err := destination.Stat()
	if err != nil || !fileInfo.Mode().IsRegular() || fileInfo.Size() < 0 ||
		uint64(fileInfo.Size()) != archiveBytes {
		return "", fmt.Errorf("file size for %s archive does not match", label)
	}
	if _, err := destination.Seek(0, io.SeekStart); err != nil {
		return "", fmt.Errorf("cannot rewind %s archive for read-back: %w", label, err)
	}
	digest := sha256.New()
	readBackBytes, err := io.Copy(digest, destination)
	if err != nil || readBackBytes < 0 || uint64(readBackBytes) != archiveBytes ||
		hex.EncodeToString(digest.Sum(nil)) != archiveSHA256 {
		return "", fmt.Errorf("read-back SHA-256 for %s archive does not match", label)
	}
	if err := destination.Close(); err != nil {
		return "", fmt.Errorf("cannot close %s archive: %w", label, err)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := verifyDestination(ctx, sourceStableID, destinationDirectory); err != nil {
		return "", fmt.Errorf("post-write physical destination verification failed: %w", err)
	}
	pathInfo, err := os.Stat(absPath)
	if err != nil || !os.SameFile(createdInfo, pathInfo) {
		return "", errors.New("export file identity changed during write")
	}
	removePartial = false
	return absPath, nil
}
