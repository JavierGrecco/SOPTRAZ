package catalog

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/artifact"
	"github.com/JavierGrecco/SOPTRAZ/internal/platform/trustedtime"
	"github.com/JavierGrecco/SOPTRAZ/internal/storage/sqlitetuf"
)

var (
	ErrInvalidOfflineCatalogVerifier = errors.New("configuración del verificador offline inválida")
	ErrOfflineTrustedTimeUnavailable = errors.New("no hay evidencia temporal fresca suficiente para verificar el catálogo")
	ErrOfflineCatalogChanged         = errors.New("el snapshot del catálogo cambió durante la verificación")
)

// OfflineCatalogVerifierConfig injects the independently provisioned root,
// the durable TUF trust store, a fresh authenticated time provider and an
// explicit acceptance policy. Time evidence is obtained on every call;
// persisted LastAcceptedTrustedTime is used only as an anti-rollback floor.
type OfflineCatalogVerifierConfig struct {
	Anchor         *TrustAnchor
	Store          *sqlitetuf.Store
	RepositoryID   string
	TimeProvider   trustedtime.TrustedTimeBatchProvider
	TimePolicy     trustedtime.Policy
	MaxDelegations int
}

// OfflineCatalogVerifier authenticates already-persisted TUF metadata without
// contacting the repository. It does obtain fresh time evidence from the
// configured provider, which may itself use a network (for example Roughtime).
// If that provider cannot produce fresh evidence, verification fails closed;
// cached time state and the operating-system wall clock are never fallbacks.
type OfflineCatalogVerifier struct {
	anchor         *TrustAnchor
	store          *sqlitetuf.Store
	repositoryID   string
	timeProvider   trustedtime.TrustedTimeBatchProvider
	timePolicy     trustedtime.Policy
	maxDelegations int
}

// OfflineVerifiedTarget binds an artifact v1 descriptor to a target authenticated
// from the persisted TUF generation. It is not proof that the artifact bytes are
// installed or locally present; artifact.Resolver must still verify the actual
// file before any use. ReferenceTime is the conservative upper bound accepted
// during this verification, and TrustedTimeRevision records the durable floor.
type OfflineVerifiedTarget struct {
	Target              VerifiedTarget
	RepositoryID        string
	GenerationID        int64
	Root                TrustState
	TrustedTimeRevision int64
	ReferenceTime       time.Time
}

func cloneOfflineTimePolicy(policy trustedtime.Policy) trustedtime.Policy {
	cloned := policy
	cloned.AllowedSources = append([]trustedtime.SourcePolicy(nil), policy.AllowedSources...)
	for index := range cloned.AllowedSources {
		cloned.AllowedSources[index].AllowedKeyIDs = append(
			[]string(nil),
			policy.AllowedSources[index].AllowedKeyIDs...,
		)
	}
	return cloned
}

// NewOfflineCatalogVerifier creates a verifier with explicit trust dependencies.
// It does not invent a quorum, an uncertainty tolerance, a bootstrap root or a
// default delegation limit.
func NewOfflineCatalogVerifier(config OfflineCatalogVerifierConfig) (*OfflineCatalogVerifier, error) {
	if config.Anchor == nil || config.Store == nil || config.TimeProvider == nil {
		return nil, fmt.Errorf("%w: se requieren ancla, trust store y proveedor temporal", ErrInvalidOfflineCatalogVerifier)
	}
	if config.Store.DatabasePath() == "" {
		return nil, fmt.Errorf("%w: se requiere un trust store SQLite persistente con ruta canónica", ErrInvalidOfflineCatalogVerifier)
	}
	if config.RepositoryID == "" || config.RepositoryID != strings.TrimSpace(config.RepositoryID) || len(config.RepositoryID) > 128 {
		return nil, fmt.Errorf("%w: RepositoryID inválido", ErrInvalidOfflineCatalogVerifier)
	}
	if config.MaxDelegations < 1 || config.MaxDelegations > sqlitetuf.MaxGenerationRoles {
		return nil, fmt.Errorf("%w: MaxDelegations fuera del rango admitido", ErrInvalidOfflineCatalogVerifier)
	}
	timePolicy := cloneOfflineTimePolicy(config.TimePolicy)
	if err := timePolicy.Validate(); err != nil {
		return nil, fmt.Errorf("%w: política temporal: %v", ErrInvalidOfflineCatalogVerifier, err)
	}
	if _, _, err := config.Anchor.initialRootSnapshot(); err != nil {
		return nil, fmt.Errorf("%w: bootstrap root: %v", ErrInvalidOfflineCatalogVerifier, err)
	}
	return &OfflineCatalogVerifier{
		anchor:         config.Anchor,
		store:          config.Store,
		repositoryID:   config.RepositoryID,
		timeProvider:   config.TimeProvider,
		timePolicy:     timePolicy,
		maxDelegations: config.MaxDelegations,
	}, nil
}

