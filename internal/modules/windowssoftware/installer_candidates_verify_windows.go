//go:build windows

package windowssoftware

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// openInstallerCandidateFile pins a regular file handle, rejects reparse/cloud
// placeholders on the handle itself, and denies concurrent write/delete opens
// until hashing and signature verification finish.
func openInstallerCandidateFile(path string) (*os.File, error) {
	pathPointer, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	handle, err := windows.CreateFile(
		pathPointer,
		windows.GENERIC_READ,
		windows.FILE_SHARE_READ,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_OPEN_NO_RECALL|windows.FILE_FLAG_SEQUENTIAL_SCAN,
		0,
	)
	runtime.KeepAlive(pathPointer)
	if err != nil {
		return nil, err
	}

	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(handle, &info); err != nil {
		_ = windows.CloseHandle(handle)
		return nil, err
	}
	const unavailable = windows.FILE_ATTRIBUTE_REPARSE_POINT |
		windows.FILE_ATTRIBUTE_OFFLINE |
		windows.FILE_ATTRIBUTE_RECALL_ON_OPEN |
		windows.FILE_ATTRIBUTE_RECALL_ON_DATA_ACCESS
	if info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0 || info.FileAttributes&unavailable != 0 {
		_ = windows.CloseHandle(handle)
		return nil, errors.New("candidate is not an ordinary local file")
	}

	file := os.NewFile(uintptr(handle), path)
	if file == nil {
		_ = windows.CloseHandle(handle)
		return nil, errors.New("could not wrap installer candidate handle")
	}
	return file, nil
}

// verifyInstallerCandidateAuthenticode checks only formats for which this
// stage explicitly uses the generic Authenticode policy provider. MSIX/Appx
// packages require a package-specific verifier and are not promoted here.
func verifyInstallerCandidateAuthenticode(path string, file *os.File, extension string) (string, string) {
	switch extension {
	case ".exe", ".msi", ".msp", ".cab":
	default:
		return SignatureUnsupported, ""
	}
	if file == nil {
		return SignatureIndeterminate, "missing_open_file"
	}
	pathPointer, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return SignatureVerificationFailed, "path_encoding_failed"
	}

	fileInfo := windows.WinTrustFileInfo{
		Size:         uint32(unsafe.Sizeof(windows.WinTrustFileInfo{})),
		FilePath:     pathPointer,
		File:         windows.Handle(file.Fd()),
		KnownSubject: nil,
	}
	trustData := windows.WinTrustData{
		Size:                            uint32(unsafe.Sizeof(windows.WinTrustData{})),
		UIChoice:                        windows.WTD_UI_NONE,
		RevocationChecks:                windows.WTD_REVOKE_WHOLECHAIN,
		UnionChoice:                     windows.WTD_CHOICE_FILE,
		FileOrCatalogOrBlobOrSgnrOrCert: unsafe.Pointer(&fileInfo),
		StateAction:                     windows.WTD_STATEACTION_VERIFY,
		ProvFlags:                       windows.WTD_CACHE_ONLY_URL_RETRIEVAL | windows.WTD_REVOCATION_CHECK_CHAIN_EXCLUDE_ROOT | windows.WTD_DISABLE_MD2_MD4,
		UIContext:                       windows.WTD_UICONTEXT_INSTALL,
	}

	verifyErr := windows.WinVerifyTrustEx(
		windows.InvalidHWND,
		&windows.WINTRUST_ACTION_GENERIC_VERIFY_V2,
		&trustData,
	)
	trustData.StateAction = windows.WTD_STATEACTION_CLOSE
	closeErr := windows.WinVerifyTrustEx(
		windows.InvalidHWND,
		&windows.WINTRUST_ACTION_GENERIC_VERIFY_V2,
		&trustData,
	)
	runtime.KeepAlive(&fileInfo)
	runtime.KeepAlive(pathPointer)
	runtime.KeepAlive(file)

	if verifyErr == nil {
		if closeErr != nil {
			return SignatureIndeterminate, winTrustStatusCode(closeErr)
		}
		return SignatureTrusted, "0x00000000"
	}
	return signatureStatusFromWinTrustError(verifyErr)
}

func signatureStatusFromWinTrustError(err error) (string, string) {
	code, ok := err.(syscall.Errno)
	if !ok {
		return SignatureVerificationFailed, "provider_error"
	}
	value := uint32(code)
	statusCode := fmt.Sprintf("0x%08X", value)
	switch value {
	case 0x800B0100: // TRUST_E_NOSIGNATURE
		return SignatureNotSigned, statusCode
	case 0x80092012, // CRYPT_E_NO_REVOCATION_CHECK
		0x80092013, // CRYPT_E_REVOCATION_OFFLINE
		0x800B010E: // CERT_E_REVOCATION_FAILURE
		return SignatureIndeterminate, statusCode
	default:
		return SignatureVerificationFailed, statusCode
	}
}

func installerCandidateSignaturePolicy() string {
	return "wintrust_authenticode_v2_cache_only"
}

func winTrustStatusCode(err error) string {
	code, ok := err.(syscall.Errno)
	if !ok {
		return "provider_error"
	}
	return fmt.Sprintf("0x%08X", uint32(code))
}
