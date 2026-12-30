//go:build windows

package diskinventory

import (
	"context"
	"fmt"
	"reflect"

	"golang.org/x/sys/windows"
)

// CapturePhysicalDiskGPTMetadataBackup captures original GPT metadata from
// one already selected physical disk. The source is reopened with GENERIC_READ;
// identity and the complete partition table are checked before and after.
func CapturePhysicalDiskGPTMetadataBackup(
	ctx context.Context,
	candidate PhysicalDiskCandidate,
) (GPTMetadataBackup, error) {
	var empty GPTMetadataBackup
	if ctx == nil {
		ctx = context.Background()
	}
	if candidate.DiskNumber > 4095 || !ValidPhysicalDiskFingerprint(candidate.Device.StableID) ||
		!candidate.IdentityVerified || !candidate.PhysicalBusSupported ||
		candidate.Device.CapacityBytes == 0 {
		return empty, fmt.Errorf("%w: selected physical disk candidate is not verified", ErrGPTMetadataBackupRejected)
	}
	if err := ctx.Err(); err != nil {
		return empty, err
	}

	path := fmt.Sprintf("\\\\.\\PhysicalDrive%d", candidate.DiskNumber)
	handle, err := openWindowsReadOnlyQueryHandle(path)
	if err != nil {
		return empty, fmt.Errorf("open source disk read-only: %w", err)
	}
	defer windows.CloseHandle(handle)

	before, reader, err := inspectWindowsPhysicalDiskMetadataOnHandle(ctx, handle, candidate.DiskNumber)
	if err != nil {
		return empty, err
	}
	if !DiskSelectionMatchesInventory(candidate, before) ||
		before.CollectionStatus != CollectionOK {
		return empty, fmt.Errorf("%w: selected disk identity or GPT inventory changed before backup", ErrGPTMetadataBackupRejected)
	}

	backup, err := BuildGPTMetadataBackup(ctx, reader, before)
	if err != nil {
		return empty, err
	}
	after, _, err := inspectWindowsPhysicalDiskMetadataOnHandle(ctx, handle, candidate.DiskNumber)
	if err != nil || !DiskSelectionMatchesInventory(candidate, after) ||
		!reflect.DeepEqual(before.PartitionTable, after.PartitionTable) ||
		before.LogicalSectorSizeBytes != after.LogicalSectorSizeBytes ||
		before.PhysicalSectorSizeBytes != after.PhysicalSectorSizeBytes {
		return empty, fmt.Errorf("%w: disk identity, geometry or GPT changed during backup", ErrGPTMetadataBackupRejected)
	}
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	return backup, nil
}

func inspectWindowsPhysicalDiskMetadataOnHandle(
	ctx context.Context,
	handle windows.Handle,
	diskNumber uint32,
) (PhysicalDiskPartitionInventory, windowsPhysicalDiskReaderAt, error) {
	var empty PhysicalDiskPartitionInventory
	if err := ctx.Err(); err != nil {
		return empty, windowsPhysicalDiskReaderAt{}, err
	}
	capacity, err := queryWindowsDiskLength(ctx, handle)
	if err != nil || capacity == 0 {
		return empty, windowsPhysicalDiskReaderAt{}, fmt.Errorf("%w: cannot read source disk capacity", ErrGPTMetadataBackupRejected)
	}
	descriptorData, err := queryWindowsStorageProperty(ctx, handle, windowsStorageDeviceProperty)
	if err != nil {
		return empty, windowsPhysicalDiskReaderAt{}, fmt.Errorf("%w: cannot read source device descriptor", ErrGPTMetadataBackupRejected)
	}
	descriptor, err := parseWindowsStorageDeviceDescriptor(descriptorData)
	if err != nil {
		return empty, windowsPhysicalDiskReaderAt{}, fmt.Errorf("%w: source device descriptor is invalid", ErrGPTMetadataBackupRejected)
	}
	stableID, identitySource, identityOK, err := windowsIdentityFingerprint(ctx, handle, descriptor)
	if err != nil {
		return empty, windowsPhysicalDiskReaderAt{}, fmt.Errorf("%w: cannot verify source disk identity", ErrGPTMetadataBackupRejected)
	}
	if !identityOK {
		identitySource = "unknown"
	}
	alignmentData, err := queryWindowsStorageProperty(ctx, handle, windowsStorageAccessAlignmentProperty)
	if err != nil {
		return empty, windowsPhysicalDiskReaderAt{}, fmt.Errorf("%w: cannot read source sector geometry", ErrGPTMetadataBackupRejected)
	}
	logicalSector, physicalSector, err := parseWindowsStorageAccessAlignment(alignmentData)
	if err != nil {
		return empty, windowsPhysicalDiskReaderAt{}, fmt.Errorf("%w: source sector geometry is invalid", ErrGPTMetadataBackupRejected)
	}
	reader := windowsPhysicalDiskReaderAt{ctx: ctx, handle: handle, size: capacity}
	table, err := ParsePartitionTable(reader, logicalSector, capacity)
	if err != nil {
		return empty, windowsPhysicalDiskReaderAt{}, fmt.Errorf("%w: source partition table cannot be parsed", ErrGPTMetadataBackupRejected)
	}
	device := PhysicalDevice{
		Name:             fmt.Sprintf("PhysicalDrive%d", diskNumber),
		DeviceInstanceID: fmt.Sprintf("windows:physicaldrive:%d", diskNumber),
		StableID:         stableID,
		IdentitySource:   identitySource,
		CapacityBytes:    capacity,
	}
	busSupported := windowsPhysicalBusSupported(descriptor.BusType, identitySource)
	inventory := PhysicalDiskPartitionInventory{
		Device:                  device,
		BusType:                 descriptor.BusType,
		LogicalSectorSizeBytes:  logicalSector,
		PhysicalSectorSizeBytes: physicalSector,
		DiskSizeBytes:           capacity,
		PartitionTable:          table,
		CollectionStatus:        CollectionOK,
		IdentityVerified:        identityOK,
		PhysicalBusSupported:    busSupported,
		ReadOnlyHandle:          true,
		ExclusiveAccessProven:   false,
		MutationsApplied:        false,
		Findings:                []Finding{},
	}
	if !identityOK || !busSupported || table.Status != PartitionTableValid {
		inventory.CollectionStatus = CollectionPartial
		inventory.Findings = append(inventory.Findings, Finding{
			Code:     "gpt_metadata_backup_source_not_actionable",
			Severity: "blocker",
			Message:  "La identidad, el transporte o la integridad GPT no permiten crear el respaldo.",
		})
	}
	return inventory, reader, nil
}
