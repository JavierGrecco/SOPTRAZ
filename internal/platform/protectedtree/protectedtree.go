// Package protectedtree provides fail-closed inspection of filesystem trees
// used for private artifact installation. It does not authorize execution.
package protectedtree

import "errors"

var (
	ErrUnsafe      = errors.New("el árbol no cumple la política de protección")
	ErrUnavailable = errors.New("no se pudo demostrar la protección del árbol")
)

// InspectDirectory verifies a directory and every ancestor from the filesystem
// root. The returned path is canonical. Unknown filesystems, unsupported ACL
// inspection, or any ambiguous result must return ErrUnavailable.
func InspectDirectory(path string) (string, error) {
	return inspectDirectory(path)
}

// InspectExecutable verifies a regular executable file and every ancestor.
// The returned path is canonical. It is a point-in-time observation only.
func InspectExecutable(path string) (string, error) {
	return inspectExecutable(path)
}
