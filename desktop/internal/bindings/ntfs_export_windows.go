//go:build windows

package bindings

import (
	"context"
	"fmt"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
)

func verifyNTFSExportDestinationNative(ctx context.Context, sourceStableID, destinationDirectory string) error {
	enumeration, err := diskinventory.EnumeratePhysicalDisks(ctx)
	if err != nil {
		return ErrNTFSExportDestinationUnverified
	}
	candidate, err := diskinventory.SelectPhysicalDiskCandidate(enumeration, sourceStableID)
	if err != nil {
		return ErrNTFSExportDestinationUnverified
	}
	snapshot, err := diskinventory.NewNativeSource().Inspect(
		ctx,
		fmt.Sprintf("\\\\.\\PhysicalDrive%d", candidate.DiskNumber),
		destinationDirectory,
	)
	if err != nil || !snapshot.TopologyComplete || !snapshot.SourceWholePhysicalDisk ||
		!snapshot.DestinationLocalBlockFS || !snapshot.Destination.ReadOnlyKnown ||
		snapshot.Destination.ReadOnly {
		return ErrNTFSExportDestinationUnverified
	}
	if len(snapshot.Source.PhysicalMedia) != 1 ||
		snapshot.Source.PhysicalMedia[0].StableID != sourceStableID ||
		!diskinventory.ValidPhysicalDiskFingerprint(snapshot.Source.PhysicalMedia[0].StableID) {
		return ErrNTFSExportDestinationUnverified
	}
	if len(snapshot.Destination.PhysicalMedia) == 0 {
		return ErrNTFSExportDestinationUnverified
	}
	for _, finding := range snapshot.Findings {
		switch finding.Code {
		case "windows_source_use_state_unverifiable", "windows_source_mounted":
			// The shared source handle cannot prove a point-in-time snapshot.
			// It does not weaken the independent-destination requirement.
		default:
			return ErrNTFSExportDestinationUnverified
		}
	}
	for _, medium := range snapshot.Destination.PhysicalMedia {
		if !diskinventory.ValidPhysicalDiskFingerprint(medium.StableID) ||
			medium.IdentitySource == "" || medium.CapacityBytes == 0 {
			return ErrNTFSExportDestinationUnverified
		}
		if medium.StableID == sourceStableID {
			return ErrNTFSExportDestinationSamePhysicalDisk
		}
	}
	return nil
}
