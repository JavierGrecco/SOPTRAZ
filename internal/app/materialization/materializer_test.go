package materialization

import (
	"context"
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/diagnostics"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/artifact"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/catalog"
	"github.com/JavierGrecco/SOPTRAZ/internal/platform/trustedtime"
	"github.com/JavierGrecco/SOPTRAZ/internal/storage/sqlitetuf"
	"github.com/sigstore/sigstore/pkg/signature"
	"github.com/theupdateframework/go-tuf/v2/metadata"
)

func materializerTestAnchor(t *testing.T) *catalog.TrustAnchor {
	t.Helper()
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate test root key: %v", err)
	}
	publicKey, ok := privateKey.Public().(ed25519.PublicKey)
	if !ok {
		t.Fatal("test root public key is not Ed25519")
	}
	tufKey, err := metadata.KeyFromPublicKey(publicKey)
	if err != nil {
		t.Fatalf("convert test root public key: %v", err)
	}
	root := metadata.Root(time.Now().UTC().AddDate(1, 0, 0))
	if err := root.Signed.AddKey(tufKey, metadata.ROOT); err != nil {
		t.Fatalf("add root key: %v", err)
	}
	signer, err := signature.LoadSigner(privateKey, crypto.SHA256)
	if err != nil {
		t.Fatalf("load test root signer: %v", err)
	}
	if _, err := root.Sign(signer); err != nil {
		t.Fatalf("sign test root: %v", err)
	}
	raw, err := root.ToBytes(false)
	if err != nil {
		t.Fatalf("marshal test root: %v", err)
	}
	digest := sha256.Sum256(raw)
	anchor, err := catalog.NewPinnedTrustAnchor(raw, hex.EncodeToString(digest[:]))
	if err != nil {
		t.Fatalf("pin test root: %v", err)
	}
	return anchor
}

func materializerTestPolicy() trustedtime.Policy {
	source := trustedtime.SourcePolicy{
		ID:            "test-time-source",
		OperatorID:    "test-time-operator",
		Kind:          trustedtime.SourceRoughtime,
		Assurance:     trustedtime.AssuranceAttested,
		TrustAnchorID: "test-time-anchor",
		AllowedKeyIDs: []string{"test-time-key"},
	}
	return trustedtime.Policy{
		AllowedSources:              []trustedtime.SourcePolicy{source},
		MinimumAssurance:            trustedtime.AssuranceAuthenticated,
		MinimumIndependentOperators: 1,
		MaximumUncertainty:          time.Second,
	}
}

func TestMaterializerConstructionFailureWritesRedactedPrivateRootIncident(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("private-root validation is deliberately unavailable on this platform")
	}

	parent := t.TempDir()
	const rootLeaf = "managed-artifacts"
	unmanagedRoot := filepath.Join(parent, rootLeaf)
	if err := os.Mkdir(unmanagedRoot, 0o700); err != nil {
		t.Fatalf("create unmanaged root: %v", err)
	}
	reportDirectory := t.TempDir()
	storePath := filepath.Join(t.TempDir(), "catalog-trust.sqlite")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()

	logger, err := diagnostics.Open(reportDirectory, "materialization-composition-failure-test")
	if err != nil {
		t.Fatalf("open diagnostics logger: %v", err)
	}
	defer func() {
		if err := logger.Close(); err != nil {
			t.Errorf("close diagnostics logger: %v", err)
		}
	}()

	store, err := sqlitetuf.Open(context.Background(), storePath)
	if err != nil {
		t.Fatalf("open TUF trust store: %v", err)
	}
	defer func() {
		if err := store.Close(); err != nil {
			t.Errorf("close TUF trust store: %v", err)
		}
	}()

	_, err = New(Config{
		ArtifactParent: parent,
		ArtifactRoot:   rootLeaf,
		Anchor:         materializerTestAnchor(t),
		Store:          store,
		RepositoryID:   "materializer-composition-failure-test",
		TUF: catalog.TUFClientConfig{
			MetadataURL:               server.URL + "/metadata",
			RequestTimeout:            2 * time.Second,
			RetryCount:                1,
			AllowInsecureLoopbackHTTP: true,
		},
		TimePolicy:  materializerTestPolicy(),
		Diagnostics: logger,
	})
	if !errors.Is(err, artifact.ErrManagedRootInvalid) {
		t.Fatalf("New() error = %v, want ErrManagedRootInvalid", err)
	}

	raw, err := os.ReadFile(logger.Path())
	if err != nil {
		t.Fatalf("read diagnostics report: %v", err)
	}
	report := string(raw)
	for _, expected := range []string{
		"Componente: artifact",
		"Operación: open_root",
		"Código: artifact.materialize.root_rejected",
		"Descripción: La raíz privada existente no conserva el marcador, el árbol o los permisos requeridos.",
	} {
		if !strings.Contains(report, expected) {
			t.Errorf("composition failure report missing %q: %s", expected, report)
		}
	}
	for _, sensitive := range []string{parent, unmanagedRoot, reportDirectory, storePath, server.URL} {
		if strings.Contains(report, sensitive) {
			t.Errorf("composition failure report exposed %q: %s", sensitive, report)
		}
	}
}

