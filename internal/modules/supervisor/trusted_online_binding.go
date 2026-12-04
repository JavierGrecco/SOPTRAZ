package supervisor

import (
	"context"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/artifact"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/catalog"
	"github.com/JavierGrecco/SOPTRAZ/internal/platform/trustedtime"
)

// TrustedOnlineProcessArtifactBinding binds a read-only process profile to a
// target whose metadata expiry was checked against a freshly accepted
// FreshBatch and whose time high-water was durably committed. It is distinct
// from both ProcessPreflight (offline) and OnlineProcessArtifactBinding (the
// older online token that still relies on the updater's local RefTime).
//
// This binding is evidence only: it does not authorize a process launch. A new
// FreshBatch and a full TUF/file revalidation are required before any future
// security-sensitive use.
type TrustedOnlineProcessArtifactBinding struct {
	profile  ProcessProfile
	verified catalog.TrustedOnlineMaterializedArtifact
}

// NewTrustedOnlineProcessArtifactBinding validates the fixed read-only profile,
// verifies the target/artifact/provenance association, and immediately performs
// a fresh TUF/time/file revalidation. The supplied FreshBatch is consumed by
// the catalog verifier exactly once.
func NewTrustedOnlineProcessArtifactBinding(
	ctx context.Context,
	profile ProcessProfile,
	verified catalog.TrustedOnlineMaterializedArtifact,
	freshBatch trustedtime.FreshBatch,
) (TrustedOnlineProcessArtifactBinding, error) {
	if err := profile.Validate(); err != nil {
		return TrustedOnlineProcessArtifactBinding{}, err
	}
	if err := validateTrustedOnlineProcessArtifactMatch(
		profile,
		verified.Metadata(),
		verified.InstalledArtifact(),
		verified.Provenance(),
	); err != nil {
		return TrustedOnlineProcessArtifactBinding{}, err
	}
	revalidated, err := verified.Revalidate(ctx, freshBatch)
	if err != nil {
		return TrustedOnlineProcessArtifactBinding{}, fmt.Errorf("revalidar FreshBatch, metadata TUF y archivo antes de asociar el perfil: %w", err)
	}
	if err := validateTrustedOnlineProcessArtifactMatch(
		profile,
		revalidated.Metadata(),
		revalidated.InstalledArtifact(),
		revalidated.Provenance(),
	); err != nil {
		return TrustedOnlineProcessArtifactBinding{}, err
	}
	return TrustedOnlineProcessArtifactBinding{
		profile:  cloneProcessProfile(profile),
		verified: revalidated,
	}, nil
}

// Revalidate requires a new FreshBatch and repeats online metadata expiry,
// durable time high-water, complete TUF target hashes and same-file checks.
func (binding TrustedOnlineProcessArtifactBinding) Revalidate(
	ctx context.Context,
	freshBatch trustedtime.FreshBatch,
) (TrustedOnlineProcessArtifactBinding, error) {
	if err := binding.profile.Validate(); err != nil {
		return TrustedOnlineProcessArtifactBinding{}, err
	}
	if err := validateTrustedOnlineProcessArtifactMatch(
		binding.profile,
		binding.verified.Metadata(),
		binding.verified.InstalledArtifact(),
		binding.verified.Provenance(),
	); err != nil {
		return TrustedOnlineProcessArtifactBinding{}, err
	}
	revalidated, err := binding.verified.Revalidate(ctx, freshBatch)
	if err != nil {
		return TrustedOnlineProcessArtifactBinding{}, fmt.Errorf("revalidar binding online con trusted time: %w", err)
	}
	if err := validateTrustedOnlineProcessArtifactMatch(
		binding.profile,
		revalidated.Metadata(),
		revalidated.InstalledArtifact(),
		revalidated.Provenance(),
	); err != nil {
		return TrustedOnlineProcessArtifactBinding{}, err
	}
	return TrustedOnlineProcessArtifactBinding{
		profile:  cloneProcessProfile(binding.profile),
		verified: revalidated,
	}, nil
}

func (binding TrustedOnlineProcessArtifactBinding) Profile() ProcessProfile {
	return cloneProcessProfile(binding.profile)
}

func (binding TrustedOnlineProcessArtifactBinding) Target() catalog.VerifiedTarget {
	return binding.verified.Metadata()
}

func (binding TrustedOnlineProcessArtifactBinding) InstalledArtifact() artifact.ResolvedArtifact {
	return binding.verified.InstalledArtifact()
}

func (binding TrustedOnlineProcessArtifactBinding) Provenance() catalog.TrustedOnlineProvenance {
	return binding.verified.Provenance()
}

// RequiresFreshTrustedTimeRevalidation is always true: even a valid persisted
// time high-water is not an eternal launch permit. The consumer must obtain a
// new provider batch and call Revalidate before any future launch integration.
func (TrustedOnlineProcessArtifactBinding) RequiresFreshTrustedTimeRevalidation() bool {
	return true
}

// LaunchAuthorized remains false until SOPTRAZ has a reviewed process runner,
// per-platform launch identity/TOCTOU controls and a dedicated preflight.
func (TrustedOnlineProcessArtifactBinding) LaunchAuthorized() bool {
	return false
}

func validateTrustedOnlineProcessArtifactMatch(
	profile ProcessProfile,
	target catalog.VerifiedTarget,
	installed artifact.ResolvedArtifact,
	provenance catalog.TrustedOnlineProvenance,
) error {
	if target.Path == "" || target.Length <= 0 || target.SHA256 == "" ||
		installed.Path == "" || installed.Descriptor.ID == "" || installed.Size <= 0 ||
		provenance.RepositoryID == "" || provenance.GenerationID < 1 ||
		provenance.Root.Version < 1 || !validTrustedOnlineSHA256(provenance.Root.SHA256) ||
		provenance.TrustedTimeRevision < 1 || provenance.ReferenceTime.IsZero() {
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

func validTrustedOnlineSHA256(value string) bool {
	if len(value) != 64 || value != strings.ToLower(value) {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}
