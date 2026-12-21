//go:build windows

package diskinventory

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"time"

	"golang.org/x/sys/windows"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/ntfsread"
)

// withVerifiedPhysicalNTFSReader keeps the same GENERIC_READ disk handle open
// throughout the journal read and performs a second identity/geometry/table
// snapshot before closing it. The filesystem reader is bounded to the selected
// partition and is enforced read-only by libntfs.
func withVerifiedPhysicalNTFSReader(
	ctx context.Context,
	selection NTFSPartitionSelection,
	scan func(*ntfsread.Reader) error,
) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !validNTFSPartitionSelection(selection) || scan == nil {
		return ErrNTFSJournalSelectionInvalid
	}

	enumeration, err := EnumeratePhysicalDisks(ctx)
	if err != nil {
		return fmt.Errorf("enumerate physical disks before NTFS journal scan: %w", err)
	}
	candidate, err := SelectPhysicalDiskCandidate(enumeration, selection.DiskFingerprint)
	if err != nil {
		return err
	}
	if candidate.Device.CapacityBytes == 0 || candidate.DiskNumber > 4095 {
		return ErrInvalidNTFSInspectionReport
	}

	handlePath := fmt.Sprintf("\\\\.\\PhysicalDrive%d", candidate.DiskNumber)
	handle, err := openWindowsReadOnlyQueryHandle(handlePath)
	if err != nil {
		return fmt.Errorf("open selected physical disk read-only: %w", err)
	}
	defer windows.CloseHandle(handle)

	capacity, descriptor, stableID, identitySource, identityOK, logicalSector, physicalSector, table, err :=
		readWindowsEFIPhysicalSnapshot(ctx, handle, candidate.DiskNumber)
	if err != nil {
		return fmt.Errorf("read physical disk identity snapshot: %w", err)
	}
	device := PhysicalDevice{
		Name: candidate.Device.Name, DeviceInstanceID: candidate.Device.DeviceInstanceID,
		StableID: stableID, IdentitySource: identitySource, CapacityBytes: capacity,
	}
	inventory := PhysicalDiskPartitionInventory{
		Device: device, BusType: descriptor.BusType, LogicalSectorSizeBytes: logicalSector,
		PhysicalSectorSizeBytes: physicalSector, DiskSizeBytes: capacity, PartitionTable: table,
		CollectionStatus: CollectionOK, IdentityVerified: identityOK,
		PhysicalBusSupported: windowsPhysicalBusSupported(descriptor.BusType, identitySource),
		ReadOnlyHandle:       true, ExclusiveAccessProven: false, MutationsApplied: false,
		Findings: []Finding{},
	}
	if !identityOK || !inventory.PhysicalBusSupported ||
		stableID != candidate.Device.StableID ||
		identitySource != candidate.Device.IdentitySource ||
		capacity != candidate.Device.CapacityBytes ||
		descriptor.BusType != candidate.BusType ||
		!DiskSelectionMatchesInventory(candidate, inventory) ||
		table.Status != PartitionTableValid {
		return errors.New("physical disk identity, capacity, bus or partition table changed before NTFS journal scan")
	}

	efiSelection := EFIFileSystemSelection{
		DiskFingerprint:          selection.DiskFingerprint,
		PartitionScheme:          selection.PartitionScheme,
		PartitionNumber:          selection.PartitionNumber,
		PartitionFirstLBA:        selection.PartitionFirstLBA,
		PartitionLastLBA:         selection.PartitionLastLBA,
		PartitionSignatureSHA256: selection.PartitionSignatureSHA256,
	}
	_, partitionOffset, partitionBytes, err := matchEFIFileSystemPartition(table, logicalSector, efiSelection)
	if err != nil {
		return fmt.Errorf("selected NTFS partition no longer matches the physical partition table: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	diskReader := windowsPhysicalDiskReaderAt{ctx: ctx, handle: handle, size: capacity}
	partitionReader := boundedPartitionReaderAt{
		source: diskReader, start: partitionOffset, length: partitionBytes,
	}
	volume, err := ntfsread.OpenReadOnly(partitionReader, partitionBytes)
	if err != nil {
		return fmt.Errorf("open selected physical partition as enforced read-only NTFS: %w", err)
	}
	scanErr := scan(volume)
	closeErr := volume.Close()
	if scanErr == nil && closeErr != nil {
		scanErr = closeErr
	}
	if ctxErr := ctx.Err(); ctxErr != nil && scanErr == nil {
		scanErr = ctxErr
	}

	// A cancelled scan still gets one bounded identity check after the reader
	// has retired its I/O. This preserves the partial report without trusting
	// a device that changed while the scan was being cancelled.
	validationCtx := ctx
	var validationCancel context.CancelFunc
	if ctx.Err() != nil {
		validationCtx, validationCancel = context.WithTimeout(context.Background(), 10*time.Second)
		defer validationCancel()
	}
	capacityAfter, descriptorAfter, stableIDAfter, identitySourceAfter, identityOKAfter, logicalAfter, physicalAfter, tableAfter, afterErr :=
		readWindowsEFIPhysicalSnapshot(validationCtx, handle, candidate.DiskNumber)
	if afterErr != nil || !identityOKAfter ||
		stableIDAfter != stableID ||
		identitySourceAfter != identitySource ||
		capacityAfter != capacity ||
		descriptorAfter.BusType != descriptor.BusType ||
		logicalAfter != logicalSector ||
		physicalAfter != physicalSector ||
		!reflect.DeepEqual(tableAfter, table) {
		if afterErr != nil {
			return fmt.Errorf("post-read physical NTFS source revalidation failed: %w", afterErr)
		}
		return errors.New("physical NTFS source identity, geometry or partition table changed during journal read")
	}
	return scanErr
}

func scanPhysicalPartitionNTFSUSNNative(
	ctx context.Context,
	selection NTFSPartitionSelection,
	options ntfsread.USNScanOptions,
	emit func(ntfsread.USNEvent) error,
) (ntfsread.USNScanReport, error) {
	var report ntfsread.USNScanReport
	err := withVerifiedPhysicalNTFSReader(ctx, selection, func(reader *ntfsread.Reader) error {
		var scanErr error
		report, scanErr = reader.ScanUSNJournal(ctx, options, emit)
		if scanErr != nil && report.SchemaVersion == "" {
			return scanErr
		}
		// Scanner-level partial/unavailable status is carried in the report.
		// Continue to the same-handle post-read identity check.
		return nil
	})
	return report, err
}

func scanPhysicalPartitionNTFSLogFileNative(
	ctx context.Context,
	selection NTFSPartitionSelection,
	options ntfsread.LogFileScanOptions,
	emitRecord func(ntfsread.LogFileEvent) error,
	emitTransaction func(ntfsread.LogFileTransaction) error,
) (ntfsread.LogFileScanReport, error) {
	var report ntfsread.LogFileScanReport
	err := withVerifiedPhysicalNTFSReader(ctx, selection, func(reader *ntfsread.Reader) error {
		var scanErr error
		report, scanErr = reader.ScanLogFile(ctx, options, emitRecord, emitTransaction)
		if scanErr != nil && report.SchemaVersion == "" {
			return scanErr
		}
		return nil
	})
	return report, err
}
