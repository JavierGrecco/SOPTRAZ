package catalog

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/diagnostics"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/artifact"
	"github.com/JavierGrecco/SOPTRAZ/internal/platform/trustedtime"
	"github.com/JavierGrecco/SOPTRAZ/internal/storage/sqlitetuf"
	"github.com/theupdateframework/go-tuf/v2/metadata"
	"github.com/theupdateframework/go-tuf/v2/metadata/trustedmetadata"
)

var (
	ErrInvalidOnlineCatalogVerifier = errors.New("configuración del verificador TUF online inválida")
	ErrOnlineTrustedTimeUnavailable = errors.New("no se pudo aceptar tiempo confiable para TUF online")
	ErrOnlineCatalogVerification    = errors.New("no se pudo verificar el catálogo TUF online")
	ErrOnlineTargetChanged          = errors.New("el target TUF online cambió desde la materialización")
)

// OnlineCatalogVerifierConfig composes a pinned TUF root, durable repository
// trust store, explicit trusted-time policy and bounded repository endpoints.
// It intentionally does not construct go-tuf's Updater: v2.6.0 exposes only
// UnsafeSetRefTime on Updater, which its API documents for tests only.
type OnlineCatalogVerifierConfig struct {
	Anchor       *TrustAnchor
	Store        *sqlitetuf.Store
	RepositoryID string
	TUF          TUFClientConfig
	TimePolicy   trustedtime.Policy
}

// OnlineCatalogVerifier authenticates fresh online metadata with the exact
// upper bound accepted from FreshBatch, persists that time high-water and the
// TUF generation, and optionally materializes a verified target. Each
// operation holds the repository OS lock so root/time/generation state cannot
// be mixed with another SOPTRAZ writer.
type OnlineCatalogVerifier struct {
	anchor            *TrustAnchor
	store             *sqlitetuf.Store
	repositoryID      string
	metadataURL       string
	metadataBaseURL   string
	targetsURL        string
	bootstrapRootJSON []byte
	bootstrapState    sqlitetuf.RootState
	requestTimeout    time.Duration
	retryCount        uint
	retryInterval     time.Duration
	maxRootRotate     int64
	maxDelegations    int
	timePolicy        trustedtime.Policy
	httpClient        *http.Client
	diagnostics       TUFDiagnosticRecorder
}

// TrustedOnlineProvenance identifies the durable trust state and the exact
// accepted time bound used for this online metadata decision. It is provenance,
// not a launch authorization or a guarantee that the decision remains fresh.
type TrustedOnlineProvenance struct {
	RepositoryID        string
	GenerationID        int64
	Root                TrustState
	TrustedTimeRevision int64
	ReferenceTime       time.Time
}

// OnlineVerifiedTarget is opaque evidence that a descriptor matched a freshly
// downloaded TUF target after FreshBatch acceptance and durable high-water
// commit. It contains no installed-file claim.
type OnlineVerifiedTarget struct {
	target     VerifiedTarget
	descriptor artifact.Descriptor
	provenance TrustedOnlineProvenance
}

func (verified OnlineVerifiedTarget) Metadata() VerifiedTarget {
	return cloneVerifiedTarget(verified.target)
}

func (verified OnlineVerifiedTarget) Descriptor() artifact.Descriptor {
	return verified.descriptor
}

func (verified OnlineVerifiedTarget) Provenance() TrustedOnlineProvenance {
	return verified.provenance
}

// TrustedOnlineMaterializedArtifact binds the online TUF evidence to bytes
// materialized in the private artifact root and to the same filesystem object.
type TrustedOnlineMaterializedArtifact struct {
	verifier   *OnlineCatalogVerifier
	resolver   *artifact.Resolver
	target     VerifiedTarget
	descriptor artifact.Descriptor
	installed  artifact.ResolvedArtifact
	provenance TrustedOnlineProvenance
}

func (verified TrustedOnlineMaterializedArtifact) Metadata() VerifiedTarget {
	return cloneVerifiedTarget(verified.target)
}

func (verified TrustedOnlineMaterializedArtifact) InstalledArtifact() artifact.ResolvedArtifact {
	return verified.installed
}

func (verified TrustedOnlineMaterializedArtifact) Provenance() TrustedOnlineProvenance {
	return verified.provenance
}

// Revalidate requires a new, single-use FreshBatch. It re-downloads and
// authenticates the current metadata at the accepted reference time, persists
// the new time high-water/generation, compares the complete target hash set,
// and revalidates the same installed file object.
func (verified TrustedOnlineMaterializedArtifact) Revalidate(
	ctx context.Context,
	freshBatch trustedtime.FreshBatch,
) (TrustedOnlineMaterializedArtifact, error) {
	if verified.verifier == nil || verified.resolver == nil ||
		verified.descriptor.Validate() != nil ||
		verified.installed.Descriptor != verified.descriptor {
		return TrustedOnlineMaterializedArtifact{}, ErrOnlineTargetChanged
	}
	current, err := verified.verifier.VerifyDescriptor(ctx, verified.descriptor, freshBatch)
	if err != nil {
		return TrustedOnlineMaterializedArtifact{}, err
	}
	if !sameVerifiedTarget(current.target, verified.target) {
		verified.verifier.recordOperationFailure("revalidate", verified.descriptor, ErrOnlineTargetChanged)
		return TrustedOnlineMaterializedArtifact{}, ErrOnlineTargetChanged
	}
	installed, err := verified.resolver.RevalidateWithHashes(
		verified.installed,
		current.target.contentHashes(),
	)
	if err != nil {
		return TrustedOnlineMaterializedArtifact{}, fmt.Errorf("revalidar bytes e identidad del target TUF online: %w", err)
	}
	return TrustedOnlineMaterializedArtifact{
		verifier:   verified.verifier,
		resolver:   verified.resolver,
		target:     cloneVerifiedTarget(current.target),
		descriptor: verified.descriptor,
		installed:  installed,
		provenance: current.provenance,
	}, nil
}

type onlineMetadataVerification struct {
	targetFiles        *metadata.TargetFiles
	target             VerifiedTarget
	provenance         TrustedOnlineProvenance
	fetcher            *contextBoundTUFHttpFetcher
	consistentSnapshot bool
}

type onlineFetchedMetadata struct {
	rootCandidates []capturedRootMetadata
	timestamp      []byte
	snapshot       []byte
	topTargets     []byte
	roleBytes      map[string][]byte
	roleValues     map[string]*metadata.Metadata[metadata.TargetsType]
	prefetched     targetPathResolution
}