// VerifyDescriptor obtains a fresh batch of protocol-authenticated time
// observations, applies the configured Policy against the last accepted floor,
// atomically advances that floor, then replays the exact persisted generation
// using the accepted interval's upper bound. Repository metadata is never
// fetched. A shared OS lock excludes concurrent online refreshes for this
// repository while the snapshot and temporal decision are bound together.
func (verifier *OfflineCatalogVerifier) VerifyDescriptor(
	ctx context.Context,
	descriptor artifact.Descriptor,
) (result OfflineVerifiedTarget, returnErr error) {
	if verifier == nil || verifier.anchor == nil || verifier.store == nil || verifier.timeProvider == nil {
		return OfflineVerifiedTarget{}, ErrInvalidOfflineCatalogVerifier
	}
	if ctx == nil {
		return OfflineVerifiedTarget{}, fmt.Errorf("%w: el contexto no puede ser nil", ErrInvalidOfflineCatalogVerifier)
	}
	if err := descriptor.Validate(); err != nil {
		return OfflineVerifiedTarget{}, fmt.Errorf("%w: descriptor artifact v1: %v", ErrOfflineGenerationReplay, err)
	}

	lock, err := acquirePersistentTUFRepositoryLock(verifier.store, verifier.repositoryID)
	if err != nil {
		return OfflineVerifiedTarget{}, fmt.Errorf("adquirir exclusión del repositorio TUF: %w", err)
	}
	defer func() {
		if unlockErr := lock.Unlock(); unlockErr != nil {
			returnErr = errors.Join(returnErr, fmt.Errorf("liberar exclusión del repositorio TUF: %w", unlockErr))
			result = OfflineVerifiedTarget{}
		}
	}()

	initialSnapshot, err := verifier.store.LoadOfflineSnapshot(ctx, verifier.repositoryID)
	if err != nil {
		return OfflineVerifiedTarget{}, fmt.Errorf("%w: cargar snapshot offline: %w", ErrOfflineGenerationReplay, err)
	}

	var previous *trustedtime.AcceptedTime
	var expectedRevision int64
	if initialSnapshot.LastAcceptedTrustedTime != nil {
		state := initialSnapshot.LastAcceptedTrustedTime
		previous = &state.Accepted
		expectedRevision = state.Revision
	}

	freshBatch, err := trustedtime.ObserveFreshBatch(ctx, verifier.timeProvider)
	if err != nil {
		return OfflineVerifiedTarget{}, fmt.Errorf("%w: obtener observaciones nuevas: %w", ErrOfflineTrustedTimeUnavailable, err)
	}
	accepted, err := freshBatch.Evaluate(verifier.timePolicy, previous)
	if err != nil {
		return OfflineVerifiedTarget{}, fmt.Errorf("%w: aplicar política de aceptación al lote fresco: %w", ErrOfflineTrustedTimeUnavailable, err)
	}
	referenceTime, err := accepted.ReferenceTime()
	if err != nil {
		return OfflineVerifiedTarget{}, fmt.Errorf("%w: calcular referencia temporal aceptada: %w", ErrOfflineTrustedTimeUnavailable, err)
	}

	committedTime, err := verifier.store.CommitLastAcceptedTrustedTime(
		ctx,
		verifier.repositoryID,
		expectedRevision,
		accepted,
	)
	if err != nil {
		return OfflineVerifiedTarget{}, fmt.Errorf("%w: persistir high-water temporal: %w", ErrOfflineTrustedTimeUnavailable, err)
	}
	if committedTime.Revision != expectedRevision+1 {
		return OfflineVerifiedTarget{}, fmt.Errorf("%w: revisión temporal confirmada inesperada", ErrOfflineTrustedTimeUnavailable)
	}

	if err := ctx.Err(); err != nil {
		return OfflineVerifiedTarget{}, fmt.Errorf("%w: operación cancelada antes del replay offline: %v", ErrOfflineTrustedTimeUnavailable, err)
	}

	// Reload after committing so the returned generation and the exact temporal
	// revision used for expiry checks are observed in one SQLite read snapshot.
	snapshot, err := verifier.store.LoadOfflineSnapshot(ctx, verifier.repositoryID)
	if err != nil {
		return OfflineVerifiedTarget{}, fmt.Errorf("%w: recargar snapshot offline: %w", ErrOfflineGenerationReplay, err)
	}
	if snapshot.Generation.ID != initialSnapshot.Generation.ID ||
		snapshot.LatestRoot != initialSnapshot.LatestRoot {
		return OfflineVerifiedTarget{}, ErrOfflineCatalogChanged
	}
	if snapshot.LastAcceptedTrustedTime == nil ||
		snapshot.LastAcceptedTrustedTime.Revision != committedTime.Revision {
		return OfflineVerifiedTarget{}, fmt.Errorf("%w: %w", ErrOfflineCatalogChanged, sqlitetuf.ErrTrustedTimeStateConflict)
	}
	referenceTime, err = snapshot.LastAcceptedTrustedTime.Accepted.ReferenceTime()
	if err != nil {
		return OfflineVerifiedTarget{}, fmt.Errorf("%w: estado temporal persistido inválido: %w", ErrOfflineTrustedTimeUnavailable, err)
	}
	if !referenceTime.Equal(committedTime.Accepted.Interval.Latest) {
		return OfflineVerifiedTarget{}, fmt.Errorf("%w: el high-water leído no coincide con la decisión recién confirmada", ErrOfflineCatalogChanged)
	}

	bootstrapRootJSON, bootstrapState, err := verifier.anchor.initialRootSnapshot()
	if err != nil {
		return OfflineVerifiedTarget{}, fmt.Errorf("%w: recuperar bootstrap independiente: %w", ErrOfflineGenerationReplay, err)
	}
	replayed, err := replayOfflineTargetMetadata(
		snapshot,
		bootstrapRootJSON,
		bootstrapState,
		referenceTime,
		descriptor.RelativePath,
		verifier.maxDelegations,
	)
	if err != nil {
		return OfflineVerifiedTarget{}, err
	}
	target, err := verifySignedArtifactTarget(descriptor.RelativePath, replayed.resolution.target, descriptor)
	if err != nil {
		return OfflineVerifiedTarget{}, fmt.Errorf("%w: binding de artifact v1: %w", ErrOfflineGenerationReplay, err)
	}

	return OfflineVerifiedTarget{
		Target:       target,
		RepositoryID: verifier.repositoryID,
		GenerationID: snapshot.Generation.ID,
		Root: TrustState{
			Version: snapshot.LatestRoot.Version,
			SHA256:  snapshot.LatestRoot.SHA256,
		},
		TrustedTimeRevision: snapshot.LastAcceptedTrustedTime.Revision,
		ReferenceTime:       referenceTime,
	}, nil
}
