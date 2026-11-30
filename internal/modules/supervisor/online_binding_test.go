package supervisor

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/artifact"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/catalog"
)

func validOnlineProcessBindingEvidence(t *testing.T) (ProcessProfile, catalog.VerifiedTarget, artifact.ResolvedArtifact) {
	t.Helper()
	profile := validProcessProfile()
	current := artifact.CurrentPlatform()
	descriptor := artifact.Descriptor{
		SchemaVersion: artifact.ArtifactDescriptorSchemaVersion,
		ID:            profile.ArtifactID,
		Version:       profile.ArtifactVersion,
		OS:            current.OS,
		Architecture:  current.Architecture,
		RelativePath:  "osquery/5.24.1/" + current.OS + "-" + current.Architecture + "/osqueryi",
		SHA256:        strings.Repeat("a", 64),
		SizeBytes:     128,
		License:       "Apache-2.0",
		SourceURI:     "https://example.invalid/osquery",
	}
	target := catalog.VerifiedTarget{
		Path:   descriptor.RelativePath,
		Length: descriptor.SizeBytes,
		SHA256: descriptor.SHA256,
	}
	installed := artifact.ResolvedArtifact{
		Descriptor: descriptor,
		Path:       "/managed/" + descriptor.RelativePath,
		Size:       descriptor.SizeBytes,
	}
	return profile, target, installed
}

func TestValidateOnlineProcessArtifactMatchAcceptsExactTargetBinding(t *testing.T) {
	profile, target, installed := validOnlineProcessBindingEvidence(t)
	if err := validateOnlineProcessArtifactMatch(profile, target, installed); err != nil {
		t.Fatalf("validateOnlineProcessArtifactMatch() = %v", err)
	}
}

func TestValidateOnlineProcessArtifactMatchRejectsProfileAndTargetMismatches(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*ProcessProfile, *catalog.VerifiedTarget, *artifact.ResolvedArtifact)
		want   error
	}{
		{
			name: "artifact ID",
			mutate: func(profile *ProcessProfile, _ *catalog.VerifiedTarget, _ *artifact.ResolvedArtifact) {
				profile.ArtifactID = "soptraz.other"
			},
			want: ErrProcessArtifactMismatch,
		},
		{
			name: "artifact version",
			mutate: func(profile *ProcessProfile, _ *catalog.VerifiedTarget, _ *artifact.ResolvedArtifact) {
				profile.ArtifactVersion = "5.24.2"
			},
			want: ErrProcessArtifactMismatch,
		},
		{
			name: "target path",
			mutate: func(_ *ProcessProfile, target *catalog.VerifiedTarget, _ *artifact.ResolvedArtifact) {
				target.Path += ".other"
			},
			want: ErrProcessArtifactMismatch,
		},
		{
			name: "target length",
			mutate: func(_ *ProcessProfile, target *catalog.VerifiedTarget, _ *artifact.ResolvedArtifact) {
				target.Length++
			},
			want: ErrProcessArtifactMismatch,
		},
		{
			name: "target SHA-256",
			mutate: func(_ *ProcessProfile, target *catalog.VerifiedTarget, _ *artifact.ResolvedArtifact) {
				target.SHA256 = strings.Repeat("b", 64)
			},
			want: ErrProcessArtifactMismatch,
		},
		{
			name: "installed size",
			mutate: func(_ *ProcessProfile, _ *catalog.VerifiedTarget, installed *artifact.ResolvedArtifact) {
				installed.Size--
			},
			want: ErrProcessArtifactMismatch,
		},
		{
			name: "installed path unavailable",
			mutate: func(_ *ProcessProfile, _ *catalog.VerifiedTarget, installed *artifact.ResolvedArtifact) {
				installed.Path = ""
			},
			want: ErrProcessPreflightUnavailable,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			profile, target, installed := validOnlineProcessBindingEvidence(t)
			test.mutate(&profile, &target, &installed)
			if err := validateOnlineProcessArtifactMatch(profile, target, installed); !errors.Is(err, test.want) {
				t.Fatalf("validateOnlineProcessArtifactMatch() = %v, want %v", err, test.want)
			}
		})
	}
}

func TestNewOnlineProcessArtifactBindingRejectsMissingOpaqueTUFToken(t *testing.T) {
	if _, err := NewOnlineProcessArtifactBinding(
		context.Background(),
		validProcessProfile(),
		catalog.TUFMaterializedArtifact{},
	); !errors.Is(err, ErrProcessPreflightUnavailable) {
		t.Fatalf("NewOnlineProcessArtifactBinding() = %v, want ErrProcessPreflightUnavailable", err)
	}
}

func TestNewOnlineProcessArtifactBindingValidatesProfileBeforeTUFToken(t *testing.T) {
	profile := validProcessProfile()
	profile.ExecutionMode = "shell"
	if _, err := NewOnlineProcessArtifactBinding(
		context.Background(),
		profile,
		catalog.TUFMaterializedArtifact{},
	); !errors.Is(err, ErrInvalidProcessProfile) {
		t.Fatalf("NewOnlineProcessArtifactBinding() = %v, want ErrInvalidProcessProfile", err)
	}
}

func TestOnlineProcessArtifactBindingAlwaysRequiresTrustedTimeGate(t *testing.T) {
	var binding OnlineProcessArtifactBinding
	if !binding.RequiresTrustedTimeValidation() {
		t.Fatal("online process binding must always require the FreshBatch/high-water gate")
	}
}
