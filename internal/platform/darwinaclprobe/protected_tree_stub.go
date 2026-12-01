//go:build !darwin || !cgo

package darwinaclprobe

// InspectProtectedTree is unavailable without the Darwin descriptor/ACL
// adapter. A caller must not interpret missing support as a protected tree.
func InspectProtectedTree(string) (string, error) {
	return "", ErrProtectedTreeUnavailable
}

// InspectProtectedDirectoryTree is unavailable without the Darwin
// descriptor/ACL adapter. Missing support never means a protected directory.
func InspectProtectedDirectoryTree(string) (string, error) {
	return "", ErrProtectedTreeUnavailable
}
