package windowsmigration

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"testing"
)

func artifactForContent(path string, content []byte, declaredSize uint64, hashValue string) MigrationBundleArtifact {
	if hashValue == "" {
		hash := sha256.Sum256(content)
		hashValue = hex.EncodeToString(hash[:])
	}
	artifact := MigrationBundleArtifact{
		Category:        BundleCategoryOEMInstaller,
		SourceKind:      BundleSourceSelectedInstaller,
		Path:            path,
		SizeBytes:       declaredSize,
		SHA256:          hashValue,
		SignatureStatus: BundleSignatureTrusted,
		LicenseStatus:   BundleLicenseNotReviewed,
	}
	artifact.ArtifactID = MigrationBundleArtifactID(artifact)
	return artifact
}

type failingBundleArtifactReader struct{}

func (failingBundleArtifactReader) Read([]byte) (int, error) {
	return 0, errors.New("synthetic read failure")
}

type stalledBundleArtifactReader struct{}

func (stalledBundleArtifactReader) Read([]byte) (int, error) {
	return 0, nil
}

type cancelAfterReadBundleArtifactReader struct {
	cancel context.CancelFunc
	data   []byte
	done   bool
}

func (reader *cancelAfterReadBundleArtifactReader) Read(buffer []byte) (int, error) {
	if reader.done {
		return 0, io.EOF
	}
	reader.done = true
	n := copy(buffer, reader.data)
	reader.cancel()
	return n, nil
}

func TestVerifyMigrationBundleArtifactReaderAcceptsExactContent(t *testing.T) {
	content := []byte("a large artifact is processed in bounded streaming blocks")
	artifact := artifactForContent("installers/vendor/setup.msi", content, uint64(len(content)), "")
	if err := VerifyMigrationBundleArtifactReader(context.Background(), artifact, bytes.NewReader(content)); err != nil {
		t.Fatalf("VerifyMigrationBundleArtifactReader() error = %v", err)
	}
}

func TestVerifyMigrationBundleArtifactReaderRejectsShortLongAndModifiedContent(t *testing.T) {
	content := []byte("verified bytes")
	cases := []struct {
		name     string
		artifact MigrationBundleArtifact
		reader   io.Reader
	}{
		{
			name:     "short stream",
			artifact: artifactForContent("installers/short.msi", content, uint64(len(content)+1), ""),
			reader:   bytes.NewReader(content),
		},
		{
			name:     "long stream",
			artifact: artifactForContent("installers/long.msi", content, uint64(len(content)-1), ""),
			reader:   bytes.NewReader(content),
		},
		{
			name:     "modified bytes",
			artifact: artifactForContent("installers/modified.msi", content, uint64(len(content)), stringHash("different bytes")),
			reader:   bytes.NewReader(content),
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			err := VerifyMigrationBundleArtifactReader(context.Background(), testCase.artifact, testCase.reader)
			if !errors.Is(err, ErrBundleArtifactContentMismatch) {
				t.Fatalf("error = %v, want ErrBundleArtifactContentMismatch", err)
			}
		})
	}
}

func TestVerifyMigrationBundleArtifactReaderRejectsReadFailureAndNoProgress(t *testing.T) {
	content := []byte("fixture")
	artifact := artifactForContent("installers/read-error.msi", content, uint64(len(content)), "")
	if err := VerifyMigrationBundleArtifactReader(context.Background(), artifact, failingBundleArtifactReader{}); err == nil {
		t.Fatal("reader error was ignored")
	}
	if err := VerifyMigrationBundleArtifactReader(context.Background(), artifact, stalledBundleArtifactReader{}); !errors.Is(err, ErrBundleArtifactReaderStalled) {
		t.Fatalf("stalled reader error = %v, want ErrBundleArtifactReaderStalled", err)
	}
}

func TestVerifyMigrationBundleArtifactReaderHonorsCancellationAndNil(t *testing.T) {
	content := []byte("fixture")
	artifact := artifactForContent("installers/cancel.msi", content, uint64(len(content)), "")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := VerifyMigrationBundleArtifactReader(ctx, artifact, bytes.NewReader(content)); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled verifier error = %v, want context.Canceled", err)
	}
	streamCtx, streamCancel := context.WithCancel(context.Background())
	streamReader := &cancelAfterReadBundleArtifactReader{cancel: streamCancel, data: content}
	if err := VerifyMigrationBundleArtifactReader(streamCtx, artifact, streamReader); !errors.Is(err, context.Canceled) {
		t.Fatalf("mid-stream cancellation error = %v, want context.Canceled", err)
	}
	if err := VerifyMigrationBundleArtifactReader(context.Background(), artifact, nil); !errors.Is(err, ErrBundleArtifactContentMismatch) {
		t.Fatalf("nil reader error = %v, want ErrBundleArtifactContentMismatch", err)
	}
}

func stringHash(value string) string {
	hash := sha256.Sum256([]byte(value))
	return hex.EncodeToString(hash[:])
}
