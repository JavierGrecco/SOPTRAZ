//go:build linux || darwin

package cleanup

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
)

type nativeSource struct{}

func NewNativeSource() Source {
	return nativeSource{}
}

func (nativeSource) Snapshot(ctx context.Context) SourceSnapshot {
	snapshot := SourceSnapshot{
		Platform: runtime.GOOS,
		Status:   statusUnavailable,
		Roots:    []Root{},
		Warnings: []Warning{},
	}
	if ctx != nil && ctx.Err() != nil {
		snapshot.Warnings = append(snapshot.Warnings, Warning{
			Code: "cleanup_source_interrupted", Message: "La resolución de la carpeta temporal se interrumpió.",
		})
		return snapshot
	}
	temp := os.TempDir()
	if temp == "" || !filepath.IsAbs(temp) {
		snapshot.Warnings = append(snapshot.Warnings, Warning{
			Code: "cleanup_temp_path_invalid", Message: "El sistema no proporcionó una carpeta temporal absoluta y verificable.",
		})
		return snapshot
	}
	temp = filepath.Clean(temp)
	var allowedBase string
	switch snapshot.Platform {
	case "linux":
		allowedBase = string(os.PathSeparator) + "tmp"
	case "darwin":
		allowedBase = filepath.Join(string(os.PathSeparator), "var", "folders")
	default:
		snapshot.Status = statusUnsupported
		return snapshot
	}
	relative, err := filepath.Rel(allowedBase, temp)
	if err != nil || relative == "." || relative == ".." || filepath.IsAbs(relative) || strings.HasPrefix(relative, ".."+string(os.PathSeparator)) {
		snapshot.Warnings = append(snapshot.Warnings, Warning{
			Code: "cleanup_temp_root_outside_allowlist", Message: "La carpeta temporal no está dentro de una ubicación privada admitida; no se inspeccionó.",
		})
		return snapshot
	}
	canonicalBase, baseErr := filepath.EvalSymlinks(allowedBase)
	canonicalTemp, tempErr := filepath.EvalSymlinks(temp)
	expectedCanonicalTemp := filepath.Join(canonicalBase, relative)
	if baseErr != nil || tempErr != nil || !sameCanonicalPath(expectedCanonicalTemp, canonicalTemp) {
		snapshot.Warnings = append(snapshot.Warnings, Warning{
			Code: "cleanup_temp_root_linked", Message: "La carpeta temporal contiene un enlace o una redirección fuera de la raíz permitida; se omitió.",
		})
		return snapshot
	}
	info, err := os.Lstat(canonicalTemp)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		snapshot.Warnings = append(snapshot.Warnings, Warning{
			Code: "cleanup_temp_root_unavailable", Message: "La carpeta temporal no pudo verificarse como un directorio real.",
		})
		return snapshot
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != uint32(os.Getuid()) || info.Mode().Perm()&0o077 != 0 {
		snapshot.Warnings = append(snapshot.Warnings, Warning{
			Code: "cleanup_temp_root_not_private", Message: "La carpeta temporal no pertenece al usuario actual o no tiene permisos privados; se omitió.",
		})
		return snapshot
	}
	snapshot.Status = statusAvailable
	snapshot.Roots = append(snapshot.Roots, Root{
		ID:                   "user-temp",
		Category:             "user_temporary",
		Path:                 canonicalTemp,
		RequireSafeAncestors: true,
	})
	return snapshot
}

func isReparsePoint(path string) (bool, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return false, err
	}
	return info.Mode()&os.ModeSymlink != 0, nil
}

func sameCanonicalPath(left, right string) bool {
	return filepath.Clean(left) == filepath.Clean(right)
}

func validateRootAncestors(path string) error {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	if resolved != path {
		return fmt.Errorf("canonical temporary root changed or contains a symbolic link")
	}
	return nil
}
