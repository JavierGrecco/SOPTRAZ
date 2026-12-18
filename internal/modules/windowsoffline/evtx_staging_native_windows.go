//go:build windows

package windowsoffline

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	evtxStagingDirectoryPrefix = "soptraz-evtx-"
	evtxStagingDirectoryShare  = windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE
	evtxStagingFileShare       = windows.FILE_SHARE_READ
	evtxStagingCopyChunkSize   = 1 << 20
)

type nativeEVTXStagingSource struct{}

func (nativeEVTXStagingSource) Stage(
	ctx context.Context,
	installation Installation,
	channel string,
) (*EVTXStagedFile, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !validVolumeRef(installation.VolumeRef) ||
		installation.WindowsDirectory == "" ||
		safeDirectoryName(installation.WindowsDirectory) != installation.WindowsDirectory {
		return nil, errors.New("offline EVTX selection rejected")
	}
	canonicalChannel, _, err := normalizeEVTXChannel(channel)
	if err != nil {
		return nil, err
	}
	root, err := windowsOpenVolumeRoot(installation.VolumeRef)
	if err != nil {
		return nil, errors.New("offline EVTX selected volume could not be opened safely")
	}
	defer windows.CloseHandle(root)

	return stageWindowsEVTXFileAtRoot(ctx, root, installation.WindowsDirectory, canonicalChannel, installation.VolumeRef)
}

