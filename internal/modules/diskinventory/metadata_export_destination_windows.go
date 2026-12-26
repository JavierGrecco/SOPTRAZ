//go:build windows

package diskinventory

import (
	"context"
	"fmt"
)

// VerifyPhysicalDiskExportDestinationNative proves that a destination folder
// resolves to local writable block storage independent from the selected
// source physical disk. It deliberately makes no claim about other writers.
func VerifyPhysicalDiskExportDestinationNative(
	ctx context.Context,
	sourceStableID string,
	destinationDirectory string,
) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if !ValidPhysicalDiskFingerprint(sourceStableID) || destinationDirectory == "" {
		return ErrExportDestinationUnverified
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	enumeration, err := EnumeratePhysicalDisks(ctx)
	if err != nil {
		return ErrExportDestinationUnverified
	}
	candidate, err := SelectPhysicalDiskCandidate(enumeration, sourceStableID)
	if err != nil {
		return ErrExportDestinationUnverified
	}
	snapshot, err := NewNativeSource().Inspect(
		ctx,
		fmt.Sprintf("\\\\.\\PhysicalDrive%d", candidate.DiskNumber),
		destinationDirectory,
	)
	if err != nil || !snapshot.TopologyComplete || !snapshot.SourceWholePhysicalDisk ||
		!snapshot.DestinationLocalBlockFS || !snapshot.Destination.ReadOnlyKnown ||
		snapshot.Destination.ReadOnly {
		return ErrExportDestinationUnverified
	}
	if len(snapshot.Source.PhysicalMedia) != 1 ||
		snapshot.Source.PhysicalMedia[0].StableID != sourceStableID ||
		!ValidPhysicalDiskFingerprint(snapshot.Source.PhysicalMedia[0].StableID) {
		return ErrExportDestinationUnverified
	}
	if len(snapshot.Destination.PhysicalMedia) == 0 {
		return ErrExportDestinationUnverified
	}
	for _, finding := range snapshot.Findings {
		switch finding.Code {
		case "windows_source_use_state_unverifiable", "windows_source_mounted":
			// A shared source handle cannot prove a point-in-time snapshot.
			// This does not weaken the independent-destination requirement.
		default:
			return ErrExportDestinationUnverified
		}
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
	return ctx.Err()
}
