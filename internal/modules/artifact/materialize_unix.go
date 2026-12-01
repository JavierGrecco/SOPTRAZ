//go:build darwin || linux

package artifact

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/JavierGrecco/SOPTRAZ/internal/platform/protectedtree"
	"golang.org/x/sys/unix"
)

const (
	privateInternalDir = ".soptraz-internal"
	privateStageDir    = ".soptraz-internal/staging"
	privateMarkerPath  = ".soptraz-internal/root.marker"
	privateLockPath    = ".soptraz-internal/materialize.lock"
	privateRootMarker  = "SOPTRAZ_PRIVATE_ARTIFACT_ROOT\n1\n"
)

// NewPrivateResolver creates a new artifact root under an already protected
// parent. The leaf must not exist: creating it here proves that no other
// principal could have opened a writer before the root became private.
func NewPrivateResolver(parent, leaf string) (*Resolver, error) {
	return NewPrivateResolverWithDiagnostics(parent, leaf, nil)
}

// NewPrivateResolverWithDiagnostics is NewPrivateResolver with incident
// reporting enabled. The parent is inspected by descriptor before mkdir;
// the new root is created with owner-only permissions and inspected again.
func NewPrivateResolverWithDiagnostics(parent, leaf string, recorder DiagnosticRecorder) (*Resolver, error) {
	if !validPrivateRootLeaf(leaf) {
		return nil, fmt.Errorf("%w: nombre de raíz privada inválido", ErrManagedRootInvalid)
	}
	absoluteParent, err := filepath.Abs(parent)
	if err != nil {
		return nil, fmt.Errorf("%w: no se pudo resolver el directorio padre", ErrManagedRootInvalid)
	}
	absoluteParent = filepath.Clean(absoluteParent)
	canonicalParent, err := protectedtree.InspectDirectory(absoluteParent)
	if err != nil {
		return nil, fmt.Errorf("%w: el directorio padre no es verificable: %v", ErrArtifactMaterializerUnavailable, err)
	}
	// Use the descriptor inspector's canonical path, never continue through a
	// caller-provided symlink alias when creating the managed root.
	rootPath := filepath.Join(canonicalParent, leaf)
	if _, err := os.Lstat(rootPath); err == nil {
		return nil, ErrManagedRootAlreadyExists
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%w: no se pudo comprobar el destino", ErrArtifactMaterializerUnavailable)
	}
	if err := os.Mkdir(rootPath, 0o700); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return nil, ErrManagedRootAlreadyExists
		}
		return nil, fmt.Errorf("%w: no se pudo crear la raíz privada", ErrArtifactMaterializerUnavailable)
	}
	if err := syncAbsoluteDirectory(canonicalParent); err != nil {
		removeErr := os.Remove(rootPath)
		parentSyncErr := syncAbsoluteDirectory(canonicalParent)
		return nil, errors.Join(
			fmt.Errorf("%w: fsync del directorio padre de la raíz privada falló", ErrArtifactMaterializerUnavailable),
			removeErr,
			parentSyncErr,
		)
	}

	resolver, err := newResolverWithDiagnostics(rootPath, CurrentPlatform(), DefaultMaxArtifactBytes, recorder)
	if err != nil {
		removeErr := os.Remove(rootPath)
		parentSyncErr := syncAbsoluteDirectory(canonicalParent)
		return nil, errors.Join(
			fmt.Errorf("%w: no se pudo abrir la raíz privada", ErrArtifactMaterializerUnavailable),
			removeErr,
			parentSyncErr,
		)
	}
	if err := initializePrivateLayout(resolver); err != nil {
		closeErr := resolver.Close()
		cleanupErr := errors.Join(
			os.Remove(filepath.Join(rootPath, privateStageDir)),
			os.Remove(privateMarkerAbsolute(rootPath)),
			os.Remove(filepath.Join(rootPath, privateInternalDir)),
			os.Remove(rootPath),
			syncAbsoluteDirectory(canonicalParent),
		)
		return nil, errors.Join(err, closeErr, cleanupErr)
	}
	resolver.materializeEnabled = true
	return resolver, nil
}

