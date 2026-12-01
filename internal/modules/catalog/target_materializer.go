package catalog

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/artifact"
	"github.com/theupdateframework/go-tuf/v2/metadata"
	"github.com/theupdateframework/go-tuf/v2/metadata/fetcher"
)

var (
	ErrTUFTargetDownloadUnavailable = errors.New("la descarga cancelable del target TUF no está disponible")
	ErrTUFVerifiedTargetChanged     = errors.New("el target TUF dejó de coincidir con la evidencia materializada")
)

// TUFMaterializedArtifact is opaque evidence that a target authenticated by the
// official go-tuf updater was downloaded, hash-checked, privately materialized
// and rebound to the same filesystem object. It is not an execution capability.
type TUFMaterializedArtifact struct {
	client     *TUFClient
	resolver   *artifact.Resolver
	target     VerifiedTarget
	descriptor artifact.Descriptor
	installed  artifact.ResolvedArtifact
}

// Metadata returns a detached copy of the authenticated target information.
func (verified TUFMaterializedArtifact) Metadata() VerifiedTarget {
	return cloneVerifiedTarget(verified.target)
}

// InstalledArtifact returns a detached value copy of the materialized artifact.
func (verified TUFMaterializedArtifact) InstalledArtifact() artifact.ResolvedArtifact {
	return verified.installed
}

// Revalidate authenticates the target against the client's current trusted
// metadata and checks every TUF hash again on the same installed file handle.
// The caller's context cancels any delegated-metadata fetch needed by go-tuf.
func (verified TUFMaterializedArtifact) Revalidate(ctx context.Context) (TUFMaterializedArtifact, error) {
	if verified.client == nil || verified.resolver == nil ||
		verified.descriptor.Validate() != nil ||
		verified.installed.Descriptor != verified.descriptor {
		return TUFMaterializedArtifact{}, ErrTUFVerifiedTargetChanged
	}
	if ctx == nil {
		return TUFMaterializedArtifact{}, ErrTUFTargetDownloadUnavailable
	}
	if err := ctx.Err(); err != nil {
		return TUFMaterializedArtifact{}, err
	}

	client := verified.client
	client.mu.Lock()
	defer client.mu.Unlock()
	if client.config == nil || client.updater == nil || client.httpClient == nil {
		return TUFMaterializedArtifact{}, ErrTUFClientUnavailable
	}

	restoreFetcher, err := client.installContextFetcherLocked(ctx)
	if err != nil {
		return TUFMaterializedArtifact{}, err
	}
	defer restoreFetcher()

	current, _, err := client.resolveDescriptorLocked(ctx, verified.descriptor)
	if err != nil {
		return TUFMaterializedArtifact{}, err
	}
	if !sameVerifiedTarget(current, verified.target) {
		return TUFMaterializedArtifact{}, ErrTUFVerifiedTargetChanged
	}
	if err := ctx.Err(); err != nil {
		return TUFMaterializedArtifact{}, err
	}

	installed, err := verified.resolver.RevalidateWithHashes(
		verified.installed,
		current.contentHashes(),
	)
	if err != nil {
		return TUFMaterializedArtifact{}, fmt.Errorf("revalidar bytes e identidade del target TUF: %w", err)
	}
	return TUFMaterializedArtifact{
		client:     client,
		resolver:   verified.resolver,
		target:     cloneVerifiedTarget(current),
		descriptor: verified.descriptor,
		installed:  installed,
	}, nil
}

