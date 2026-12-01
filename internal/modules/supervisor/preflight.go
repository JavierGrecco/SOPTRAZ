package supervisor

import (
	"errors"
	"fmt"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/artifact"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/catalog"
)

var (
	ErrProcessPreflightUnavailable = errors.New("la evidencia autenticada para el preflight no está disponible")
	ErrProcessArtifactMismatch     = errors.New("el artefacto autenticado no coincide con el perfil de proceso")
)

// ProcessPreflight binds a validated read-only profile to an opaque TUF-
// authenticated artifact whose local bytes and filesystem identity were
// revalidated together. It is not permission to execute and contains no
// process-launch operation.
type ProcessPreflight struct {
	profile  ProcessProfile
	verified catalog.RevalidatedOfflineArtifact
}

// NewProcessPreflight validates the profile, checks that its artifact identity
// and platform match the authenticated target, then revalidates the installed
// bytes and same-file identity. The result is still only point-in-time
// evidence; a future runner must call RevalidateBeforeLaunch immediately
// before process creation.
func NewProcessPreflight(
	profile ProcessProfile,
	verified catalog.OfflineVerifiedArtifact,
) (ProcessPreflight, error) {
	if err := profile.Validate(); err != nil {
		return ProcessPreflight{}, err
	}
	if err := validateProcessArtifactMatch(profile, verified.Metadata(), verified.InstalledArtifact()); err != nil {
		return ProcessPreflight{}, err
	}
	revalidated, err := verified.Revalidate()
	if err != nil {
		return ProcessPreflight{}, fmt.Errorf("revalidar artefacto autenticado para el supervisor: %w", err)
	}
	if err := validateProcessArtifactMatch(profile, revalidated.Metadata(), revalidated.InstalledArtifact()); err != nil {
		return ProcessPreflight{}, err
	}
	return ProcessPreflight{
		profile:  cloneProcessProfile(profile),
		verified: revalidated,
	}, nil
}

// RevalidateBeforeLaunch repeats artifact digest and filesystem-identity
// verification while preserving the bound TUF provenance and profile. This
// is the final preflight a future runner must call immediately before it
// starts the process. It does not make verification and process creation
// atomic, and it does not launch or authorize the process.
func (preflight ProcessPreflight) RevalidateBeforeLaunch() (ProcessPreflight, error) {
	if err := preflight.profile.Validate(); err != nil {
		return ProcessPreflight{}, err
	}
	if err := validateProcessArtifactMatch(
		preflight.profile,
		preflight.verified.Metadata(),
		preflight.verified.InstalledArtifact(),
	); err != nil {
		return ProcessPreflight{}, err
	}
	revalidated, err := preflight.verified.Revalidate()
	if err != nil {
		return ProcessPreflight{}, fmt.Errorf("revalidar artefacto inmediatamente antes del lanzamiento: %w", err)
	}
	if err := validateProcessArtifactMatch(preflight.profile, revalidated.Metadata(), revalidated.InstalledArtifact()); err != nil {
		return ProcessPreflight{}, err
	}
	return ProcessPreflight{
		profile:  cloneProcessProfile(preflight.profile),
		verified: revalidated,
	}, nil
}

// Profile returns a detached copy of the validated, fixed-argument profile.
func (preflight ProcessPreflight) Profile() ProcessProfile {
	return cloneProcessProfile(preflight.profile)
}

// Provenance returns the authenticated TUF metadata associated with this
// preflight. The returned value is a copy and cannot mutate the token.
func (preflight ProcessPreflight) Provenance() catalog.OfflineVerifiedTarget {
	return preflight.verified.Metadata()
}

// InstalledArtifact returns a copy of the latest revalidated local artifact.
// Mutating this copy does not change the evidence retained in ProcessPreflight.
func (preflight ProcessPreflight) InstalledArtifact() artifact.ResolvedArtifact {
	return preflight.verified.InstalledArtifact()
}

func validateProcessArtifactMatch(
	profile ProcessProfile,
	metadata catalog.OfflineVerifiedTarget,
	installed artifact.ResolvedArtifact,
) error {
	if metadata.RepositoryID == "" ||
		metadata.GenerationID < 1 ||
		metadata.TrustedTimeRevision < 1 ||
		metadata.ReferenceTime.IsZero() ||
		installed.Path == "" ||
		installed.Descriptor.ID == "" {
		return ErrProcessPreflightUnavailable
	}
	current := artifact.CurrentPlatform()
	if installed.Descriptor.ID != profile.ArtifactID ||
		installed.Descriptor.Version != profile.ArtifactVersion ||
		installed.Descriptor.OS != current.OS ||
		installed.Descriptor.Architecture != current.Architecture ||
		metadata.Target.Path != installed.Descriptor.RelativePath ||
		metadata.Target.Length != installed.Descriptor.SizeBytes ||
		metadata.Target.SHA256 != installed.Descriptor.SHA256 ||
		installed.Size != installed.Descriptor.SizeBytes {
		return ErrProcessArtifactMismatch
	}
	return nil
}

func cloneProcessProfile(profile ProcessProfile) ProcessProfile {
	cloned := profile
	cloned.FixedArguments = append([]string(nil), profile.FixedArguments...)
	cloned.AcceptedExitCodes = append([]int(nil), profile.AcceptedExitCodes...)
	return cloned
}
