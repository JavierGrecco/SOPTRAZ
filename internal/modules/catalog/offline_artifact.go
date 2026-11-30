package catalog

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/artifact"
	"github.com/JavierGrecco/SOPTRAZ/internal/platform/trustedtime"
)

var (
	ErrOfflineInstalledArtifactResolverUnavailable = errors.New("no hay un resolver local de artefactos")
	ErrOfflineInstalledArtifactMismatch            = errors.New("el resultado local no coincide con el target autenticado")
	ErrOfflineVerifiedArtifactUnavailable          = errors.New("la evidencia compuesta del artefacto offline no está disponible")
)

// OfflineVerifiedArtifact is an opaque, point-in-time combination of
// authenticated TUF metadata and bytes verified by the application-managed
// artifact resolver. Its private fields prevent callers from fabricating a
// metadata/path pair and presenting it as catalog-issued evidence.
//
// It is not an execution capability. Revalidate returns a second opaque token
// that keeps the authenticated metadata and the same-file filesystem identity
// bound together. A future runner must revalidate again immediately before
// process creation.
type OfflineVerifiedArtifact struct {
	metadata  OfflineVerifiedTarget
	installed artifact.ResolvedArtifact
	resolver  *artifact.Resolver
}

// RevalidatedOfflineArtifact is an opaque result from a successful second
// verification. It preserves the TUF provenance and the local artifact
// identity as one value; it does not grant permission to create a process.
type RevalidatedOfflineArtifact struct {
	metadata  OfflineVerifiedTarget
	installed artifact.ResolvedArtifact
	resolver  *artifact.Resolver
}

// Metadata returns a detached value copy of the authenticated TUF evidence.
func (verified OfflineVerifiedArtifact) Metadata() OfflineVerifiedTarget {
	return verified.metadata
}

// InstalledArtifact returns a value copy of the locally resolved artifact.
// Modifying the returned copy cannot change the opaque evidence retained here.
func (verified OfflineVerifiedArtifact) InstalledArtifact() artifact.ResolvedArtifact {
	return verified.installed
}

// Metadata returns a detached value copy of the authenticated TUF evidence.
func (verified RevalidatedOfflineArtifact) Metadata() OfflineVerifiedTarget {
	return verified.metadata
}

// InstalledArtifact returns a value copy of the revalidated local artifact.
// Modifying the returned copy cannot change the opaque evidence retained here.
func (verified RevalidatedOfflineArtifact) InstalledArtifact() artifact.ResolvedArtifact {
	return verified.installed
}

// Revalidate reopens the artifact with the same confined resolver, verifies
// its bytes again and requires the path to identify the exact same filesystem
// object that was originally resolved. The TUF metadata and local evidence
// remain bound in the returned opaque value.
func (verified OfflineVerifiedArtifact) Revalidate() (RevalidatedOfflineArtifact, error) {
	return revalidateOfflineArtifact(verified.metadata, verified.installed, verified.resolver)
}

// Revalidate repeats the same-file and digest preflight on an already
// revalidated value. A future runner should call this immediately before
// process creation to minimize the remaining path-to-launch race.
func (verified RevalidatedOfflineArtifact) Revalidate() (RevalidatedOfflineArtifact, error) {
	return revalidateOfflineArtifact(verified.metadata, verified.installed, verified.resolver)
}

func revalidateOfflineArtifact(
	metadata OfflineVerifiedTarget,
	previous artifact.ResolvedArtifact,
	resolver *artifact.Resolver,
) (RevalidatedOfflineArtifact, error) {
	if resolver == nil {
		return RevalidatedOfflineArtifact{}, ErrOfflineVerifiedArtifactUnavailable
	}
	if err := validateOfflineArtifactBinding(metadata, previous.Descriptor, previous); err != nil {
		return RevalidatedOfflineArtifact{}, err
	}
	current, err := resolver.RevalidateWithHashes(previous, metadata.Target.contentHashes())
	if err != nil {
		return RevalidatedOfflineArtifact{}, fmt.Errorf("revalidar identidad y bytes del artefacto instalado: %w", err)
	}
	if err := validateOfflineArtifactBinding(metadata, previous.Descriptor, current); err != nil {
		return RevalidatedOfflineArtifact{}, err
	}
	return RevalidatedOfflineArtifact{
		metadata:  metadata,
		installed: current,
		resolver:  resolver,
	}, nil
}

func validateOfflineArtifactBinding(
	metadata OfflineVerifiedTarget,
	descriptor artifact.Descriptor,
	installed artifact.ResolvedArtifact,
) error {
	if metadata.RepositoryID == "" ||
		metadata.GenerationID < 1 ||
		metadata.Root.Version < 1 ||
		metadata.Root.SHA256 == "" ||
		metadata.TrustedTimeRevision < 1 ||
		metadata.ReferenceTime.IsZero() ||
		metadata.Target.Path == "" ||
		metadata.Target.Length < 1 ||
		metadata.Target.SHA256 == "" ||
		descriptor.Validate() != nil ||
		metadata.Target.Path != descriptor.RelativePath ||
		metadata.Target.Length != descriptor.SizeBytes ||
		metadata.Target.SHA256 != descriptor.SHA256 ||
		installed.Descriptor != descriptor ||
		installed.Path == "" ||
		installed.Size != descriptor.SizeBytes {
		return ErrOfflineInstalledArtifactMismatch
	}
	return nil
}