// OpenOrCreatePrivateResolver creates a private artifact root when absent,
// or reopens an existing root only after validating its marker and full tree.
func OpenOrCreatePrivateResolver(parent, leaf string) (*Resolver, error) {
	return OpenOrCreatePrivateResolverWithDiagnostics(parent, leaf, nil)
}

// OpenOrCreatePrivateResolverWithDiagnostics is the application lifecycle
// constructor. Existing paths are never adopted unless they pass the same
// descriptor-bound private-root validation used by OpenPrivateResolver.
func OpenOrCreatePrivateResolverWithDiagnostics(parent, leaf string, recorder DiagnosticRecorder) (*Resolver, error) {
	if !validPrivateRootLeaf(leaf) {
		return nil, fmt.Errorf("%w: nombre de raíz privada inválido", ErrManagedRootInvalid)
	}
	absoluteParent, err := filepath.Abs(parent)
	if err != nil {
		return nil, fmt.Errorf("%w: no se pudo resolver el directorio padre", ErrManagedRootInvalid)
	}
	canonicalParent, err := protectedtree.InspectDirectory(filepath.Clean(absoluteParent))
	if err != nil {
		return nil, fmt.Errorf("%w: el directorio padre no es verificable: %v", ErrArtifactMaterializerUnavailable, err)
	}
	rootPath := filepath.Join(canonicalParent, leaf)
	if _, err := os.Lstat(rootPath); err == nil {
		return OpenPrivateResolverWithDiagnostics(rootPath, recorder)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%w: no se pudo comprobar el destino", ErrArtifactMaterializerUnavailable)
	}

	resolver, err := NewPrivateResolverWithDiagnostics(canonicalParent, leaf, recorder)
	if errors.Is(err, ErrManagedRootAlreadyExists) {
		// Another SOPTRAZ instance may have created the same protected root
		// after the initial Lstat. Reopen only through the full validation path.
		return OpenPrivateResolverWithDiagnostics(rootPath, recorder)
	}
	return resolver, err
}

func validPrivateRootLeaf(leaf string) bool {
	return portablePathComponent(leaf) && leaf != "." && leaf != ".." &&
		!strings.ContainsAny(leaf, "/\\")
}

// OpenPrivateResolver reopens a root originally created by
// NewPrivateResolver. It requires the private-root marker and revalidates the
// complete directory/ACL tree before enabling future materialization.
func OpenPrivateResolver(rootPath string) (*Resolver, error) {
	return OpenPrivateResolverWithDiagnostics(rootPath, nil)
}

// OpenPrivateResolverWithDiagnostics reopens a previously created private root
// and attaches the current execution's diagnostics recorder.
func OpenPrivateResolverWithDiagnostics(rootPath string, recorder DiagnosticRecorder) (*Resolver, error) {
	absolute, err := filepath.Abs(rootPath)
	if err != nil {
		return nil, ErrManagedRootInvalid
	}
	absolute = filepath.Clean(absolute)
	canonical, err := protectedtree.InspectDirectory(absolute)
	if err != nil || canonical != absolute {
		return nil, fmt.Errorf("%w: la raíz existente no es verificable: %v", ErrArtifactMaterializerUnavailable, err)
	}
	resolver, err := newResolverWithDiagnostics(absolute, CurrentPlatform(), DefaultMaxArtifactBytes, recorder)
	if err != nil {
		return nil, fmt.Errorf("%w: no se pudo abrir la raíz existente", ErrArtifactMaterializerUnavailable)
	}
	if err := validatePrivateLayout(resolver); err != nil {
		_ = resolver.Close()
		return nil, err
	}
	resolver.materializeEnabled = true
	return resolver, nil
}

func privateMarkerAbsolute(root string) string {
	return filepath.Join(root, filepath.FromSlash(privateMarkerPath))
}

