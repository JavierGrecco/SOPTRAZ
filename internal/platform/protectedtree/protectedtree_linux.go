//go:build linux

package protectedtree

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

type openedObject struct {
	path string
	file *os.File
	info os.FileInfo
}

const (
	ext4SuperMagic    = 0x0000ef53
	xfsSuperMagic     = 0x58465342
	btrfsSuperMagic   = 0x9123683e
	tmpfsSuperMagic   = 0x01021994
	overlaySuperMagic = 0x794c7630
)

func inspectDirectory(path string) (string, error) {
	return inspect(path, true)
}

func inspectExecutable(path string) (string, error) {
	return inspect(path, false)
}

func inspect(path string, finalDirectory bool) (string, error) {
	if path == "" || !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return "", fmt.Errorf("%w: se requiere una ruta absoluta y canónica", ErrUnsafe)
	}

	canonical, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", fmt.Errorf("%w: no se pudo resolver la ruta real", ErrUnavailable)
	}
	canonical, err = filepath.Abs(canonical)
	if err != nil {
		return "", fmt.Errorf("%w: no se pudo absolutizar la ruta real", ErrUnavailable)
	}
	canonical = filepath.Clean(canonical)
	if canonical == string(filepath.Separator) {
		return "", fmt.Errorf("%w: la raíz del volumen no es un árbol privado", ErrUnsafe)
	}

	relative := strings.TrimPrefix(canonical, string(filepath.Separator))
	components := strings.Split(relative, string(filepath.Separator))
	for _, component := range components {
		if component == "" || component == "." || component == ".." {
			return "", fmt.Errorf("%w: componente ambiguo", ErrUnsafe)
		}
	}

	rootFD, err := unix.Open(string(filepath.Separator), unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return "", fmt.Errorf("%w: no se pudo abrir la raíz", ErrUnavailable)
	}
	root := os.NewFile(uintptr(rootFD), string(filepath.Separator))
	if root == nil {
		_ = unix.Close(rootFD)
		return "", ErrUnavailable
	}

	opened := []openedObject{{path: string(filepath.Separator), file: root}}
	defer func() {
		for i := len(opened) - 1; i >= 0; i-- {
			_ = opened[i].file.Close()
		}
	}()

	if err := inspectDescriptor(root, true); err != nil {
		return "", err
	}
	rootInfo, err := root.Stat()
	if err != nil {
		return "", fmt.Errorf("%w: no se pudo inspeccionar la raíz", ErrUnavailable)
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
			return "", fmt.Errorf("%w: componente no abrible sin seguir enlaces", ErrUnavailable)
		}
		file := os.NewFile(uintptr(fd), component)
		if file == nil {
			_ = unix.Close(fd)
			return "", ErrUnavailable
		}
		if err := inspectDescriptor(file, isDirectory); err != nil {
			_ = file.Close()
			return "", err
		}
		info, statErr := file.Stat()
		if statErr != nil {
			_ = file.Close()
			return "", fmt.Errorf("%w: no se pudo inspeccionar un componente", ErrUnavailable)
		}

		currentPath = filepath.Join(currentPath, component)
		opened = append(opened, openedObject{path: currentPath, file: file, info: info})
		current = file
	}

	for _, object := range opened {
		currentInfo, err := os.Lstat(object.path)
		if err != nil || currentInfo.Mode()&os.ModeSymlink != 0 || !os.SameFile(object.info, currentInfo) {
			return "", fmt.Errorf("%w: cambió la identidad de un componente", ErrUnavailable)
		}
	}
	return canonical, nil
}

func inspectDescriptor(file *os.File, directory bool) error {
	if file == nil {
		return ErrUnavailable
	}
	var stat unix.Stat_t
	if err := unix.Fstat(int(file.Fd()), &stat); err != nil {
		return fmt.Errorf("%w: no se pudo consultar metadata", ErrUnavailable)
	}
	if err := validateStat(&stat, directory); err != nil {
		return err
	}
	var fs unix.Statfs_t
	if err := unix.Fstatfs(int(file.Fd()), &fs); err != nil {
		return fmt.Errorf("%w: no se pudo determinar el filesystem", ErrUnavailable)
	}
	switch uint64(fs.Type) {
	case ext4SuperMagic, xfsSuperMagic, btrfsSuperMagic, tmpfsSuperMagic, overlaySuperMagic:
	default:
		return fmt.Errorf("%w: filesystem Linux no auditado", ErrUnavailable)
	}
	if err := rejectPOSIXACL(int(file.Fd()), directory); err != nil {
		return err
	}
	return nil
}

func validateStat(stat *unix.Stat_t, directory bool) error {
	mode := uint32(stat.Mode)
	if directory {
		if mode&uint32(unix.S_IFMT) != uint32(unix.S_IFDIR) {
			return fmt.Errorf("%w: un ancestro no es directorio", ErrUnsafe)
		}
	} else {
		if mode&uint32(unix.S_IFMT) != uint32(unix.S_IFREG) {
			return fmt.Errorf("%w: el destino no es archivo regular", ErrUnsafe)
		}
		if stat.Nlink != 1 {
			return fmt.Errorf("%w: el ejecutable tiene enlaces duros", ErrUnsafe)
		}
		if mode&0o0111 == 0 {
			return fmt.Errorf("%w: el archivo no tiene permiso de ejecución", ErrUnsafe)
		}
		if mode&0o6000 != 0 {
			return fmt.Errorf("%w: el archivo tiene bits setuid/setgid", ErrUnsafe)
		}
	}

	uid := uint32(unix.Geteuid())
	if stat.Uid != 0 && stat.Uid != uid {
		return fmt.Errorf("%w: propietario no confiable", ErrUnsafe)
	}
	if mode&0o022 != 0 {
		// A root-owned sticky ancestor such as /tmp prevents another UID from
		// unlinking or renaming a private child. The child itself must still
		// be owned by the effective UID and not group/other writable.
		if !directory || stat.Uid != 0 || mode&0o1000 == 0 {
			return fmt.Errorf("%w: un componente permite escritura a grupo u otros", ErrUnsafe)
		}
	}
	return nil
}

func rejectPOSIXACL(fd int, directory bool) error {
	attributes := []string{"system.posix_acl_access"}
	if directory {
		attributes = append(attributes, "system.posix_acl_default")
	}
	for _, attribute := range attributes {
		size, err := unix.Fgetxattr(fd, attribute, nil)
		if err == unix.ENODATA {
			continue
		}
		if err != nil {
			return fmt.Errorf("%w: no se pudo verificar %s", ErrUnavailable, attribute)
		}
		if size > 0 {
			return fmt.Errorf("%w: ACL POSIX extendida presente", ErrUnsafe)
		}
		return fmt.Errorf("%w: respuesta ACL vacía ambigua", ErrUnavailable)
	}
	return nil
}