func TestMaterializerComposesOneDiagnosticsLoggerAcrossOnlineTUFAndPrivateResolver(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("private materialization is deliberately unavailable on this platform")
	}

	parent := t.TempDir()
	reportDirectory := t.TempDir()
	storePath := filepath.Join(t.TempDir(), "catalog-trust.sqlite")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()

	logger, err := diagnostics.Open(reportDirectory, "materialization-composition-test")
	if err != nil {
		t.Fatalf("open diagnostics logger: %v", err)
	}
	defer func() {
		if err := logger.Close(); err != nil {
			t.Errorf("close diagnostics logger: %v", err)
		}
	}()

	store, err := sqlitetuf.Open(context.Background(), storePath)
	if err != nil {
		t.Fatalf("open TUF trust store: %v", err)
	}
	defer func() {
		if err := store.Close(); err != nil {
			t.Errorf("close TUF trust store: %v", err)
		}
	}()

	const rootLeaf = "managed-artifacts"
	materializer, err := New(Config{
		ArtifactParent: parent,
		ArtifactRoot:   rootLeaf,
		Anchor:         materializerTestAnchor(t),
		Store:          store,
		RepositoryID:   "materializer-composition-test",
		TUF: catalog.TUFClientConfig{
			MetadataURL:               server.URL + "/metadata",
			RequestTimeout:            2 * time.Second,
			RetryCount:                1,
			AllowInsecureLoopbackHTTP: true,
		},
		TimePolicy:  materializerTestPolicy(),
		Diagnostics: logger,
	})
	if err != nil {
		t.Fatalf("compose materialization runtime: %v", err)
	}
	defer func() {
		if err := materializer.Close(); err != nil {
			t.Errorf("close materializer: %v", err)
		}
	}()

	trustedBytes := []byte("trusted target bytes")
	corruptBytes := []byte("corrupt target bytes")
	platform := artifact.CurrentPlatform()
	descriptor := artifact.Descriptor{
		SchemaVersion: artifact.ArtifactDescriptorSchemaVersion,
		ID:            "soptraz.test-artifact",
		Version:       "1.2.3",
		OS:            platform.OS,
		Architecture:  platform.Architecture,
		RelativePath:  "probe/diagnostics.bin",
		SHA256:        hex.EncodeToString(sha256.New().Sum(nil)),
		SizeBytes:     int64(len(trustedBytes)),
		License:       "Apache-2.0",
		SourceURI:     "https://example.invalid/releases/diagnostics.bin",
	}
	digest := sha256.Sum256(trustedBytes)
	descriptor.SHA256 = hex.EncodeToString(digest[:])
	if err := descriptor.Validate(); err != nil {
		t.Fatalf("test artifact descriptor invalid: %v", err)
	}

	// The configured test server returns 503 before FreshBatch evaluation.
	// The application verifier must still emit a redacted local diagnostic.
	if _, err := materializer.VerifyDescriptor(context.Background(), descriptor, trustedtime.FreshBatch{}); err == nil {
		t.Fatal("VerifyDescriptor() unexpectedly succeeded against an unavailable repository")
	}

	managedRoot := filepath.Join(parent, rootLeaf)
	targetPath := filepath.Join(managedRoot, filepath.FromSlash(descriptor.RelativePath))
	if err := os.MkdirAll(filepath.Dir(targetPath), 0o700); err != nil {
		t.Fatalf("create test target directory: %v", err)
	}
	if err := os.WriteFile(targetPath, corruptBytes, 0o600); err != nil {
		t.Fatalf("write corrupt target: %v", err)
	}
	if len(corruptBytes) != len(trustedBytes) {
		t.Fatal("test payloads must have equal size")
	}
	if _, err := materializer.resolver.Resolve(descriptor); !errors.Is(err, artifact.ErrArtifactIntegrity) {
		t.Fatalf("resolve corrupt artifact error = %v, want ErrArtifactIntegrity", err)
	}

	raw, err := os.ReadFile(logger.Path())
	if err != nil {
		t.Fatalf("read diagnostics report: %v", err)
	}
	report := string(raw)
	for _, expected := range []string{
		"Componente: catalog.tuf",
		"Operación: verify",
		"Código: tuf.online.repository_unavailable",
		"Componente: artifact",
		"Operación: resolve",
		"Código: artifact.integrity_mismatch",
		"artefacto=soptraz.test-artifact",
	} {
		if !strings.Contains(report, expected) {
			t.Errorf("combined diagnostics report missing %q: %s", expected, report)
		}
	}
	for _, sensitive := range []string{parent, managedRoot, reportDirectory, storePath, server.URL, "Service Unavailable"} {
		if strings.Contains(report, sensitive) {
			t.Errorf("combined diagnostics report exposed %q: %s", sensitive, report)
		}
	}

	if err := materializer.Close(); err != nil {
		t.Fatalf("close materializer explicitly: %v", err)
	}
	if _, err := materializer.VerifyDescriptor(context.Background(), descriptor, trustedtime.FreshBatch{}); !errors.Is(err, ErrMaterializerClosed) {
		t.Fatalf("VerifyDescriptor() after close = %v, want ErrMaterializerClosed", err)
	}
}


