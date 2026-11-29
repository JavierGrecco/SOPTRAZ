//go:build !darwin && !linux

package artifact

import (
	"context"
	"errors"
	"runtime"
	"testing"
)

func TestPrivateArtifactMaterializationUnavailableOnUnauditedPlatforms(t *testing.T) {
	if _, err := NewPrivateResolver(t.TempDir(), "managed-artifacts"); !errors.Is(err, ErrArtifactMaterializerUnavailable) {
		t.Fatalf("NewPrivateResolver() error = %v, want unavailable", err)
	}
	if _, err := OpenPrivateResolver(t.TempDir()); !errors.Is(err, ErrArtifactMaterializerUnavailable) {
		t.Fatalf("OpenPrivateResolver() error = %v, want unavailable", err)
	}
	resolver := newTestResolver(t, t.TempDir(), CurrentPlatform())
	descriptor := testDescriptor([]byte("payload"))
	descriptor.OS = runtime.GOOS
	descriptor.Architecture = runtime.GOARCH
	if _, err := resolver.Materialize(context.Background(), descriptor, nil); !errors.Is(err, ErrArtifactMaterializerUnavailable) {
		t.Fatalf("Materialize() error = %v, want unavailable", err)
	}
}
