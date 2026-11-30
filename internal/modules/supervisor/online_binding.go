package supervisor

import (
	"context"
	"fmt"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/artifact"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/catalog"
)

// OnlineProcessArtifactBinding binds a read-only process profile to a target
// downloaded and authenticated by the online TUF client. It deliberately is
// not ProcessPreflight: online TrustedMetadata.RefTime is not yet bound to the
// SOPTRAZ FreshBatch/high-water policy, so this value cannot authorize launch.
type OnlineProcessArtifactBinding struct {
	profile  ProcessProfile
	verified catalog.TUFMaterializedArtifact
}

// NewOnlineProcessArtifactBinding validates the read-only profile, checks its
// artifact identity/platform against the authenticated online target, and
// revalidates all TUF hashes and filesystem identity. It preserves online
// provenance separately from OfflineVerifiedArtifact.
func NewOnlineProcessArtifactBinding(
	ctx context.Context,
	profile ProcessProfile,
	verified catalog.TUFMaterializedArtifact,
) (OnlineProcessArtifactBinding, error) {
	if err := profile.Validate(); err != nil {
		return OnlineProcessArtifactBinding{}, err
	}
	if err := validateOnlineProcessArtifactMatch(
		profile,
		verified.Metadata(),
		verified.InstalledArtifact(),
	); err != nil {
		return OnlineProcessArtifactBinding{}, err
	}
	revalidated, err := verified.Revalidate(ctx)
	if err != nil {
		return OnlineProcessArtifactBinding{}, fmt.Errorf("revalidar el target online antes de asociarlo al perfil: %w", err)
	}
	if err := validateOnlineProcessArtifactMatch(
		profile,
		revalidated.Metadata(),
		revalidated.InstalledArtifact(),
	); err != nil {
		return OnlineProcessArtifactBinding{}, err
	}
	return OnlineProcessArtifactBinding{
		profile:  cloneProcessProfile(profile),
		verified: revalidated,
	}, nil
}

// Revalidate repeats online TUF metadata resolution, the complete signed hash
// set check and same-file verification, while preserving the profile binding.
// It remains an evidence refresh, not a launch authorization.
func (binding OnlineProcessArtifactBinding) Revalidate(ctx context.Context) (OnlineProcessArtifactBinding, error) {
	if err := binding.profile.Validate(); err != nil {
		return OnlineProcessArtifactBinding{}, err
	}
	if err := validateOnlineProcessArtifactMatch(
		binding.profile,
		binding.verified.Metadata(),
		binding.verified.InstalledArtifact(),
	); err != nil {
		return OnlineProcessArtifactBinding{}, err
	}
	revalidated, err := binding.verified.Revalidate(ctx)
	if err != nil {
		return OnlineProcessArtifactBinding{}, fmt.Errorf("revalidar el binding online del supervisor: %w", err)
	}
	if err := validateOnlineProcessArtifactMatch(
		binding.profile,
		revalidated.Metadata(),
		revalidated.InstalledArtifact(),
	); err != nil {
		return OnlineProcessArtifactBinding{}, err
	}
	return OnlineProcessArtifactBinding{
		profile:  cloneProcessProfile(binding.profile),
		verified: revalidated,
	}, nil
}

// Profile returns a detached copy of the fixed-argument read-only profile.
func (binding OnlineProcessArtifactBinding) Profile() ProcessProfile {
	return cloneProcessProfile(binding.profile)
}

// Target returns the TUF-authenticated online target metadata.
func (binding OnlineProcessArtifactBinding) Target() catalog.VerifiedTarget {
	return binding.verified.Metadata()
}

// InstalledArtifact returns the latest revalidated local artifact value copy.
func (binding OnlineProcessArtifactBinding) InstalledArtifact() artifact.ResolvedArtifact {
	return binding.verified.InstalledArtifact()
}

// RequiresTrustedTimeValidation makes the remaining security gate explicit.
// The online updater currently evaluates expiry using its local RefTime; the
// binding must not be promoted to ProcessPreflight until FreshBatch/high-water
// evidence is composed with the online TUF generation.
func (OnlineProcessArtifactBinding) RequiresTrustedTimeValidation() bool {
	return true
}

func validateOnlineProcessArtifactMatch(
	profile ProcessProfile,
	target catalog.VerifiedTarget,
	installed artifact.ResolvedArtifact,
) error {
	if target.Path == "" || target.Length <= 0 || target.SHA256 == "" ||
		installed.Path == "" || installed.Descriptor.ID == "" ||
		installed.Size <= 0 {
		return ErrProcessPreflightUnavailable
	}
	current := artifact.CurrentPlatform()
	if installed.Descriptor.ID != profile.ArtifactID ||
		installed.Descriptor.Version != profile.ArtifactVersion ||
		installed.Descriptor.OS != current.OS ||
		installed.Descriptor.Architecture != current.Architecture ||
		target.Path != installed.Descriptor.RelativePath ||
		target.Length != installed.Descriptor.SizeBytes ||
		target.SHA256 != installed.Descriptor.SHA256 ||
		installed.Size != installed.Descriptor.SizeBytes {
		return ErrProcessArtifactMismatch
	}
	return nil
}
