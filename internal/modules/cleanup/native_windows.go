//go:build windows

package cleanup

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

type nativeSource struct{}

func NewNativeSource() Source {
	return nativeSource{}
}

func (nativeSource) Snapshot(ctx context.Context) SourceSnapshot {
	snapshot := SourceSnapshot{
		Platform: "windows",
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
	localAppData, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	if err != nil || localAppData == "" {
		snapshot.Warnings = append(snapshot.Warnings, Warning{
			Code: "cleanup_local_appdata_unavailable", Message: "Windows no permitió resolver la carpeta LocalAppData del usuario actual.",
		})
		return snapshot
	}
	temp := filepath.Join(localAppData, "Temp")
	volume := filepath.VolumeName(temp)
	if volume == "" {
		snapshot.Warnings = append(snapshot.Warnings, Warning{
			Code: "cleanup_temp_volume_unknown", Message: "No se pudo identificar la unidad de la carpeta temporal.",
		})
		return snapshot
	}
	driveRoot := strings.TrimRight(volume, string(os.PathSeparator)) + string(os.PathSeparator)
	rootPointer, err := windows.UTF16PtrFromString(driveRoot)
	if err != nil {
		snapshot.Warnings = append(snapshot.Warnings, Warning{
			Code: "cleanup_temp_volume_invalid", Message: "La ruta de la unidad temporal no pudo validarse.",
		})
		return snapshot
	}
	switch windows.GetDriveType(rootPointer) {
	case windows.DRIVE_FIXED, windows.DRIVE_RAMDISK:
	default:
		snapshot.Warnings = append(snapshot.Warnings, Warning{
			Code: "cleanup_temp_volume_not_local", Message: "La carpeta temporal está en una unidad extraíble, remota o no identificada; no se inspeccionó.",
		})
		return snapshot
	}
	temp = filepath.Clean(temp)
	tempPointer, err := windows.UTF16PtrFromString(temp)
	if err != nil {
		snapshot.Warnings = append(snapshot.Warnings, Warning{
			Code: "cleanup_temp_root_invalid", Message: "La ruta de la carpeta temporal no pudo validarse.",
		})
		return snapshot
	}
	attributes, err := windows.GetFileAttributes(tempPointer)
	if err != nil || attributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		snapshot.Warnings = append(snapshot.Warnings, Warning{
			Code: "cleanup_temp_root_reparse_or_unavailable", Message: "La carpeta temporal no pudo verificarse como un directorio local sin puntos de reanálisis.",
		})
		return snapshot
	}
	info, err := os.Lstat(temp)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		snapshot.Warnings = append(snapshot.Warnings, Warning{
			Code: "cleanup_temp_root_unavailable", Message: "La carpeta temporal no pudo verificarse como un directorio real.",
		})
		return snapshot
	}
	snapshot.Status = statusAvailable
	snapshot.Roots = append(snapshot.Roots, Root{
		ID:       "user-temp",
		Category: "user_temporary",
		Path:     temp,
	})
	return snapshot
}

func isReparsePoint(path string) (bool, error) {
	pointer, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return false, err
	}
	attributes, err := windows.GetFileAttributes(pointer)
	if err != nil {
		return false, err
	}
	return attributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0, nil
}

func sameCanonicalPath(left, right string) bool {
	return strings.EqualFold(filepath.Clean(left), filepath.Clean(right))
}
