//go:build !windows

package windowssoftware

func validateInstallerCandidateDirectoryNative(string) error {
	return ErrWindowsOnly
}

func isUnavailableInstallerCandidateFile(string) bool {
	return false
}