func initializePrivateLayout(resolver *Resolver) error {
	if err := resolver.root.Mkdir(privateInternalDir, 0o700); err != nil {
		return fmt.Errorf("%w: no se pudo crear el directorio interno", ErrArtifactMaterializerUnavailable)
	}
	if err := resolver.root.Mkdir(privateStageDir, 0o700); err != nil {
		return fmt.Errorf("%w: no se pudo crear el staging privado", ErrArtifactMaterializerUnavailable)
	}
	marker, err := resolver.root.OpenFile(privateMarkerPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("%w: no se pudo crear el marcador de raíz privada", ErrArtifactMaterializerUnavailable)
	}
	_, writeErr := io.WriteString(marker, privateRootMarker)
	syncErr := marker.Sync()
	closeErr := marker.Close()
	if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
		return fmt.Errorf("%w: no se pudo persistir el marcador de raíz privada: %v", ErrArtifactMaterializerUnavailable, err)
	}
	if err := validatePrivateLayout(resolver); err != nil {
		return err
	}
	if err := syncDirectory(resolver.root, privateInternalDir); err != nil {
		return fmt.Errorf("%w: fsync del directorio interno falló", ErrArtifactMaterializerUnavailable)
	}
	if err := syncDirectory(resolver.root, "."); err != nil {
		return fmt.Errorf("%w: fsync de la raíz privada falló", ErrArtifactMaterializerUnavailable)
	}
	return nil
}

func validatePrivateLayout(resolver *Resolver) error {
	if resolver == nil || resolver.root == nil {
		return ErrArtifactMaterializerUnavailable
	}
	canonical, err := protectedtree.InspectDirectory(resolver.rootPath)
	if err != nil || canonical != resolver.rootPath {
		return fmt.Errorf("%w: raíz privada no verificable: %v", ErrArtifactMaterializerUnavailable, err)
	}
	privateDirectories := []struct {
		relative string
		absolute string
	}{
		{relative: ".", absolute: resolver.rootPath},
		{relative: privateInternalDir, absolute: filepath.Join(resolver.rootPath, privateInternalDir)},
		{relative: privateStageDir, absolute: filepath.Join(resolver.rootPath, filepath.FromSlash(privateStageDir))},
	}
	for _, directory := range privateDirectories {
		info, statErr := resolver.root.Lstat(directory.relative)
		if statErr != nil || !info.IsDir() ||
			info.Mode().Perm() != 0o700 ||
			info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
			return fmt.Errorf("%w: el directorio %q no conserva permisos privados 0700", ErrManagedRootInvalid, directory.relative)
		}
		canonicalDirectory, inspectErr := protectedtree.InspectDirectory(directory.absolute)
		if inspectErr != nil || canonicalDirectory != directory.absolute {
			return fmt.Errorf("%w: directorio interno no verificable: %v", ErrArtifactMaterializerUnavailable, inspectErr)
		}
	}
	markerInfo, markerErr := resolver.root.Lstat(privateMarkerPath)
	if markerErr != nil || markerInfo.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 || !markerInfo.Mode().IsRegular() {
		return ErrManagedRootInvalid
	}
	marker, err := resolver.root.Open(privateMarkerPath)
	if err != nil {
		return fmt.Errorf("%w: falta el marcador de raíz privada", ErrManagedRootInvalid)
	}
	info, statErr := marker.Stat()
	data, readErr := io.ReadAll(io.LimitReader(marker, int64(len(privateRootMarker))+1))
	closeErr := marker.Close()
	if err := errors.Join(statErr, readErr, closeErr); err != nil {
		return fmt.Errorf("%w: no se pudo leer el marcador", ErrArtifactMaterializerUnavailable)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 || string(data) != privateRootMarker {
		return ErrManagedRootInvalid
	}
	return nil
}

// Materialize copies an exact descriptor-sized stream into a private staging
// file, hashes while writing, fsyncs, and atomically publishes without
// replacing an existing path. Only a Resolver created/opened as private can
// materialize. source is treated as untrusted input.
func (resolver *Resolver) Materialize(ctx context.Context, descriptor Descriptor, source io.Reader) (ResolvedArtifact, error) {
	if resolver == nil {
		return ResolvedArtifact{}, ErrArtifactMaterializerUnavailable
	}
	if ctx == nil || source == nil {
		return ResolvedArtifact{}, fmt.Errorf("%w: contexto o fuente ausente", ErrArtifactMaterializerUnavailable)
	}
	resolver.mu.RLock()
	defer resolver.mu.RUnlock()
	if resolver.closed || resolver.root == nil {
		return ResolvedArtifact{}, ErrResolverClosed
	}
	if !resolver.materializeEnabled {
		return ResolvedArtifact{}, ErrArtifactMaterializerUnavailable
	}
	resolver.materializeMu.Lock()
	defer resolver.materializeMu.Unlock()
	return resolver.materializeLocked(ctx, descriptor, source)
}

