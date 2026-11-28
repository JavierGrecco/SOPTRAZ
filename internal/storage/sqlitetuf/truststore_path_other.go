//go:build !windows && !darwin && !linux

package sqlitetuf

import "fmt"

// Unsupported platforms fail closed until a native path/ACL validator exists.
func validateTrustStoreParent(string) error {
	return fmt.Errorf("la validación segura de rutas SQLite no está implementada en este sistema operativo")
}

func prepareTrustStoreFile(string) error {
	return fmt.Errorf("la apertura segura de archivos SQLite no está implementada en este sistema operativo")
}
