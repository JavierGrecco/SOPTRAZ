//go:build !darwin && !linux

package artifact

import (
	"context"
	"io"
)

// NewPrivateResolver is unavailable until this platform has a descriptor-bound
// managed-root/ACL verifier and exclusive publication primitive.
func NewPrivateResolver(string, string) (*Resolver, error) {
	return nil, ErrArtifactMaterializerUnavailable
}

func NewPrivateResolverWithDiagnostics(string, string, DiagnosticRecorder) (*Resolver, error) {
	return nil, ErrArtifactMaterializerUnavailable
}

func OpenOrCreatePrivateResolver(string, string) (*Resolver, error) {
	return nil, ErrArtifactMaterializerUnavailable
}

func OpenOrCreatePrivateResolverWithDiagnostics(string, string, DiagnosticRecorder) (*Resolver, error) {
	return nil, ErrArtifactMaterializerUnavailable
}

func OpenPrivateResolver(string) (*Resolver, error) {
	return nil, ErrArtifactMaterializerUnavailable
}

func OpenPrivateResolverWithDiagnostics(string, DiagnosticRecorder) (*Resolver, error) {
	return nil, ErrArtifactMaterializerUnavailable
}

func (resolver *Resolver) Materialize(context.Context, Descriptor, io.Reader) (ResolvedArtifact, error) {
	return ResolvedArtifact{}, ErrArtifactMaterializerUnavailable
}
