//go:build windows

package diskinventory

import (
	"context"
	"errors"
	"sort"
)

type cachedWindowsPartitionInspection struct {
	inventory PhysicalDiskPartitionInventory
	err       error
}

type windowsVolumeExtentsSnapshot struct {
	volumeRef string
	extents   []WindowsVolumeDiskExtent
	err       error
}

func InspectWindowsVolumeBackings(ctx context.Context, volumeRefs []string) []WindowsVolumeBackingReport {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(volumeRefs) == 0 {
		return []WindowsVolumeBackingReport{}
	}
	limit := len(volumeRefs)
	if limit > MaxWindowsVolumeBackingVolumes {
		limit = MaxWindowsVolumeBackingVolumes
	}

	enumeration, enumerationErr := EnumeratePhysicalDisks(ctx)
	snapshots := make([]windowsVolumeExtentsSnapshot, len(volumeRefs))
	neededDisks := make(map[uint32]struct{})
	for index, volumeRef := range volumeRefs {
		snapshot := windowsVolumeExtentsSnapshot{volumeRef: volumeRef}
		switch {
		case index >= limit:
			snapshot.err = errors.New("volume backing limit reached")
		case !validWindowsVolumeGUIDPath(volumeRef):
			snapshot.err = errors.New("volume GUID reference rejected")
		case ctx.Err() != nil:
			snapshot.err = ctx.Err()
		default:
			snapshot.extents, snapshot.err = queryWindowsVolumeExtents(ctx, volumeRef)
			if snapshot.err == nil {
				for _, extent := range snapshot.extents {
					if extent.DiskNumber <= 4095 {
						neededDisks[extent.DiskNumber] = struct{}{}
					}
				}
			}
		}
		snapshots[index] = snapshot
	}

	// Re-read each unique physical partition table once for this entire
	// volume snapshot. All per-volume reports below reuse these verified
	// results while retaining each volume's independent extent boundaries.
	diskNumbers := make([]uint32, 0, len(neededDisks))
	for diskNumber := range neededDisks {
		diskNumbers = append(diskNumbers, diskNumber)
	}
	sort.Slice(diskNumbers, func(i, j int) bool { return diskNumbers[i] < diskNumbers[j] })

	cache := make(map[uint32]cachedWindowsPartitionInspection, len(diskNumbers))
	if enumerationErr == nil && enumeration.CollectionStatus == CollectionOK {
		for _, diskNumber := range diskNumbers {
			if ctx.Err() != nil {
				break
			}
			matches := make([]PhysicalDiskCandidate, 0, 1)
			for _, candidate := range enumeration.Disks {
				if candidate.DiskNumber == diskNumber {
					matches = append(matches, candidate)
				}
			}
			if len(matches) != 1 {
				cache[diskNumber] = cachedWindowsPartitionInspection{
					err: errors.New("volume extent disk number is not unique in physical enumeration"),
				}
				continue
			}
			candidate, selectErr := SelectPhysicalDiskCandidate(enumeration, matches[0].Device.StableID)
			if selectErr != nil || candidate.DiskNumber != diskNumber {
				cache[diskNumber] = cachedWindowsPartitionInspection{
					err: errors.New("volume extent disk identity is not uniquely selectable"),
				}
				continue
			}
			inventory, inspectErr := InspectPhysicalDiskPartitions(ctx, diskNumber)
			cache[diskNumber] = cachedWindowsPartitionInspection{inventory: inventory, err: inspectErr}
		}
	}

	reports := make([]WindowsVolumeBackingReport, 0, len(volumeRefs))
	for index, snapshot := range snapshots {
		report := newWindowsVolumeBackingReport(snapshot.volumeRef)
		switch {
		case index >= limit:
			report.Status = WindowsVolumeBackingPartial
			report.addFinding("windows_volume_backing_volume_limit", "blocker", "Se alcanzó el límite de volúmenes cuya topología física puede inspeccionarse.")
		case snapshot.err != nil:
			report.Status = WindowsVolumeBackingUnavailable
			report.addFinding("windows_volume_backing_extents_unavailable", "blocker", "Windows no permitió recuperar una lista completa y válida de extents del volumen.")
		default:
			report = CorrelateWindowsVolumeDiskExtents(
				ctx, snapshot.volumeRef, snapshot.extents, enumeration,
				func(_ context.Context, diskNumber uint32) (PhysicalDiskPartitionInventory, error) {
					cached, ok := cache[diskNumber]
					if !ok {
						return PhysicalDiskPartitionInventory{}, errors.New("physical partition snapshot unavailable")
					}
					return cached.inventory, cached.err
				},
			)
			if enumerationErr != nil {
				report.addFinding("windows_volume_backing_disk_enumeration_failed", "blocker", "La enumeración física no pudo completarse; las relaciones se conservan como no concluyentes.")
			}
		}
		if ctx.Err() != nil {
			report.Status = WindowsVolumeBackingPartial
			report.CoverageComplete = false
		}
		reports = append(reports, report)
	}
	return reports
}