func (resolver *Resolver) materializeLocked(ctx context.Context, descriptor Descriptor, source io.Reader) (result ResolvedArtifact, returnErr error) {
	if err := descriptor.Validate(); err != nil {
		return ResolvedArtifact{}, err
	}
	defer func() {
		if returnErr != nil {
			resolver.recordMaterializationFailure(descriptor, returnErr)
		}
	}()
	if descriptor.OS != resolver.platform.OS || descriptor.Architecture != resolver.platform.Architecture {
		return ResolvedArtifact{}, ErrUnsupportedPlatform
	}
	if err := validatePrivateLayout(resolver); err != nil {
		return ResolvedArtifact{}, err
	}

	lockFile, err := openMaterializeLock(resolver.root)
	if err != nil {
		return ResolvedArtifact{}, err
	}
	defer func() {
		unlockErr := unix.Flock(int(lockFile.Fd()), unix.LOCK_UN)
		closeErr := lockFile.Close()
		if err := errors.Join(unlockErr, closeErr); err != nil {
			returnErr = errors.Join(returnErr, fmt.Errorf("%w: no se pudo liberar el lock", ErrArtifactMaterializerUnavailable))
			result = ResolvedArtifact{}
		}
	}()

	if err := cleanupStaging(resolver.root); err != nil {
		return ResolvedArtifact{}, err
	}
	createdDirs, err := ensureArtifactParents(resolver, descriptor.RelativePath)
	if err != nil {
		return ResolvedArtifact{}, err
	}
	cleanupCreatedDirs := true
	defer func() {
		if cleanupCreatedDirs {
			if cleanupErr := cleanupCreatedDirectories(resolver.root, createdDirs); cleanupErr != nil {
				returnErr = errors.Join(
					returnErr,
					fmt.Errorf("%w: no se pudieron limpiar los directorios creados: %w", ErrArtifactMaterializerUnavailable, cleanupErr),
				)
				result = ResolvedArtifact{}
			}
		}
	}()

	relativePath := filepath.FromSlash(descriptor.RelativePath)
	if _, err := resolver.root.Lstat(relativePath); err == nil {
		return ResolvedArtifact{}, ErrArtifactAlreadyInstalled
	} else if !errors.Is(err, fs.ErrNotExist) {
		return ResolvedArtifact{}, fmt.Errorf("%w: no se pudo inspeccionar el destino", ErrArtifactMaterializerUnavailable)
	}

	stagePath, file, err := createStageFile(resolver.root)
	if err != nil {
		return ResolvedArtifact{}, err
	}
	stageOwned := true
	defer func() {
		if stageOwned {
			if cleanupErr := cleanupStageFile(resolver.root, stagePath, file); cleanupErr != nil {
				returnErr = errors.Join(
					returnErr,
					fmt.Errorf("%w: no se pudo limpiar el staging temporal: %w", ErrArtifactMaterializerUnavailable, cleanupErr),
				)
				result = ResolvedArtifact{}
			}
		}
	}()

	hasher := sha256.New()
	bytesWritten, err := copyContext(ctx, file, source, hasher, descriptor.SizeBytes)
	if err != nil {
		return ResolvedArtifact{}, fmt.Errorf("copiar bytes del target al staging privado: %w", err)
	}
	if bytesWritten != descriptor.SizeBytes || hex.EncodeToString(hasher.Sum(nil)) != descriptor.SHA256 {
		return ResolvedArtifact{}, ErrArtifactIntegrity
	}
	if err := ctx.Err(); err != nil {
		return ResolvedArtifact{}, err
	}
	if err := file.Chmod(0o700); err != nil {
		return ResolvedArtifact{}, fmt.Errorf("%w: no se pudo fijar el modo ejecutable privado", ErrArtifactMaterializerUnavailable)
	}
	if err := file.Sync(); err != nil {
		return ResolvedArtifact{}, fmt.Errorf("%w: fsync del artefacto temporal falló", ErrArtifactMaterializerUnavailable)
	}
	stagedInfo, err := file.Stat()
	if err != nil {
		return ResolvedArtifact{}, fmt.Errorf("%w: no se pudo verificar el staging", ErrArtifactMaterializerUnavailable)
	}
	if err := file.Close(); err != nil {
		return ResolvedArtifact{}, fmt.Errorf("%w: no se pudo cerrar el writer del staging", ErrArtifactMaterializerUnavailable)
	}
	file = nil

	stageAbsolute := filepath.Join(resolver.rootPath, filepath.FromSlash(stagePath))
	canonicalStage, inspectErr := protectedtree.InspectExecutable(stageAbsolute)
	if inspectErr != nil || canonicalStage != stageAbsolute {
		return ResolvedArtifact{}, fmt.Errorf("%w: el staging no cumple la política de protección: %v", ErrArtifactMaterializerUnavailable, inspectErr)
	}
	if _, err := resolver.root.Lstat(relativePath); err == nil {
		return ResolvedArtifact{}, ErrArtifactAlreadyInstalled
	} else if !errors.Is(err, fs.ErrNotExist) {
		return ResolvedArtifact{}, fmt.Errorf("%w: el destino cambió antes de publicar", ErrArtifactMaterializerUnavailable)
	}
	if err := ctx.Err(); err != nil {
		return ResolvedArtifact{}, err
	}

	if err := renamePrivateNoReplace(resolver.root, resolver.rootPath, stagePath, relativePath); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return ResolvedArtifact{}, ErrArtifactAlreadyInstalled
		}
		return ResolvedArtifact{}, fmt.Errorf("%w: publicación atómica exclusiva del artefacto falló: %v", ErrArtifactMaterializerUnavailable, err)
	}
	stageOwned = false
	published := true
	defer func() {
		if published {
			// Remove only the exact inode published by this transaction; never
			// unlink a replacement that appeared after publication.
			if cleanupErr := removePublishedArtifactIfSame(resolver.root, relativePath, stagedInfo); cleanupErr != nil {
				returnErr = errors.Join(
					returnErr,
					fmt.Errorf("%w: no se pudo revertir la publicación fallida: %w", ErrArtifactMaterializerUnavailable, cleanupErr),
				)
				result = ResolvedArtifact{}
			}
		}
	}()

	if err := syncDirectory(resolver.root, privateStageDir); err != nil {
		return ResolvedArtifact{}, fmt.Errorf("%w: fsync del staging tras publicar falló", ErrArtifactMaterializerUnavailable)
	}
	if err := syncDirectory(resolver.root, pathpkgDir(relativePath)); err != nil {
		return ResolvedArtifact{}, fmt.Errorf("%w: fsync del directorio destino falló", ErrArtifactMaterializerUnavailable)
	}
	if err := ctx.Err(); err != nil {
		return ResolvedArtifact{}, err
	}
	resolved, err := resolver.resolveLocked(descriptor)
	if err != nil {
		return ResolvedArtifact{}, fmt.Errorf("revalidar bytes publicados: %w", err)
	}
	if resolved.fileInfo == nil || !os.SameFile(stagedInfo, resolved.fileInfo) {
		return ResolvedArtifact{}, ErrArtifactIdentityChanged
	}

	published = false
	cleanupCreatedDirs = false
	return resolved, nil
}


