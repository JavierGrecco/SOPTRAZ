//go:build windows

package windowssoftware

import (
	"errors"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	fileAttributeDirectory          = 0x00000010
	fileAttributeOffline            = 0x00001000
	fileAttributeReparsePoint       = 0x00000400
	fileAttributeRecallOnOpen       = 0x00040000
	fileAttributeRecallOnDataAccess = 0x00400000
)

var (
	installerCandidateKernel32      = windows.NewLazySystemDLL("kernel32.dll")
	installerCandidateGetAttributes = installerCandidateKernel32.NewProc("GetFileAttributesW")
)

func validateInstallerCandidateDirectoryNative(directory string) error {
	if directory == "" || !filepath.IsAbs(directory) {
		return errors.New("se requiere una carpeta local con ruta absoluta")
	}
	volume := filepath.VolumeName(directory)
	if volume == "" || strings.HasPrefix(volume, string(filepath.Separator)+string(filepath.Separator)) {
		return errors.New("no se admiten rutas UNC ni volúmenes sin letra local")
	}
	root := strings.TrimRight(volume, string(filepath.Separator)) + string(filepath.Separator)
	rootPointer, err := windows.UTF16PtrFromString(root)
	if err != nil {
		return errors.New("la raíz del volumen no es válida")
	}
	switch windows.GetDriveType(rootPointer) {
	case windows.DRIVE_FIXED, windows.DRIVE_REMOVABLE, windows.DRIVE_RAMDISK:
	default:
		return errors.New("la carpeta debe estar en un volumen local fijo o extraíble; se rechazan recursos de red")
	}
	canonical, err := filepath.EvalSymlinks(directory)
	if err != nil {
		return errors.New("no se pudo resolver la carpeta seleccionada")
	}
	canonicalVolume := filepath.VolumeName(canonical)
	if canonicalVolume == "" || strings.HasPrefix(canonicalVolume, string(filepath.Separator)+string(filepath.Separator)) {
		return errors.New("la ruta resuelta termina en un recurso de red o volumen no admitido")
	}
	canonicalRoot := strings.TrimRight(canonicalVolume, string(filepath.Separator)) + string(filepath.Separator)
	canonicalRootPointer, err := windows.UTF16PtrFromString(canonicalRoot)
	if err != nil {
		return errors.New("la raíz del volumen resuelto no es válida")
	}
	switch windows.GetDriveType(canonicalRootPointer) {
	case windows.DRIVE_FIXED, windows.DRIVE_REMOVABLE, windows.DRIVE_RAMDISK:
	default:
		return errors.New("la ruta resuelta no está en un volumen local")
	}
	attributes, err := installerCandidateFileAttributes(canonical)
	if err != nil || attributes&fileAttributeDirectory == 0 || attributes&fileAttributeReparsePoint != 0 {
		return errors.New("la carpeta no es un directorio local ordinario")
	}
	return nil
}

// Reparse points and cloud recall placeholders are rejected before opening a
// file so inventory cannot trigger hydration or network activity.
func isUnavailableInstallerCandidateFile(path string) bool {
	attributes, err := installerCandidateFileAttributes(path)
	if err != nil {
		return true
	}
	const unavailable = fileAttributeReparsePoint |
		fileAttributeOffline |
		fileAttributeRecallOnOpen |
		fileAttributeRecallOnDataAccess
	return attributes&unavailable != 0
}

func installerCandidateFileAttributes(path string) (uint32, error) {
	if err := installerCandidateGetAttributes.Find(); err != nil {
		return 0, err
	}
	pointer, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	attributes, _, callErr := installerCandidateGetAttributes.Call(uintptr(unsafe.Pointer(pointer)))
	runtime.KeepAlive(pointer)
	if uint32(attributes) == ^uint32(0) {
		return 0, callErr
	}
	return uint32(attributes), nil
}
