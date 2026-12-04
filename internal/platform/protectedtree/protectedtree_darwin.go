//go:build darwin && cgo

package protectedtree

import (
	"errors"

	"github.com/JavierGrecco/SOPTRAZ/internal/platform/darwinaclprobe"
)

func inspectDirectory(path string) (string, error) {
	canonical, err := darwinaclprobe.InspectProtectedDirectoryTree(path)
	if errors.Is(err, darwinaclprobe.ErrProtectedTreeUnsafe) {
		return "", errors.Join(ErrUnsafe, err)
	}
	if err != nil {
		return "", errors.Join(ErrUnavailable, err)
	}
	return canonical, nil
}

func inspectExecutable(path string) (string, error) {
	canonical, err := darwinaclprobe.InspectProtectedTree(path)
	if errors.Is(err, darwinaclprobe.ErrProtectedTreeUnsafe) {
		return "", errors.Join(ErrUnsafe, err)
	}
	if err != nil {
		return "", errors.Join(ErrUnavailable, err)
	}
	return canonical, nil
}
