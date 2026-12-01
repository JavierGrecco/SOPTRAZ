//go:build windows

package artifact

import (
	"errors"
	"fmt"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// fileRenameInformationEx mirrors FILE_RENAME_INFO when SetFileInformationByHandle
// is called with FileRenameInfoEx. Flags is deliberately zero: in particular,
// FILE_RENAME_REPLACE_IF_EXISTS is never set.
type fileRenameInformationEx struct {
	Flags          uint32
	RootDirectory  windows.Handle
	FileNameLength uint32
	FileName       [1]uint16
}

// fileRenameInformation mirrors the original FILE_RENAME_INFO layout. Its
// ReplaceIfExists field is a one-byte BOOLEAN and must remain zero to prohibit
// replacement of an existing destination.
type fileRenameInformation struct {
	ReplaceIfExists uint8
	RootDirectory   windows.Handle
	FileNameLength  uint32
	FileName        [1]uint16
}

type setFileInformationByHandleFunc func(windows.Handle, uint32, *byte, uint32) error

// renameNoReplaceWindows is the Windows primitive for exclusive publication.
// It prefers FileRenameInfoEx and falls back only to the original FileRenameInfo
// class with ReplaceIfExists=false when the extended class is unsupported.
// Both paths are kernel-level no-replace operations; no path-based or replacing
// rename fallback is permitted.
//
// The caller must retain a DELETE-capable source handle and a validated
// destination-directory handle for the duration of the call. It is not wired
// into Resolver.Materialize until the remaining Windows DACL, traversal,
// identity and durability gates are implemented and reviewed.
func renameNoReplaceWindows(sourceFile, destinationDirectory windows.Handle, destinationName string) error {
	return renameNoReplaceWindowsWithSetter(
		sourceFile,
		destinationDirectory,
		destinationName,
		windows.SetFileInformationByHandle,
	)
}

func renameNoReplaceWindowsWithSetter(
	sourceFile, destinationDirectory windows.Handle,
	destinationName string,
	setInformation setFileInformationByHandleFunc,
) error {
	if !portablePathComponent(destinationName) ||
		destinationName == "." || destinationName == ".." ||
		strings.ContainsAny(destinationName, \`/\\\`) {
		return ErrArtifactPath
	}
	if setInformation == nil {
		return errors.New("Windows file-information setter is unavailable")
	}

	encodedName, err := windows.UTF16FromString(destinationName)
	if err != nil {
		return fmt.Errorf("%w: nombre de destino Windows inválido", ErrArtifactPath)
	}
	nameUnits := encodedName[:len(encodedName)-1]
	if len(nameUnits) == 0 || len(nameUnits) > 255 {
		return ErrArtifactPath
	}

	nameBytes := len(nameUnits) * 2

	var extendedLayout fileRenameInformationEx
	extendedOffset := int(unsafe.Offsetof(extendedLayout.FileName))
	extendedBuffer := make([]byte, extendedOffset+nameBytes)
	extended := (*fileRenameInformationEx)(unsafe.Pointer(&extendedBuffer[0]))
	extended.Flags = 0
	extended.RootDirectory = destinationDirectory
	extended.FileNameLength = uint32(nameBytes)
	copy(unsafe.Slice(&extended.FileName[0], len(nameUnits)), nameUnits)

	err = setInformation(
		sourceFile,
		windows.FileRenameInfoEx,
		&extendedBuffer[0],
		uint32(len(extendedBuffer)),
	)
	if err == nil {
		return nil
	}
	// ERROR_INVALID_PARAMETER is returned by Windows when this information
	// class is unavailable on the running OS/filesystem. Do not reinterpret any
	// other failure as lack of support or retry a potentially partial operation.
	if !errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return err
	}

	var legacyLayout fileRenameInformation
	legacyOffset := int(unsafe.Offsetof(legacyLayout.FileName))
	legacyBuffer := make([]byte, legacyOffset+nameBytes)
	legacy := (*fileRenameInformation)(unsafe.Pointer(&legacyBuffer[0]))
	legacy.ReplaceIfExists = 0
	legacy.RootDirectory = destinationDirectory
	legacy.FileNameLength = uint32(nameBytes)
	copy(unsafe.Slice(&legacy.FileName[0], len(nameUnits)), nameUnits)

	return setInformation(
		sourceFile,
		windows.FileRenameInfo,
		&legacyBuffer[0],
		uint32(len(legacyBuffer)),
	)
}
