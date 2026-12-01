//go:build darwin || linux

package artifact

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/diagnostics"
)

func newPrivateTestResolver(t *testing.T) (*Resolver, string) {
	t.Helper()
	parent := t.TempDir()
	if err := os.Chmod(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	resolver, err := NewPrivateResolver(parent, "managed-artifacts")
	if err != nil {
		t.Fatalf("NewPrivateResolver() error = %v", err)
	}
	root := resolver.rootPath
	t.Cleanup(func() {
		if err := resolver.Close(); err != nil {
			t.Errorf("close private resolver: %v", err)
		}
	})
	return resolver, root
}

func currentDescriptor(content []byte) Descriptor {
	descriptor := testDescriptor(content)
	descriptor.OS = runtime.GOOS
	descriptor.Architecture = runtime.GOARCH
	return descriptor
}

func TestPrivateMaterializerPublishesVerifiedBytes(t *testing.T) {
	resolver, root := newPrivateTestResolver(t)
	content := []byte("verified artifact payload")
	descriptor := currentDescriptor(content)

	installed, err := resolver.Materialize(context.Background(), descriptor, bytes.NewReader(content))
	if err != nil {
		t.Fatalf("Materialize() error = %v", err)
	}
	if installed.Descriptor != descriptor || installed.Size != int64(len(content)) {
		t.Fatalf("materialized descriptor/size mismatch: %#v", installed)
	}
	if installed.Path != filepath.Join(root, filepath.FromSlash(descriptor.RelativePath)) {
		t.Fatalf("materialized path = %q", installed.Path)
	}
	data, err := os.ReadFile(installed.Path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, content) {
		t.Fatalf("published bytes = %q, want %q", data, content)
	}
	info, err := os.Stat(installed.Path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o111 == 0 || info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("published mode = %o, want private executable mode", info.Mode().Perm())
	}
	revalidated, err := resolver.Revalidate(installed)
	if err != nil {
		t.Fatalf("Revalidate() after materialization: %v", err)
	}
	if !os.SameFile(installed.fileInfo, revalidated.fileInfo) {
		t.Fatal("materialized file identity changed during revalidation")
	}
}

func TestPrivateMaterializerRejectsDigestMismatchAndCleansStaging(t *testing.T) {
	resolver, root := newPrivateTestResolver(t)
	content := []byte("bytes that do not match descriptor digest")
	descriptor := currentDescriptor(content)
	descriptor.SHA256 = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

	if _, err := resolver.Materialize(context.Background(), descriptor, bytes.NewReader(content)); !errors.Is(err, ErrArtifactIntegrity) {
		t.Fatalf("Materialize() error = %v, want integrity failure", err)
	}
	if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(descriptor.RelativePath))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed materialization left destination, stat error = %v", err)
	}
	entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(privateStageDir)))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("failed materialization left %d staging files", len(entries))
	}
}

func TestPrivateMaterializerRejectsTruncatedAndOversizedReaders(t *testing.T) {
	for _, test := range []struct {
		name string
		data []byte
	}{
		{name: "truncated", data: []byte("short")},
		{name: "oversized", data: []byte("this payload is longer than the signed descriptor")},
	} {
		t.Run(test.name, func(t *testing.T) {
			resolver, root := newPrivateTestResolver(t)
			descriptor := currentDescriptor([]byte("signed exact payload"))
			_, err := resolver.Materialize(context.Background(), descriptor, bytes.NewReader(test.data))
			if !errors.Is(err, ErrArtifactIntegrity) {
				t.Fatalf("Materialize() error = %v, want integrity failure", err)
			}
			if _, statErr := os.Lstat(filepath.Join(root, filepath.FromSlash(descriptor.RelativePath))); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("failed materialization left destination: %v", statErr)
			}
		})
	}
}

func TestPrivateMaterializerHonorsContextCancellation(t *testing.T) {
	resolver, root := newPrivateTestResolver(t)
	content := []byte("payload")
	descriptor := currentDescriptor(content)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := resolver.Materialize(ctx, descriptor, bytes.NewReader(content)); !errors.Is(err, context.Canceled) {
		t.Fatalf("Materialize() error = %v, want context cancellation", err)
	}
	if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(descriptor.RelativePath))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cancelled materialization left destination: %v", err)
	}
}

