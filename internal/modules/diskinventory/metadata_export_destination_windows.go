//go:build windows

package diskinventory

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// VerifyPhysicalDiskExportDestinationNative proves that a destination folder
// resolves to local writable block storage independent from the selected
// source physical disk. It deliberately makes no claim about other writers.
func VerifyPhysicalDiskExportDestinationNative(
	ctx context.Context,
	sourceStableID string,
	destinationDirectory string,
) error {
	snapshot, err := inspectNativePhysicalDiskExportDestination(ctx, sourceStableID, destinationDirectory)
	if err != nil {
		return err
	}
	if len(snapshot.Destination.PhysicalMedia) == 0 {
		return ErrExportDestinationUnverified
	}
	for _, medium := range snapshot.Destination.PhysicalMedia {
		if !ValidPhysicalDiskFingerprint(medium.StableID) ||
			medium.IdentitySource == "" || medium.CapacityBytes == 0 {
			return ErrExportDestinationUnverified
		}
		if medium.StableID == sourceStableID {
			return ErrExportDestinationSameDisk
		}
	}
	return nil
}

// VerifyPhysicalDiskPartitionExportDestinationNative permits a lower-assurance
// staging destination on another partition of the same physical disk. The
// destination volume and source volume must each correlate to exact, disjoint
// partitions on one stable disk. This does not protect the backup from failure
// of that disk and must never be labelled an independent backup.
func VerifyPhysicalDiskPartitionExportDestinationNative(
	ctx context.Context,
	sourceStableID string,
	sourceVolumeRef string,
	destinationDirectory string,
) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if !ValidPhysicalDiskFingerprint(sourceStableID) ||
		!validWindowsVolumeGUIDPath(sourceVolumeRef) ||
		destinationDirectory == "" {
		return ErrExportDestinationUnverified
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	snapshot, err := inspectNativePhysicalDiskExportDestination(ctx, sourceStableID, destinationDirectory)
	if err != nil {
		return err
	}
	if len(snapshot.Destination.PhysicalMedia) != 1 {
		return ErrWindowsVolumePartitionNotSameDisk
	}
	destinationMedium := snapshot.Destination.PhysicalMedia[0]
	if !ValidPhysicalDiskFingerprint(destinationMedium.StableID) ||
		destinationMedium.IdentitySource == "" ||
		destinationMedium.CapacityBytes == 0 ||
		destinationMedium.StableID != sourceStableID {
		return ErrWindowsVolumePartitionNotSameDisk
	}

	destinationVolumeRef, err := resolveWindowsDestinationVolumeRef(
		filepath.Clean(destinationDirectory),
		windowsSystemVolumeResolverAPI{
			volumePathName: windowsVolumePathNameForPath,
			volumeName:     windowsVolumeNameForMountPoint,
		},
	)
	if err != nil || !validWindowsVolumeGUIDPath(destinationVolumeRef) {
		return ErrExportDestinationUnverified
	}
	if strings.EqualFold(destinationVolumeRef, sourceVolumeRef) {
		return ErrWindowsVolumePartitionNotSeparate
	}

	backings := InspectWindowsVolumeBackings(ctx, []string{sourceVolumeRef, destinationVolumeRef})
	if len(backings) != 2 {
		return ErrExportDestinationUnverified
	}
	if err := ValidateWindowsSeparatePartitionVolumeBackings(
		sourceVolumeRef, backings[0],
		destinationVolumeRef, backings[1],
		sourceStableID,
	); err != nil {
		if errors.Is(err, ErrWindowsVolumePartitionNotSameDisk) {
			return err
		}
		if errors.Is(err, ErrWindowsVolumePartitionNotSeparate) {
			return err
		}
		return ErrExportDestinationUnverified
	}
	return ctx.Err()
}

func inspectNativePhysicalDiskExportDestination(
	ctx context.Context,
	sourceStableID string,
	destinationDirectory string,
) (Snapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if !ValidPhysicalDiskFingerprint(sourceStableID) || destinationDirectory == "" {
		return Snapshot{}, ErrExportDestinationUnverified
	}
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	enumeration, err := EnumeratePhysicalDisks(ctx)
	if err != nil {
		return Snapshot{}, ErrExportDestinationUnverified
	}
	candidate, err := SelectPhysicalDiskCandidate(enumeration, sourceStableID)
	if err != nil {
		return Snapshot{}, ErrExportDestinationUnverified
	}
	snapshot, err := NewNativeSource().Inspect(
		ctx,
		fmt.Sprintf("\\\\.\\PhysicalDrive%d", candidate.DiskNumber),
		destinationDirectory,
	)
	if err != nil || !snapshot.TopologyComplete || !snapshot.SourceWholePhysicalDisk ||
		!snapshot.DestinationLocalBlockFS || !snapshot.Destination.ReadOnlyKnown ||
		snapshot.Destination.ReadOnly {
		return Snapshot{}, ErrExportDestinationUnverified
	}
	if len(snapshot.Source.PhysicalMedia) != 1 ||
		snapshot.Source.PhysicalMedia[0].StableID != sourceStableID ||
		!ValidPhysicalDiskFingerprint(snapshot.Source.PhysicalMedia[0].StableID) {
		return Snapshot{}, ErrExportDestinationUnverified
	}
	for _, finding := range snapshot.Findings {
		switch finding.Code {
		case "windows_source_use_state_unverifiable", "windows_source_mounted":
			// A shared source handle cannot prove a point-in-time snapshot.
		default:
			return Snapshot{}, ErrExportDestinationUnverified
		}
	}
	return snapshot, nil
}


// resolveWindowsDestinationVolumeRef maps an existing absolute local directory
// to the Volume GUID that owns it. The injectable native API boundary is tested
// independently so a mount point is never inferred from its drive letter.
func resolveWindowsDestinationVolumeRef(
	destinationDirectory string,
	api windowsSystemVolumeResolverAPI,
) (string, error) {
	if !validWindowsSystemDirectoryPath(destinationDirectory) ||
		api.volumePathName == nil || api.volumeName == nil {
		return "", ErrExportDestinationUnverified
	}
	mountPath, err := api.volumePathName(destinationDirectory)
	if err != nil || !validWindowsVolumeMountPointPath(mountPath) {
		return "", ErrExportDestinationUnverified
	}
	volumeRef, err := api.volumeName(mountPath)
	if err != nil || !validWindowsVolumeGUIDPath(volumeRef) {
		return "", ErrExportDestinationUnverified
	}
	return volumeRef, nil
}
