//go:build windows

package windowsoffline

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestWindowsOfflineEVTXStagingAndQuerySmoke(t *testing.T) {
	fixturePath := os.Getenv("SOPTRAZ_TEST_EVTX_FIXTURE")
	if fixturePath == "" {
		t.Skip("set SOPTRAZ_TEST_EVTX_FIXTURE to a benign EVTX fixture")
	}
	fixture, err := os.ReadFile(fixturePath)
	if err != nil {
		t.Fatal(err)
	}
	if int64(len(fixture)) < 4096 || int64(len(fixture)) > EVTXStagedMaxFileBytes {
		t.Fatalf("test fixture size outside supported range: %d", len(fixture))
	}

	rootPath := t.TempDir()
	logsPath := filepath.Join(rootPath, "Windows", "System32", "winevt", "Logs")
	if err := os.MkdirAll(logsPath, 0o700); err != nil {
		t.Fatal(err)
	}
	sourcePath := filepath.Join(logsPath, "System.evtx")
	if err := os.WriteFile(sourcePath, fixture, 0o600); err != nil {
		t.Fatal(err)
	}

	root := openWindowsEVTXTestDirectoryRoot(t, rootPath)
	defer windows.CloseHandle(root)

	staged, err := stageWindowsEVTXFileAtRoot(context.Background(), root, "Windows", EVTXChannelSystem, "")
	if err != nil {
		t.Fatalf("stageWindowsEVTXFileAtRoot: %v", err)
	}
	stagedPath := staged.path
	stagedDirectory := filepath.Dir(stagedPath)
	defer staged.Close()

	wantDigest := sha256.Sum256(fixture)
	info := staged.Info()
	if info.Channel != EVTXChannelSystem || info.SourceFileName != "System.evtx" ||
		info.FileSizeBytes != int64(len(fixture)) ||
		info.SnapshotSHA256 != hex.EncodeToString(wantDigest[:]) {
		t.Fatalf("staged file evidence mismatch: %+v", info)
	}

	stagedBytes, err := os.ReadFile(stagedPath)
	if err != nil {
		t.Fatalf("read private staged copy: %v", err)
	}
	if !equalEVTXBytesForTest(stagedBytes, fixture) {
		t.Fatal("private staged copy differs from selected source")
	}
	clear(stagedBytes)

	writer, err := os.OpenFile(stagedPath, os.O_WRONLY, 0)
	if err == nil {
		_ = writer.Close()
		t.Fatal("another writer opened the private EVTX while the staging lease was active")
	}
	if !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
		t.Fatalf("writer open error = %v, want ERROR_SHARING_VIOLATION", err)
	}
	if err := os.Remove(stagedPath); err == nil {
		t.Fatal("private staged EVTX could be removed while the staging lease was active")
	}

	report := ProbeStagedOfflineEVTX(context.Background(), nativeEVTXProbeSource{}, staged)
	if report.Status != EVTXProbeAvailable {
		t.Fatalf("EvtQueryFilePath on the staged copy returned %q: %+v", report.Status, report)
	}

	if err := staged.Close(); err != nil {
		t.Fatalf("staged cleanup failed: %v", err)
	}
	if _, err := os.Stat(stagedPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("private staged file remains after Close: %v", err)
	}
	if _, err := os.Stat(stagedDirectory); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("private staging directory remains after Close: %v", err)
	}
}

func equalEVTXBytesForTest(left, right []byte) bool {
	if len(left) != len(right) {
		return false
	}
	var difference byte
	for index := range left {
		difference |= left[index] ^ right[index]
	}
	return difference == 0
}

func TestWindowsEVTXStagingVolumeGUIDExtraction(t *testing.T) {
	path := strings.ReplaceAll("//?/Volume{01234567-89AB-CDEF-0123-456789ABCDEF}/Windows/Temp", "/", "\\")
	volumeRef, err := windowsVolumeGUIDFromFinalPath(path)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.ReplaceAll("//?/Volume{01234567-89AB-CDEF-0123-456789ABCDEF}/", "/", "\\")
	if volumeRef != want {
		t.Fatalf("volume ref = %q, want %q", volumeRef, want)
	}
}

func TestWindowsEVTXStagingRefusesSelectedSourceVolume(t *testing.T) {
	tempRoot := filepath.Clean(os.TempDir())
	path, err := windows.UTF16PtrFromString(tempRoot)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(
		path,
		windows.FILE_LIST_DIRECTORY|windows.FILE_READ_ATTRIBUTES|windows.SYNCHRONIZE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT,
		0,
	)
	runtime.KeepAlive(path)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(handle)
	finalPath, err := windowsFinalPathByHandleFlags(handle, windowsFinalPathVolumeGUID)
	if err != nil {
		t.Fatal(err)
	}
	sourceVolume, err := windowsVolumeGUIDFromFinalPath(finalPath)
	if err != nil {
		t.Fatal(err)
	}
	_, _, _, err = createWindowsPrivateEVTXStagingDirectory(sourceVolume)
	if err == nil || !strings.Contains(err.Error(), "selected source volume") {
		t.Fatalf("same-volume staging was not rejected: %v", err)
	}
}

func openWindowsEVTXTestDirectoryRoot(t *testing.T, path string) windows.Handle {
	t.Helper()
	encoded, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(
		encoded,
		windows.FILE_LIST_DIRECTORY|windows.FILE_APPEND_DATA|windows.FILE_READ_ATTRIBUTES|windows.SYNCHRONIZE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT,
		0,
	)
	runtime.KeepAlive(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := windowsFileInfoForHandle(handle, true); err != nil {
		_ = windows.CloseHandle(handle)
		t.Fatalf("test root is not a safe directory: %v", err)
	}
	return handle
}