// NewOnlineCatalogVerifier creates a trusted-time-aware online verifier.
// Metadata and target bytes are fetched without caching a second executable
// copy. The caller supplies a fresh batch per operation; this constructor does
// not contact the repository or consume temporal evidence.
func NewOnlineCatalogVerifier(config OnlineCatalogVerifierConfig) (*OnlineCatalogVerifier, error) {
	if config.Anchor == nil || config.Store == nil {
		return nil, fmt.Errorf("%w: se requieren ancla y trust store", ErrInvalidOnlineCatalogVerifier)
	}
	if config.Store.DatabasePath() == "" {
		return nil, fmt.Errorf("%w: se requiere un trust store SQLite persistente con ruta canónica", ErrInvalidOnlineCatalogVerifier)
	}
	if config.RepositoryID == "" || config.RepositoryID != strings.TrimSpace(config.RepositoryID) || len(config.RepositoryID) > 128 {
		return nil, fmt.Errorf("%w: RepositoryID inválido", ErrInvalidOnlineCatalogVerifier)
	}
	if err := config.TimePolicy.Validate(); err != nil {
		return nil, fmt.Errorf("%w: política temporal: %v", ErrInvalidOnlineCatalogVerifier, err)
	}
	if err := validateRepositoryURL(config.TUF.MetadataURL, config.TUF.AllowInsecureLoopbackHTTP); err != nil {
		return nil, fmt.Errorf("%w: MetadataURL: %v", ErrInvalidOnlineCatalogVerifier, err)
	}
	targetsURL := config.TUF.TargetsURL
	if targetsURL == "" {
		var err error
		targetsURL, err = url.JoinPath(config.TUF.MetadataURL, "targets")
		if err != nil {
			return nil, fmt.Errorf("%w: construir TargetsURL: %v", ErrInvalidOnlineCatalogVerifier, err)
		}
	}
	if err := validateRepositoryURL(targetsURL, config.TUF.AllowInsecureLoopbackHTTP); err != nil {
		return nil, fmt.Errorf("%w: TargetsURL: %v", ErrInvalidOnlineCatalogVerifier, err)
	}

	requestTimeout := config.TUF.RequestTimeout
	if requestTimeout == 0 {
		requestTimeout = 15 * time.Second
	}
	if requestTimeout < time.Second || requestTimeout > 2*time.Minute {
		return nil, fmt.Errorf("%w: RequestTimeout debe estar entre 1s y 2m", ErrInvalidOnlineCatalogVerifier)
	}
	retryCount := config.TUF.RetryCount
	if retryCount == 0 {
		retryCount = 1
	}
	if retryCount > 3 {
		return nil, fmt.Errorf("%w: RetryCount no puede superar 3 intentos", ErrInvalidOnlineCatalogVerifier)
	}
	if config.TUF.RetryInterval < 0 || config.TUF.RetryInterval > 5*time.Second {
		return nil, fmt.Errorf("%w: RetryInterval debe estar entre 0 y 5s", ErrInvalidOnlineCatalogVerifier)
	}
	maxRootRotations := config.TUF.MaxRootRotations
	if maxRootRotations == 0 {
		maxRootRotations = 32
	}
	if maxRootRotations < 1 || maxRootRotations > 256 {
		return nil, fmt.Errorf("%w: MaxRootRotations debe estar entre 1 y 256", ErrInvalidOnlineCatalogVerifier)
	}
	maxDelegations := config.TUF.MaxDelegations
	if maxDelegations == 0 {
		maxDelegations = 32
	}
	if maxDelegations < 1 || maxDelegations > 128 {
		return nil, fmt.Errorf("%w: MaxDelegations debe estar entre 1 y 128", ErrInvalidOnlineCatalogVerifier)
	}

	bootstrapJSON, bootstrapState, err := config.Anchor.initialRootSnapshot()
	if err != nil {
		return nil, fmt.Errorf("%w: bootstrap root: %v", ErrInvalidOnlineCatalogVerifier, err)
	}
	registerCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := config.Store.RegisterRepository(registerCtx, sqlitetuf.RepositoryConfig{
		ID:            config.RepositoryID,
		MetadataURL:   config.TUF.MetadataURL,
		AnchorVersion: bootstrapState.Version,
		AnchorSHA256:  bootstrapState.SHA256,
	}); err != nil {
		return nil, fmt.Errorf("%w: registrar pin del repositorio: %w", ErrInvalidOnlineCatalogVerifier, err)
	}

	return &OnlineCatalogVerifier{
		anchor:            config.Anchor,
		store:             config.Store,
		repositoryID:      config.RepositoryID,
		metadataURL:       config.TUF.MetadataURL,
		metadataBaseURL:   strings.TrimRight(config.TUF.MetadataURL, "/"),
		targetsURL:        strings.TrimRight(targetsURL, "/"),
		bootstrapRootJSON: append([]byte(nil), bootstrapJSON...),
		bootstrapState:    sqlitetuf.RootState{Version: bootstrapState.Version, SHA256: bootstrapState.SHA256},
		requestTimeout:    requestTimeout,
		retryCount:        retryCount,
		retryInterval:     config.TUF.RetryInterval,
		maxRootRotate:     maxRootRotations,
		maxDelegations:    maxDelegations,
		timePolicy:        cloneOfflineTimePolicy(config.TimePolicy),
		httpClient: &http.Client{
			Timeout: requestTimeout,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		diagnostics: config.TUF.Diagnostics,
	}, nil
}

// Close closes idle HTTP connections. The SQLite store remains caller-owned.
func (verifier *OnlineCatalogVerifier) Close() error {
	if verifier == nil {
		return nil
	}
	if verifier.httpClient != nil {
		verifier.httpClient.CloseIdleConnections()
	}
	return nil
}

// VerifyDescriptor obtains and verifies fresh online metadata at the accepted
// trusted-time reference. FreshBatch is consumed only after repository network
// fetches finish, so protocol latency and metadata download time are included
// in the suspend-aware age applied by FreshBatch.Evaluate.
func (verifier *OnlineCatalogVerifier) VerifyDescriptor(
	ctx context.Context,
	descriptor artifact.Descriptor,
	freshBatch trustedtime.FreshBatch,
) (result OnlineVerifiedTarget, returnErr error) {
	defer func() {
		if returnErr != nil {
			verifier.recordOperationFailure("verify", descriptor, returnErr)
		}
	}()
	if verifier == nil || verifier.anchor == nil || verifier.store == nil {
		return OnlineVerifiedTarget{}, ErrInvalidOnlineCatalogVerifier
	}
	if ctx == nil {
		return OnlineVerifiedTarget{}, fmt.Errorf("%w: contexto ausente", ErrInvalidOnlineCatalogVerifier)
	}
	if err := descriptor.Validate(); err != nil {
		return OnlineVerifiedTarget{}, fmt.Errorf("%w: descriptor artifact v1: %w", ErrInvalidTargetDescriptor, err)
	}
	lock, err := acquirePersistentTUFRepositoryLock(verifier.store, verifier.repositoryID)
	if err != nil {
		return OnlineVerifiedTarget{}, fmt.Errorf("adquirir exclusión del repositorio TUF online: %w", err)
	}
	defer func() {
		if unlockErr := lock.Unlock(); unlockErr != nil {
			returnErr = errors.Join(returnErr, fmt.Errorf("liberar exclusión del repositorio TUF online: %w", unlockErr))
			result = OnlineVerifiedTarget{}
		}
	}()

	verification, err := verifier.verifyDescriptorLocked(ctx, descriptor, freshBatch)
	if err != nil {
		return OnlineVerifiedTarget{}, err
	}
	return OnlineVerifiedTarget{
		target:     cloneVerifiedTarget(verification.target),
		descriptor: descriptor,
		provenance: verification.provenance,
	}, nil
}

// DownloadAndMaterializeTarget verifies the online target with FreshBatch,
// downloads the exact consistent-snapshot path, verifies every signed TUF
// hash, and publishes only through the private artifact resolver.
func (verifier *OnlineCatalogVerifier) DownloadAndMaterializeTarget(
	ctx context.Context,
	descriptor artifact.Descriptor,
	freshBatch trustedtime.FreshBatch,
	resolver *artifact.Resolver,
) (result TrustedOnlineMaterializedArtifact, returnErr error) {
	defer func() {
		if returnErr != nil {
			verifier.recordOperationFailure("download_materialize", descriptor, returnErr)
		}
	}()
	if verifier == nil || verifier.anchor == nil || verifier.store == nil {
		return TrustedOnlineMaterializedArtifact{}, ErrInvalidOnlineCatalogVerifier
	}
	if ctx == nil {
		return TrustedOnlineMaterializedArtifact{}, fmt.Errorf("%w: contexto ausente", ErrInvalidOnlineCatalogVerifier)
	}
	if err := descriptor.Validate(); err != nil {
		return TrustedOnlineMaterializedArtifact{}, fmt.Errorf("%w: descriptor artifact v1: %w", ErrInvalidTargetDescriptor, err)
	}
	if resolver == nil {
		return TrustedOnlineMaterializedArtifact{}, ErrOfflineInstalledArtifactResolverUnavailable
	}
	if err := resolver.MaterializerAvailable(); err != nil {
		return TrustedOnlineMaterializedArtifact{}, fmt.Errorf("materializador privado no disponible: %w", err)
	}

	lock, err := acquirePersistentTUFRepositoryLock(verifier.store, verifier.repositoryID)
	if err != nil {
		return TrustedOnlineMaterializedArtifact{}, fmt.Errorf("adquirir exclusión del repositorio TUF online: %w", err)
	}
	defer func() {
		if unlockErr := lock.Unlock(); unlockErr != nil {
			returnErr = errors.Join(returnErr, fmt.Errorf("liberar exclusión del repositorio TUF online: %w", unlockErr))
			result = TrustedOnlineMaterializedArtifact{}
		}
	}()

	verification, err := verifier.verifyDescriptorLocked(ctx, descriptor, freshBatch)
	if err != nil {
		return TrustedOnlineMaterializedArtifact{}, err
	}
	targetURL, err := verifier.targetURL(descriptor.RelativePath, verification.targetFiles, verification.consistentSnapshot)
	if err != nil {
		return TrustedOnlineMaterializedArtifact{}, err
	}
	// go-tuf's Fetcher API returns []byte: MaxTargetBytes limits payload length,
	// not total process memory. Keep the official signed length/hash validation below.
	targetBytes, err := verification.fetcher.DownloadFile(targetURL, verification.targetFiles.Length, 0)
	if err != nil {
		return TrustedOnlineMaterializedArtifact{}, fmt.Errorf("descargar target TUF bajo metadata temporal autenticada: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return TrustedOnlineMaterializedArtifact{}, err
	}
	if err := verification.targetFiles.VerifyLengthHashes(targetBytes); err != nil {
		return TrustedOnlineMaterializedArtifact{}, fmt.Errorf("%w: validar todos los hashes TUF del target: %w", ErrInvalidTarget, err)
	}
	verifiedSource, err := newVerifiedTargetReader(bytes.NewReader(targetBytes), verification.target)
	if err != nil {
		return TrustedOnlineMaterializedArtifact{}, fmt.Errorf("preparar verificación completa del target: %w", err)
	}
	installed, err := resolver.Materialize(ctx, descriptor, verifiedSource)
	if err != nil {
		return TrustedOnlineMaterializedArtifact{}, fmt.Errorf("materializar target online en raíz privada: %w", err)
	}
	revalidated, err := resolver.RevalidateWithHashes(installed, verification.target.contentHashes())
	if err != nil {
		return TrustedOnlineMaterializedArtifact{}, fmt.Errorf("revalidar target online publicado: %w", err)
	}
	return TrustedOnlineMaterializedArtifact{
		verifier:   verifier,
		resolver:   resolver,
		target:     cloneVerifiedTarget(verification.target),
		descriptor: descriptor,
		installed:  revalidated,
		provenance: verification.provenance,
	}, nil
}

// recordOperationFailure emits one bounded, redacted incident for an online
// catalog operation. Expected caller input errors and cancellation stay quiet;
// private-resolver failures are already recorded by the artifact component.
func (verifier *OnlineCatalogVerifier) recordOperationFailure(
	operation string,
	descriptor artifact.Descriptor,
	err error,
) {
	if verifier == nil || verifier.diagnostics == nil || err == nil {
		return
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, ErrInvalidOnlineCatalogVerifier) ||
		errors.Is(err, ErrInvalidTargetDescriptor) ||
		errors.Is(err, artifact.ErrInvalidDescriptor) ||
		errors.Is(err, artifact.ErrUnsupportedPlatform) ||
		errors.Is(err, artifact.ErrArtifactAlreadyInstalled) ||
		errors.Is(err, artifact.ErrArtifactIntegrity) ||
		errors.Is(err, artifact.ErrArtifactIdentityChanged) ||
		errors.Is(err, artifact.ErrArtifactPath) ||
		errors.Is(err, artifact.ErrManagedRootInvalid) ||
		errors.Is(err, artifact.ErrArtifactMaterializerUnavailable) ||
		errors.Is(err, artifact.ErrResolverClosed) ||
		errors.Is(err, ErrOfflineInstalledArtifactResolverUnavailable) {
		return
	}

	severity := diagnostics.SeverityError
	code := "tuf.online.operation_failed"
	message := "No se pudo completar la operación TUF online."

	var httpDownloadErr *metadata.ErrDownloadHTTP
	if errors.As(err, &httpDownloadErr) {
		code = "tuf.online.repository_unavailable"
		message = "No se pudo obtener metadata del repositorio TUF."
	} else {
		switch {
		case errors.Is(err, ErrMetadataExpiredAtOrBefore):
			severity = diagnostics.SeverityCritical
			code = "tuf.online.metadata_expired"
			message = "La metadata TUF venció o alcanzó el límite de expiración aceptado."
		case errors.Is(err, ErrOnlineCatalogVerification):
			severity = diagnostics.SeverityCritical
			code = "tuf.online.verification_rejected"
			message = "La cadena de confianza o el binding del catálogo TUF fue rechazado."
		case errors.Is(err, ErrOnlineTargetChanged):
			severity = diagnostics.SeverityCritical
			code = "tuf.online.target_changed"
			message = "El target TUF cambió respecto de la evidencia materializada."
		case errors.Is(err, ErrOnlineTrustedTimeUnavailable):
			code = "tuf.online.trusted_time_unavailable"
			message = "No se pudo aceptar o persistir tiempo confiable para la operación TUF."
		}
	}

	cause := "fallo durante la operación TUF online"
	if descriptor.Validate() == nil {
		cause = "artefacto=" + descriptor.ID
	}
	recordTUFDiagnostic(verifier.diagnostics, severity, code, operation, message, cause)
}

func (verifier *OnlineCatalogVerifier) verifyDescriptorLocked(
	ctx context.Context,
	descriptor artifact.Descriptor,
	freshBatch trustedtime.FreshBatch,
) (onlineMetadataVerification, error) {
	if err := ctx.Err(); err != nil {
		return onlineMetadataVerification{}, err
	}
	if err := verifier.store.RegisterRepository(ctx, sqlitetuf.RepositoryConfig{
		ID:            verifier.repositoryID,
		MetadataURL:   verifier.metadataURL,
		AnchorVersion: verifier.bootstrapState.Version,
		AnchorSHA256:  verifier.bootstrapState.SHA256,
	}); err != nil {
		return onlineMetadataVerification{}, fmt.Errorf("%w: validar identidad persistida del repositorio: %w", ErrOnlineCatalogVerification, err)
	}

	rootRecords, latestRootState, err := verifier.store.LoadRootChain(ctx, verifier.repositoryID)
	if err != nil {
		return onlineMetadataVerification{}, fmt.Errorf("%w: cargar root-chain persistida: %w", ErrOnlineCatalogVerification, err)
	}
	latestRootJSON, replayedRoot, err := replayStoredRootChain(
		verifier.bootstrapRootJSON,
		TrustState{Version: verifier.bootstrapState.Version, SHA256: verifier.bootstrapState.SHA256},
		rootRecords,
	)
	if err != nil {
		return onlineMetadataVerification{}, fmt.Errorf("%w: replay de root-chain: %w", ErrOnlineCatalogVerification, err)
	}
	if replayedRoot.Version != latestRootState.Version || replayedRoot.SHA256 != latestRootState.SHA256 {
		return onlineMetadataVerification{}, fmt.Errorf("%w: high-water root no coincide con root-chain", ErrOnlineCatalogVerification)
	}

	previousState, err := verifier.store.LoadLastAcceptedTrustedTime(ctx, verifier.repositoryID)
	if err != nil {
		return onlineMetadataVerification{}, fmt.Errorf("%w: cargar high-water temporal: %w", ErrOnlineTrustedTimeUnavailable, err)
	}
	var previous *trustedtime.AcceptedTime
	var expectedTimeRevision int64
	if previousState != nil {
		accepted := previousState.Accepted
		previous = &accepted
		expectedTimeRevision = previousState.Revision
	}

	fetcher, err := verifier.newContextFetcher(ctx)
	if err != nil {
		return onlineMetadataVerification{}, err
	}
	fetched, err := verifier.fetchRepositoryMetadata(ctx, fetcher, latestRootJSON, latestRootState, descriptor.RelativePath)
	if err != nil {
		return onlineMetadataVerification{}, err
	}
	if err := ctx.Err(); err != nil {
		return onlineMetadataVerification{}, err
	}

	accepted, err := freshBatch.Evaluate(verifier.timePolicy, previous)
	if err != nil {
		return onlineMetadataVerification{}, fmt.Errorf("%w: aceptar FreshBatch: %w", ErrOnlineTrustedTimeUnavailable, err)
	}
	referenceTime, err := accepted.ReferenceTime()
	if err != nil {
		return onlineMetadataVerification{}, fmt.Errorf("%w: calcular ReferenceTime: %w", ErrOnlineTrustedTimeUnavailable, err)
	}
	persistCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	committedTime, err := verifier.store.CommitLastAcceptedTrustedTime(
		persistCtx,
		verifier.repositoryID,
		expectedTimeRevision,
		accepted,
	)
	cancel()
	if err != nil {
		return onlineMetadataVerification{}, fmt.Errorf("%w: persistir high-water temporal: %w", ErrOnlineTrustedTimeUnavailable, err)
	}
	if committedTime.Revision != expectedTimeRevision+1 {
		return onlineMetadataVerification{}, fmt.Errorf("%w: revisión temporal inesperada", ErrOnlineTrustedTimeUnavailable)
	}
	reloadedTime, err := verifier.store.LoadLastAcceptedTrustedTime(ctx, verifier.repositoryID)
	if err != nil || reloadedTime == nil ||
		reloadedTime.Revision != committedTime.Revision ||
		!reloadedTime.Accepted.Interval.Latest.Equal(referenceTime) {
		if err == nil {
			err = sqlitetuf.ErrTrustedTimeStateConflict
		}
		return onlineMetadataVerification{}, fmt.Errorf("%w: releer high-water recién confirmado: %w", ErrOnlineTrustedTimeUnavailable, err)
	}

	verifiedRoots, finalRootJSON, finalRootState, rootErr := verifyCapturedRootRotations(
		latestRootJSON,
		TrustState{Version: latestRootState.Version, SHA256: latestRootState.SHA256},
		fetched.rootCandidates,
	)
	if len(verifiedRoots) > 0 {
		rootCtx, rootCancel := context.WithTimeout(ctx, 10*time.Second)
		committedRoot, commitErr := verifier.store.CommitVerifiedRoots(
			rootCtx,
			verifier.repositoryID,
			sqlitetuf.RootState{Version: latestRootState.Version, SHA256: latestRootState.SHA256},
			verifiedRoots,
		)
		rootCancel()
		if commitErr != nil {
			return onlineMetadataVerification{}, fmt.Errorf("%w: persistir root rotations verificadas: %w", ErrOnlineCatalogVerification, commitErr)
		}
		if committedRoot.Version != finalRootState.Version || committedRoot.SHA256 != finalRootState.SHA256 {
			return onlineMetadataVerification{}, fmt.Errorf("%w: estado de root confirmado inesperado", ErrOnlineCatalogVerification)
		}
	}
	if rootErr != nil {
		return onlineMetadataVerification{}, fmt.Errorf("%w: validar root rotations: %w", ErrOnlineCatalogVerification, rootErr)
	}

	trusted, err := trustedmetadata.New(finalRootJSON)
	if err != nil {
		return onlineMetadataVerification{}, fmt.Errorf("%w: abrir root online verificada: %w", ErrOnlineCatalogVerification, err)
	}
	trusted.RefTime = referenceTime.UTC().Round(0)
	if err := rejectMetadataExpiryAtOrBefore(metadata.ROOT, trusted.Root.Signed.Expires, referenceTime); err != nil {
		return onlineMetadataVerification{}, fmt.Errorf("%w: %w", ErrMetadataExpiredAtOrBefore, err)
	}

	timestamp, err := metadata.Timestamp().FromBytes(fetched.timestamp)
	if err != nil {
		return onlineMetadataVerification{}, fmt.Errorf("%w: analizar timestamp: %w", ErrOnlineCatalogVerification, err)
	}
	if err := rejectMetadataExpiryAtOrBefore(metadata.TIMESTAMP, timestamp.Signed.Expires, referenceTime); err != nil {
		return onlineMetadataVerification{}, fmt.Errorf("%w: %w", ErrMetadataExpiredAtOrBefore, err)
	}
	if _, err := trusted.UpdateTimestamp(fetched.timestamp); err != nil {
		return onlineMetadataVerification{}, fmt.Errorf("%w: verificar timestamp bajo trusted ReferenceTime: %w", ErrOnlineCatalogVerification, err)
	}

	snapshot, err := metadata.Snapshot().FromBytes(fetched.snapshot)
	if err != nil {
		return onlineMetadataVerification{}, fmt.Errorf("%w: analizar snapshot: %w", ErrOnlineCatalogVerification, err)
	}
	if err := rejectMetadataExpiryAtOrBefore(metadata.SNAPSHOT, snapshot.Signed.Expires, referenceTime); err != nil {
		return onlineMetadataVerification{}, fmt.Errorf("%w: %w", ErrMetadataExpiredAtOrBefore, err)
	}
	if _, err := trusted.UpdateSnapshot(fetched.snapshot, false); err != nil {
		return onlineMetadataVerification{}, fmt.Errorf("%w: verificar snapshot bajo trusted ReferenceTime: %w", ErrOnlineCatalogVerification, err)
	}

	topTargets, err := metadata.Targets().FromBytes(fetched.topTargets)
	if err != nil {
		return onlineMetadataVerification{}, fmt.Errorf("%w: analizar targets top-level: %w", ErrOnlineCatalogVerification, err)
	}
	if err := rejectMetadataExpiryAtOrBefore(metadata.TARGETS, topTargets.Signed.Expires, referenceTime); err != nil {
		return onlineMetadataVerification{}, fmt.Errorf("%w: %w", ErrMetadataExpiredAtOrBefore, err)
	}
	if _, err := trusted.UpdateTargets(fetched.topTargets); err != nil {
		return onlineMetadataVerification{}, fmt.Errorf("%w: verificar targets top-level: %w", ErrOnlineCatalogVerification, err)
	}

	trustedResolution, err := resolveTargetPath(
		descriptor.RelativePath,
		verifier.maxDelegations,
		func(roleName, parentRole string) (*metadata.Metadata[metadata.TargetsType], error) {
			if roleName == metadata.TARGETS {
				if parentRole != metadata.ROOT || trusted.Targets[metadata.TARGETS] == nil {
					return nil, fmt.Errorf("rol top-level targets ausente o con parent inesperado")
				}
				return trusted.Targets[metadata.TARGETS], nil
			}
			if roleName == metadata.ROOT || roleName == metadata.TIMESTAMP || roleName == metadata.SNAPSHOT {
				return nil, fmt.Errorf("rol reservado %q dentro de delegaciones", roleName)
			}
			raw, ok := fetched.roleBytes[roleName]
			if !ok {
				return nil, fmt.Errorf("metadata delegada %q no fue descargada", roleName)
			}
			parsed := fetched.roleValues[roleName]
			if parsed == nil {
				return nil, fmt.Errorf("metadata delegada %q no fue analizada", roleName)
			}
			if err := rejectMetadataExpiryAtOrBefore(roleName, parsed.Signed.Expires, referenceTime); err != nil {
				return nil, err
			}
			return trusted.UpdateDelegatedTargets(raw, roleName, parentRole)
		},
	)
	if err != nil {
		return onlineMetadataVerification{}, fmt.Errorf("%w: reproducir delegaciones bajo trusted ReferenceTime: %w", ErrOnlineCatalogVerification, err)
	}

	verifiedTarget, err := verifySignedArtifactTarget(descriptor.RelativePath, trustedResolution.target, descriptor)
	if err != nil {
		return onlineMetadataVerification{}, fmt.Errorf("%w: binding Artifact v1: %w", ErrOnlineCatalogVerification, err)
	}
	roles, err := onlineGenerationRoles(trusted, trustedResolution, fetched)
	if err != nil {
		return onlineMetadataVerification{}, err
	}
	replayed, err := replayVerifiedGeneration(finalRootJSON, sqlitetuf.RootState{
		Version: finalRootState.Version,
		SHA256:  finalRootState.SHA256,
	}, referenceTime, roles, verifier.maxDelegations)
	if err != nil {
		return onlineMetadataVerification{}, fmt.Errorf("%w: replay independiente de la generación descargada: %w", ErrOnlineCatalogVerification, err)
	}
	if !reflect.DeepEqual(replayed.Root, trusted.Root) ||
		!reflect.DeepEqual(replayed.Timestamp, trusted.Timestamp) ||
		!reflect.DeepEqual(replayed.Snapshot, trusted.Snapshot) {
		return onlineMetadataVerification{}, fmt.Errorf("%w: el replay independiente no coincide con trustedmetadata online", ErrOnlineCatalogVerification)
	}
	for roleName, role := range trusted.Targets {
		if role != nil && !reflect.DeepEqual(replayed.Targets[roleName], role) {
			return onlineMetadataVerification{}, fmt.Errorf("%w: el replay independiente del rol %q no coincide", ErrOnlineCatalogVerification, roleName)
		}
	}

	generation, err := verifier.commitOnlineGeneration(ctx, finalRootState, roles)
	if err != nil {
		return onlineMetadataVerification{}, err
	}
	if err := ctx.Err(); err != nil {
		return onlineMetadataVerification{}, err
	}

	targetFiles := trustedResolution.target
	targetFiles.Path = descriptor.RelativePath
	return onlineMetadataVerification{
		targetFiles:        targetFiles,
		target:             cloneVerifiedTarget(verifiedTarget),
		consistentSnapshot: trusted.Root.Signed.ConsistentSnapshot,
		provenance: TrustedOnlineProvenance{
			RepositoryID:        verifier.repositoryID,
			GenerationID:        generation.ID,
			Root:                TrustState{Version: finalRootState.Version, SHA256: finalRootState.SHA256},
			TrustedTimeRevision: committedTime.Revision,
			ReferenceTime:       referenceTime,
		},
		fetcher: fetcher,
	}, nil
}

func (verifier *OnlineCatalogVerifier) fetchRepositoryMetadata(
	ctx context.Context,
	fetcher *contextBoundTUFHttpFetcher,
	latestRootJSON []byte,
	latestRootState sqlitetuf.RootState,
	targetPath string,
) (onlineFetchedMetadata, error) {
	result := onlineFetchedMetadata{
		rootCandidates: make([]capturedRootMetadata, 0),
		roleBytes:      make(map[string][]byte),
		roleValues:     make(map[string]*metadata.Metadata[metadata.TargetsType]),
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	rootMetadata, err := metadata.Root().FromBytes(latestRootJSON)
	if err != nil || int64(rootMetadata.Signed.Version) != latestRootState.Version {
		return result, fmt.Errorf("%w: latest root no coincide con el estado persistido", ErrOnlineCatalogVerification)
	}

	// Root rotation is signature-checked later, after FreshBatch.Evaluate.
	// Fetching the bounded sequential chain now ensures network latency is
	// included in the monotonic age of the accepted temporal interval.
	for offset := int64(1); offset <= verifier.maxRootRotate; offset++ {
		if latestRootState.Version > int64(^uint64(0)>>1)-offset {
			return result, fmt.Errorf("%w: se agotó la secuencia de versiones root", ErrOnlineCatalogVerification)
		}
		nextVersion := latestRootState.Version + offset
		rawURL := verifier.metadataBaseURL + "/" + strconv.FormatInt(nextVersion, 10) + ".root.json"
		data, fetchErr := fetcher.DownloadFile(rawURL, MaxRootMetadataBytes, 0)
		if fetchErr != nil {
			var httpErr *metadata.ErrDownloadHTTP
			if errors.As(fetchErr, &httpErr) && httpErr.StatusCode == http.StatusNotFound {
				break
			}
			return result, fmt.Errorf("%w: descargar root v%d: %w", ErrOnlineCatalogVerification, nextVersion, fetchErr)
		}
		parsed, parseErr := metadata.Root().FromBytes(data)
		if parseErr != nil || int64(parsed.Signed.Version) != nextVersion {
			return result, fmt.Errorf("%w: respuesta root solicitada v%d inválida", ErrOnlineCatalogVerification, nextVersion)
		}
		result.rootCandidates = append(result.rootCandidates, capturedRootMetadata{
			version:  nextVersion,
			metadata: append([]byte(nil), data...),
		})
	}

	timestampBytes, err := fetcher.DownloadFile(verifier.metadataBaseURL+"/timestamp.json", MaxTimestampMetadataBytes, 0)
	if err != nil {
		return result, fmt.Errorf("%w: descargar timestamp: %w", ErrOnlineCatalogVerification, err)
	}
	timestamp, err := metadata.Timestamp().FromBytes(timestampBytes)
	if err != nil || timestamp.Signed.Type != metadata.TIMESTAMP {
		return result, fmt.Errorf("%w: timestamp descargado inválido", ErrOnlineCatalogVerification)
	}
	lastRoot := rootMetadata
	if len(result.rootCandidates) > 0 {
		lastRoot, err = metadata.Root().FromBytes(result.rootCandidates[len(result.rootCandidates)-1].metadata)
		if err != nil {
			return result, fmt.Errorf("%w: analizar última root recibida: %w", ErrOnlineCatalogVerification, err)
		}
	}
	consistent := lastRoot.Signed.ConsistentSnapshot
	snapshotMeta := timestamp.Signed.Meta[metadata.SNAPSHOT+".json"]
	if snapshotMeta == nil {
		return result, fmt.Errorf("%w: timestamp no declara snapshot.json", ErrOnlineCatalogVerification)
	}
	snapshotLimit, err := tufMetaDownloadLimit(snapshotMeta, MaxSnapshotMetadataBytes)
	if err != nil {
		return result, err
	}
	snapshotVersion := ""
	if consistent {
		snapshotVersion = strconv.FormatInt(snapshotMeta.Version, 10)
	}
	snapshotBytes, err := verifier.downloadTopLevelMetadataRole(fetcher, metadata.SNAPSHOT, snapshotLimit, snapshotVersion)
	if err != nil {
		return result, fmt.Errorf("%w: descargar snapshot: %w", ErrOnlineCatalogVerification, err)
	}
	snapshot, err := metadata.Snapshot().FromBytes(snapshotBytes)
	if err != nil || snapshot.Signed.Type != metadata.SNAPSHOT {
		return result, fmt.Errorf("%w: snapshot descargado inválido", ErrOnlineCatalogVerification)
	}
	targetsMeta := snapshot.Signed.Meta[metadata.TARGETS+".json"]
	if targetsMeta == nil {
		return result, fmt.Errorf("%w: snapshot no declara targets.json", ErrOnlineCatalogVerification)
	}
	targetsLimit, err := tufMetaDownloadLimit(targetsMeta, MaxTargetsMetadataBytes)
	if err != nil {
		return result, err
	}
	targetsVersion := ""
	if consistent {
		targetsVersion = strconv.FormatInt(targetsMeta.Version, 10)
	}
	topTargetsBytes, err := verifier.downloadTopLevelMetadataRole(fetcher, metadata.TARGETS, targetsLimit, targetsVersion)
	if err != nil {
		return result, fmt.Errorf("%w: descargar targets top-level: %w", ErrOnlineCatalogVerification, err)
	}
	topTargets, err := metadata.Targets().FromBytes(topTargetsBytes)
	if err != nil || topTargets.Signed.Type != metadata.TARGETS {
		return result, fmt.Errorf("%w: targets top-level descargado inválido", ErrOnlineCatalogVerification)
	}

	result.timestamp = append([]byte(nil), timestampBytes...)
	result.snapshot = append([]byte(nil), snapshotBytes...)
	result.topTargets = append([]byte(nil), topTargetsBytes...)
	result.roleBytes[metadata.TARGETS] = append([]byte(nil), topTargetsBytes...)
	result.roleValues[metadata.TARGETS] = topTargets

	// This pre-verification walk uses parsed bytes only to determine the exact
	// bounded set of role URLs to fetch. No role becomes trusted until the
	// same walk is replayed through trustedmetadata after FreshBatch acceptance.
	result.prefetched, err = resolveTargetPath(
		targetPath,
		verifier.maxDelegations,
		func(roleName, parentRole string) (*metadata.Metadata[metadata.TargetsType], error) {
			if roleName == metadata.TARGETS {
				if parentRole != metadata.ROOT {
					return nil, fmt.Errorf("targets top-level solicitado desde %q", parentRole)
				}
				return topTargets, nil
			}
			if roleName == metadata.ROOT || roleName == metadata.TIMESTAMP || roleName == metadata.SNAPSHOT {
				return nil, fmt.Errorf("rol reservado %q", roleName)
			}
			if err := validateDelegatedRoleName(roleName); err != nil {
				return nil, err
			}
			if existing := result.roleValues[roleName]; existing != nil {
				return existing, nil
			}
			metaInfo := snapshot.Signed.Meta[roleName+".json"]
			if metaInfo == nil {
				return nil, fmt.Errorf("snapshot no declara metadata para rol %q", roleName)
			}
			limit, err := tufMetaDownloadLimit(metaInfo, MaxTargetsMetadataBytes)
			if err != nil {
				return nil, err
			}
			version := ""
			if consistent {
				version = strconv.FormatInt(metaInfo.Version, 10)
			}
			raw, err := verifier.downloadMetadataRole(fetcher, roleName, limit, version)
			if err != nil {
				return nil, err
			}
			parsed, err := metadata.Targets().FromBytes(raw)
			if err != nil || parsed.Signed.Type != metadata.TARGETS {
				return nil, fmt.Errorf("metadata delegada %q no es targets válido", roleName)
			}
			result.roleBytes[roleName] = append([]byte(nil), raw...)
			result.roleValues[roleName] = parsed
			return parsed, nil
		},
	)
	if err != nil {
		return result, fmt.Errorf("%w: preselección acotada de delegaciones: %w", ErrOnlineCatalogVerification, err)
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	return result, nil
}

func (verifier *OnlineCatalogVerifier) downloadTopLevelMetadataRole(
	fetcher *contextBoundTUFHttpFetcher,
	roleName string,
	maxLength int64,
	version string,
) ([]byte, error) {
	if err := validateTopLevelMetadataRoleName(roleName); err != nil {
		return nil, err
	}
	return verifier.downloadMetadataRoleFile(fetcher, roleName, maxLength, version)
}

func validateTopLevelMetadataRoleName(roleName string) error {
	if roleName != metadata.SNAPSHOT && roleName != metadata.TARGETS {
		return fmt.Errorf("rol top-level no permitido para descarga %q", roleName)
	}
	return nil
}

func (verifier *OnlineCatalogVerifier) downloadMetadataRole(
	fetcher *contextBoundTUFHttpFetcher,
	roleName string,
	maxLength int64,
	version string,
) ([]byte, error) {
	if err := validateDelegatedRoleName(roleName); err != nil {
		return nil, err
	}
	return verifier.downloadMetadataRoleFile(fetcher, roleName, maxLength, version)
}

func (verifier *OnlineCatalogVerifier) downloadMetadataRoleFile(
	fetcher *contextBoundTUFHttpFetcher,
	roleName string,
	maxLength int64,
	version string,
) ([]byte, error) {
	filename := url.PathEscape(roleName) + ".json"
	if version != "" {
		filename = version + "." + filename
	}
	return fetcher.DownloadFile(verifier.metadataBaseURL+"/"+filename, maxLength, 0)
}

func tufMetaDownloadLimit(info *metadata.MetaFiles, fallback int64) (int64, error) {
	if info == nil || fallback < 1 {
		return 0, fmt.Errorf("%w: referencia MetaFiles ausente", ErrOnlineCatalogVerification)
	}
	limit := info.Length
	if limit == 0 {
		limit = fallback
	}
	if limit < 1 || limit > fallback || info.Length < 0 {
		return 0, fmt.Errorf("%w: longitud declarada de metadata fuera de límite", ErrOnlineCatalogVerification)
	}
	return limit, nil
}

func (verifier *OnlineCatalogVerifier) newContextFetcher(ctx context.Context) (*contextBoundTUFHttpFetcher, error) {
	bases, err := targetFetcherAllowedBases(verifier.metadataURL, verifier.targetsURL)
	if err != nil {
		return nil, err
	}
	return &contextBoundTUFHttpFetcher{
		ctx:           ctx,
		client:        verifier.httpClient,
		allowedBases:  bases,
		maxAttempts:   verifier.retryCount,
		retryInterval: verifier.retryInterval,
	}, nil
}

func onlineGenerationRoles(
	trusted *trustedmetadata.TrustedMetadata,
	resolution targetPathResolution,
	fetched onlineFetchedMetadata,
) ([]sqlitetuf.VerifiedRoleMetadata, error) {
	if trusted == nil || trusted.Timestamp == nil || trusted.Snapshot == nil ||
		trusted.Targets[metadata.TARGETS] == nil {
		return nil, fmt.Errorf("%w: trustedmetadata online incompleta", ErrOnlineCatalogVerification)
	}
	parentsByRole := make(map[string]map[string]bool)
	selected := map[string]bool{metadata.TARGETS: true}
	for _, visit := range resolution.visited {
		selected[visit.role] = true
		if visit.role == metadata.TARGETS {
			continue
		}
		if visit.parent == "" || visit.parent == metadata.ROOT {
			return nil, fmt.Errorf("%w: rol delegado %q sin padre targets", ErrOnlineCatalogVerification, visit.role)
		}
		if parentsByRole[visit.role] == nil {
			parentsByRole[visit.role] = make(map[string]bool)
		}
		parentsByRole[visit.role][visit.parent] = true
	}

	roles := []sqlitetuf.VerifiedRoleMetadata{
		{
			Role:      metadata.TIMESTAMP,
			Version:   trusted.Timestamp.Signed.Version,
			ExpiresAt: trusted.Timestamp.Signed.Expires,
			Metadata:  append([]byte(nil), fetched.timestamp...),
		},
		{
			Role:      metadata.SNAPSHOT,
			Version:   trusted.Snapshot.Signed.Version,
			ExpiresAt: trusted.Snapshot.Signed.Expires,
			Metadata:  append([]byte(nil), fetched.snapshot...),
		},
	}
	roleNames := make([]string, 0, len(selected))
	for roleName := range selected {
		roleNames = append(roleNames, roleName)
	}
	sort.Strings(roleNames)
	for _, roleName := range roleNames {
		raw := fetched.roleBytes[roleName]
		value := trusted.Targets[roleName]
		if len(raw) == 0 || value == nil {
			return nil, fmt.Errorf("%w: bytes o metadata trusted ausentes para %q", ErrOnlineCatalogVerification, roleName)
		}
		parents := make([]string, 0, len(parentsByRole[roleName]))
		for parent := range parentsByRole[roleName] {
			parents = append(parents, parent)
		}
		sort.Strings(parents)
		roles = append(roles, sqlitetuf.VerifiedRoleMetadata{
			Role:      roleName,
			Parents:   parents,
			Version:   value.Signed.Version,
			ExpiresAt: value.Signed.Expires,
			Metadata:  append([]byte(nil), raw...),
		})
	}
	return roles, nil
}

func (verifier *OnlineCatalogVerifier) commitOnlineGeneration(
	ctx context.Context,
	rootState TrustState,
	roles []sqlitetuf.VerifiedRoleMetadata,
) (sqlitetuf.Generation, error) {
	activeID, err := verifier.store.ActiveGenerationID(ctx, verifier.repositoryID)
	if err != nil {
		return sqlitetuf.Generation{}, fmt.Errorf("%w: leer generación activa: %w", ErrOnlineCatalogVerification, err)
	}
	if activeID > 0 {
		active, loadErr := verifier.store.LoadActiveGeneration(ctx, verifier.repositoryID)
		if loadErr == nil && generationContentMatches(active, sqlitetuf.RootState{
			Version: rootState.Version,
			SHA256:  rootState.SHA256,
		}, roles) {
			return active, nil
		}
		if loadErr != nil &&
			!errors.Is(loadErr, sqlitetuf.ErrGenerationRootMismatch) &&
			!errors.Is(loadErr, sqlitetuf.ErrGenerationNotFound) {
			return sqlitetuf.Generation{}, fmt.Errorf("%w: validar generación anterior: %w", ErrOnlineCatalogVerification, loadErr)
		}
	}
	generation, err := verifier.store.CommitGeneration(
		ctx,
		verifier.repositoryID,
		activeID,
		sqlitetuf.RootState{Version: rootState.Version, SHA256: rootState.SHA256},
		roles,
	)
	if err != nil {
		return sqlitetuf.Generation{}, fmt.Errorf("%w: persistir generación TUF online: %w", ErrOnlineCatalogVerification, err)
	}
	return generation, nil
}

func (verifier *OnlineCatalogVerifier) targetURL(
	targetPath string,
	target *metadata.TargetFiles,
	consistentSnapshot bool,
) (string, error) {
	if target == nil || target.Length <= 0 || target.Length > MaxTargetBytes {
		return "", fmt.Errorf("%w: longitud del target fuera de límite", ErrOnlineCatalogVerification)
	}
	remotePath := targetPath
	if consistentSnapshot {
		algorithm := selectOnlineTargetHashAlgorithm(target.Hashes)
		digest, ok := target.Hashes[algorithm]
		if algorithm == "" || !ok || len(digest) == 0 {
			return "", fmt.Errorf("%w: no hay hash para construir consistent snapshot", ErrOnlineCatalogVerification)
		}
		baseName := path.Base(targetPath)
		dirName, ok := strings.CutSuffix(targetPath, "/"+baseName)
		if !ok {
			remotePath = hex.EncodeToString(digest) + "." + baseName
		} else {
			remotePath = dirName + "/" + hex.EncodeToString(digest) + "." + baseName
		}
	}
	return verifier.targetsURL + "/" + remotePath, nil
}

func selectOnlineTargetHashAlgorithm(hashes metadata.Hashes) string {
	if _, ok := hashes["sha256"]; ok {
		return "sha256"
	}
	if _, ok := hashes["sha512"]; ok {
		return "sha512"
	}
	algorithms := make([]string, 0, len(hashes))
	for algorithm := range hashes {
		algorithms = append(algorithms, algorithm)
	}
	sort.Strings(algorithms)
	if len(algorithms) == 0 {
		return ""
	}
	return algorithms[0]
}