// DownloadAndMaterializeTarget resolves the descriptor through the official
// go-tuf updater, downloads the exact authenticated target with the caller's
// context, and sends the verified bytes directly to the private artifact
// resolver. Target caching is disabled for this one DownloadTarget call, while
// authenticated metadata caching remains enabled. go-tuf v2.6.0 returns target
// bytes as []byte; MaxTargetBytes caps payload length, not total process memory.
// The materializer writes the already-buffered payload to disk incrementally.
func (client *TUFClient) DownloadAndMaterializeTarget(
	ctx context.Context,
	descriptor artifact.Descriptor,
	resolver *artifact.Resolver,
) (TUFMaterializedArtifact, error) {
	if client == nil {
		return TUFMaterializedArtifact{}, ErrTUFClientUnavailable
	}
	if ctx == nil {
		return TUFMaterializedArtifact{}, ErrTUFTargetDownloadUnavailable
	}
	if err := ctx.Err(); err != nil {
		return TUFMaterializedArtifact{}, err
	}
	if err := descriptor.Validate(); err != nil {
		return TUFMaterializedArtifact{}, fmt.Errorf("%w: %v", ErrInvalidTargetDescriptor, err)
	}
	if resolver == nil {
		return TUFMaterializedArtifact{}, ErrOfflineInstalledArtifactResolverUnavailable
	}
	if err := resolver.MaterializerAvailable(); err != nil {
		return TUFMaterializedArtifact{}, fmt.Errorf("el materializador privado no está disponible: %w", err)
	}

	client.mu.Lock()
	defer client.mu.Unlock()
	if client.config == nil || client.updater == nil || client.httpClient == nil ||
		client.config.Fetcher == nil {
		return TUFMaterializedArtifact{}, ErrTUFClientUnavailable
	}

	restoreFetcher, err := client.installContextFetcherLocked(ctx)
	if err != nil {
		return TUFMaterializedArtifact{}, err
	}
	defer restoreFetcher()

	verified, target, err := client.resolveDescriptorLocked(ctx, descriptor)
	if err != nil {
		return TUFMaterializedArtifact{}, err
	}
	if err := ctx.Err(); err != nil {
		return TUFMaterializedArtifact{}, err
	}

	// DownloadTarget verifies the complete signed TUF hash set. Disable only
	// its target-file write; delegated metadata has already been persisted by
	// GetTargetInfo and the trusted generation commit above.
	previousCacheSetting := client.config.DisableLocalCache
	client.config.DisableLocalCache = true
	_, targetBytes, downloadErr := client.updater.DownloadTarget(target, "", "")
	client.config.DisableLocalCache = previousCacheSetting
	if downloadErr != nil {
		return TUFMaterializedArtifact{}, fmt.Errorf("descargar target TUF autenticado: %w", downloadErr)
	}
	if err := ctx.Err(); err != nil {
		return TUFMaterializedArtifact{}, err
	}

	verifiedSource, err := newVerifiedTargetReader(bytes.NewReader(targetBytes), verified)
	if err != nil {
		return TUFMaterializedArtifact{}, fmt.Errorf("preparar verificación de todos los hashes TUF: %w", err)
	}
	installed, err := resolver.Materialize(ctx, descriptor, verifiedSource)
	if err != nil {
		return TUFMaterializedArtifact{}, fmt.Errorf("materializar target TUF en raíz privada: %w", err)
	}
	// Materialize has completed its own cancellation checks and publication
	// rollback. A cancellation observed after it returns must not turn a
	// successfully published artifact into an error without its evidence token.
	revalidated, err := resolver.RevalidateWithHashes(installed, verified.contentHashes())
	if err != nil {
		return TUFMaterializedArtifact{}, fmt.Errorf("revalidar target TUF publicado: %w", err)
	}
	return TUFMaterializedArtifact{
		client:     client,
		resolver:   resolver,
		target:     cloneVerifiedTarget(verified),
		descriptor: descriptor,
		installed:  revalidated,
	}, nil
}

// installContextFetcherLocked replaces the go-tuf fetcher while client.mu is
// held. It restores the original fetcher when the returned function is called.
func (client *TUFClient) installContextFetcherLocked(ctx context.Context) (func(), error) {
	if client.config == nil || client.config.Fetcher == nil || client.httpClient == nil {
		return nil, ErrTUFClientUnavailable
	}
	bases, err := targetFetcherAllowedBases(client.config.RemoteMetadataURL, client.config.RemoteTargetsURL)
	if err != nil {
		return nil, err
	}
	original := client.config.Fetcher
	client.config.Fetcher = &contextBoundTUFHttpFetcher{
		ctx:           ctx,
		client:        client.httpClient,
		allowedBases:  bases,
		maxAttempts:   client.retryCount,
		retryInterval: client.retryInterval,
	}
	return func() { client.config.Fetcher = original }, nil
}

type contextBoundTUFHttpFetcher struct {
	ctx           context.Context
	client        *http.Client
	allowedBases  []*url.URL
	maxAttempts   uint
	retryInterval time.Duration
}

var _ fetcher.Fetcher = (*contextBoundTUFHttpFetcher)(nil)

func targetFetcherAllowedBases(metadataURL, targetsURL string) ([]*url.URL, error) {
	rawBases := []string{metadataURL, targetsURL}
	bases := make([]*url.URL, 0, len(rawBases))
	for _, raw := range rawBases {
		parsed, err := url.Parse(raw)
		if err != nil || parsed == nil || parsed.Host == "" ||
			(parsed.Scheme != "https" && parsed.Scheme != "http") ||
			parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
			return nil, fmt.Errorf("%w: origen TUF no válido para descarga contextual", ErrTUFTargetDownloadUnavailable)
		}
		bases = append(bases, parsed)
	}
	return bases, nil
}

