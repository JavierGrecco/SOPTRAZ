//go:build darwin && !cgo

package protectedtree

func inspectDirectory(string) (string, error) {
	return "", ErrUnavailable
}

func inspectExecutable(string) (string, error) {
	return "", ErrUnavailable
}
