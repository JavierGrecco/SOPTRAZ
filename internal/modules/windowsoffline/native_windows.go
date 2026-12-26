//go:build windows

package windowsoffline

import (
	"context"
	"errors"
	"io"
	"os"
	"runtime"
	"strings"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
	"golang.org/x/sys/windows"
)

const (
	windowsFileAttributeDirectory    = 0x00000010
	windowsFileAttributeReparsePoint = 0x00000400
	windowsInitialPathBuffer         = 256
	windowsMaxPathBuffer             = 32 << 10
)

type nativeSource struct{}

type installationEvidence struct {
	systemHive   bool
	softwareHive bool
	kernelImage  bool
	coreLibrary  bool
}

func (nativeSource) Snapshot(ctx context.Context) (Snapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	buffer := make([]uint16, 1024)
	handle, err := windows.FindFirstVolume(&buffer[0], uint32(len(buffer)))
	runtime.KeepAlive(buffer)
	if err != nil {
		return Snapshot{}, err
	}
	defer windows.FindVolumeClose(handle)

	snapshot := Snapshot{
		CollectionStatus: StatusAvailable,
		Volumes:          []Volume{},
		Installations:    []Installation{},
		Warnings:         []Warning{},
	}
	volumeRefs := make([]string, 0, 32)
	for index := 0; index < MaxVolumes; index++ {
		if err := ctx.Err(); err != nil {
			snapshot.CollectionStatus = StatusPartial
			snapshot.Warnings = append(snapshot.Warnings, Warning{
				Code:    "windows_volume_enumeration_interrupted",
				Message: "La enumeración se interrumpió; los volúmenes restantes no fueron inspeccionados.",
			})
			break
		}
		volumeRef := windows.UTF16ToString(buffer)
		if !validVolumeRef(volumeRef) {
			snapshot.CollectionStatus = StatusPartial
			snapshot.Warnings = append(snapshot.Warnings, Warning{
				Code:    "windows_volume_reference_invalid",
				Message: "Windows devolvió una referencia de volumen con formato inesperado; se omitió.",
			})
		} else {
			volumeRefs = append(volumeRefs, volumeRef)
		}
		for position := range buffer {
			buffer[position] = 0
		}
		err = windows.FindNextVolume(handle, &buffer[0], uint32(len(buffer)))
		runtime.KeepAlive(buffer)
		if errors.Is(err, windows.ERROR_NO_MORE_FILES) {
			break
		}
		if err != nil {
			snapshot.CollectionStatus = StatusPartial
			snapshot.Warnings = append(snapshot.Warnings, Warning{
				Code:    "windows_volume_enumeration_incomplete",
				Message: "Windows no permitió continuar la enumeración de volúmenes; la lista puede estar incompleta.",
			})
			break
		}
		if index == MaxVolumes-1 {
			snapshot.Truncated = true
			snapshot.CollectionStatus = StatusPartial
			snapshot.Warnings = append(snapshot.Warnings, Warning{
				Code:    "windows_volume_limit_reached",
				Message: "Se alcanzó el límite de volúmenes inspeccionados; puede haber más volúmenes.",
			})
		}
	}

	// Reuse one physical-disk enumeration for the volume set. Each volume is
	// correlated from its own extent snapshot and one partition-table read per
	// unique physical disk, with those table snapshots shared across volumes.
	backingReports := diskinventory.InspectWindowsVolumeBackings(ctx, volumeRefs)
	remainingRootEntries := MaxRootEntriesTotal
	for index, volumeRef := range volumeRefs {
		if err := ctx.Err(); err != nil {
			snapshot.CollectionStatus = StatusPartial
			snapshot.Warnings = append(snapshot.Warnings, Warning{
				Code:    "windows_volume_inspection_interrupted",
				Message: "La inspección de volúmenes se interrumpió; los restantes no se completaron.",
			})
			break
		}
		if remainingRootEntries == 0 {
			snapshot.Truncated = true
			snapshot.CollectionStatus = StatusPartial
			snapshot.Warnings = append(snapshot.Warnings, Warning{
				Code:    "windows_discovery_root_entry_limit",
				Message: "Se alcanzó el presupuesto global de entradas raíz inspeccionadas; hay volúmenes restantes sin inspeccionar.",
			})
			break
		}
		volume, installations, inspectedRoots := inspectWindowsVolume(
			ctx, volumeRef, remainingRootEntries, MaxInstallations-len(snapshot.Installations),
		)
		remainingRootEntries -= inspectedRoots
		if remainingRootEntries < 0 {
			remainingRootEntries = 0
		}
		if index < len(backingReports) {
			backing := backingReports[index]
			volume.PhysicalBacking = &backing
			if backing.Status != diskinventory.WindowsVolumeBackingCorrelated {
				if snapshot.CollectionStatus == StatusAvailable {
					snapshot.CollectionStatus = StatusPartial
				}
				snapshot.Warnings = append(snapshot.Warnings, Warning{
					Code: "windows_volume_physical_backing_incomplete",
					Message: "Uno o más volúmenes no pudieron vincularse de forma concluyente con particiones físicas; las instalaciones asociadas permanecen sin correlación física completa.",
				})
			}
		} else {
			volume.InspectionStatus = VolumePartial
			snapshot.CollectionStatus = StatusPartial
			snapshot.Warnings = append(snapshot.Warnings, Warning{
				Code: "windows_volume_physical_backing_missing",
				Message: "No se obtuvo un informe de extents físicos para uno de los volúmenes enumerados.",
			})
		}
		snapshot.Volumes = append(snapshot.Volumes, volume)
		snapshot.Installations = append(snapshot.Installations, installations...)
		if volume.InspectionStatus != VolumeAvailable || volume.FileSystem == "unknown" ||
			volume.RootEntriesTruncated {
			snapshot.CollectionStatus = StatusPartial
		}
		if len(snapshot.Installations) >= MaxInstallations {
			snapshot.Truncated = true
			snapshot.CollectionStatus = StatusPartial
			snapshot.Warnings = append(snapshot.Warnings, Warning{
				Code:    "windows_discovery_installation_limit",
				Message: "Se alcanzó el límite de instalaciones candidatas; puede haber más resultados.",
			})
			break
		}
	}
	snapshot.InspectedVolumes = len(snapshot.Volumes)
	return snapshot, nil
}

