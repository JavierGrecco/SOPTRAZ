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

var installerCandidateWinTrustProc = windows.NewLazySystemDLL("wintrust.dll").NewProc("WinVerifyTrustEx")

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
func verifyInstallerCandidateAuthenticode(path string, file *os.File, extension string) (string, string, string) {
	switch extension {
	case ".exe", ".msi", ".msp", ".cab":
	default:
		return SignatureUnsupported, "", ""
	}
	if file == nil {
		return SignatureIndeterminate, "missing_open_file", ""
	}
	if err := installerCandidateWinTrustProc.Find(); err != nil {
		return SignatureVerificationFailed, "wintrust_api_unavailable", ""
	}
	pathPointer, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return SignatureVerificationFailed, "path_encoding_failed", ""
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

	verifyResult, verifyLastError := callInstallerCandidateWinTrust(&trustData)
	trustData.StateAction = windows.WTD_STATEACTION_CLOSE
	closeResult, closeLastError := callInstallerCandidateWinTrust(&trustData)
	runtime.KeepAlive(&fileInfo)
	runtime.KeepAlive(pathPointer)
	runtime.KeepAlive(file)

	if verifyResult == 0 {
		if closeResult != 0 {
			return SignatureIndeterminate, fmt.Sprintf("0x%08X", closeResult), formatInstallerCandidateLastError(closeLastError)
		}
		return SignatureTrusted, "0x00000000", ""
	}
	return classifyWinTrustResult(verifyResult, verifyLastError)
}

// Proc.Call captures the thread's last-error value as part of the same system
// call. A separate GetLastError call would be unreliable after returning to Go.
func callInstallerCandidateWinTrust(data *windows.WinTrustData) (uint32, uint32) {
	result, _, callErr := installerCandidateWinTrustProc.Call(
		uintptr(windows.InvalidHWND),
		uintptr(unsafe.Pointer(&windows.WINTRUST_ACTION_GENERIC_VERIFY_V2)),
		uintptr(unsafe.Pointer(data)),
	)
	runtime.KeepAlive(data)
	lastError := uint32(0)
	if code, ok := callErr.(syscall.Errno); ok {
		lastError = uint32(code)
	}
	return uint32(result), lastError
}

func formatInstallerCandidateLastError(value uint32) string {
	if value == 0 {
		return ""
	}
	return fmt.Sprintf("0x%08X", value)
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
