//go:build windows

package diskinventory

import (
	"context"
	"fmt"
	"reflect"

	"golang.org/x/sys/windows"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/ntfsread"
)

func inspectPhysicalPartitionNTFSNative(
	ctx context.Context,
	selection NTFSPartitionSelection,
	options ntfsread.ScanOptions,
	emit NTFSInspectionEmitter,
	indexEmit NTFSIndexInspectionEmitter,
) (NTFSPartitionInspection, error) {
	report := newNTFSPartitionInspection(selection)
	if ctx == nil {
		ctx = context.Background()
	}
	enumeration, err := EnumeratePhysicalDisks(ctx)
	if err != nil {
		report.Status = NTFSInspectionUnavailable
		report.addNTFSInspectionFinding("ntfs_disk_enumeration_failed", "No se pudo enumerar el disco físico antes de abrir la partición NTFS.")
		return report, err
	}
	candidate, err := SelectPhysicalDiskCandidate(enumeration, selection.DiskFingerprint)
	if err != nil {
		report.Status = NTFSInspectionPartial
		report.addNTFSInspectionFinding("ntfs_disk_selection_not_verified", "La huella no identifica un único disco completamente enumerado, verificado y compatible.")
		return report, err
	}
	if candidate.Device.CapacityBytes == 0 || candidate.DiskNumber > 4095 {
		report.Status = NTFSInspectionPartial
		report.addNTFSInspectionFinding("ntfs_disk_selection_invalid", "La capacidad o el número temporal del disco seleccionado no son válidos.")
		return report, ErrInvalidNTFSInspectionReport
	}

	path := fmt.Sprintf("\\\\.\\PhysicalDrive%d", candidate.DiskNumber)
	handle, err := openWindowsReadOnlyQueryHandle(path)
	if err != nil {
		report.Status = NTFSInspectionUnavailable
		report.addNTFSInspectionFinding("ntfs_disk_open_failed", "Windows no pudo abrir el disco seleccionado con acceso GENERIC_READ.")
		return report, err
	}
	defer windows.CloseHandle(handle)

	capacity, descriptor, stableID, identitySource, identityOK, logicalSector, physicalSector, table, err :=
		readWindowsEFIPhysicalSnapshot(ctx, handle, candidate.DiskNumber)
	if err != nil {
		report.Status = NTFSInspectionUnavailable
		report.addNTFSInspectionFinding("ntfs_disk_snapshot_failed", "No se pudo obtener una captura verificable de identidad, geometría y tabla de particiones.")
		return report, err
	}
	device := PhysicalDevice{
		Name:             candidate.Device.Name,
		DeviceInstanceID: candidate.Device.DeviceInstanceID,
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
	if !identityOK || !busSupported ||
		stableID != candidate.Device.StableID ||
		identitySource != candidate.Device.IdentitySource ||
		capacity != candidate.Device.CapacityBytes ||
		descriptor.BusType != candidate.BusType ||
		!DiskSelectionMatchesInventory(candidate, inventory) ||
		table.Status != PartitionTableValid {
		report.Status = NTFSInspectionPartial
		report.addNTFSInspectionFinding("ntfs_disk_identity_revalidation_failed", "La identidad, capacidad, bus o integridad de tabla no coincide con la enumeración previa; no se leyó la partición.")
		return report, nil
	}

	efiSelection := EFIFileSystemSelection{
		DiskFingerprint:          selection.DiskFingerprint,
		PartitionScheme:          selection.PartitionScheme,
		PartitionNumber:          selection.PartitionNumber,
		PartitionFirstLBA:        selection.PartitionFirstLBA,
		PartitionLastLBA:         selection.PartitionLastLBA,
		PartitionSignatureSHA256: selection.PartitionSignatureSHA256,
	}
	_, partitionOffset, partitionBytes, err :=
		matchEFIFileSystemPartition(table, logicalSector, efiSelection)
	if err != nil {
		report.Status = NTFSInspectionPartial
		report.addNTFSInspectionFinding("ntfs_partition_reference_mismatch", "La firma, número o rango LBA no coincide con una única partición física.")
		return report, nil
	}
	if err := ctx.Err(); err != nil {
		report.Status = NTFSInspectionPartial
		report.addNTFSInspectionFinding("ntfs_partition_scan_cancelled", "La consulta se canceló antes de iniciar el recorrido MFT.")
		return report, err
	}

	report.ReadOnlyHandle = true
	diskReader := windowsPhysicalDiskReaderAt{ctx: ctx, handle: handle, size: capacity}
	partitionReader := boundedPartitionReaderAt{
		source: diskReader,
		start:  partitionOffset,
		length: partitionBytes,
	}
	volume, err := ntfsread.OpenReadOnlyWithOptions(partitionReader, partitionBytes, ntfsread.OpenOptions{Strict: options.StrictValidation})
	if err != nil {
		report.Status = NTFSInspectionUnsupported
		report.ScanReport.Status = ntfsread.StatusUnsupported
		report.ScanReport.VolumeBytes = 0
		report.addNTFSInspectionFinding("ntfs_volume_open_failed", "El rango coincide con la partición física, pero no se pudo abrir como NTFS read-only. Puede ser otro filesystem, un volumen cifrado o NTFS no compatible.")
		report.ScanReport.Warnings = appendBoundedNTFSWarning(report.ScanReport.Warnings,
			"ntfs_volume_open_failed",
			"No se pudo abrir el volumen seleccionado como NTFS.")
		// Still revalidate the same physical handle below.
	} else {
		report.ScanReport, err = volume.Scan(ctx, options, emit)
		if options.IncludeIndexes && ctx.Err() == nil {
			indexReport, indexErr := volume.ScanDirectoryIndexes(ctx, ntfsread.IndexScanOptions{
				MaxMFTEntries:                   options.MaxEntries,
				MaxIndexEntries:                 options.MaxIndexEntries,
				SkipResidual:                    options.ActiveIndexesOnly,
				MaxResidualIndexAllocationBytes: options.MaxResidualIndexAllocationBytes,
			}, indexEmit)
			report.IndexScanReport = &indexReport
			if indexErr != nil && err == nil {
				err = indexErr
			}
		}
		closeErr := volume.Close()
		if closeErr != nil {
			if err == nil {
				err = closeErr
			}
			report.ScanReport.Status = ntfsread.StatusPartial
			report.ScanReport.Warnings = appendBoundedNTFSWarning(report.ScanReport.Warnings,
				"ntfs_volume_close_failed",
				"No se pudo cerrar el lector NTFS correctamente.")
		}
		report.Status = mapNTFSInspectionStatus(report.ScanReport.Status)
		if report.IndexScanReport != nil && report.IndexScanReport.Status != ntfsread.StatusAvailable &&
			report.Status == NTFSInspectionAvailable {
			report.Status = NTFSInspectionPartial
		}
	}

	if ctxErr := ctx.Err(); ctxErr != nil {
		downgradeNTFSPartitionInspection(&report, "ntfs_partition_scan_cancelled",
			"El recorrido se interrumpió antes de revalidar identidad y tabla del mismo handle.")
		if err == nil {
			err = ctxErr
		}
	}

	capacityAfter, descriptorAfter, stableIDAfter, identitySourceAfter, identityOKAfter, logicalAfter, physicalAfter, tableAfter, afterErr :=
		readWindowsEFIPhysicalSnapshot(ctx, handle, candidate.DiskNumber)
	if afterErr != nil || !identityOKAfter ||
		stableIDAfter != stableID ||
		identitySourceAfter != identitySource ||
		capacityAfter != capacity ||
		descriptorAfter.BusType != descriptor.BusType ||
		logicalAfter != logicalSector ||
		physicalAfter != physicalSector ||
		!reflect.DeepEqual(tableAfter, table) {
		downgradeNTFSPartitionInspection(&report, "ntfs_partition_post_read_revalidation_failed",
			"La identidad, geometría o tabla no pudo revalidarse sobre el mismo handle después del recorrido MFT.")
		if err == nil && afterErr != nil {
			err = afterErr
		}
	}
	if validationErr := ValidateNTFSPartitionInspectionReport(report); validationErr != nil {
		report.Status = NTFSInspectionPartial
		report.addNTFSInspectionFinding("ntfs_report_validation_failed", "El informe NTFS no superó la validación de su contrato read-only.")
		if err == nil {
			err = validationErr
		}
	}
	return report, err
}
