//go:build !windows

package windowssoftware

import "os"

func openInstallerCandidateFile(path string) (*os.File, error) {
	return os.Open(path)
}

func verifyInstallerCandidateAuthenticode(string, *os.File, string) (string, string, string) {
	return SignatureUnsupported, "", ""
}

func installerCandidateSignaturePolicy() string {
	return "unsupported_non_windows"
}
