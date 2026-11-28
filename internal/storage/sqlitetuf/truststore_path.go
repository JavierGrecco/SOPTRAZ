package sqlitetuf

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

var errTrustStorePathNotRegular = errors.New("la ruta SQLite debe ser un archivo regular sin enlaces")

// prepareTrustStorePath creates a missing parent directory, resolves intentional
// directory aliases, validates the canonical parent chain for the current OS,
// and creates/opens the database file without following a final-component link.
// It deliberately does not rewrite permissions on existing parent directories.
func prepareTrustStorePath(path string) (string, error) {
	if strings.TrimSpace(path) == "" || path == ":memory:" {
		return "", fmt.Errorf("%w: se requiere una ruta de archivo local", ErrInvalidTrustStore)
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("%w: resolver la ruta: %v", ErrInvalidTrustStore, err)
	}
	absolute = filepath.Clean(absolute)
	parent := filepath.Dir(absolute)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return "", fmt.Errorf("%w: crear el directorio: %v", ErrInvalidTrustStore, err)
	}

	// Resolve documented OS aliases such as /var -> /private/var on macOS.
	// Security checks and SQLite must use the same canonical parent.
	resolvedParent, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return "", fmt.Errorf("%w: resolver directorio real del almacén: %v", ErrInvalidTrustStore, err)
	}
	resolvedParent, err = filepath.Abs(resolvedParent)
	if err != nil {
		return "", fmt.Errorf("%w: resolver directorio canónico del almacén: %v", ErrInvalidTrustStore, err)
	}
	resolvedParent = filepath.Clean(resolvedParent)
	if err := validateTrustStoreParent(resolvedParent); err != nil {
		return "", fmt.Errorf("%w: directorio del almacén no seguro: %v", ErrInvalidTrustStore, err)
	}

	name := filepath.Base(absolute)
	if name == "." || name == ".." || name == string(filepath.Separator) || name == "" {
		return "", fmt.Errorf("%w: nombre de archivo SQLite inválido", ErrInvalidTrustStore)
	}
	canonicalPath := filepath.Join(resolvedParent, name)
	if err := prepareTrustStoreFile(canonicalPath); err != nil {
		return "", fmt.Errorf("%w: archivo SQLite no seguro: %v", ErrInvalidTrustStore, err)
	}
	return canonicalPath, nil
}
