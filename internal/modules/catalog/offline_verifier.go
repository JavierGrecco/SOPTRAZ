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
// durable TUF trust store, and explicit acceptance policy. A FreshBatch is
// supplied separately to each verification; this verifier has no provider.
type OfflineCatalogVerifierConfig struct {
	Anchor         *TrustAnchor
	Store          *sqlitetuf.Store
	RepositoryID   string
	TimePolicy     trustedtime.Policy
	MaxDelegations int
}

// OfflineCatalogVerifier authenticates persisted TUF metadata using only
// local storage and a single-use FreshBatch obtained by the caller from a
// protocol provider. This type has no provider dependency and performs no
// HTTP, DNS or socket I/O. Cached time state and the OS wall clock are not
// fallbacks when a FreshBatch is unavailable.
type OfflineCatalogVerifier struct {
	anchor         *TrustAnchor
	store          *sqlitetuf.Store
	repositoryID   string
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
	if config.Anchor == nil || config.Store == nil {
		return nil, fmt.Errorf("%w: se requieren ancla y trust store", ErrInvalidOfflineCatalogVerifier)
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
		timePolicy:     timePolicy,
		maxDelegations: config.MaxDelegations,
	}, nil
}

// VerifyDescriptor consumes one FreshBatch previously obtained by the caller
// from a configured time provider. FreshBatch ages its conservative upper
// bound using process-monotonic elapsed time and is single-use. This method
// performs no network I/O: it applies Policy, persists the accepted high-water,
// and replays the local generation under one fixed reference time. A shared
// OS lock excludes concurrent online refreshes during the local operation.
func (verifier *OfflineCatalogVerifier) VerifyDescriptor(
	ctx context.Context,
	descriptor artifact.Descriptor,
	freshBatch trustedtime.FreshBatch,
) (result OfflineVerifiedTarget, returnErr error) {
	if verifier == nil || verifier.anchor == nil || verifier.store == nil {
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
