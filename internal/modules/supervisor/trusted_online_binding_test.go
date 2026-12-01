package supervisor

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/artifact"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/catalog"
	"github.com/JavierGrecco/SOPTRAZ/internal/platform/trustedtime"
)

func validTrustedOnlineProcessBindingEvidence(
	t *testing.T,
) (ProcessProfile, catalog.VerifiedTarget, artifact.ResolvedArtifact, catalog.TrustedOnlineProvenance) {
	t.Helper()
	profile, target, installed := validOnlineProcessBindingEvidence(t)
	provenance := catalog.TrustedOnlineProvenance{
		RepositoryID: "soptraz-test-repository",
		GenerationID: 1,
		Root: catalog.TrustState{
			Version: 1,
			SHA256:  strings.Repeat("a", 64),
		},
		TrustedTimeRevision: 1,
		ReferenceTime:       time.Now().UTC(),
	}
	return profile, target, installed, provenance
}

func TestValidateTrustedOnlineProcessArtifactMatchAcceptsCompleteTrustedBinding(t *testing.T) {
	profile, target, installed, provenance := validTrustedOnlineProcessBindingEvidence(t)
	if err := validateTrustedOnlineProcessArtifactMatch(profile, target, installed, provenance); err != nil {
		t.Fatalf("validateTrustedOnlineProcessArtifactMatch() = %v", err)
	}
}

func TestValidateTrustedOnlineProcessArtifactMatchRejectsIncompleteProvenance(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*catalog.TrustedOnlineProvenance)
	}{
		{name: "repository ID", mutate: func(value *catalog.TrustedOnlineProvenance) { value.RepositoryID = "" }},
		{name: "generation", mutate: func(value *catalog.TrustedOnlineProvenance) { value.GenerationID = 0 }},
		{name: "root version", mutate: func(value *catalog.TrustedOnlineProvenance) { value.Root.Version = 0 }},
		{name: "root digest", mutate: func(value *catalog.TrustedOnlineProvenance) { value.Root.SHA256 = "not-a-digest" }},
		{name: "time revision", mutate: func(value *catalog.TrustedOnlineProvenance) { value.TrustedTimeRevision = 0 }},
		{name: "reference time", mutate: func(value *catalog.TrustedOnlineProvenance) { value.ReferenceTime = time.Time{} }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			profile, target, installed, provenance := validTrustedOnlineProcessBindingEvidence(t)
			test.mutate(&provenance)
			if err := validateTrustedOnlineProcessArtifactMatch(profile, target, installed, provenance); !errors.Is(err, ErrProcessPreflightUnavailable) {
				t.Fatalf("validateTrustedOnlineProcessArtifactMatch() = %v, want ErrProcessPreflightUnavailable", err)
			}
		})
	}
}

func TestValidateTrustedOnlineProcessArtifactMatchRejectsProfileAndArtifactMismatch(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*ProcessProfile, *catalog.VerifiedTarget, *artifact.ResolvedArtifact)
	}{
		{
			name: "artifact ID",
			mutate: func(profile *ProcessProfile, _ *catalog.VerifiedTarget, _ *artifact.ResolvedArtifact) {
				profile.ArtifactID = "soptraz.other"
			},
		},
		{
			name: "artifact version",
			mutate: func(profile *ProcessProfile, _ *catalog.VerifiedTarget, _ *artifact.ResolvedArtifact) {
				profile.ArtifactVersion = "5.24.2"
			},
		},
		{
			name: "target path",
			mutate: func(_ *ProcessProfile, target *catalog.VerifiedTarget, _ *artifact.ResolvedArtifact) {
				target.Path += ".other"
			},
		},
		{
			name: "target length",
			mutate: func(_ *ProcessProfile, target *catalog.VerifiedTarget, _ *artifact.ResolvedArtifact) {
				target.Length++
			},
		},
		{
			name: "target SHA-256",
			mutate: func(_ *ProcessProfile, target *catalog.VerifiedTarget, _ *artifact.ResolvedArtifact) {
				target.SHA256 = strings.Repeat("b", 64)
			},
		},
		{
			name: "installed path",
			mutate: func(_ *ProcessProfile, _ *catalog.VerifiedTarget, installed *artifact.ResolvedArtifact) {
				installed.Path = ""
			},
		},
		{
			name: "installed size",
			mutate: func(_ *ProcessProfile, _ *catalog.VerifiedTarget, installed *artifact.ResolvedArtifact) {
				installed.Size--
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			profile, target, installed, provenance := validTrustedOnlineProcessBindingEvidence(t)
			test.mutate(&profile, &target, &installed)
			if err := validateTrustedOnlineProcessArtifactMatch(profile, target, installed, provenance); err == nil {
				t.Fatal("validateTrustedOnlineProcessArtifactMatch() accepted a mismatched binding")
			}
		})
	}
}

func TestNewTrustedOnlineProcessArtifactBindingRejectsMissingOpaqueToken(t *testing.T) {
	if _, err := NewTrustedOnlineProcessArtifactBinding(
		context.Background(),
		validProcessProfile(),
		catalog.TrustedOnlineMaterializedArtifact{},
		trustedtime.FreshBatch{},
	); !errors.Is(err, ErrProcessPreflightUnavailable) {
		t.Fatalf("NewTrustedOnlineProcessArtifactBinding() = %v, want ErrProcessPreflightUnavailable", err)
	}
}

func TestTrustedOnlineProcessArtifactBindingNeverAuthorizesLaunch(t *testing.T) {
	var binding TrustedOnlineProcessArtifactBinding
	if !binding.RequiresFreshTrustedTimeRevalidation() {
		t.Fatal("trusted online process binding must require a fresh trusted-time revalidation")
	}
	if binding.LaunchAuthorized() {
		t.Fatal("trusted online process binding must not authorize process launch")
	}
}
