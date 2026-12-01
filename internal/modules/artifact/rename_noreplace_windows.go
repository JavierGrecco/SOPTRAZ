//go:build windows

package artifact

import (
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

// renameNoReplaceWindows is the Windows primitive for exclusive publication.
// The caller must retain a DELETE-capable source handle and a validated
// destination-directory handle for the duration of the call. It is not wired
// into Resolver.Materialize until the remaining Windows DACL, traversal,
// identity and durability gates are implemented and reviewed.
func renameNoReplaceWindows(sourceFile, destinationDirectory windows.Handle, destinationName string) error {
	if !portablePathComponent(destinationName) ||
		destinationName == "." || destinationName == ".." ||
		strings.ContainsAny(destinationName, `/\\`) {
		return ErrArtifactPath
	}

	encodedName, err := windows.UTF16FromString(destinationName)
	if err != nil {
		return fmt.Errorf("%w: nombre de destino Windows inválido", ErrArtifactPath)
	}
	nameUnits := encodedName[:len(encodedName)-1]
	if len(nameUnits) == 0 || len(nameUnits) > 255 {
		return ErrArtifactPath
	}

	var layout fileRenameInformationEx
	nameOffset := int(unsafe.Offsetof(layout.FileName))
	nameBytes := len(nameUnits) * 2
	buffer := make([]byte, nameOffset+nameBytes)
	information := (*fileRenameInformationEx)(unsafe.Pointer(&buffer[0]))
	information.Flags = 0
	information.RootDirectory = destinationDirectory
	information.FileNameLength = uint32(nameBytes)
	copy(unsafe.Slice(&information.FileName[0], len(nameUnits)), nameUnits)

	return windows.SetFileInformationByHandle(
		sourceFile,
		windows.FileRenameInfoEx,
		&buffer[0],
		uint32(len(buffer)),
	)
}
