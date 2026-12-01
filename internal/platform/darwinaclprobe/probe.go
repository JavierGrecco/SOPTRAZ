// Package darwinaclprobe exposes a read-only test seam for inspecting whether
// an opened macOS filesystem object carries an extended ACL property.
// It is not yet used to authorize process execution.
package darwinaclprobe

import (
	"errors"
	"fmt"
	"os"
)

var (
	ErrACLInspectionUnavailable = errors.New("la inspección ACL por descriptor no está disponible en esta compilación")
	ErrInvalidFile              = errors.New("se requiere un archivo abierto")
	ErrInvalidACLState          = errors.New("el sistema devolvió un estado ACL desconocido")
	ErrProtectedTreeUnsafe      = errors.New("el árbol del ejecutable no cumple la política de protección")
	ErrProtectedTreeUnavailable = errors.New("no se pudo demostrar la protección del árbol del ejecutable")
)

// State reports whether the descriptor's filesec record contains an ACL
// property. Present deliberately includes an explicit ACL with zero entries.
type State uint8

const (
	StateUnknown State = iota
	StateAbsent
	StatePresent
)

func (state State) String() string {
	switch state {
	case StateAbsent:
		return "absent"
	case StatePresent:
		return "present"
	default:
		return "unknown"
	}
}

// Inspect queries ACL-property presence through the already-open descriptor.
// It does not resolve a pathname and never changes the file or its ACL.
func Inspect(file *os.File) (State, error) {
	if file == nil {
		return StateUnknown, ErrInvalidFile
	}
	state, err := inspectDescriptor(file.Fd())
	if err != nil {
		return StateUnknown, fmt.Errorf("inspeccionar propiedad ACL del descriptor: %w", err)
	}
	if state != StateAbsent && state != StatePresent {
		return StateUnknown, ErrInvalidACLState
	}
	return state, nil
}