func TestPrivateMaterializerDoesNotPublishWhenSourceCancelsContext(t *testing.T) {
	resolver, root := newPrivateTestResolver(t)
	content := []byte("payload cancelled at the final read")
	descriptor := currentDescriptor(content)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	source := &cancelAfterReadReader{data: content, cancel: cancel}
	if _, err := resolver.Materialize(ctx, descriptor, source); !errors.Is(err, context.Canceled) {
		t.Fatalf("Materialize() error = %v, want context cancellation", err)
	}
	if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(descriptor.RelativePath))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cancelled final read published an artifact: %v", err)
	}
	entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(privateStageDir)))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("cancelled final read left %d staging files", len(entries))
	}
}

func TestPrivateMaterializerRollsBackWhenContextCancelsDuringCopy(t *testing.T) {
	resolver, root := newPrivateTestResolver(t)
	content := []byte("partial payload that must not be published")
	descriptor := currentDescriptor(content)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	reader := &cancelAfterFirstRead{data: content, cancel: cancel}
	if _, err := resolver.Materialize(ctx, descriptor, reader); !errors.Is(err, context.Canceled) {
		t.Fatalf("Materialize() error = %v, want context cancellation", err)
	}
	targetPath := filepath.Join(root, filepath.FromSlash(descriptor.RelativePath))
	if _, err := os.Lstat(targetPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cancelled copy left a published artifact: %v", err)
	}
	entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(privateStageDir)))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("cancelled copy left %d staging files", len(entries))
	}
}

type cancelAfterFirstRead struct {
	data   []byte
	cancel context.CancelFunc
	done   bool
}

func (reader *cancelAfterFirstRead) Read(buffer []byte) (int, error) {
	if reader.done {
		return 0, io.EOF
	}
	reader.done = true
	count := copy(buffer, reader.data)
	reader.cancel()
	return count, nil
}

func TestPrivateMaterializerNeverOverwritesExistingArtifact(t *testing.T) {
	resolver, _ := newPrivateTestResolver(t)
	content := []byte("first exact payload")
	descriptor := currentDescriptor(content)
	if _, err := resolver.Materialize(context.Background(), descriptor, bytes.NewReader(content)); err != nil {
		t.Fatal(err)
	}
	replacement := []byte("replacement payload")
	replacementDescriptor := descriptor
	replacementDescriptor.SHA256 = currentDescriptor(replacement).SHA256
	replacementDescriptor.SizeBytes = int64(len(replacement))
	if _, err := resolver.Materialize(context.Background(), replacementDescriptor, bytes.NewReader(replacement)); !errors.Is(err, ErrArtifactAlreadyInstalled) {
		t.Fatalf("second Materialize() error = %v, want already-installed", err)
	}
}

func TestMaterializationRequiresNewlyCreatedPrivateResolver(t *testing.T) {
	root := t.TempDir()
	resolver := newTestResolver(t, root, CurrentPlatform())
	if _, err := resolver.Materialize(context.Background(), currentDescriptor([]byte("payload")), bytes.NewReader([]byte("payload"))); !errors.Is(err, ErrArtifactMaterializerUnavailable) {
		t.Fatalf("Materialize() on read-only resolver = %v, want unavailable", err)
	}
}