// MaterializeVerifiedArtifact authenticates the descriptor from the
// persisted TUF generation, then copies the supplied target stream into a
// newly-created private artifact root. The materializer independently checks
// exact signed size and SHA-256 while copying. Only after publication and
// same-file revalidation does this method issue composite opaque evidence.
//
// The source must be the bytes for the exact TUF target named by descriptor;
// the reader is treated as untrusted input and cannot change the accepted
// digest. A trusted-time high-water is deliberately not rolled back if the
// subsequent local materialization fails.
func (verifier *OfflineCatalogVerifier) MaterializeVerifiedArtifact(
	ctx context.Context,
	descriptor artifact.Descriptor,
	freshBatch trustedtime.FreshBatch,
	resolver *artifact.Resolver,
	source io.Reader,
) (OfflineVerifiedArtifact, error) {
	if resolver == nil {
		return OfflineVerifiedArtifact{}, ErrOfflineInstalledArtifactResolverUnavailable
	}
	if source == nil {
		return OfflineVerifiedArtifact{}, fmt.Errorf("%w: flujo de bytes ausente", artifact.ErrArtifactMaterializerUnavailable)
	}
	if ctx == nil {
		return OfflineVerifiedArtifact{}, fmt.Errorf("%w: contexto ausente", ErrInvalidOfflineCatalogVerifier)
	}
	if err := ctx.Err(); err != nil {
		return OfflineVerifiedArtifact{}, err
	}
	if err := resolver.MaterializerAvailable(); err != nil {
		return OfflineVerifiedArtifact{}, fmt.Errorf("resolver privado no disponible antes de consumir el lote temporal: %w", err)
	}
	metadata, err := verifier.VerifyDescriptor(ctx, descriptor, freshBatch)
	if err != nil {
		return OfflineVerifiedArtifact{}, err
	}
	if err := ctx.Err(); err != nil {
		return OfflineVerifiedArtifact{}, err
	}

	verifiedSource, err := newVerifiedTargetReader(source, metadata.Target)
	if err != nil {
		return OfflineVerifiedArtifact{}, fmt.Errorf("preparar verificación de todos los hashes TUF: %w", err)
	}
	installed, err := resolver.Materialize(ctx, descriptor, verifiedSource)
	if err != nil {
		return OfflineVerifiedArtifact{}, fmt.Errorf("materializar bytes del target TUF autenticado: %w", err)
	}
	if err := validateOfflineArtifactBinding(metadata, descriptor, installed); err != nil {
		return OfflineVerifiedArtifact{}, err
	}
	revalidated, err := resolver.RevalidateWithHashes(installed, metadata.Target.contentHashes())
	if err != nil {
		return OfflineVerifiedArtifact{}, fmt.Errorf("revalidar artefacto publicado: %w", err)
	}
	if err := validateOfflineArtifactBinding(metadata, descriptor, revalidated); err != nil {
		return OfflineVerifiedArtifact{}, err
	}
	return OfflineVerifiedArtifact{
		metadata:  metadata,
		installed: revalidated,
		resolver:  resolver,
	}, nil
}

// VerifyInstalledArtifact first authenticates the descriptor through the
// offline TUF replay and then asks the concrete confined artifact resolver to
// verify the installed file's platform, path, size and SHA-256. Requiring the
// concrete resolver prevents a caller-supplied implementation from minting
// catalog evidence. This method never downloads, installs or executes anything.
//
// VerifyDescriptor commits a newly accepted trusted-time high-water before
// resolving local bytes. If the file is absent or corrupt, the method returns
// an empty result but deliberately does not roll back valid time evidence.
func (verifier *OfflineCatalogVerifier) VerifyInstalledArtifact(
	ctx context.Context,
	descriptor artifact.Descriptor,
	freshBatch trustedtime.FreshBatch,
	resolver *artifact.Resolver,
) (OfflineVerifiedArtifact, error) {
	if resolver == nil {
		return OfflineVerifiedArtifact{}, ErrOfflineInstalledArtifactResolverUnavailable
	}
	metadata, err := verifier.VerifyDescriptor(ctx, descriptor, freshBatch)
	if err != nil {
		return OfflineVerifiedArtifact{}, err
	}
	if err := ctx.Err(); err != nil {
		return OfflineVerifiedArtifact{}, err
	}

	installed, err := resolver.ResolveWithHashes(descriptor, metadata.Target.contentHashes())
	if err != nil {
		return OfflineVerifiedArtifact{}, fmt.Errorf("verificar bytes locales del target autenticado: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return OfflineVerifiedArtifact{}, err
	}
	if err := validateOfflineArtifactBinding(metadata, descriptor, installed); err != nil {
		return OfflineVerifiedArtifact{}, err
	}

	return OfflineVerifiedArtifact{
		metadata:  metadata,
		installed: installed,
		resolver:  resolver,
	}, nil
}
