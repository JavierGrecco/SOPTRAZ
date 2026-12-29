package windowsmigration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
)

const bundleArtifactVerifyBufferBytes = 128 << 10

var (
	ErrBundleArtifactContentMismatch = errors.New("migration bundle artifact content does not match its manifest")
	ErrBundleArtifactReaderStalled   = errors.New("migration bundle artifact reader made no progress")
)

// VerifyMigrationBundleArtifactReader streams one artifact and checks its
// exact byte count and SHA-256 against the manifest. The reader is never
// buffered in memory beyond a fixed-size block. Context cancellation is
// checked between Read calls; a reader blocked inside Read must provide its
// own cancellation mechanism.
func VerifyMigrationBundleArtifactReader(
	ctx context.Context,
	artifact MigrationBundleArtifact,
	reader io.Reader,
) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if reader == nil {
		return fmt.Errorf("%w: reader is nil", ErrBundleArtifactContentMismatch)
	}
	if err := validateBundleArtifact(artifact); err != nil {
		return err
	}

	expectedHash, err := hex.DecodeString(artifact.SHA256)
	if err != nil {
		return fmt.Errorf("%w: invalid SHA-256 encoding", ErrBundleArtifactContentMismatch)
	}

	hasher := sha256.New()
	buffer := make([]byte, bundleArtifactVerifyBufferBytes)
	var total uint64
	emptyReads := 0
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, readErr := reader.Read(buffer)
		if n < 0 || n > len(buffer) {
			return fmt.Errorf("%w: reader returned an invalid byte count", ErrBundleArtifactContentMismatch)
		}
		if n > 0 {
			emptyReads = 0
			if uint64(n) > artifact.SizeBytes-total {
				return fmt.Errorf("%w: content exceeds declared size", ErrBundleArtifactContentMismatch)
			}
			total += uint64(n)
			_, _ = hasher.Write(buffer[:n])
		} else if readErr == nil {
			emptyReads++
			if emptyReads >= 100 {
				return ErrBundleArtifactReaderStalled
			}
		}

		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return fmt.Errorf("read migration bundle artifact: %w", readErr)
		}
	}

	if err := ctx.Err(); err != nil {
		return err
	}
	if total != artifact.SizeBytes {
		return fmt.Errorf("%w: got %d bytes, expected %d", ErrBundleArtifactContentMismatch, total, artifact.SizeBytes)
	}
	if !equalBytes(hasher.Sum(nil), expectedHash) {
		return fmt.Errorf("%w: SHA-256 differs", ErrBundleArtifactContentMismatch)
	}
	return nil
}

func equalBytes(left, right []byte) bool {
	if len(left) != len(right) {
		return false
	}
	var difference byte
	for index := range left {
		difference |= left[index] ^ right[index]
	}
	return difference == 0
}