// renamePrivateNoReplace publishes a staged file without ever replacing an
// existing destination. Both directory descriptors are opened beneath root;
// the native syscall then performs the exclusive rename relative to those
// descriptors, avoiding a check-then-rename overwrite race.
func renamePrivateNoReplace(root *os.Root, rootPath, source, destination string) error {
	if root == nil || rootPath == "" {
		return ErrArtifactMaterializerUnavailable
	}
	sourceSlash := filepath.ToSlash(source)
	destinationSlash := filepath.ToSlash(destination)
	if path.Clean(sourceSlash) != sourceSlash || path.Clean(destinationSlash) != destinationSlash {
		return ErrArtifactPath
	}
	sourceName := path.Base(sourceSlash)
	destinationName := path.Base(destinationSlash)
	if sourceName == "" || sourceName == "." || sourceName == ".." ||
		destinationName == "" || destinationName == "." || destinationName == ".." {
		return ErrArtifactPath
	}

	sourceDirectory, err := openPrivatePublishDirectory(root, rootPath, path.Dir(sourceSlash))
	if err != nil {
		return err
	}
	defer sourceDirectory.Close()

	destinationDirectory, err := openPrivatePublishDirectory(root, rootPath, path.Dir(destinationSlash))
	if err != nil {
		return err
	}
	defer destinationDirectory.Close()

	return renameNoReplaceAt(
		int(sourceDirectory.Fd()),
		sourceName,
		int(destinationDirectory.Fd()),
		destinationName,
	)
}

