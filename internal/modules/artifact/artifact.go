// Package artifact resolves and verifies already-installed third-party executables.
// It never downloads, installs or launches an artifact. Descriptors must come from
// a separately trusted registry: matching SHA-256 proves byte correspondence to
// that descriptor, not publisher identity or release authenticity.
package artifact

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/url"
	"os"
	pathpkg "path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"

	"github.com/JavierGrecco/SOPTRAZ/internal/diagnostics"
)

var artifactVersionPattern = regexp.MustCompile("^(0|[1-9][0-9]*)[.](0|[1-9][0-9]*)[.](0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?([+][0-9A-Za-z.-]+)?$")

const ArtifactDescriptorSchemaVersion = "1.0.0"

const DefaultMaxArtifactBytes int64 = 512 << 20

var (
	ErrInvalidDescriptor               = errors.New("descriptor de artefacto inválido")
	ErrUnsupportedPlatform             = errors.New("plataforma o arquitectura no compatible")
	ErrArtifactPath                    = errors.New("ruta de artefacto no permitida")
	ErrArtifactIntegrity               = errors.New("integridad del artefacto no válida")
	ErrArtifactIdentityChanged         = errors.New("el archivo instalado fue sustituido después de verificarse")
	ErrArtifactNotResolved             = errors.New("el resultado local no es íntegro o no fue emitido por este resolver")
	ErrResolverClosed                  = errors.New("el resolver de artefactos está cerrado")
	ErrArtifactAlreadyInstalled        = errors.New("ya existe un artefacto en la ruta administrada; no se sobrescribe")
	ErrArtifactMaterializerUnavailable = errors.New("la materialización segura de artefactos no está disponible en esta plataforma o filesystem")
	ErrManagedRootAlreadyExists        = errors.New("la raíz privada de artefactos ya existe; no se adopta una raíz preexistente")
	ErrManagedRootInvalid              = errors.New("la raíz privada de artefactos no cumple la política de protección")
)

var artifactIDPattern = regexp.MustCompile(`^[a-z][a-z0-9]*(?:[.-][a-z0-9]+)*$`)

// Platform identifies a specific operating-system/architecture pair.
type Platform struct {
	OS           string
	Architecture string
}

func CurrentPlatform() Platform {
	return Platform{OS: runtime.GOOS, Architecture: runtime.GOARCH}
}

func (platform Platform) Validate() error {
	var supported bool
	switch platform.OS {
	case "windows":
		supported = platform.Architecture == "amd64" || platform.Architecture == "arm64"
	case "darwin":
		supported = platform.Architecture == "amd64" || platform.Architecture == "arm64"
	case "linux":
		supported = platform.Architecture == "amd64" || platform.Architecture == "arm64" ||
			platform.Architecture == "386" || platform.Architecture == "arm"
	default:
		return fmt.Errorf("%w: sistema operativo %q", ErrUnsupportedPlatform, platform.OS)
	}
	if !supported {
		return fmt.Errorf("%w: combinación %s/%s", ErrUnsupportedPlatform, platform.OS, platform.Architecture)
	}
	return nil
}

// Descriptor is trusted registry metadata, never data supplied by a caller/UI.
// RelativePath is slash-separated and rooted in the application-managed store.
type Descriptor struct {
	SchemaVersion string `json:"schemaVersion"`
	ID            string `json:"artifactId"`
	Version       string `json:"version"`
	OS            string `json:"os"`
	Architecture  string `json:"architecture"`
	RelativePath  string `json:"relativePath"`
	SHA256        string `json:"sha256"`
	SizeBytes     int64  `json:"sizeBytes"`
	License       string `json:"license"`
	SourceURI     string `json:"sourceUri"`
}

// portablePathComponent rejects names that can be interpreted specially by
// Windows filesystems, even when the registry is read on Linux or macOS.
func portablePathComponent(part string) bool {
	if part == "" || strings.TrimRight(part, " .") != part {
		return false
	}
	for _, character := range part {
		if character < 0x20 || strings.ContainsRune(`<>":|?*`, character) {
			return false
		}
	}
	base := strings.ToUpper(strings.SplitN(part, ".", 2)[0])
	switch base {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$", "CLOCK$",
		"COM¹", "COM²", "COM³", "LPT¹", "LPT²", "LPT³":
		return false
	}
	if len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '1' && base[3] <= '9' {
		return false
	}
	return true
}