func inspectWindowsVolume(ctx context.Context, volumeRef string, rootBudget, installationBudget int) (Volume, []Installation, int) {
	volume := Volume{
		Ref:              volumeRef,
		FileSystem:       "unknown",
		DriveLetters:     []string{},
		InspectionStatus: VolumeAvailable,
	}
	installations := []Installation{}
	if fileSystem, err := windowsVolumeFileSystem(volumeRef); err == nil {
		volume.FileSystem = fileSystem
	} else {
		volume.InspectionStatus = VolumePartial
	}
	if letters, err := windowsVolumeDriveLetters(volumeRef); err == nil {
		volume.DriveLetters = letters
	} else {
		volume.InspectionStatus = VolumePartial
	}
	if rootBudget <= 0 {
		volume.InspectionStatus = VolumePartial
		volume.RootEntriesTruncated = true
		return volume, installations, 0
	}
	if installationBudget <= 0 {
		volume.InspectionStatus = VolumePartial
		return volume, installations, 0
	}
	names, truncated, err := windowsRootDirectoryNames(ctx, volumeRef, min(MaxRootEntriesPerVolume, rootBudget))
	if err != nil {
		volume.InspectionStatus = VolumeUnavailable
		return volume, installations, 0
	}
	volume.RootEntriesInspected = len(names)
	volume.RootEntriesTruncated = truncated
	if truncated {
		volume.InspectionStatus = VolumePartial
	}
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			volume.InspectionStatus = VolumePartial
			break
		}
		name = safeDirectoryName(name)
		if name == "" {
			continue
		}
		folderPath := joinWindowsPath(volumeRef, name)
		isDirectory, safe, pathErr := windowsPathType(folderPath, true)
		if pathErr != nil {
			volume.InspectionStatus = VolumePartial
			continue
		}
		if !isDirectory || !safe {
			continue
		}
		evidence, err := inspectWindowsInstallation(folderPath)
		if err != nil {
			volume.InspectionStatus = VolumePartial
			continue
		}
		if !evidence.systemHive && !evidence.softwareHive && !evidence.kernelImage && !evidence.coreLibrary {
			continue
		}
		installations = append(installations, Installation{
			VolumeRef:           volumeRef,
			WindowsDirectory:    name,
			SystemHivePresent:   evidence.systemHive,
			SoftwareHivePresent: evidence.softwareHive,
			KernelImagePresent:  evidence.kernelImage,
			CoreLibraryPresent:  evidence.coreLibrary,
		})
		if len(installations) >= installationBudget {
			volume.InspectionStatus = VolumePartial
			break
		}
	}
	return volume, installations, len(names)
}

func inspectWindowsInstallation(windowsDirectory string) (installationEvidence, error) {
	var evidence installationEvidence
	system32 := joinWindowsPath(windowsDirectory, "System32")
	isDirectory, safe, err := windowsPathType(system32, true)
	if err != nil {
		return evidence, err
	}
	if !isDirectory || !safe {
		return evidence, nil
	}
	config := joinWindowsPath(system32, "Config")
	isDirectory, safe, err = windowsPathType(config, true)
	if err != nil {
		return evidence, err
	}
	if isDirectory && safe {
		evidence.systemHive, err = windowsRegularFile(joinWindowsPath(config, "SYSTEM"))
		if err != nil {
			return evidence, err
		}
		evidence.softwareHive, err = windowsRegularFile(joinWindowsPath(config, "SOFTWARE"))
		if err != nil {
			return evidence, err
		}
	}
	evidence.kernelImage, err = windowsRegularFile(joinWindowsPath(system32, "ntoskrnl.exe"))
	if err != nil {
		return evidence, err
	}
	evidence.coreLibrary, err = windowsRegularFile(joinWindowsPath(system32, "kernel32.dll"))
	if err != nil {
		return evidence, err
	}
	return evidence, nil
}