func (fetcher *contextBoundTUFHttpFetcher) DownloadFile(
	rawURL string,
	maxLength int64,
	_ time.Duration,
) ([]byte, error) {
	if fetcher == nil || fetcher.ctx == nil || fetcher.client == nil ||
		maxLength <= 0 || maxLength > MaxTargetBytes {
		return nil, ErrTUFTargetDownloadUnavailable
	}
	if err := fetcher.ctx.Err(); err != nil {
		return nil, err
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || !fetcher.allowedURL(parsed) {
		return nil, ErrTUFTargetDownloadUnavailable
	}

	attempts := fetcher.maxAttempts
	if attempts == 0 {
		attempts = 1
	}
	var lastErr error
	for attempt := uint(0); attempt < attempts; attempt++ {
		data, retryable, downloadErr := fetcher.downloadOnce(rawURL, maxLength)
		if downloadErr == nil {
			return data, nil
		}
		lastErr = downloadErr
		if !retryable || attempt+1 >= attempts {
			break
		}
		if fetcher.retryInterval > 0 {
			timer := time.NewTimer(fetcher.retryInterval)
			select {
			case <-fetcher.ctx.Done():
				if !timer.Stop() {
					<-timer.C
				}
				return nil, fetcher.ctx.Err()
			case <-timer.C:
			}
		}
	}
	return nil, lastErr
}

func (fetcher *contextBoundTUFHttpFetcher) allowedURL(candidate *url.URL) bool {
	if candidate == nil || candidate.Host == "" || candidate.User != nil ||
		candidate.RawQuery != "" || candidate.Fragment != "" {
		return false
	}
	for _, base := range fetcher.allowedBases {
		if !strings.EqualFold(candidate.Scheme, base.Scheme) ||
			!strings.EqualFold(candidate.Host, base.Host) {
			continue
		}
		basePath := strings.TrimRight(base.Path, "/")
		prefix := basePath + "/"
		if basePath == "" {
			prefix = "/"
		}
		if !strings.HasPrefix(candidate.Path, prefix) {
			continue
		}
		if strings.Contains(strings.ToLower(candidate.EscapedPath()), "%2f") ||
			strings.Contains(strings.ToLower(candidate.EscapedPath()), "%5c") {
			return false
		}
		for _, segment := range strings.Split(strings.TrimPrefix(candidate.Path, prefix), "/") {
			if segment == "" || segment == "." || segment == ".." {
				return false
			}
		}
		return true
	}
	return false
}

func (fetcher *contextBoundTUFHttpFetcher) downloadOnce(rawURL string, maxLength int64) ([]byte, bool, error) {
	if err := fetcher.ctx.Err(); err != nil {
		return nil, false, err
	}
	request, err := http.NewRequestWithContext(fetcher.ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, false, ErrTUFTargetDownloadUnavailable
	}
	response, err := fetcher.client.Do(request)
	if err != nil {
		if contextErr := fetcher.ctx.Err(); contextErr != nil {
			return nil, false, contextErr
		}
		return nil, true, fmt.Errorf("solicitud HTTP al repositorio TUF falló: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		retryable := response.StatusCode == http.StatusRequestTimeout ||
			response.StatusCode == http.StatusTooManyRequests ||
			response.StatusCode >= http.StatusInternalServerError
		return nil, retryable, &metadata.ErrDownloadHTTP{
			StatusCode: response.StatusCode,
			URL:        rawURL,
		}
	}
	if response.ContentLength > maxLength {
		return nil, false, &metadata.ErrDownloadLengthMismatch{
			Msg: fmt.Sprintf("descarga TUF excede el límite esperado de %d bytes", maxLength),
		}
	}
	if header := response.Header.Get("Content-Length"); header != "" {
		length, parseErr := strconv.ParseInt(header, 10, 64)
		if parseErr != nil || length < 0 || length > maxLength {
			return nil, false, &metadata.ErrDownloadLengthMismatch{
				Msg: fmt.Sprintf("Content-Length TUF inválido o superior al límite de %d bytes", maxLength),
			}
		}
	}
	data, readErr := io.ReadAll(io.LimitReader(response.Body, maxLength+1))
	if readErr != nil {
		if contextErr := fetcher.ctx.Err(); contextErr != nil {
			return nil, false, contextErr
		}
		return nil, true, fmt.Errorf("leer respuesta del repositorio TUF: %w", readErr)
	}
	if err := fetcher.ctx.Err(); err != nil {
		return nil, false, err
	}
	if int64(len(data)) > maxLength {
		return nil, false, &metadata.ErrDownloadLengthMismatch{
			Msg: fmt.Sprintf("descarga TUF excede el límite esperado de %d bytes", maxLength),
		}
	}
	return data, false, nil
}

func cloneVerifiedTarget(target VerifiedTarget) VerifiedTarget {
	cloned := target
	cloned.hashes = make([]verifiedTargetHash, len(target.hashes))
	for index, item := range target.hashes {
		cloned.hashes[index] = verifiedTargetHash{
			algorithm: item.algorithm,
			digest:    append([]byte(nil), item.digest...),
		}
	}
	return cloned
}

func sameVerifiedTarget(left, right VerifiedTarget) bool {
	if left.Path != right.Path || left.Length != right.Length ||
		left.SHA256 != right.SHA256 || len(left.hashes) != len(right.hashes) {
		return false
	}
	for index, leftHash := range left.hashes {
		rightHash := right.hashes[index]
		if leftHash.algorithm != rightHash.algorithm ||
			!bytes.Equal(leftHash.digest, rightHash.digest) {
			return false
		}
	}
	return true
}