func openPrivatePublishDirectory(root *os.Root, rootPath, relative string) (*os.File, error) {
	if relative == "" {
		relative = "."
	}
	relativePath := filepath.FromSlash(relative)
	directory, err := root.Open(relativePath)
	if err != nil {
		return nil, fmt.Errorf("%w: no se pudo abrir un directorio de publicación confinado", ErrArtifactMaterializerUnavailable)
	}
	fail := func() (*os.File, error) {
		_ = directory.Close()
		return nil, ErrArtifactMaterializerUnavailable
	}

	openedInfo, err := directory.Stat()
	if err != nil || !openedInfo.IsDir() || openedInfo.Mode()&os.ModeSymlink != 0 ||
		openedInfo.Mode().Perm()&0o077 != 0 {
		return fail()
	}

	absolute := filepath.Clean(filepath.Join(rootPath, relativePath))
	canonical, err := protectedtree.InspectDirectory(absolute)
	if err != nil || canonical != absolute {
		return fail()
	}
	pathInfo, err := root.Lstat(relativePath)
	if err != nil || !pathInfo.IsDir() || pathInfo.Mode()&os.ModeSymlink != 0 ||
		pathInfo.Mode().Perm()&0o077 != 0 || !os.SameFile(openedInfo, pathInfo) {
		return fail()
	}
	return directory, nil
}

func ensureArtifactParents(resolver *Resolver, relativePath string) ([]string, error) {
	parts := strings.Split(path.Dir(relativePath), "/")
	if len(parts) == 1 && parts[0] == "." {
		return nil, nil
	}
	created := make([]string, 0, len(parts))
	cleanupOnFailure := func(primary error) ([]string, error) {
		return nil, errors.Join(primary, cleanupCreatedDirectories(resolver.root, created))
	}
	current := ""
	for _, part := range parts {
		if current == "" {
			current = part
		} else {
			current = path.Join(current, part)
		}
		rel := filepath.FromSlash(current)
		info, err := resolver.root.Lstat(rel)
		if errors.Is(err, fs.ErrNotExist) {
			if err := resolver.root.Mkdir(rel, 0o700); err != nil {
				return cleanupOnFailure(fmt.Errorf("%w: no se pudo crear un directorio privado", ErrArtifactMaterializerUnavailable))
			}
			created = append(created, rel)
			if err := syncDirectory(resolver.root, pathpkgDir(rel)); err != nil {
				return cleanupOnFailure(fmt.Errorf("%w: fsync del directorio padre recién creado falló: %w", ErrArtifactMaterializerUnavailable, err))
			}
			info, err = resolver.root.Lstat(rel)
		}
		if err != nil || info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 || !info.IsDir() {
			return cleanupOnFailure(fmt.Errorf("%w: directorio destino no válido", ErrArtifactPath))
		}
		if info.Mode().Perm()&0o077 != 0 {
			return cleanupOnFailure(fmt.Errorf("%w: directorio administrado no es privado", ErrArtifactMaterializerUnavailable))
		}
		absolute := filepath.Join(resolver.rootPath, rel)
		canonical, inspectErr := protectedtree.InspectDirectory(absolute)
		if inspectErr != nil || canonical != absolute {
			return cleanupOnFailure(fmt.Errorf("%w: ancestro destino no verificable: %v", ErrArtifactMaterializerUnavailable, inspectErr))
		}
	}
	return created, nil
}

