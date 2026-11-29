//go:build darwin && cgo

package darwinaclprobe

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

type protectedTreeObject struct {
	path string
	file *os.File
	info os.FileInfo
}

// InspectProtectedTree is a laboratory preflight for a path-based macOS
// launch strategy. It opens every component from the filesystem root without
// following links, verifies owner/mode and ACL-property absence by descriptor,
// then rechecks that the canonical names still identify the opened objects.
//
// This is an inventory/preflight observation, not launch authorization. It
// does not prove that path is beneath the application-managed artifact root;
// callers must obtain it from a previously verified ResolvedArtifact and keep
// this observation bound to that exact descriptor/hash evidence. It also
// cannot detect writable descriptors opened by another principal before the
// tree was hardened, and it excludes same-UID processes and administrators.
// A future installer must create artifacts inside the protected tree from
// the beginning without exposing a writable handle to an untrusted principal.
func InspectProtectedTree(path string) (string, error) {
	return inspectProtectedPath(path, false)
}

// InspectProtectedDirectoryTree applies the same descriptor-bound ACL and
// ownership policy to a managed directory and all of its ancestors.
func InspectProtectedDirectoryTree(path string) (string, error) {
	return inspectProtectedPath(path, true)
}

func inspectProtectedPath(path string, finalDirectory bool) (string, error) {
	if strings.TrimSpace(path) == "" ||
		!filepath.IsAbs(path) ||
		filepath.Clean(path) != path {
		return "", fmt.Errorf("%w: se requiere una ruta absoluta y canónica", ErrProtectedTreeUnsafe)
	}

	canonical, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", fmt.Errorf("%w: no se pudo resolver la ruta real", ErrProtectedTreeUnavailable)
	}
	canonical, err = filepath.Abs(canonical)
	if err != nil {
		return "", fmt.Errorf("%w: no se pudo absolutizar la ruta real", ErrProtectedTreeUnavailable)
	}
	canonical = filepath.Clean(canonical)
	if canonical == string(filepath.Separator) {
		return "", fmt.Errorf("%w: no se puede usar la raíz del volumen como raíz gestionada", ErrProtectedTreeUnsafe)
	}

	relative := strings.TrimPrefix(canonical, string(filepath.Separator))
	components := strings.Split(relative, string(filepath.Separator))
	for _, component := range components {
		if component == "" || component == "." || component == ".." {
			return "", fmt.Errorf("%w: la ruta contiene un componente ambiguo", ErrProtectedTreeUnsafe)
		}
	}

	rootFD, err := unix.Open(
		string(filepath.Separator),
		unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW,
		0,
	)
	if err != nil {
		return "", fmt.Errorf("%w: no se pudo abrir la raíz del volumen", ErrProtectedTreeUnavailable)
	}
	root := os.NewFile(uintptr(rootFD), string(filepath.Separator))
	if root == nil {
		_ = unix.Close(rootFD)
		return "", ErrProtectedTreeUnavailable
	}

	opened := []protectedTreeObject{{
		path: string(filepath.Separator),
		file: root,
	}}
	closeOpened := func() {
		for i := len(opened) - 1; i >= 0; i-- {
			_ = opened[i].file.Close()
		}
	}
	defer closeOpened()

	rootInfo, err := root.Stat()
	if err != nil {
		return "", fmt.Errorf("%w: no se pudo inspeccionar la raíz", ErrProtectedTreeUnavailable)
	}
	var rootStat unix.Stat_t
	if err := unix.Fstat(int(root.Fd()), &rootStat); err != nil {
		return "", fmt.Errorf("%w: no se pudo consultar la raíz", ErrProtectedTreeUnavailable)
	}
	if err := validateProtectedTreeStat(&rootStat, true); err != nil {
		return "", err
	}
	if err := requireNoExtendedACL(root); err != nil {
		return "", err
	}
	opened[0].info = rootInfo

	current := root
	currentPath := string(filepath.Separator)
	for index, component := range components {
		isDirectory := index < len(components)-1 || finalDirectory
		flags := unix.O_RDONLY | unix.O_CLOEXEC | unix.O_NOFOLLOW | unix.O_NONBLOCK
		if isDirectory {
			flags |= unix.O_DIRECTORY
		}

		fd, openErr := unix.Openat(int(current.Fd()), component, flags, 0)
		if openErr != nil {
			return "", fmt.Errorf("%w: componente no abrible sin seguir enlaces", ErrProtectedTreeUnavailable)
		}
		file := os.NewFile(uintptr(fd), component)
		if file == nil {
			_ = unix.Close(fd)
			return "", ErrProtectedTreeUnavailable
		}

		info, statErr := file.Stat()
		if statErr != nil {
			_ = file.Close()
			return "", fmt.Errorf("%w: no se pudo inspeccionar un componente", ErrProtectedTreeUnavailable)
		}
		var stat unix.Stat_t
		if statErr := unix.Fstat(fd, &stat); statErr != nil {
			_ = file.Close()
			return "", fmt.Errorf("%w: no se pudo consultar un componente", ErrProtectedTreeUnavailable)
		}
		if err := validateProtectedTreeStat(&stat, isDirectory); err != nil {
			_ = file.Close()
			return "", err
		}
		if err := requireNoExtendedACL(file); err != nil {
			_ = file.Close()
			return "", err
		}

		currentPath = filepath.Join(currentPath, component)
		opened = append(opened, protectedTreeObject{
			path: currentPath,
			file: file,
			info: info,
		})
		current = file
	}

	// A path-based spawn resolves names again. Confirm every canonical name
	// still identifies the descriptor we inspected. The permission boundary
	// is what prevents another principal from changing it after this check.
	for _, object := range opened {
		currentInfo, err := os.Lstat(object.path)
		if err != nil || currentInfo.Mode()&os.ModeSymlink != 0 || !os.SameFile(object.info, currentInfo) {
			return "", fmt.Errorf("%w: cambió la identidad de un componente del árbol", ErrProtectedTreeUnavailable)
		}
	}
	return canonical, nil
}