func TestPrivateResolverUsesCanonicalParentWhenInputIsSymlink(t *testing.T) {
	parent := t.TempDir()
	if err := os.Chmod(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	alias := parent + "-alias"
	if err := os.Symlink(parent, alias); err != nil {
		t.Fatal(err)
	}

	resolver, err := NewPrivateResolver(alias, "managed-artifacts")
	if err != nil {
		t.Fatalf("NewPrivateResolver() through parent alias: %v", err)
	}
	defer resolver.Close()

	canonicalParent, err := filepath.EvalSymlinks(parent)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(canonicalParent, "managed-artifacts")
	if resolver.rootPath != want {
		t.Fatalf("private root path = %q, want canonical path %q", resolver.rootPath, want)
	}
}

func TestOpenOrCreatePrivateResolverCreatesAndReopensPrivateRoot(t *testing.T) {
	parent := t.TempDir()
	first, err := OpenOrCreatePrivateResolver(parent, "managed-artifacts")
	if err != nil {
		t.Fatalf("OpenOrCreatePrivateResolver() create error = %v", err)
	}
	if err := first.MaterializerAvailable(); err != nil {
		t.Fatalf("created resolver is not materializer-capable: %v", err)
	}
	rootPath := first.rootPath
	if err := first.Close(); err != nil {
		t.Fatalf("close created resolver: %v", err)
	}

	reopened, err := OpenOrCreatePrivateResolverWithDiagnostics(parent, "managed-artifacts", &recordingArtifactDiagnosticRecorder{})
	if err != nil {
		t.Fatalf("OpenOrCreatePrivateResolverWithDiagnostics() reopen error = %v", err)
	}
	defer reopened.Close()
	if reopened.rootPath != rootPath {
		t.Fatalf("reopened root = %q, want original root %q", reopened.rootPath, rootPath)
	}
	if err := reopened.MaterializerAvailable(); err != nil {
		t.Fatalf("reopened resolver is not materializer-capable: %v", err)
	}
}

func TestOpenOrCreatePrivateResolverRejectsUnmanagedExistingDirectory(t *testing.T) {
	parent := t.TempDir()
	rootPath := filepath.Join(parent, "managed-artifacts")
	if err := os.Mkdir(rootPath, 0o700); err != nil {
		t.Fatalf("create unmanaged existing directory: %v", err)
	}
	if _, err := OpenOrCreatePrivateResolver(parent, "managed-artifacts"); !errors.Is(err, ErrManagedRootInvalid) {
		t.Fatalf("OpenOrCreatePrivateResolver() error = %v, want ErrManagedRootInvalid", err)
	}
}

func TestPrivateResolverCannotAdoptExistingRoot(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "managed-artifacts")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := NewPrivateResolver(parent, "managed-artifacts"); !errors.Is(err, ErrManagedRootAlreadyExists) {
		t.Fatalf("NewPrivateResolver() error = %v, want existing-root rejection", err)
	}
}

func TestPrivateResolverCanReopenItsOwnRoot(t *testing.T) {
	parent := t.TempDir()
	if err := os.Chmod(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	first, err := NewPrivateResolver(parent, "managed-artifacts")
	if err != nil {
		t.Fatal(err)
	}
	root := first.rootPath
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := OpenPrivateResolver(root)
	if err != nil {
		t.Fatalf("OpenPrivateResolver() error = %v", err)
	}
	defer reopened.Close()
	content := []byte("after restart")
	descriptor := currentDescriptor(content)
	if _, err := reopened.Materialize(context.Background(), descriptor, bytes.NewReader(content)); err != nil {
		t.Fatalf("Materialize() after reopening root: %v", err)
	}
}

func TestOpenPrivateResolverRejectsNonPrivateManagedDirectories(t *testing.T) {
	for _, test := range []struct {
		name     string
		relative string
	}{
		{name: "root", relative: "."},
		{name: "internal", relative: privateInternalDir},
		{name: "staging", relative: privateStageDir},
	} {
		t.Run(test.name, func(t *testing.T) {
			parent := t.TempDir()
			if err := os.Chmod(parent, 0o700); err != nil {
				t.Fatal(err)
			}
			created, err := NewPrivateResolver(parent, "managed-artifacts")
			if err != nil {
				t.Fatalf("NewPrivateResolver(): %v", err)
			}
			root := created.rootPath
			if err := created.Close(); err != nil {
				t.Fatalf("Close(): %v", err)
			}

			managedPath := root
			if test.relative != "." {
				managedPath = filepath.Join(root, filepath.FromSlash(test.relative))
			}
			if err := os.Chmod(managedPath, 0o755); err != nil {
				t.Fatalf("Chmod(%q): %v", test.relative, err)
			}
			if reopened, err := OpenPrivateResolver(root); err == nil {
				_ = reopened.Close()
				t.Fatalf("OpenPrivateResolver() accepted %s directory with mode 0755", test.name)
			} else if !errors.Is(err, ErrManagedRootInvalid) {
				t.Fatalf("OpenPrivateResolver() error = %v, want ErrManagedRootInvalid", err)
			}
		})
	}
}

func TestPrivateMaterializerCleansOrphanedStageFiles(t *testing.T) {
	resolver, root := newPrivateTestResolver(t)
	stageDir := filepath.Join(root, filepath.FromSlash(privateStageDir))
	orphan := filepath.Join(stageDir, "stage-recovery-fixture.tmp")
	if err := os.WriteFile(orphan, []byte("partial"), 0o600); err != nil {
		t.Fatal(err)
	}
	content := []byte("completed payload")
	if _, err := resolver.Materialize(context.Background(), currentDescriptor(content), bytes.NewReader(content)); err != nil {
		t.Fatalf("Materialize() after orphan recovery: %v", err)
	}
	if _, err := os.Lstat(orphan); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("orphan stage file remains, stat error = %v", err)
	}
}