// stageWindowsEVTXFileAtRoot is also exercised against a temporary directory
// tree in Windows CI. The root handle represents the selected volume root.
func stageWindowsEVTXFileAtRoot(
	ctx context.Context,
	root windows.Handle,
	windowsDirectory string,
	channel string,
	sourceVolumeRef string,
) (_ *EVTXStagedFile, resultErr error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if root == 0 || root == windows.InvalidHandle ||
		windowsDirectory == "" || safeDirectoryName(windowsDirectory) != windowsDirectory {
		return nil, errors.New("offline EVTX root or Windows directory rejected")
	}
	canonicalChannel, sourceFileName, err := normalizeEVTXChannel(channel)
	if err != nil {
		return nil, err
	}

	windowsHandle, err := windowsOpenRelativeHandle(root, windowsDirectory, true, registryHiveDirectoryShare)
	if err != nil {
		return nil, errors.New("offline EVTX Windows directory is missing or unsafe")
	}
	defer windows.CloseHandle(windowsHandle)

	system32Handle, err := windowsOpenRelativeHandle(windowsHandle, "System32", true, registryHiveDirectoryShare)
	if err != nil {
		return nil, errors.New("offline EVTX System32 directory is missing or unsafe")
	}
	defer windows.CloseHandle(system32Handle)

	winevtHandle, err := windowsOpenRelativeHandle(system32Handle, "winevt", true, registryHiveDirectoryShare)
	if err != nil {
		return nil, errors.New("offline EVTX winevt directory is missing or unsafe")
	}
	defer windows.CloseHandle(winevtHandle)

	logsHandle, err := windowsOpenRelativeHandle(winevtHandle, "Logs", true, registryHiveDirectoryShare)
	if err != nil {
		return nil, errors.New("offline EVTX Logs directory is missing or unsafe")
	}
	defer windows.CloseHandle(logsHandle)

	sourceHandle, err := windowsOpenRelativeHandle(logsHandle, sourceFileName, false, registryHiveFileShare)
	if err != nil {
		return nil, errors.New("offline EVTX source file could not be opened read-only")
	}
	defer windows.CloseHandle(sourceHandle)

	sourceBefore, err := windowsEVTXProbeFileInfo(sourceHandle)
	if err != nil {
		return nil, errors.New("offline EVTX source is a reparse point, directory, device or inaccessible file")
	}
	sourceSize := uint64(sourceBefore.FileSizeHigh)<<32 | uint64(sourceBefore.FileSizeLow)
	if sourceSize < 4096 || sourceSize > evtxProbeMaxFileBytes {
		return nil, errors.New("offline EVTX source size is outside the supported 4 KiB..64 MiB range")
	}

	stageDirectoryHandle, stageDirectoryPath, tempRootHandle, err := createWindowsPrivateEVTXStagingDirectory(sourceVolumeRef)
	if err != nil {
		return nil, errors.New("private offline EVTX staging directory could not be created")
	}
	var stagedFileHandle windows.Handle = windows.InvalidHandle
	stagedFileCreated := false
	stagePath := filepath.Join(stageDirectoryPath, EVTXStagedFileName)
	stageOwned := true
	defer func() {
		if stageOwned {
			resultErr = errors.Join(resultErr, cleanupWindowsEVTXStaging(
				stagedFileHandle, stagePath, stagedFileCreated, stageDirectoryHandle, tempRootHandle,
			))
		}
	}()

	stagedFileHandle, err = windowsCreateRelativeEVTXFile(stageDirectoryHandle)
	if err != nil {
		return nil, errors.New("private offline EVTX staging file could not be created")
	}
	stagedFileCreated = true
	stagedBefore, err := windowsEVTXProbeFileInfo(stagedFileHandle)
	if err != nil {
		return nil, errors.New("private offline EVTX staging handle could not be validated")
	}

	sourceDigest, err := copyWindowsEVTXBounded(ctx, sourceHandle, stagedFileHandle, int64(sourceSize))
	if err != nil {
		return nil, err
	}
	if err := windows.FlushFileBuffers(stagedFileHandle); err != nil {
		return nil, errors.New("private offline EVTX staging flush failed")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	sourceAfter, sourceInfoErr := windowsEVTXProbeFileInfo(sourceHandle)
	stagedAfter, stagedInfoErr := windowsEVTXProbeFileInfo(stagedFileHandle)
	if sourceInfoErr != nil || !sameWindowsEVTXProbeFileInfo(sourceBefore, sourceAfter) {
		return nil, errors.New("offline EVTX source identity or metadata changed during capture")
	}
	if stagedInfoErr != nil || !sameWindowsEVTXProbeFileIdentity(stagedBefore, stagedAfter) {
		return nil, errors.New("private offline EVTX staging identity changed during capture")
	}
	stagedSize := uint64(stagedAfter.FileSizeHigh)<<32 | uint64(stagedAfter.FileSizeLow)
	if stagedSize != sourceSize {
		return nil, errors.New("private offline EVTX staging size differs from the source")
	}

	readbackHandle, err := windowsOpenRelativeHandle(
		stageDirectoryHandle,
		EVTXStagedFileName,
		false,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
	)
	if err != nil {
		return nil, errors.New("private offline EVTX staging copy could not be reopened for verification")
	}
	readbackInfo, infoErr := windowsEVTXProbeFileInfo(readbackHandle)
	if infoErr != nil || !sameWindowsEVTXProbeFileIdentity(stagedAfter, readbackInfo) {
		_ = windows.CloseHandle(readbackHandle)
		return nil, errors.New("private offline EVTX staging verification opened a different file identity")
	}
	stagedDigest, hashErr := hashWindowsEVTXBounded(ctx, readbackHandle, int64(stagedSize))
	closeReadbackErr := windows.CloseHandle(readbackHandle)
	if hashErr != nil {
		return nil, hashErr
	}
	if closeReadbackErr != nil {
		return nil, errors.New("private offline EVTX staging verification handle could not be closed")
	}
	if sourceDigest != stagedDigest {
		return nil, errors.New("private offline EVTX staging SHA-256 differs from the source")
	}

	// Release the only writable handle, then keep a read-only/delete-on-close
	// lease. It allows EvtQueryFilePath to reopen the path while blocking writers.
	if err := windows.CloseHandle(stagedFileHandle); err != nil {
		return nil, errors.New("private offline EVTX staging writer handle could not be closed")
	}
	stagedFileHandle = windows.InvalidHandle
	stagedFileHandle, err = windowsOpenRelativeEVTXReadLease(stageDirectoryHandle)
	if err != nil {
		return nil, errors.New("private offline EVTX read-only lease could not be opened")
	}
	leaseInfo, leaseInfoErr := windowsEVTXProbeFileInfo(stagedFileHandle)
	if leaseInfoErr != nil || !sameWindowsEVTXProbeFileIdentity(stagedAfter, leaseInfo) {
		return nil, errors.New("private offline EVTX read-only lease refers to a different file identity")
	}
	leaseSize := uint64(leaseInfo.FileSizeHigh)<<32 | uint64(leaseInfo.FileSizeLow)
	if leaseSize != sourceSize {
		return nil, errors.New("private offline EVTX read-only lease has an unexpected size")
	}
	leaseDigest, leaseHashErr := hashWindowsEVTXBounded(ctx, stagedFileHandle, int64(leaseSize))
	if leaseHashErr != nil {
		return nil, leaseHashErr
	}
	if leaseDigest != sourceDigest {
		return nil, errors.New("private offline EVTX read-only lease SHA-256 differs from the source")
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	stagedPath := stagePath
	if err := validateEVTXStagedPath(stagedPath); err != nil {
		return nil, errors.New("private offline EVTX staging path failed local-path validation")
	}

	stageOwned = false
	return &EVTXStagedFile{
		path: stagedPath,
		info: EVTXStagedFileInfo{
			Channel:        canonicalChannel,
			SourceFileName: sourceFileName,
			FileSizeBytes:  int64(stagedSize),
			SnapshotSHA256: hex.EncodeToString(sourceDigest[:]),
		},
		closeFn: func() error {
			return cleanupWindowsEVTXStaging(stagedFileHandle, stagedPath, true, stageDirectoryHandle, tempRootHandle)
		},
	}, nil
}

func createWindowsPrivateEVTXStagingDirectory(sourceVolumeRef string) (windows.Handle, string, windows.Handle, error) {
	tempRoot := filepath.Clean(os.TempDir())
	if !filepath.IsAbs(tempRoot) || strings.HasPrefix(tempRoot, `\\`) ||
		strings.ContainsAny(tempRoot, "*\x00\r\n") {
		return windows.InvalidHandle, "", windows.InvalidHandle, errors.New("Windows temporary root is not a local absolute path")
	}
	rootPtr, err := windows.UTF16PtrFromString(tempRoot)
	if err != nil {
		return windows.InvalidHandle, "", windows.InvalidHandle, err
	}
	rootHandle, err := windows.CreateFile(
		rootPtr,
		windows.FILE_LIST_DIRECTORY|windows.FILE_APPEND_DATA|windows.FILE_READ_ATTRIBUTES|windows.SYNCHRONIZE,
		evtxStagingDirectoryShare,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT,
		0,
	)
	runtime.KeepAlive(rootPtr)
	if err != nil {
		return windows.InvalidHandle, "", windows.InvalidHandle, err
	}
	rootOwned := true
	defer func() {
		if rootOwned {
			_ = windows.CloseHandle(rootHandle)
		}
	}()
	if _, err := windowsFileInfoForHandle(rootHandle, true); err != nil {
		return windows.InvalidHandle, "", windows.InvalidHandle, errors.New("Windows temporary root is a reparse point or unsafe directory")
	}
	if sourceVolumeRef != "" {
		if !validVolumeRef(sourceVolumeRef) {
			return windows.InvalidHandle, "", windows.InvalidHandle, fmt.Errorf("%w: selected source volume reference is invalid", ErrEVTXStagingVolumeIdentityUnavailable)
		}
		rootFinalPath, err := windowsFinalPathByHandleFlags(rootHandle, windowsFinalPathVolumeGUID)
		if err != nil {
			return windows.InvalidHandle, "", windows.InvalidHandle, fmt.Errorf("%w: temporary root Volume GUID could not be read", ErrEVTXStagingVolumeIdentityUnavailable)
		}
		tempVolumeRef, err := windowsVolumeGUIDFromFinalPath(rootFinalPath)
		if err != nil {
			return windows.InvalidHandle, "", windows.InvalidHandle, fmt.Errorf("%w: %v", ErrEVTXStagingVolumeIdentityUnavailable, err)
		}
		if strings.EqualFold(strings.TrimSuffix(tempVolumeRef, "\\"), strings.TrimSuffix(sourceVolumeRef, "\\")) {
			return windows.InvalidHandle, "", windows.InvalidHandle, ErrEVTXStagingSourceVolumeConflict
		}
	}

	tokenUser, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil || tokenUser == nil || tokenUser.User.Sid == nil {
		return windows.InvalidHandle, "", windows.InvalidHandle, errors.New("current Windows user SID is unavailable")
	}
	userSID := tokenUser.User.Sid.String()
	if userSID == "" {
		return windows.InvalidHandle, "", windows.InvalidHandle, errors.New("current Windows user SID is invalid")
	}
	securityDescriptor, err := windows.SecurityDescriptorFromString(
		"O:" + userSID + "D:P(A;OICI;FA;;;" + userSID + ")(A;OICI;FA;;;SY)",
	)
	if err != nil {
		return windows.InvalidHandle, "", windows.InvalidHandle, errors.New("private EVTX staging ACL could not be constructed")
	}

	randomName := make([]byte, 16)
	if _, err := rand.Read(randomName); err != nil {
		return windows.InvalidHandle, "", windows.InvalidHandle, err
	}
	directoryName := evtxStagingDirectoryPrefix + hex.EncodeToString(randomName)
	ntName, err := windows.NewNTUnicodeString(directoryName)
	if err != nil {
		return windows.InvalidHandle, "", windows.InvalidHandle, err
	}
	attributes := windows.OBJECT_ATTRIBUTES{
		Length:             uint32(unsafe.Sizeof(windows.OBJECT_ATTRIBUTES{})),
		RootDirectory:      rootHandle,
		ObjectName:         ntName,
		Attributes:         windows.OBJ_CASE_INSENSITIVE | windows.OBJ_DONT_REPARSE,
		SecurityDescriptor: securityDescriptor,
	}
	var directoryHandle windows.Handle
	var statusBlock windows.IO_STATUS_BLOCK
	err = windows.NtCreateFile(
		&directoryHandle,
		windows.FILE_LIST_DIRECTORY|windows.FILE_WRITE_DATA|windows.FILE_READ_ATTRIBUTES|windows.DELETE|windows.SYNCHRONIZE,
		&attributes,
		&statusBlock,
		nil,
		windows.FILE_ATTRIBUTE_DIRECTORY,
		evtxStagingDirectoryShare,
		windows.FILE_CREATE,
		windows.FILE_DIRECTORY_FILE|windows.FILE_OPEN_REPARSE_POINT|windows.FILE_SYNCHRONOUS_IO_NONALERT,
		0,
		0,
	)
	runtime.KeepAlive(ntName)
	runtime.KeepAlive(&attributes)
	runtime.KeepAlive(&statusBlock)
	runtime.KeepAlive(securityDescriptor)
	if err != nil {
		if directoryHandle != 0 && directoryHandle != windows.InvalidHandle {
			_ = windows.CloseHandle(directoryHandle)
		}
		return windows.InvalidHandle, "", windows.InvalidHandle, err
	}
	if _, err := windowsFileInfoForHandle(directoryHandle, true); err != nil {
		_ = cleanupWindowsEVTXStaging(windows.InvalidHandle, "", false, directoryHandle, rootHandle)
		rootOwned = false
		return windows.InvalidHandle, "", windows.InvalidHandle, err
	}
	finalPath, err := windowsFinalPathByHandle(directoryHandle)
	if err != nil || !isLocalWindowsAbsolutePath(finalPath) {
		_ = cleanupWindowsEVTXStaging(windows.InvalidHandle, "", false, directoryHandle, rootHandle)
		rootOwned = false
		return windows.InvalidHandle, "", windows.InvalidHandle, errors.New("private EVTX directory final path is not a local path")
	}
	rootOwned = false
	return directoryHandle, finalPath, rootHandle, nil
}

func windowsOpenRelativeEVTXReadLease(parent windows.Handle) (windows.Handle, error) {
	if parent == 0 || parent == windows.InvalidHandle {
		return windows.InvalidHandle, errors.New("invalid private EVTX parent directory handle")
	}
	name, err := windows.NewNTUnicodeString(EVTXStagedFileName)
	if err != nil {
		return windows.InvalidHandle, err
	}
	attributes := windows.OBJECT_ATTRIBUTES{
		Length:        uint32(unsafe.Sizeof(windows.OBJECT_ATTRIBUTES{})),
		RootDirectory: parent,
		ObjectName:    name,
		Attributes:    windows.OBJ_CASE_INSENSITIVE | windows.OBJ_DONT_REPARSE,
	}
	var handle windows.Handle
	var statusBlock windows.IO_STATUS_BLOCK
	err = windows.NtCreateFile(
		&handle,
		windows.FILE_READ_DATA|windows.FILE_READ_ATTRIBUTES|windows.SYNCHRONIZE,
		&attributes,
		&statusBlock,
		nil,
		windows.FILE_ATTRIBUTE_NORMAL,
		windows.FILE_SHARE_READ,
		windows.FILE_OPEN,
		windows.FILE_NON_DIRECTORY_FILE|windows.FILE_OPEN_REPARSE_POINT|windows.FILE_SYNCHRONOUS_IO_NONALERT,
		0,
		0,
	)
	runtime.KeepAlive(name)
	runtime.KeepAlive(&attributes)
	runtime.KeepAlive(&statusBlock)
	if err != nil {
		if handle != 0 && handle != windows.InvalidHandle {
			_ = windows.CloseHandle(handle)
		}
		return windows.InvalidHandle, err
	}
	if _, err := windowsFileInfoForHandle(handle, false); err != nil {
		_ = windows.CloseHandle(handle)
		return windows.InvalidHandle, err
	}
	return handle, nil
}

func windowsCreateRelativeEVTXFile(parent windows.Handle) (windows.Handle, error) {
	if parent == 0 || parent == windows.InvalidHandle {
		return windows.InvalidHandle, errors.New("invalid private EVTX parent directory handle")
	}
	name, err := windows.NewNTUnicodeString(EVTXStagedFileName)
	if err != nil {
		return windows.InvalidHandle, err
	}
	attributes := windows.OBJECT_ATTRIBUTES{
		Length:        uint32(unsafe.Sizeof(windows.OBJECT_ATTRIBUTES{})),
		RootDirectory: parent,
		ObjectName:    name,
		Attributes:    windows.OBJ_CASE_INSENSITIVE | windows.OBJ_DONT_REPARSE,
	}
	var handle windows.Handle
	var statusBlock windows.IO_STATUS_BLOCK
	err = windows.NtCreateFile(
		&handle,
		windows.FILE_READ_DATA|windows.FILE_WRITE_DATA|windows.FILE_READ_ATTRIBUTES|windows.DELETE|windows.SYNCHRONIZE,
		&attributes,
		&statusBlock,
		nil,
		windows.FILE_ATTRIBUTE_NORMAL,
		evtxStagingFileShare,
		windows.FILE_CREATE,
		windows.FILE_NON_DIRECTORY_FILE|windows.FILE_OPEN_REPARSE_POINT|windows.FILE_SYNCHRONOUS_IO_NONALERT,
		0,
		0,
	)
	runtime.KeepAlive(name)
	runtime.KeepAlive(&attributes)
	runtime.KeepAlive(&statusBlock)
	if err != nil {
		if handle != 0 && handle != windows.InvalidHandle {
			_ = windows.CloseHandle(handle)
		}
		return windows.InvalidHandle, err
	}
	if _, err := windowsFileInfoForHandle(handle, false); err != nil {
		_ = windows.CloseHandle(handle)
		return windows.InvalidHandle, err
	}
	return handle, nil
}

func copyWindowsEVTXBounded(ctx context.Context, source, destination windows.Handle, size int64) ([32]byte, error) {
	var sum [32]byte
	if size < 0 || size > evtxProbeMaxFileBytes {
		return sum, errors.New("offline EVTX copy size exceeds its budget")
	}
	hash := sha256.New()
	buffer := make([]byte, evtxStagingCopyChunkSize)
	defer clear(buffer)
	var copied int64
	for copied < size {
		if err := ctx.Err(); err != nil {
			return sum, err
		}
		want := int64(len(buffer))
		if remaining := size - copied; remaining < want {
			want = remaining
		}
		chunk := buffer[:int(want)]
		var read uint32
		if err := windows.ReadFile(source, chunk, &read, nil); err != nil {
			return sum, fmt.Errorf("offline EVTX source read failed: %w", err)
		}
		if read == 0 || uint64(read) > uint64(len(chunk)) {
			return sum, errors.New("offline EVTX source returned an invalid short read")
		}
		if _, err := hash.Write(chunk[:read]); err != nil {
			return sum, errors.New("offline EVTX source digest failed")
		}
		var written uint32
		for written < read {
			if err := ctx.Err(); err != nil {
				return sum, err
			}
			var n uint32
			if err := windows.WriteFile(destination, chunk[written:read], &n, nil); err != nil {
				return sum, fmt.Errorf("private offline EVTX stage write failed: %w", err)
			}
			if n == 0 || n > read-written {
				return sum, errors.New("private offline EVTX stage returned an invalid short write")
			}
			written += n
		}
		copied += int64(read)
	}
	copy(sum[:], hash.Sum(nil))
	return sum, nil
}

func hashWindowsEVTXBounded(ctx context.Context, file windows.Handle, size int64) ([32]byte, error) {
	var sum [32]byte
	if size < 0 || size > evtxProbeMaxFileBytes {
		return sum, errors.New("private offline EVTX verification size exceeds its budget")
	}
	hash := sha256.New()
	buffer := make([]byte, evtxStagingCopyChunkSize)
	defer clear(buffer)
	var readTotal int64
	for readTotal < size {
		if err := ctx.Err(); err != nil {
			return sum, err
		}
		want := int64(len(buffer))
		if remaining := size - readTotal; remaining < want {
			want = remaining
		}
		chunk := buffer[:int(want)]
		var read uint32
		if err := windows.ReadFile(file, chunk, &read, nil); err != nil {
			return sum, fmt.Errorf("private offline EVTX verification read failed: %w", err)
		}
		if read == 0 || uint64(read) > uint64(len(chunk)) {
			return sum, errors.New("private offline EVTX verification returned an invalid short read")
		}
		if _, err := hash.Write(chunk[:read]); err != nil {
			return sum, errors.New("private offline EVTX verification digest failed")
		}
		readTotal += int64(read)
	}
	copy(sum[:], hash.Sum(nil))
	return sum, nil
}

const windowsFinalPathVolumeGUID = 0x00000001 // VOLUME_NAME_GUID

func windowsFinalPathByHandle(handle windows.Handle) (string, error) {
	return windowsFinalPathByHandleFlags(handle, 0)
}

func windowsFinalPathByHandleFlags(handle windows.Handle, flags uint32) (string, error) {
	if handle == 0 || handle == windows.InvalidHandle {
		return "", windows.ERROR_INVALID_HANDLE
	}
	size := uint32(512)
	for attempt := 0; attempt < 8; attempt++ {
		if size < 2 || size > windowsMaxPathBuffer {
			break
		}
		buffer := make([]uint16, size)
		n, err := windows.GetFinalPathNameByHandle(handle, &buffer[0], size, flags)
		runtime.KeepAlive(buffer)
		if err == nil && n > 0 && n < size {
			return windows.UTF16ToString(buffer[:n]), nil
		}
		if err != nil && !errors.Is(err, windows.ERROR_MORE_DATA) {
			return "", err
		}
		if n >= size {
			size = n + 1
		} else {
			size *= 2
		}
	}
	return "", errors.New("Windows final path exceeded the supported buffer")
}

func windowsVolumeGUIDFromFinalPath(path string) (string, error) {
	lower := strings.ToLower(path)
	if len(path) < 12 ||
		path[0] != '\\' || path[1] != '\\' ||
		path[2] != '?' || path[3] != '\\' ||
		!strings.HasPrefix(lower[4:], "volume{") {
		return "", errors.New("final path does not expose a Volume GUID")
	}
	closing := strings.IndexByte(path, '}')
	if closing < 0 || closing+1 >= len(path) || path[closing+1] != '\\' {
		return "", errors.New("final Volume GUID path is malformed")
	}
	volumeRef := path[:closing+2]
	if !validVolumeRef(volumeRef) {
		return "", errors.New("final Volume GUID reference is invalid")
	}
	return volumeRef, nil
}

func isLocalWindowsAbsolutePath(path string) bool {
	if path == "" || len(path) > EVTXProbeMaxPathBytes ||
		strings.ContainsAny(path, "*\x00\r\n") {
		return false
	}
	lower := strings.ToLower(path)
	if strings.HasPrefix(path, `\\`) {
		volumePath := strings.HasPrefix(lower, `\\?\volume{`)
		extendedDrivePath := len(lower) >= 7 &&
			strings.HasPrefix(lower, `\\?\`) &&
			lower[4] >= 'a' && lower[4] <= 'z' &&
			lower[5] == ':' && lower[6] == '\\'
		return volumePath || extendedDrivePath
	}
	return len(lower) >= 3 && lower[1] == ':' && lower[2] == '\\'
}

func cleanupWindowsEVTXStaging(
	fileHandle windows.Handle,
	stagedPath string,
	fileCreated bool,
	directoryHandle, tempRootHandle windows.Handle,
) error {
	var cleanupErrors []error
	fileDeleted := !fileCreated
	if fileHandle != 0 && fileHandle != windows.InvalidHandle {
		if err := markWindowsHandleForDeletion(fileHandle); err == nil {
			fileDeleted = true
		}
		if err := windows.CloseHandle(fileHandle); err != nil {
			cleanupErrors = append(cleanupErrors, errors.New("private EVTX staging file handle could not be closed"))
		}
	}
	// The final query lease is deliberately read-only and has no DELETE access.
	// If it cannot be marked for deletion, close it first and delete by its path.
	if !fileDeleted && fileCreated && stagedPath != "" {
		path, err := windows.UTF16PtrFromString(stagedPath)
		if err != nil {
			cleanupErrors = append(cleanupErrors, errors.New("private EVTX staging file path could not be encoded for cleanup"))
		} else {
			if err := windows.DeleteFile(path); err == nil {
				fileDeleted = true
			} else {
				cleanupErrors = append(cleanupErrors, errors.New("private EVTX staging file could not be deleted"))
			}
			runtime.KeepAlive(path)
		}
	}
	if directoryHandle != 0 && directoryHandle != windows.InvalidHandle {
		if fileDeleted {
			if err := markWindowsHandleForDeletion(directoryHandle); err != nil {
				cleanupErrors = append(cleanupErrors, errors.New("private EVTX staging directory could not be marked for deletion"))
			}
		} else {
			cleanupErrors = append(cleanupErrors, errors.New("private EVTX staging directory retained because its file could not be deleted"))
		}
		if err := windows.CloseHandle(directoryHandle); err != nil {
			cleanupErrors = append(cleanupErrors, errors.New("private EVTX staging directory handle could not be closed"))
		}
	}
	if tempRootHandle != 0 && tempRootHandle != windows.InvalidHandle {
		if err := windows.CloseHandle(tempRootHandle); err != nil {
			cleanupErrors = append(cleanupErrors, errors.New("Windows temporary root handle could not be closed"))
		}
	}
	return errors.Join(cleanupErrors...)
}

func markWindowsHandleForDeletion(handle windows.Handle) error {
	deleteFlag := uint8(1)
	return windows.SetFileInformationByHandle(
		handle,
		windows.FileDispositionInfo,
		(*byte)(unsafe.Pointer(&deleteFlag)),
		uint32(unsafe.Sizeof(deleteFlag)),
	)
}


func sameWindowsEVTXProbeFileIdentity(before, after windows.ByHandleFileInformation) bool {
	return before.VolumeSerialNumber == after.VolumeSerialNumber &&
		before.FileIndexHigh == after.FileIndexHigh &&
		before.FileIndexLow == after.FileIndexLow &&
		after.FileAttributes&(windows.FILE_ATTRIBUTE_REPARSE_POINT|
			windows.FILE_ATTRIBUTE_DIRECTORY|windows.FILE_ATTRIBUTE_DEVICE) == 0
}
