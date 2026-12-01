//go:build windows

package artifact

import (
	"errors"
	"fmt"
	"math"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	fileRenameInformationClass   uint32 = 10
	fileRenameInformationExClass uint32 = 65

	statusInvalidInfoClass windows.NTStatus = 0xC0000003
	statusInvalidParameter windows.NTStatus = 0xC000000D
	statusNotSupported     windows.NTStatus = 0xC00000BB
)

// fileRenameInformationEx mirrors FILE_RENAME_INFORMATION_EX from ntifs.h.
// Reserved is explicit rather than implicit alignment padding.
type fileRenameInformationEx struct {
	Flags          uint32
	Reserved       uint32
	RootDirectory  windows.Handle
	FileNameLength uint32
	FileName       [1]uint16
}

// fileRenameInformation mirrors FILE_RENAME_INFORMATION from ntifs.h.
// ReplaceIfExists is a BOOLEAN (one byte); zero prohibits replacement.
type fileRenameInformation struct {
	ReplaceIfExists byte
	RootDirectory   windows.Handle
	FileNameLength  uint32
	FileName        [1]uint16
}

type setNtFileInformationFunc func(
	windows.Handle,
	*windows.IO_STATUS_BLOCK,
	*byte,
	uint32,
	uint32,
) error

// renameNoReplaceWindows is a kernel-level no-replace publication primitive.
// It uses NT's extended class first with Flags=0 and falls back only when that
// class is unavailable. The legacy class receives ReplaceIfExists=false.
//
// This is deliberately not wired into Resolver.Materialize until Windows DACL,
// traversal/reparse, file identity, sharing and durability gates are completed
// and independently reviewed.
func renameNoReplaceWindows(sourceFile, destinationDirectory windows.Handle, destinationName string) error {
	return renameNoReplaceWindowsWithSetter(
		sourceFile,
		destinationDirectory,
		destinationName,
		windows.NtSetInformationFile,
	)
}

func renameNoReplaceWindowsWithSetter(
	sourceFile, destinationDirectory windows.Handle,
	destinationName string,
	setInformation setNtFileInformationFunc,
) error {
	if !portablePathComponent(destinationName) ||
		destinationName == "." || destinationName == ".." ||
		strings.ContainsAny(destinationName, "/\\") {
		return ErrArtifactPath
	}
	if setInformation == nil {
		return errors.New("Windows NT file-information setter is unavailable")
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
	extendedSize := extendedOffset + nameBytes
	if extendedSize < 24 {
		extendedSize = 24
	}
	if uint64(extendedSize) > math.MaxUint32 {
		return ErrArtifactPath
	}
	extendedBuffer := make([]byte, extendedSize)
	extended := (*fileRenameInformationEx)(unsafe.Pointer(&extendedBuffer[0]))
	extended.Flags = 0
	extended.Reserved = 0
	extended.RootDirectory = destinationDirectory
	extended.FileNameLength = uint32(nameBytes)
	copy(unsafe.Slice(&extended.FileName[0], len(nameUnits)), nameUnits)

	var extendedStatus windows.IO_STATUS_BLOCK
	err = setInformation(
		sourceFile,
		&extendedStatus,
		&extendedBuffer[0],
		uint32(len(extendedBuffer)),
		fileRenameInformationExClass,
	)
	runtime.KeepAlive(extendedBuffer)
	if err == nil {
		return nil
	}
	if !renameInformationClassUnavailable(err) {
		return err
	}

	var legacyLayout fileRenameInformation
	legacyOffset := int(unsafe.Offsetof(legacyLayout.FileName))
	legacySize := legacyOffset + nameBytes
	if uint64(legacySize) > math.MaxUint32 {
		return ErrArtifactPath
	}
	legacyBuffer := make([]byte, legacySize)
	legacy := (*fileRenameInformation)(unsafe.Pointer(&legacyBuffer[0]))
	legacy.ReplaceIfExists = 0
	legacy.RootDirectory = destinationDirectory
	legacy.FileNameLength = uint32(nameBytes)
	copy(unsafe.Slice(&legacy.FileName[0], len(nameUnits)), nameUnits)

	var legacyStatus windows.IO_STATUS_BLOCK
	legacyErr := setInformation(
		sourceFile,
		&legacyStatus,
		&legacyBuffer[0],
		uint32(len(legacyBuffer)),
		fileRenameInformationClass,
	)
	runtime.KeepAlive(legacyBuffer)
	return legacyErr
}

func renameInformationClassUnavailable(err error) bool {
	var status windows.NTStatus
	if !errors.As(err, &status) {
		return false
	}
	return status == statusInvalidInfoClass ||
		status == statusInvalidParameter ||
		status == statusNotSupported
}