func validateProtectedTreeStat(stat *unix.Stat_t, directory bool) error {
	mode := uint32(stat.Mode)
	if directory {
		if mode&uint32(unix.S_IFMT) != uint32(unix.S_IFDIR) {
			return fmt.Errorf("%w: un ancestro no es directorio", ErrProtectedTreeUnsafe)
		}
	} else {
		if mode&uint32(unix.S_IFMT) != uint32(unix.S_IFREG) {
			return fmt.Errorf("%w: el ejecutable no es un archivo regular", ErrProtectedTreeUnsafe)
		}
		if stat.Nlink != 1 {
			return fmt.Errorf("%w: el ejecutable tiene enlaces duros", ErrProtectedTreeUnsafe)
		}
		if mode&0o0111 == 0 {
			return fmt.Errorf("%w: el archivo no tiene permiso de ejecución", ErrProtectedTreeUnsafe)
		}
		if mode&0o6000 != 0 {
			return fmt.Errorf("%w: el archivo tiene bits setuid/setgid", ErrProtectedTreeUnsafe)
		}
	}

	euid := uint32(unix.Geteuid())
	if stat.Uid != euid && stat.Uid != 0 {
		return fmt.Errorf("%w: propietario no confiable", ErrProtectedTreeUnsafe)
	}
	if mode&0o022 != 0 {
		// A root-owned sticky ancestor such as /private/tmp protects each
		// user's child names from removal or replacement by other UIDs.
		// The executable and user-owned directories must never use this path.
		if !directory || stat.Uid != 0 || mode&0o1000 == 0 {
			return fmt.Errorf("%w: un componente permite escritura a grupo u otros", ErrProtectedTreeUnsafe)
		}
	}
	return nil
}

func requireNoExtendedACL(file *os.File) error {
	state, err := Inspect(file)
	if err != nil {
		return fmt.Errorf("%w: no se pudo comprobar la propiedad ACL", ErrProtectedTreeUnavailable)
	}
	switch state {
	case StateAbsent:
		return nil
	case StatePresent:
		return ErrProtectedTreeUnsafe
	default:
		return ErrProtectedTreeUnavailable
	}
}
