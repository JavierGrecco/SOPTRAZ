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
		recordCompositionFailure(config.Diagnostics, err)
		return nil, fmt.Errorf("componer verificador TUF online: %w", err)
	}

	resolver, err := artifact.OpenOrCreatePrivateResolverWithDiagnostics(
		config.ArtifactParent,
		config.ArtifactRoot,
		config.Diagnostics,
	)
	if err != nil {
		recordCompositionFailure(config.Diagnostics, err)
		return nil, errors.Join(
			fmt.Errorf("componer raíz privada de artefactos: %w", err),
			verifier.Close(),
		)
	}

	return &Materializer{verifier: verifier, resolver: resolver}, nil
}


func recordCompositionFailure(recorder DiagnosticRecorder, err error) {
	if recorder == nil || err == nil {
		return
	}

	event := diagnostics.Event{
		Severity:  diagnostics.SeverityError,
		Component: "materialization",
		Operation: "compose",
		Code:      "materialization.compose.failed",
		Message:   "No se pudo inicializar el flujo privado de artefactos verificados.",
		Cause:     "fallo durante la composición de componentes",
	}
	switch {
	case errors.Is(err, artifact.ErrManagedRootInvalid):
		event.Severity = diagnostics.SeverityCritical
		event.Component = "artifact"
		event.Operation = "open_root"
		event.Code = "artifact.materialize.root_rejected"
		event.Message = "La raíz privada existente no conserva el marcador, el árbol o los permisos requeridos."
		event.Cause = "falló la validación de la raíz privada administrada"
	case errors.Is(err, sqlitetuf.ErrRepositoryConflict):
		event.Severity = diagnostics.SeverityCritical
		event.Component = "catalog.tuf"
		event.Operation = "bootstrap"
		event.Code = "tuf.repository.binding_conflict"
		event.Message = "La configuración persistida del repositorio TUF no coincide con el ancla o el origen configurado."
		event.Cause = "conflicto con el vínculo de confianza TUF persistido"
	case errors.Is(err, sqlitetuf.ErrCorruptTrustStore):
		event.Severity = diagnostics.SeverityCritical
		event.Component = "catalog.tuf"
		event.Operation = "bootstrap"
		event.Code = "tuf.repository.store_corrupt"
		event.Message = "El almacén local de confianza TUF no superó las comprobaciones de integridad."
		event.Cause = "falló la validación del almacén de confianza local"
	case errors.Is(err, artifact.ErrArtifactMaterializerUnavailable):
		// Windows and unaudited platforms intentionally fail closed. Their
		// known lack of a materializer is a capability boundary, not an
		// incident worth writing on every normal startup.
		if platform := artifact.CurrentPlatform().OS; platform != "linux" && platform != "darwin" {
			return
		}
		event.Component = "artifact"
		event.Operation = "open_root"
		event.Code = "artifact.materialize.storage_unavailable"
		event.Message = "El filesystem o el directorio padre no permite verificar una raíz privada segura."
		event.Cause = "no se pudo verificar el almacenamiento privado"
	case errors.Is(err, sqlitetuf.ErrInvalidTrustStore), errors.Is(err, sqlitetuf.ErrSchemaTooNew):
		event.Component = "catalog.tuf"
		event.Operation = "bootstrap"
		event.Code = "tuf.repository.store_unavailable"
		event.Message = "No se pudo abrir o preparar el almacén local de confianza TUF."
		event.Cause = "falló la apertura del almacén de confianza local"
	case errors.Is(err, catalog.ErrInvalidOnlineCatalogVerifier):
		event.Component = "catalog.tuf"
		event.Operation = "bootstrap"
		event.Code = "tuf.online.bootstrap_failed"
		event.Message = "No se pudo inicializar la configuración del verificador TUF online."
		event.Cause = "falló la validación de configuración o del ancla TUF"
	}

	_ = recorder.Record(event)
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
