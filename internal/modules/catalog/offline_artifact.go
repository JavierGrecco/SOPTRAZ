package catalog

import (
	"context"
	"errors"
	"fmt"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/artifact"
	"github.com/JavierGrecco/SOPTRAZ/internal/platform/trustedtime"
)

var (
	ErrOfflineInstalledArtifactResolverUnavailable = errors.New("no hay un resolver local de artefactos")
	ErrOfflineInstalledArtifactMismatch            = errors.New("el resultado local no coincide con el target autenticado")
)

// InstalledArtifactResolver verifies bytes beneath an application-managed
// directory. artifact.Resolver is the production implementation.
type InstalledArtifactResolver interface {
	Resolve(descriptor artifact.Descriptor) (artifact.ResolvedArtifact, error)
}

// OfflineVerifiedArtifact combines authenticated TUF metadata with a successful
// point-in-time verification of the installed local bytes. It is not an
// execution capability: callers must re-open and re-validate the path under the
// managed root immediately before any future process creation.
type OfflineVerifiedArtifact struct {
	Metadata  OfflineVerifiedTarget
	Installed artifact.ResolvedArtifact
}

// VerifyInstalledArtifact first authenticates the descriptor through the
// offline TUF replay and then asks the confined local resolver to verify the
// installed file's platform, path, size and SHA-256. It never downloads,
// installs or executes anything.
//
// VerifyDescriptor commits a newly accepted trusted-time high-water before
// resolving local bytes. If the file is absent or corrupt, the method returns
// an empty result but deliberately does not roll back valid time evidence.
func (verifier *OfflineCatalogVerifier) VerifyInstalledArtifact(
	ctx context.Context,
	descriptor artifact.Descriptor,
	freshBatch trustedtime.FreshBatch,
	resolver InstalledArtifactResolver,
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

	installed, err := resolver.Resolve(descriptor)
	if err != nil {
		return OfflineVerifiedArtifact{}, fmt.Errorf("verificar bytes locales del target autenticado: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return OfflineVerifiedArtifact{}, err
	}
	if installed.Descriptor != descriptor ||
		installed.Path == "" ||
		installed.Size != descriptor.SizeBytes ||
		installed.Size != metadata.Target.Length ||
		installed.Descriptor.RelativePath != metadata.Target.Path ||
		installed.Descriptor.SHA256 != metadata.Target.SHA256 {
		return OfflineVerifiedArtifact{}, ErrOfflineInstalledArtifactMismatch
	}

	return OfflineVerifiedArtifact{
		Metadata:  metadata,
		Installed: installed,
	}, nil
}
