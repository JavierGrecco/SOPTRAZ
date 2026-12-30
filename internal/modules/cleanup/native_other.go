//go:build !linux && !darwin && !windows

package cleanup

import "context"

type nativeSource struct{}

func NewNativeSource() Source {
	return nativeSource{}
}

func (nativeSource) Snapshot(context.Context) SourceSnapshot {
	return SourceSnapshot{
		Platform: "unknown",
		Status:   statusUnsupported,
		Roots:    []Root{},
		Warnings: []Warning{{Code: "cleanup_platform_unsupported", Message: "El analizador de limpieza todavía no tiene una fuente nativa validada para este sistema."}},
	}
}

func isReparsePoint(string) (bool, error) {
	return false, nil
}

func sameCanonicalPath(left, right string) bool {
	return left == right
}

func validateRootAncestors(string) error {
	return nil
}