func cleanupCreatedDirectories(root *os.Root, directories []string) error {
	var cleanupErr error
	for i := len(directories) - 1; i >= 0; i-- {
		relative := directories[i]
		if err := root.Remove(relative); err != nil && !errors.Is(err, fs.ErrNotExist) {
			cleanupErr = errors.Join(cleanupErr, fmt.Errorf("remover directorio %q: %w", relative, err))
		}
		if err := syncDirectory(root, pathpkgDir(relative)); err != nil {
			cleanupErr = errors.Join(cleanupErr, fmt.Errorf("sincronizar padre de %q: %w", relative, err))
		}
	}
	return cleanupErr
}

func cleanupStageFile(root *os.Root, relative string, file *os.File) error {
	var cleanupErr error
	if file != nil {
		if err := file.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
			cleanupErr = errors.Join(cleanupErr, fmt.Errorf("cerrar staging %q: %w", relative, err))
		}
	}
	if err := root.Remove(relative); err != nil && !errors.Is(err, fs.ErrNotExist) {
		cleanupErr = errors.Join(cleanupErr, fmt.Errorf("remover staging %q: %w", relative, err))
	}
	if err := syncDirectory(root, privateStageDir); err != nil {
		cleanupErr = errors.Join(cleanupErr, fmt.Errorf("sincronizar staging: %w", err))
	}
	return cleanupErr
}

func removePublishedArtifactIfSame(root *os.Root, relative string, stagedInfo os.FileInfo) error {
	info, err := root.Lstat(relative)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspeccionar publicación %q: %w", relative, err)
	}
	if stagedInfo == nil || !os.SameFile(stagedInfo, info) {
		return ErrArtifactIdentityChanged
	}
	if err := root.Remove(relative); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remover publicación %q: %w", relative, err)
	}
	if err := syncDirectory(root, pathpkgDir(relative)); err != nil {
		return fmt.Errorf("sincronizar padre de publicación %q: %w", relative, err)
	}
	return nil
}

func syncAbsoluteDirectory(absolute string) error {
	directory, err := os.Open(absolute)
	if err != nil {
		return err
	}
	syncErr := directory.Sync()
	closeErr := directory.Close()
	return errors.Join(syncErr, closeErr)
}