// ValidateRelativePath applies the same cross-platform path policy to catalog targets
// and artifact descriptors. TUF target paths must not acquire different filesystem
// semantics when they are later resolved on Windows, macOS or Linux.
func ValidateRelativePath(relativePath string) error {
	if relativePath == "" || strings.Contains(relativePath, `\`) || strings.HasPrefix(relativePath, "/") || pathpkg.IsAbs(relativePath) {
		return fmt.Errorf("%w: se requiere una ruta relativa canónica con separadores '/'", ErrArtifactPath)
	}
	if pathpkg.Clean(relativePath) != relativePath {
		return fmt.Errorf("%w: la ruta contiene segmentos ambiguos", ErrArtifactPath)
	}
	parts := strings.Split(relativePath, "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || !portablePathComponent(part) {
			return fmt.Errorf("%w: la ruta contiene un segmento no permitido o no portable", ErrArtifactPath)
		}
	}
	if parts[0] == ".soptraz-internal" {
		return fmt.Errorf("%w: la ruta usa un directorio interno reservado", ErrArtifactPath)
	}
	return nil
}
func (descriptor Descriptor) Validate() error {
	if descriptor.SchemaVersion != ArtifactDescriptorSchemaVersion {
		return fmt.Errorf("%w: schemaVersion debe ser %s", ErrInvalidDescriptor, ArtifactDescriptorSchemaVersion)
	}
	if !artifactIDPattern.MatchString(descriptor.ID) || len(descriptor.ID) > 128 {
		return fmt.Errorf("%w: module/artefacto ID inválido", ErrInvalidDescriptor)
	}
	if !artifactVersionPattern.MatchString(descriptor.Version) || len(descriptor.Version) > 80 {
		return fmt.Errorf("%w: versión debe usar SemVer", ErrInvalidDescriptor)
	}
	if strings.TrimSpace(descriptor.License) == "" || len(descriptor.License) > 120 {
		return fmt.Errorf("%w: licencia ausente o demasiado larga", ErrInvalidDescriptor)
	}
	if descriptor.SizeBytes <= 0 || descriptor.SizeBytes > DefaultMaxArtifactBytes {
		return fmt.Errorf("%w: sizeBytes debe estar entre 1 y %d", ErrInvalidDescriptor, DefaultMaxArtifactBytes)
	}
	if err := (Platform{OS: descriptor.OS, Architecture: descriptor.Architecture}).Validate(); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidDescriptor, err)
	}
	if len(descriptor.SHA256) != sha256.Size*2 || descriptor.SHA256 != strings.ToLower(descriptor.SHA256) {
		return fmt.Errorf("%w: SHA-256 debe tener 64 caracteres hexadecimales minúsculos", ErrInvalidDescriptor)
	}
	if _, err := hex.DecodeString(descriptor.SHA256); err != nil {
		return fmt.Errorf("%w: SHA-256 inválido: %v", ErrInvalidDescriptor, err)
	}
	if err := ValidateRelativePath(descriptor.RelativePath); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidDescriptor, err)
	}
	u, err := url.Parse(descriptor.SourceURI)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return fmt.Errorf("%w: SourceURI debe ser HTTPS y no contener credenciales", ErrInvalidDescriptor)
	}
	return nil
}

// ResolvedArtifact is returned only after platform, path and SHA-256 checks.
type ResolvedArtifact struct {
	Descriptor Descriptor
	Path       string
	Size       int64

	// fileInfo preserves the identity of the opened file, not merely its path
	// and digest. resolver binds the result to the Resolver that produced it.
	// Both fields are intentionally unexported so callers cannot manufacture
	// an execution-preflight result from serialized or caller-supplied data.
	descriptor Descriptor
	path       string
	size       int64
	fileInfo   os.FileInfo
	resolver   *Resolver
}

// ContentHash is an additional digest authenticated by the artifact catalog.
// SHA-256 is always checked against Descriptor; this type carries the complete
// TUF hash set (including SHA-512) through resolve and revalidation operations.
type ContentHash struct {
	Algorithm string
	Digest    []byte
}

// Resolver verifies artifacts under one application-managed directory.
// It does not trust PATH, search other locations or fall back to another build.
type Resolver struct {
	root        *os.Root
	rootPath    string
	platform    Platform
	maxBytes    int64
	diagnostics DiagnosticRecorder

	mu                 sync.RWMutex
	closed             bool
	closeErr           error
	materializeEnabled bool
	materializeMu      sync.Mutex
}

// DiagnosticRecorder receives security-relevant resolver incidents. Implementations
// must be safe for concurrent calls. Reporting is best-effort and never changes
// the result of artifact resolution.
type DiagnosticRecorder interface {
	Record(diagnostics.Event) error
}

// NewResolver binds artifact lookup to the platform on which SOPTRAZ is running.
// Callers cannot spoof a target platform to resolve a different OS binary.
func NewResolver(root string) (*Resolver, error) {
	return NewResolverWithDiagnostics(root, nil)
}

// NewResolverWithDiagnostics enables local reporting of security-relevant
// integrity and path-substitution failures. A nil recorder keeps the resolver silent.
func NewResolverWithDiagnostics(root string, recorder DiagnosticRecorder) (*Resolver, error) {
	return newResolverWithDiagnostics(root, CurrentPlatform(), DefaultMaxArtifactBytes, recorder)
}

func newResolver(root string, platform Platform, maxBytes int64) (*Resolver, error) {
	return newResolverWithDiagnostics(root, platform, maxBytes, nil)
}

func newResolverWithDiagnostics(root string, platform Platform, maxBytes int64, recorder DiagnosticRecorder) (*Resolver, error) {
	if err := platform.Validate(); err != nil {
		return nil, err
	}
	if maxBytes <= 0 || maxBytes > DefaultMaxArtifactBytes {
		return nil, fmt.Errorf("límite de artefacto debe estar entre 1 y %d bytes", DefaultMaxArtifactBytes)
	}
	absoluteRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolver raíz de artefactos: %w", err)
	}
	resolvedRoot, err := filepath.EvalSymlinks(absoluteRoot)
	if err != nil {
		return nil, fmt.Errorf("resolver raíz administrada de artefactos: %w", err)
	}
	rootHandle, err := os.OpenRoot(resolvedRoot)
	if err != nil {
		return nil, fmt.Errorf("abrir raíz administrada de artefactos: %w", err)
	}
	info, err := rootHandle.Stat(".")
	if err != nil || !info.IsDir() {
		_ = rootHandle.Close()
		if err != nil {
			return nil, fmt.Errorf("inspeccionar raíz administrada de artefactos: %w", err)
		}
		return nil, fmt.Errorf("%w: la raíz no es un directorio", ErrArtifactPath)
	}
	return &Resolver{
		root: rootHandle, rootPath: resolvedRoot, platform: platform, maxBytes: maxBytes, diagnostics: recorder,
	}, nil
}

// MaterializerAvailable reports whether this resolver was opened through
// the private-root creation/reopen path. Check this before consuming a
// one-shot trusted-time batch; ordinary read-only resolvers cannot install.
func (resolver *Resolver) MaterializerAvailable() error {
	if resolver == nil {
		return ErrArtifactMaterializerUnavailable
	}
	resolver.mu.RLock()
	defer resolver.mu.RUnlock()
	if resolver.closed || resolver.root == nil {
		return ErrResolverClosed
	}
	if !resolver.materializeEnabled {
		return ErrArtifactMaterializerUnavailable
	}
	return nil
}

// Close releases the confined directory handle. It waits for in-flight
// resolutions, prevents new ones from starting, and is safe to call repeatedly.
func (resolver *Resolver) Close() error {
	if resolver == nil {
		return nil
	}
	resolver.mu.Lock()
	defer resolver.mu.Unlock()
	if resolver.closed {
		return resolver.closeErr
	}
	resolver.closed = true
	if resolver.root != nil {
		resolver.closeErr = resolver.root.Close()
	}
	return resolver.closeErr
}

func (resolver *Resolver) recordIncident(descriptor Descriptor, code, message string) {
	resolver.recordArtifactIncident("resolve", descriptor, code, message)
}

// recordMaterializationFailure records only failures that indicate an integrity,
// identity or protected-storage problem. Expected cancellation, duplicate installs,
// and caller validation errors remain quiet. Messages are fixed and never include
// filesystem paths, repository URLs, or raw external errors.
func (resolver *Resolver) recordMaterializationFailure(descriptor Descriptor, err error) {
	if err == nil {
		return
	}
	switch {
	case errors.Is(err, ErrArtifactIntegrity):
		resolver.recordArtifactIncident(
			"materialize", descriptor,
			"artifact.materialize.integrity_mismatch",
			"Los bytes recibidos no coinciden con el descriptor autenticado.",
		)
	case errors.Is(err, ErrArtifactIdentityChanged), errors.Is(err, ErrArtifactPath):
		resolver.recordArtifactIncident(
			"materialize", descriptor,
			"artifact.materialize.identity_rejected",
			"No se pudo confirmar la identidad o la ruta privada del artefacto.",
		)
	case errors.Is(err, ErrManagedRootInvalid):
		resolver.recordArtifactIncident(
			"materialize", descriptor,
			"artifact.materialize.root_rejected",
			"La raíz privada dejó de cumplir la política de protección.",
		)
	case errors.Is(err, ErrArtifactMaterializerUnavailable):
		resolver.recordArtifactIncident(
			"materialize", descriptor,
			"artifact.materialize.storage_unavailable",
			"No se pudo completar o confirmar la escritura privada del artefacto.",
		)
	}
}

func (resolver *Resolver) recordArtifactIncident(operation string, descriptor Descriptor, code, message string) {
	if resolver == nil || resolver.diagnostics == nil {
		return
	}
	// Never include absolute paths, source URLs or raw filesystem errors.
	// Descriptor IDs have passed strict validation before this helper is called.
	_ = resolver.diagnostics.Record(diagnostics.Event{
		Severity:  diagnostics.SeverityCritical,
		Component: "artifact",
		Operation: operation,
		Code:      code,
		Message:   message,
		Cause:     "artefacto=" + descriptor.ID,
	})
}

// Resolve accepts only an exact platform match and verifies the bytes on disk.
// No PATH lookup, download, extraction or process execution is performed.
func (resolver *Resolver) Resolve(descriptor Descriptor) (ResolvedArtifact, error) {
	return resolver.ResolveWithHashes(descriptor, nil)
}

// ResolveWithHashes performs the ordinary Artifact v1 checks and additionally
// validates every digest supplied by the authenticated catalog while reading
// the same opened file handle.
func (resolver *Resolver) ResolveWithHashes(descriptor Descriptor, hashes []ContentHash) (ResolvedArtifact, error) {
	if resolver == nil {
		return ResolvedArtifact{}, fmt.Errorf("resolver de artefactos no inicializado")
	}
	resolver.mu.RLock()
	defer resolver.mu.RUnlock()
	return resolver.resolveLockedWithHashes(descriptor, hashes)
}

// resolveLocked performs the same confined lookup while the caller holds
// resolver.mu.RLock. Materialize uses it before releasing the root handle.
func (resolver *Resolver) resolveLocked(descriptor Descriptor) (ResolvedArtifact, error) {
	return resolver.resolveLockedWithHashes(descriptor, nil)
}

func (resolver *Resolver) resolveLockedWithHashes(descriptor Descriptor, hashes []ContentHash) (ResolvedArtifact, error) {
	if resolver.closed || resolver.root == nil {
		return ResolvedArtifact{}, ErrResolverClosed
	}
	if err := descriptor.Validate(); err != nil {
		return ResolvedArtifact{}, err
	}
	if descriptor.OS != resolver.platform.OS || descriptor.Architecture != resolver.platform.Architecture {
		return ResolvedArtifact{}, fmt.Errorf("%w: requerido %s/%s; actual %s/%s", ErrUnsupportedPlatform, descriptor.OS, descriptor.Architecture, resolver.platform.OS, resolver.platform.Architecture)
	}

	expectedHashes := make([]ContentHash, len(hashes))
	additionalHashers := make([]hash.Hash, len(hashes))
	seenAlgorithms := make(map[string]struct{}, len(hashes))
	for index, expected := range hashes {
		if _, exists := seenAlgorithms[expected.Algorithm]; exists {
			return ResolvedArtifact{}, fmt.Errorf("%w: hash adicional duplicado %q", ErrInvalidDescriptor, expected.Algorithm)
		}
		seenAlgorithms[expected.Algorithm] = struct{}{}
		expectedHashes[index] = ContentHash{
			Algorithm: expected.Algorithm,
			Digest:    append([]byte(nil), expected.Digest...),
		}
		switch expected.Algorithm {
		case "sha256":
			if len(expected.Digest) != sha256.Size {
				return ResolvedArtifact{}, fmt.Errorf("%w: digest SHA-256 adicional inválido", ErrInvalidDescriptor)
			}
			additionalHashers[index] = sha256.New()
		case "sha512":
			if len(expected.Digest) != sha512.Size {
				return ResolvedArtifact{}, fmt.Errorf("%w: digest SHA-512 inválido", ErrInvalidDescriptor)
			}
			additionalHashers[index] = sha512.New()
		default:
			return ResolvedArtifact{}, fmt.Errorf("%w: algoritmo hash adicional no soportado %q", ErrInvalidDescriptor, expected.Algorithm)
		}
	}

	parts := strings.Split(descriptor.RelativePath, "/")
	var finalInfo os.FileInfo
	for index := range parts {
		relativePart := filepath.FromSlash(strings.Join(parts[:index+1], "/"))
		info, err := resolver.root.Lstat(relativePart)
		if err != nil {
			return ResolvedArtifact{}, fmt.Errorf("localizar artefacto %q bajo raíz confinada: %w", descriptor.ID, err)
		}
		if info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			resolver.recordIncident(descriptor, "artifact.path_rejected", "La ruta del artefacto contiene un enlace o reparse point no permitido.")
			return ResolvedArtifact{}, fmt.Errorf("%w: no se permiten symlinks ni reparse points en la ruta del artefacto", ErrArtifactPath)
		}
		if index < len(parts)-1 && !info.IsDir() {
			resolver.recordIncident(descriptor, "artifact.path_rejected", "Un componente intermedio de la ruta no es un directorio.")
			return ResolvedArtifact{}, fmt.Errorf("%w: un componente intermedio no es directorio", ErrArtifactPath)
		}
		if index == len(parts)-1 {
			if !info.Mode().IsRegular() {
				resolver.recordIncident(descriptor, "artifact.path_rejected", "El destino del artefacto no es un archivo regular.")
				return ResolvedArtifact{}, fmt.Errorf("%w: el artefacto debe ser un archivo regular", ErrArtifactPath)
			}
			finalInfo = info
		}
	}

	relativePath := filepath.FromSlash(descriptor.RelativePath)
	file, err := resolver.root.Open(relativePath)
	if err != nil {
		return ResolvedArtifact{}, fmt.Errorf("abrir artefacto confinado a la raíz: %w", err)
	}
	defer file.Close()
	openedInfo, err := file.Stat()
	if err != nil || !openedInfo.Mode().IsRegular() || !os.SameFile(finalInfo, openedInfo) {
		resolver.recordIncident(descriptor, "artifact.path_substituted", "No se pudo confirmar que el archivo abierto sea el mismo que fue inspeccionado.")
		return ResolvedArtifact{}, fmt.Errorf("%w: el archivo cambió entre la inspección y la apertura", ErrArtifactPath)
	}
	if openedInfo.Size() > resolver.maxBytes {
		return ResolvedArtifact{}, fmt.Errorf("%w: el tamaño del artefacto supera el límite", ErrInvalidDescriptor)
	}
	if openedInfo.Size() != descriptor.SizeBytes {
		resolver.recordIncident(descriptor, "artifact.integrity_mismatch", "El tamaño del archivo instalado no coincide con el descriptor confiable.")
		return ResolvedArtifact{}, ErrArtifactIntegrity
	}

	sha256Hasher := sha256.New()
	writers := make([]io.Writer, 0, len(additionalHashers)+1)
	writers = append(writers, sha256Hasher)
	for _, hasher := range additionalHashers {
		writers = append(writers, hasher)
	}
	bytesRead, err := io.Copy(io.MultiWriter(writers...), io.LimitReader(file, resolver.maxBytes+1))
	if err != nil {
		resolver.recordIncident(descriptor, "artifact.read_failed", "No se pudo leer el archivo para verificar su integridad.")
		return ResolvedArtifact{}, fmt.Errorf("calcular hashes del artefacto: %w", err)
	}
	if bytesRead > resolver.maxBytes {
		return ResolvedArtifact{}, fmt.Errorf("%w: el archivo excede el límite de lectura", ErrInvalidDescriptor)
	}
	if bytesRead != descriptor.SizeBytes {
		resolver.recordIncident(descriptor, "artifact.integrity_mismatch", "La cantidad de bytes leídos no coincide con el descriptor confiable.")
		return ResolvedArtifact{}, ErrArtifactIntegrity
	}
	if hex.EncodeToString(sha256Hasher.Sum(nil)) != descriptor.SHA256 {
		resolver.recordIncident(descriptor, "artifact.integrity_mismatch", "El SHA-256 del archivo instalado no coincide con el descriptor confiable.")
		return ResolvedArtifact{}, ErrArtifactIntegrity
	}
	for index, expected := range expectedHashes {
		if !hmac.Equal(additionalHashers[index].Sum(nil), expected.Digest) {
			resolver.recordIncident(descriptor, "artifact.integrity_mismatch", "Un hash adicional del catálogo no coincide con los bytes locales.")
			return ResolvedArtifact{}, ErrArtifactIntegrity
		}
	}

	finalOpenedInfo, err := file.Stat()
	if err != nil || !os.SameFile(openedInfo, finalOpenedInfo) || openedInfo.Size() != finalOpenedInfo.Size() || !openedInfo.ModTime().Equal(finalOpenedInfo.ModTime()) {
		resolver.recordIncident(descriptor, "artifact.path_substituted", "El archivo cambió durante la verificación de integridad.")
		return ResolvedArtifact{}, fmt.Errorf("%w: el archivo cambió durante la verificación", ErrArtifactPath)
	}
	finalPathInfo, err := resolver.root.Lstat(relativePath)
	if err != nil || finalPathInfo.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 || !finalPathInfo.Mode().IsRegular() || !os.SameFile(finalOpenedInfo, finalPathInfo) {
		resolver.recordIncident(descriptor, "artifact.path_substituted", "La ruta del artefacto fue sustituida durante la verificación.")
		return ResolvedArtifact{}, fmt.Errorf("%w: la ruta fue sustituida durante la verificación", ErrArtifactPath)
	}

	return ResolvedArtifact{
		Descriptor: descriptor,
		Path:       filepath.Join(resolver.rootPath, relativePath),
		Size:       bytesRead,
		descriptor: descriptor,
		path:       filepath.Join(resolver.rootPath, relativePath),
		size:       bytesRead,
		fileInfo:   finalOpenedInfo,
		resolver:   resolver,
	}, nil
}

// Revalidate reopens and rehashes a previously resolved artifact immediately
// before a future caller uses its path. In addition to descriptor bytes, it
// requires the path to still identify the exact same filesystem object that
// Resolve originally inspected. A same-byte replacement is rejected.
//
// This is a point-in-time preflight, not an atomic execute-by-handle primitive:
// callers must still protect the managed directory against untrusted writes
// and minimize the gap between Revalidate and process creation.
func (resolver *Resolver) Revalidate(previous ResolvedArtifact) (ResolvedArtifact, error) {
	return resolver.RevalidateWithHashes(previous, nil)
}

// RevalidateWithHashes reopens the same filesystem object and verifies both
// Artifact v1 SHA-256 and the complete authenticated catalog hash set.
func (resolver *Resolver) RevalidateWithHashes(previous ResolvedArtifact, hashes []ContentHash) (ResolvedArtifact, error) {
	if resolver == nil {
		return ResolvedArtifact{}, fmt.Errorf("resolver de artefactos no inicializado")
	}
	if previous.resolver != resolver || previous.fileInfo == nil || previous.Path == "" ||
		previous.Descriptor != previous.descriptor || previous.Path != previous.path || previous.Size != previous.size {
		return ResolvedArtifact{}, ErrArtifactNotResolved
	}

	resolver.mu.RLock()
	defer resolver.mu.RUnlock()
	current, err := resolver.resolveLockedWithHashes(previous.descriptor, hashes)
	if err != nil {
		return ResolvedArtifact{}, err
	}
	if current.Path != previous.Path || !os.SameFile(previous.fileInfo, current.fileInfo) {
		resolver.recordIncident(previous.Descriptor, "artifact.identity_changed", "La ruta ya no identifica el mismo archivo que fue verificado previamente.")
		return ResolvedArtifact{}, ErrArtifactIdentityChanged
	}
	return current, nil
}

// Root confines lookup and open operations beneath the held directory handle.
// It rejects symlinks that escape the root and resolves Windows reparse points
// within its platform implementation. The returned path is still a point-in-time
// name, not an executable capability: the supervisor must reopen it through a
// managed root immediately before process creation and protect the directory
// against untrusted writes.