func TestMaterializerReopensSamePrivateRootAfterRestart(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("private materialization is deliberately unavailable on this platform")
	}

	parent := t.TempDir()
	reportDirectory := t.TempDir()
	storePath := filepath.Join(t.TempDir(), "catalog-trust.sqlite")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()

	logger, err := diagnostics.Open(reportDirectory, "materialization-restart-test")
	if err != nil {
		t.Fatalf("open diagnostics logger: %v", err)
	}
	defer func() {
		if err := logger.Close(); err != nil {
			t.Errorf("close diagnostics logger: %v", err)
		}
	}()

	store, err := sqlitetuf.Open(context.Background(), storePath)
	if err != nil {
		t.Fatalf("open TUF trust store: %v", err)
	}
	defer func() {
		if err := store.Close(); err != nil {
			t.Errorf("close TUF trust store: %v", err)
		}
	}()

	config := Config{
		ArtifactParent: parent,
		ArtifactRoot:   "managed-artifacts",
		Anchor:         materializerTestAnchor(t),
		Store:          store,
		RepositoryID:   "materialization-restart-test",
		TUF: catalog.TUFClientConfig{
			MetadataURL:               server.URL + "/metadata",
			RequestTimeout:            2 * time.Second,
			RetryCount:                1,
			AllowInsecureLoopbackHTTP: true,
		},
		TimePolicy:  materializerTestPolicy(),
		Diagnostics: logger,
	}

	first, err := New(config)
	if err != nil {
		t.Fatalf("first materializer startup: %v", err)
	}
	firstRoot := first.resolver.rootPath
	firstInfo, err := os.Stat(firstRoot)
	if err != nil {
		t.Fatalf("stat first private root: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("close first materializer: %v", err)
	}

	restarted, err := New(config)
	if err != nil {
		t.Fatalf("materializer startup after restart: %v", err)
	}
	defer func() {
		if err := restarted.Close(); err != nil {
			t.Errorf("close restarted materializer: %v", err)
		}
	}()

	if restarted.resolver.rootPath != firstRoot {
		t.Fatalf("reopened private root = %q, want original %q", restarted.resolver.rootPath, firstRoot)
	}
	secondInfo, err := os.Stat(restarted.resolver.rootPath)
	if err != nil {
		t.Fatalf("stat reopened private root: %v", err)
	}
	if !os.SameFile(firstInfo, secondInfo) {
		t.Fatal("restart replaced the existing private root instead of reopening the same filesystem object")
	}
	if err := restarted.resolver.MaterializerAvailable(); err != nil {
		t.Fatalf("reopened resolver is not materializer-capable: %v", err)
	}
}