func TestPrivateMaterializerSerializesSeparateResolvers(t *testing.T) {
	first, root := newPrivateTestResolver(t)
	second, err := OpenPrivateResolver(root)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()

	content := []byte("one publication only")
	descriptor := currentDescriptor(content)
	var wg sync.WaitGroup
	wg.Add(2)
	errs := make(chan error, 2)
	for _, resolver := range []*Resolver{first, second} {
		go func(resolver *Resolver) {
			defer wg.Done()
			_, err := resolver.Materialize(context.Background(), descriptor, bytes.NewReader(content))
			errs <- err
		}(resolver)
	}
	wg.Wait()
	close(errs)
	successes, already := 0, 0
	for err := range errs {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, ErrArtifactAlreadyInstalled):
			already++
		default:
			t.Fatalf("unexpected concurrent materialization error: %v", err)
		}
	}
	if successes != 1 || already != 1 {
		t.Fatalf("successes=%d already-installed=%d, want 1 and 1", successes, already)
	}
}

type recordingArtifactDiagnosticRecorder struct {
	events []diagnostics.Event
}

func (recorder *recordingArtifactDiagnosticRecorder) Record(event diagnostics.Event) error {
	recorder.events = append(recorder.events, event)
	return nil
}

func TestPrivateMaterializerRecordsCriticalIntegrityFailure(t *testing.T) {
	parent := t.TempDir()
	if err := os.Chmod(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	recorder := &recordingArtifactDiagnosticRecorder{}
	resolver, err := NewPrivateResolverWithDiagnostics(parent, "managed-artifacts", recorder)
	if err != nil {
		t.Fatalf("NewPrivateResolverWithDiagnostics() error = %v", err)
	}
	defer resolver.Close()

	content := []byte("bytes that intentionally do not match the authenticated descriptor")
	descriptor := currentDescriptor(content)
	descriptor.SHA256 = "0000000000000000000000000000000000000000000000000000000000000000"
	if _, err := resolver.Materialize(context.Background(), descriptor, bytes.NewReader(content)); !errors.Is(err, ErrArtifactIntegrity) {
		t.Fatalf("Materialize() error = %v, want ErrArtifactIntegrity", err)
	}
	if len(recorder.events) != 1 {
		t.Fatalf("diagnostic event count = %d, want 1", len(recorder.events))
	}
	event := recorder.events[0]
	if event.Severity != diagnostics.SeverityCritical ||
		event.Component != "artifact" ||
		event.Operation != "materialize" ||
		event.Code != "artifact.materialize.integrity_mismatch" ||
		event.Cause != "artefacto="+descriptor.ID {
		t.Fatalf("unexpected diagnostic event: %#v", event)
	}
	if strings.Contains(event.Message, parent) || strings.Contains(event.Cause, parent) {
		t.Fatalf("diagnostic leaked a local path: %#v", event)
	}
}

func TestPrivateMaterializerDoesNotRecordExpectedCancellation(t *testing.T) {
	parent := t.TempDir()
	if err := os.Chmod(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	recorder := &recordingArtifactDiagnosticRecorder{}
	resolver, err := NewPrivateResolverWithDiagnostics(parent, "managed-artifacts", recorder)
	if err != nil {
		t.Fatalf("NewPrivateResolverWithDiagnostics() error = %v", err)
	}
	defer resolver.Close()

	content := []byte("cancelled before the first staging read")
	descriptor := currentDescriptor(content)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := resolver.Materialize(ctx, descriptor, bytes.NewReader(content)); !errors.Is(err, context.Canceled) {
		t.Fatalf("Materialize() error = %v, want context.Canceled", err)
	}
	if len(recorder.events) != 0 {
		t.Fatalf("expected cancellation produced diagnostic events: %#v", recorder.events)
	}
}

type failingArtifactDiagnosticRecorder struct {
	err error
}

func (recorder *failingArtifactDiagnosticRecorder) Record(diagnostics.Event) error {
	return recorder.err
}

func TestPrivateMaterializerWritesCriticalIncidentToLocalTextReport(t *testing.T) {
	diagnosticsDir := filepath.Join(t.TempDir(), "diagnostics")
	logger, err := diagnostics.Open(diagnosticsDir, "materializer-test")
	if err != nil {
		t.Fatalf("diagnostics.Open() error = %v", err)
	}
	loggerClosed := false
	defer func() {
		if !loggerClosed {
			if err := logger.Close(); err != nil {
				t.Errorf("close diagnostics logger: %v", err)
			}
		}
	}()

	parent := t.TempDir()
	if err := os.Chmod(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	resolver, err := NewPrivateResolverWithDiagnostics(parent, "managed-artifacts", logger)
	if err != nil {
		t.Fatalf("NewPrivateResolverWithDiagnostics() error = %v", err)
	}
	defer func() {
		if err := resolver.Close(); err != nil {
			t.Errorf("close private resolver: %v", err)
		}
	}()

	content := []byte("payload that must not match the signed descriptor")
	descriptor := currentDescriptor(content)
	descriptor.SHA256 = strings.Repeat("0", 64)
	if _, err := resolver.Materialize(context.Background(), descriptor, bytes.NewReader(content)); !errors.Is(err, ErrArtifactIntegrity) {
		t.Fatalf("Materialize() error = %v, want ErrArtifactIntegrity", err)
	}

	reportPath := logger.Path()
	if err := logger.Close(); err != nil {
		t.Fatalf("close diagnostics logger: %v", err)
	}
	loggerClosed = true
	report, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatalf("read local diagnostics report: %v", err)
	}
	reportText := string(report)
	if !strings.Contains(reportText, "artifact.materialize.integrity_mismatch") ||
		!strings.Contains(reportText, "Los bytes recibidos no coinciden con el descriptor autenticado.") {
		t.Fatalf("local TXT report does not contain the critical materialization event: %s", reportText)
	}
	if strings.Contains(reportText, parent) {
		t.Fatalf("local TXT report leaked the managed root path: %s", reportText)
	}
}

func TestPrivateMaterializerPreservesIntegrityErrorWhenDiagnosticSinkFails(t *testing.T) {
	parent := t.TempDir()
	if err := os.Chmod(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	sinkErr := errors.New("diagnostic sink closed")
	recorder := &failingArtifactDiagnosticRecorder{err: sinkErr}
	resolver, err := NewPrivateResolverWithDiagnostics(parent, "managed-artifacts", recorder)
	if err != nil {
		t.Fatalf("NewPrivateResolverWithDiagnostics() error = %v", err)
	}
	defer resolver.Close()

	content := []byte("payload with a wrong digest")
	descriptor := currentDescriptor(content)
	descriptor.SHA256 = strings.Repeat("0", 64)
	_, materializeErr := resolver.Materialize(context.Background(), descriptor, bytes.NewReader(content))
	if !errors.Is(materializeErr, ErrArtifactIntegrity) {
		t.Fatalf("Materialize() error = %v, want ErrArtifactIntegrity", materializeErr)
	}
	if errors.Is(materializeErr, sinkErr) || strings.Contains(materializeErr.Error(), sinkErr.Error()) {
		t.Fatalf("diagnostic sink error replaced or contaminated the primary error: %v", materializeErr)
	}
}

func TestCleanupStageFileClosesAndRemovesTemporaryFile(t *testing.T) {
	rootPath := t.TempDir()
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	if err := root.Mkdir(privateInternalDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := root.Mkdir(privateStageDir, 0o700); err != nil {
		t.Fatal(err)
	}
	stagePath := filepath.Join(privateStageDir, "stage-cleanup.tmp")
	file, err := root.OpenFile(stagePath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write([]byte("partial")); err != nil {
		t.Fatal(err)
	}

	if err := cleanupStageFile(root, stagePath, file); err != nil {
		t.Fatalf("cleanupStageFile() error = %v", err)
	}
	if _, err := file.Write([]byte("after cleanup")); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("write after cleanup error = %v, want os.ErrClosed", err)
	}
	if _, err := root.Lstat(stagePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("staging file remains, Lstat() error = %v", err)
	}
}

func TestCleanupStageFileReportsRemovalFailure(t *testing.T) {
	rootPath := t.TempDir()
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	if err := root.Mkdir(privateInternalDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := root.Mkdir(privateStageDir, 0o700); err != nil {
		t.Fatal(err)
	}
	stagePath := filepath.Join(privateStageDir, "stage-blocked.tmp")
	if err := root.Mkdir(stagePath, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootPath, stagePath, "keep"), []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := cleanupStageFile(root, stagePath, nil); err == nil {
		t.Fatal("cleanupStageFile() returned nil after a non-empty staging directory could not be removed")
	}
	if _, err := root.Lstat(stagePath); err != nil {
		t.Fatalf("non-empty staging directory should remain after failed removal, Lstat() error = %v", err)
	}
}

func TestRemovePublishedArtifactRemovesSameObject(t *testing.T) {
	rootPath := t.TempDir()
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	stagePath := "stage"
	publishedPath := "published"
	if err := os.WriteFile(filepath.Join(rootPath, stagePath), []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	stagedInfo, err := root.Lstat(stagePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := root.Rename(stagePath, publishedPath); err != nil {
		t.Fatal(err)
	}

	if err := removePublishedArtifactIfSame(root, publishedPath, stagedInfo); err != nil {
		t.Fatalf("removePublishedArtifactIfSame() error = %v", err)
	}
	if _, err := root.Lstat(publishedPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("published artifact remains, Lstat() error = %v", err)
	}
}

func TestCleanupCreatedDirectoriesReportsRemovalFailure(t *testing.T) {
	rootPath := t.TempDir()
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	if err := root.Mkdir("nested", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootPath, "nested", "keep"), []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := cleanupCreatedDirectories(root, []string{"nested"}); err == nil {
		t.Fatal("cleanupCreatedDirectories() returned nil after a non-empty directory could not be removed")
	}
	if _, err := root.Lstat("nested"); err != nil {
		t.Fatalf("non-empty directory should remain after failed removal, Lstat() error = %v", err)
	}
}

func TestCleanupCreatedDirectoriesRemovesInReverseOrder(t *testing.T) {
	rootPath := t.TempDir()
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	if err := root.Mkdir("outer", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := root.Mkdir(filepath.Join("outer", "inner"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := cleanupCreatedDirectories(root, []string{"outer", filepath.Join("outer", "inner")}); err != nil {
		t.Fatalf("cleanupCreatedDirectories() error = %v", err)
	}
	if _, err := root.Lstat("outer"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("outer directory remains, Lstat() error = %v", err)
	}
}

func TestRemovePublishedArtifactDoesNotDeleteReplacement(t *testing.T) {
	rootPath := t.TempDir()
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	if err := os.WriteFile(filepath.Join(rootPath, "stage"), []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	stagedInfo, err := root.Lstat("stage")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootPath, "published"), []byte("replacement"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := removePublishedArtifactIfSame(root, "published", stagedInfo); !errors.Is(err, ErrArtifactIdentityChanged) {
		t.Fatalf("removePublishedArtifactIfSame() error = %v, want ErrArtifactIdentityChanged", err)
	}
	got, err := os.ReadFile(filepath.Join(rootPath, "published"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "replacement" {
		t.Fatalf("replacement contents = %q, want replacement", got)
	}
}

func TestRenamePrivateNoReplaceRefusesExistingDestination(t *testing.T) {
	rootPath := t.TempDir()
	if err := os.Chmod(rootPath, 0o700); err != nil {
		t.Fatal(err)
	}
	canonicalRootPath, err := filepath.EvalSymlinks(rootPath)
	if err != nil {
		t.Fatalf("EvalSymlinks(%q): %v", rootPath, err)
	}
	rootPath = canonicalRootPath
	if err := os.Mkdir(filepath.Join(rootPath, "staging"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(rootPath, "targets"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootPath, "staging", "source"), []byte("authenticated payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootPath, "targets", "artifact"), []byte("pre-existing payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	err = renamePrivateNoReplace(root, rootPath, filepath.Join("staging", "source"), filepath.Join("targets", "artifact"))
	if !errors.Is(err, fs.ErrExist) {
		t.Fatalf("renamePrivateNoReplace() error = %v, want fs.ErrExist", err)
	}
	for path, want := range map[string]string{
		filepath.Join(rootPath, "staging", "source"):   "authenticated payload",
		filepath.Join(rootPath, "targets", "artifact"): "pre-existing payload",
	} {
		got, readErr := os.ReadFile(path)
		if readErr != nil {
			t.Fatalf("ReadFile(%q): %v", path, readErr)
		}
		if string(got) != want {
			t.Fatalf("%q contents = %q, want %q", path, got, want)
		}
	}
}

func TestRenamePrivateNoReplacePublishesWhenDestinationIsAbsent(t *testing.T) {
	rootPath := t.TempDir()
	if err := os.Chmod(rootPath, 0o700); err != nil {
		t.Fatal(err)
	}
	canonicalRootPath, err := filepath.EvalSymlinks(rootPath)
	if err != nil {
		t.Fatalf("EvalSymlinks(%q): %v", rootPath, err)
	}
	rootPath = canonicalRootPath
	if err := os.Mkdir(filepath.Join(rootPath, "staging"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(rootPath, "targets"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootPath, "staging", "source"), []byte("authenticated payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	if err := renamePrivateNoReplace(root, rootPath, filepath.Join("staging", "source"), filepath.Join("targets", "artifact")); err != nil {
		t.Fatalf("renamePrivateNoReplace() error = %v", err)
	}
	if _, err := os.Lstat(filepath.Join(rootPath, "staging", "source")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("source remains after rename, Lstat() error = %v", err)
	}
	got, err := os.ReadFile(filepath.Join(rootPath, "targets", "artifact"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "authenticated payload" {
		t.Fatalf("published contents = %q, want authenticated payload", got)
	}
}

func TestCopyContextRejectsReaderWithoutProgress(t *testing.T) {
	reader := noProgressReader{}
	if _, err := copyContext(context.Background(), io.Discard, reader, io.Discard, 1); !errors.Is(err, io.ErrNoProgress) {
		t.Fatalf("copyContext() error = %v, want ErrNoProgress", err)
	}
}

type cancelAfterReadReader struct {
	data   []byte
	cancel context.CancelFunc
	read   bool
}

func (reader *cancelAfterReadReader) Read(buffer []byte) (int, error) {
	if reader.read {
		return 0, io.EOF
	}
	reader.read = true
	read := copy(buffer, reader.data)
	reader.cancel()
	return read, io.EOF
}

type noProgressReader struct{}

func (noProgressReader) Read([]byte) (int, error) { return 0, nil }