func windowsRootDirectoryNames(ctx context.Context, volumeRef string, maximum int) ([]string, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if maximum <= 0 {
		return []string{}, true, nil
	}
	directory, err := os.Open(volumeRef)
	if err != nil {
		return nil, false, err
	}
	defer directory.Close()
	names, readErr := directory.Readdirnames(maximum + 1)
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		return names, false, readErr
	}
	truncated := len(names) > maximum
	if truncated {
		names = names[:maximum]
	}
	return names, truncated, nil
}

func windowsPathType(path string, wantDirectory bool) (isDirectory bool, safe bool, err error) {
	attributes, err := windowsFileAttributes(path)
	if err != nil {
		if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
			return false, false, nil
		}
		return false, false, err
	}
	isDirectory = attributes&windowsFileAttributeDirectory != 0
	safe = attributes&windowsFileAttributeReparsePoint == 0
	if wantDirectory != isDirectory {
		return false, safe, nil
	}
	return isDirectory, safe, nil
}

func windowsRegularFile(path string) (bool, error) {
	attributes, err := windowsFileAttributes(path)
	if err != nil {
		if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
			return false, nil
		}
		return false, err
	}
	if attributes&(windowsFileAttributeDirectory|windowsFileAttributeReparsePoint) != 0 {
		return false, nil
	}
	return true, nil
}

func windowsFileAttributes(path string) (uint32, error) {
	encoded, err := windows.UTF16FromString(path)
	if err != nil {
		return 0, err
	}
	attributes, err := windows.GetFileAttributes(&encoded[0])
	runtime.KeepAlive(encoded)
	return attributes, err
}

func windowsVolumeFileSystem(volumeRef string) (string, error) {
	encoded, err := windows.UTF16FromString(volumeRef)
	if err != nil {
		return "", err
	}
	label := make([]uint16, 256)
	fileSystem := make([]uint16, 64)
	var serial, maxComponent, flags uint32
	err = windows.GetVolumeInformation(
		&encoded[0], &label[0], uint32(len(label)),
		&serial, &maxComponent, &flags,
		&fileSystem[0], uint32(len(fileSystem)),
	)
	runtime.KeepAlive(encoded)
	runtime.KeepAlive(label)
	runtime.KeepAlive(fileSystem)
	if err != nil {
		return "", err
	}
	return windows.UTF16ToString(fileSystem), nil
}

func windowsVolumeDriveLetters(volumeRef string) ([]string, error) {
	encoded, err := windows.UTF16FromString(volumeRef)
	if err != nil {
		return nil, err
	}
	capacity := windowsInitialPathBuffer
	for attempt := 0; attempt < 2; attempt++ {
		if capacity < 2 || capacity > windowsMaxPathBuffer {
			return nil, errors.New("volume mount path buffer exceeded")
		}
		buffer := make([]uint16, capacity)
		var returned uint32
		err = windows.GetVolumePathNamesForVolumeName(
			&encoded[0], &buffer[0], uint32(len(buffer)), &returned,
		)
		runtime.KeepAlive(encoded)
		runtime.KeepAlive(buffer)
		if err == nil {
			if returned == 0 || (returned == 1 && buffer[0] == 0) {
				return []string{}, nil
			}
			if returned > uint32(len(buffer)) {
				return nil, errors.New("volume mount path result exceeds buffer")
			}
			return parseWindowsDriveLetters(buffer[:returned])
		}
		if !errors.Is(err, windows.ERROR_MORE_DATA) || attempt != 0 ||
			returned <= uint32(capacity) || returned > windowsMaxPathBuffer {
			return nil, err
		}
		capacity = int(returned)
	}
	return nil, errors.New("volume mount path retry exhausted")
}

func parseWindowsDriveLetters(buffer []uint16) ([]string, error) {
	if len(buffer) < 2 {
		return []string{}, nil
	}
	if buffer[len(buffer)-1] != 0 || buffer[len(buffer)-2] != 0 {
		return nil, errors.New("invalid volume mount path MULTI_SZ boundary")
	}
	letters := []string{}
	for index := 0; index < len(buffer)-1; {
		if buffer[index] == 0 {
			if index != len(buffer)-2 {
				return nil, errors.New("unexpected empty volume mount path")
			}
			break
		}
		end := index
		for end < len(buffer) && buffer[end] != 0 {
			end++
		}
		if end >= len(buffer) {
			return nil, errors.New("unterminated volume mount path")
		}
		path := windows.UTF16ToString(buffer[index:end])
		if len(path) == 3 && path[1] == ':' && path[2] == '\\' &&
			((path[0] >= 'A' && path[0] <= 'Z') || (path[0] >= 'a' && path[0] <= 'z')) {
			letters = append(letters, strings.ToUpper(path[:1])+":")
		}
		index = end + 1
	}
	return normalizeDriveLetters(letters), nil
}

func joinWindowsPath(root string, parts ...string) string {
	result := strings.TrimRight(root, "\\/")
	for _, part := range parts {
		result += "\\" + part
	}
	return result
}