func createStageFile(root *os.Root) (string, *os.File, error) {
	for attempt := 0; attempt < 8; attempt++ {
		var nonce [16]byte
		if _, err := rand.Read(nonce[:]); err != nil {
			return "", nil, fmt.Errorf("%w: no se pudo generar un nombre temporal", ErrArtifactMaterializerUnavailable)
		}
		name := "stage-" + hex.EncodeToString(nonce[:]) + ".tmp"
		relative := filepath.Join(privateStageDir, name)
		file, err := root.OpenFile(relative, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil {
			return relative, file, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", nil, fmt.Errorf("%w: no se pudo crear un staging exclusivo", ErrArtifactMaterializerUnavailable)
		}
	}
	return "", nil, fmt.Errorf("%w: no se pudo reservar un nombre de staging", ErrArtifactMaterializerUnavailable)
}

func copyContext(ctx context.Context, destination io.Writer, source io.Reader, hasher io.Writer, expected int64) (int64, error) {
	buffer := make([]byte, 32*1024)
	var total int64
	noProgress := 0
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		read, readErr := source.Read(buffer)
		if read > 0 {
			noProgress = 0
			if int64(read) > expected-total {
				return total, ErrArtifactIntegrity
			}
			if err := writeAll(destination, buffer[:read]); err != nil {
				return total, err
			}
			if _, err := hasher.Write(buffer[:read]); err != nil {
				return total, err
			}
			total += int64(read)
		} else if readErr == nil {
			noProgress++
			if noProgress > 100 {
				return total, io.ErrNoProgress
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			return total, readErr
		}
	}
	if total != expected {
		return total, ErrArtifactIntegrity
	}
	return total, nil
}

func writeAll(destination io.Writer, data []byte) error {
	for len(data) > 0 {
		written, err := destination.Write(data)
		if written > 0 {
			data = data[written:]
		}
		if err != nil {
			return err
		}
		if written == 0 {
			return io.ErrShortWrite
		}
	}
	return nil
}

func openMaterializeLock(root *os.Root) (*os.File, error) {
	if root == nil {
		return nil, ErrArtifactMaterializerUnavailable
	}
	lockPath := filepath.FromSlash(privateLockPath)

	// The lock file is created lazily for roots that were opened from disk.
	// Two independent Resolver handles can both observe ENOENT, so creation
	// must be exclusive and EEXIST must transition to an ordinary open rather
	// than treating the losing creator as a materialization failure.
	for attempt := 0; attempt < 8; attempt++ {
		pathInfo, statErr := root.Lstat(lockPath)
		var lockFile *os.File
		switch {
		case errors.Is(statErr, fs.ErrNotExist):
			lockFile, statErr = root.OpenFile(lockPath, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
			if errors.Is(statErr, fs.ErrExist) {
				continue
			}
			if statErr != nil {
				return nil, fmt.Errorf("%w: no se pudo crear el lock exclusivo de instalación: %v", ErrArtifactMaterializerUnavailable, statErr)
			}
		case statErr != nil:
			return nil, fmt.Errorf("%w: no se pudo inspeccionar el lock de instalación: %v", ErrArtifactMaterializerUnavailable, statErr)
		default:
			if !pathInfo.Mode().IsRegular() || pathInfo.Mode().Perm()&0o077 != 0 {
				return nil, ErrArtifactMaterializerUnavailable
			}
			lockFile, statErr = root.OpenFile(lockPath, os.O_RDWR, 0)
			if errors.Is(statErr, fs.ErrNotExist) {
				continue
			}
			if statErr != nil {
				return nil, fmt.Errorf("%w: no se pudo abrir el lock de instalación: %v", ErrArtifactMaterializerUnavailable, statErr)
			}
		}

		openedInfo, openedErr := lockFile.Stat()
		currentPathInfo, pathErr := root.Lstat(lockPath)
		if openedErr != nil || pathErr != nil ||
			!openedInfo.Mode().IsRegular() || openedInfo.Mode().Perm()&0o077 != 0 ||
			!currentPathInfo.Mode().IsRegular() || currentPathInfo.Mode().Perm()&0o077 != 0 ||
			!os.SameFile(openedInfo, currentPathInfo) {
			_ = lockFile.Close()
			if errors.Is(pathErr, fs.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf("%w: el lock de instalación cambió durante su apertura", ErrArtifactMaterializerUnavailable)
		}

		if err := unix.Flock(int(lockFile.Fd()), unix.LOCK_EX); err != nil {
			_ = lockFile.Close()
			return nil, fmt.Errorf("%w: no se pudo adquirir el lock de instalación: %v", ErrArtifactMaterializerUnavailable, err)
		}
		return lockFile, nil
	}
	return nil, fmt.Errorf("%w: el lock de instalación cambió repetidamente durante su apertura", ErrArtifactMaterializerUnavailable)
}

func cleanupStaging(root *os.Root) error {
	directory, err := root.Open(privateStageDir)
	if err != nil {
		return fmt.Errorf("%w: no se pudo abrir el staging", ErrArtifactMaterializerUnavailable)
	}
	entries, readErr := directory.ReadDir(-1)
	closeErr := directory.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		return fmt.Errorf("%w: no se pudo inspeccionar el staging", ErrArtifactMaterializerUnavailable)
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), "stage-") || entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: objeto inesperado dentro del staging", ErrArtifactMaterializerUnavailable)
		}
		relative := filepath.Join(privateStageDir, entry.Name())
		info, err := root.Lstat(relative)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 {
			return fmt.Errorf("%w: archivo temporal no verificable", ErrArtifactMaterializerUnavailable)
		}
		if err := root.Remove(relative); err != nil {
			return fmt.Errorf("%w: no se pudo limpiar un staging huérfano", ErrArtifactMaterializerUnavailable)
		}
	}
	return syncDirectory(root, privateStageDir)
}

func syncDirectory(root *os.Root, relative string) error {
	if relative == "" || relative == "." {
		relative = "."
	}
	directory, err := root.Open(relative)
	if err != nil {
		return err
	}
	syncErr := directory.Sync()
	closeErr := directory.Close()
	return errors.Join(syncErr, closeErr)
}

func pathpkgDir(relative string) string {
	dir := path.Dir(filepath.ToSlash(relative))
	if dir == "." {
		return "."
	}
	return filepath.FromSlash(dir)
}
