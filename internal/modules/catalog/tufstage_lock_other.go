//go:build !windows && !darwin && !linux

package catalog

import "fmt"

// Repository exclusivity is a security boundary. Unsupported platforms fail
// closed until a native lock implementation with crash-release semantics exists.
func acquireTUFOSLock(string) (tufRepositoryLock, bool, error) {
	return nil, false, fmt.Errorf("el lock interproceso TUF no está implementado en este sistema operativo")
}
