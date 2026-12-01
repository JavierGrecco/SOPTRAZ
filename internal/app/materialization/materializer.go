// Package materialization composes the online TUF verifier and private
// artifact resolver for one application-owned materialization workflow.
//
// The application owns the verifier and resolver created here. The caller
// retains ownership of the SQLite trust store and diagnostics recorder.
package materialization

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/JavierGrecco/SOPTRAZ/internal/diagnostics"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/artifact"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/catalog"
	"github.com/JavierGrecco/SOPTRAZ/internal/platform/trustedtime"
	"github.com/JavierGrecco/SOPTRAZ/internal/storage/sqlitetuf"
)

// DiagnosticRecorder is the shared sink injected into the catalog and artifact
// layers. A nil recorder is allowed when runtime diagnostics could not be
// opened; neither component's trust decision depends on the sink.
type DiagnosticRecorder interface {
	Record(diagnostics.Event) error
}

var (
	ErrInvalidMaterializerConfig = errors.New("configuración del materializador de aplicación inválida")
	ErrMaterializerClosed        = errors.New("materializador de aplicación cerrado")
)

// Config contains dependencies provisioned outside the materialization flow.
// Anchor is an independently pinned root; Store and Diagnostics remain owned
// by the caller and must outlive the returned Materializer.
type Config struct {
	ArtifactParent string
	ArtifactRoot   string
	Anchor         *catalog.TrustAnchor
	Store          *sqlitetuf.Store
	RepositoryID   string
	TUF            catalog.TUFClientConfig
	TimePolicy     trustedtime.Policy
	Diagnostics    DiagnosticRecorder
}

// Materializer is the application composition root for online verification
// and private target materialization. It never launches or executes artifacts.
type Materializer struct {
	mu       sync.RWMutex
	verifier *catalog.OnlineCatalogVerifier
	resolver *artifact.Resolver
	closed   bool
	closeErr error
}

// New constructs both components and injects the same diagnostic sink into
// each. The trust store and recorder are not closed by Materializer.Close.
func New(config Config) (*Materializer, error) {
	if strings.TrimSpace(config.ArtifactParent) == "" ||
		strings.TrimSpace(config.ArtifactRoot) == "" ||
		config.Anchor == nil || config.Store == nil ||
		strings.TrimSpace(config.RepositoryID) == "" {
		return nil, ErrInvalidMaterializerConfig
	}

	tufConfig := config.TUF
	tufConfig.Diagnostics = config.Diagnostics
	verifier, err := catalog.NewOnlineCatalogVerifier(catalog.OnlineCatalogVerifierConfig{
		Anchor:       config.Anchor,
		Store:        config.Store,
		RepositoryID: config.RepositoryID,
		TUF:          tufConfig,
		TimePolicy:   config.TimePolicy,
	})
	if err != nil {
		return nil, fmt.Errorf("componer verificador TUF online: %w", err)
	}

	resolver, err := artifact.OpenOrCreatePrivateResolverWithDiagnostics(
		config.ArtifactParent,
		config.ArtifactRoot,
		config.Diagnostics,
	)
	if err != nil {
		return nil, errors.Join(
			fmt.Errorf("componer raíz privada de artefactos: %w", err),
			verifier.Close(),
		)
	}

	return &Materializer{verifier: verifier, resolver: resolver}, nil
}

// VerifyDescriptor checks the target against current online TUF metadata and
// trusted time. It does not download, materialize, or execute the target.
func (materializer *Materializer) VerifyDescriptor(
	ctx context.Context,
	descriptor artifact.Descriptor,
	freshBatch trustedtime.FreshBatch,
) (catalog.OnlineVerifiedTarget, error) {
	if materializer == nil {
		return catalog.OnlineVerifiedTarget{}, ErrMaterializerClosed
	}
	materializer.mu.RLock()
	defer materializer.mu.RUnlock()
	if materializer.closed || materializer.verifier == nil {
		return catalog.OnlineVerifiedTarget{}, ErrMaterializerClosed
	}
	return materializer.verifier.VerifyDescriptor(ctx, descriptor, freshBatch)
}

// DownloadAndMaterializeTarget requires a one-use FreshBatch. The returned
// opaque artifact is evidence only; it is not an execution capability.
func (materializer *Materializer) DownloadAndMaterializeTarget(
	ctx context.Context,
	descriptor artifact.Descriptor,
	freshBatch trustedtime.FreshBatch,
) (catalog.TrustedOnlineMaterializedArtifact, error) {
	if materializer == nil {
		return catalog.TrustedOnlineMaterializedArtifact{}, ErrMaterializerClosed
	}
	materializer.mu.RLock()
	defer materializer.mu.RUnlock()
	if materializer.closed || materializer.verifier == nil || materializer.resolver == nil {
		return catalog.TrustedOnlineMaterializedArtifact{}, ErrMaterializerClosed
	}
	return materializer.verifier.DownloadAndMaterializeTarget(ctx, descriptor, freshBatch, materializer.resolver)
}

// Close waits for in-flight operations and releases the verifier and resolver.
// It intentionally leaves the caller-owned trust store and diagnostics logger
// open for the rest of the application runtime.
func (materializer *Materializer) Close() error {
	if materializer == nil {
		return nil
	}
	materializer.mu.Lock()
	defer materializer.mu.Unlock()
	if materializer.closed {
		return materializer.closeErr
	}
	materializer.closed = true
	if materializer.verifier != nil {
		materializer.closeErr = errors.Join(materializer.closeErr, materializer.verifier.Close())
	}
	if materializer.resolver != nil {
		materializer.closeErr = errors.Join(materializer.closeErr, materializer.resolver.Close())
	}
	return materializer.closeErr
}
