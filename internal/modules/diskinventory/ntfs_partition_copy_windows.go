//go:build windows

package diskinventory

import (
	"context"
	"errors"
	"fmt"
	"io"
	"reflect"

	"golang.org/x/sys/windows"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/ntfsread"
)

func copyPhysicalPartitionNTFSStreamNative(
	ctx context.Context,
	selection NTFSPartitionSelection,
	identity ntfsread.FileIdentity,
	streamName string,
	destination io.Writer,
	maximumBytes uint64,
) (NTFSStreamCopyReport, error) {
	report := newNTFSStreamCopyReport(selection, identity, streamName)
	enumeration, err := EnumeratePhysicalDisks(ctx)
	if err != nil {
		report.Status = NTFSInspectionUnavailable
		report.addFinding("ntfs_copy_disk_enumeration_failed", "No se pudo enumerar el disco físico antes de copiar el stream.")
		return report, err
	}
	candidate, err := SelectPhysicalDiskCandidate(enumeration, selection.DiskFingerprint)
	if err != nil {
		report.Status = NTFSInspectionPartial
		report.addFinding("ntfs_copy_disk_selection_not_verified", "La huella no identifica un único disco verificado y compatible.")
		return report, err
	}
	if candidate.Device.CapacityBytes == 0 || candidate.DiskNumber > 4095 {
		report.Status = NTFSInspectionPartial
		report.addFinding("ntfs_copy_disk_selection_invalid", "La capacidad o el número temporal del disco no son válidos.")
		return report, ErrInvalidNTFSInspectionReport
	}

	path := fmt.Sprintf("\\\\.\\PhysicalDrive%d", candidate.DiskNumber)
	handle, err := openWindowsReadOnlyQueryHandle(path)
	if err != nil {
		report.Status = NTFSInspectionUnavailable
		report.addFinding("ntfs_copy_disk_open_failed", "Windows no pudo abrir el disco seleccionado con acceso GENERIC_READ.")
		return report, err
	}
	defer windows.CloseHandle(handle)
	report.ReadOnlyHandle = true

	capacity, descriptor, stableID, identitySource, identityOK, logicalSector, physicalSector, table, err :=
		readWindowsEFIPhysicalSnapshot(ctx, handle, candidate.DiskNumber)
	if err != nil {
		report.Status = NTFSInspectionUnavailable
		report.addFinding("ntfs_copy_disk_snapshot_failed", "No se pudo obtener una captura verificable de identidad, geometría y tabla.")
		return report, err
	}
	device := PhysicalDevice{
		Name:             candidate.Device.Name,
		DeviceInstanceID: candidate.Device.DeviceInstanceID,
		StableID:         stableID,
		IdentitySource:   identitySource,
		CapacityBytes:    capacity,
	}
	inventory := PhysicalDiskPartitionInventory{
		Device:                  device,
		BusType:                 descriptor.BusType,
		LogicalSectorSizeBytes:  logicalSector,
		PhysicalSectorSizeBytes: physicalSector,
		DiskSizeBytes:           capacity,
		PartitionTable:          table,
		CollectionStatus:        CollectionOK,
		IdentityVerified:        identityOK,
		PhysicalBusSupported:    windowsPhysicalBusSupported(descriptor.BusType, identitySource),
		ReadOnlyHandle:          true,
		ExclusiveAccessProven:   false,
		MutationsApplied:        false,
		Findings:                []Finding{},
	}
	if !identityOK || !inventory.PhysicalBusSupported ||
		stableID != candidate.Device.StableID ||
		identitySource != candidate.Device.IdentitySource ||
		capacity != candidate.Device.CapacityBytes ||
		descriptor.BusType != candidate.BusType ||
		!DiskSelectionMatchesInventory(candidate, inventory) ||
		table.Status != PartitionTableValid {
		report.Status = NTFSInspectionPartial
		report.addFinding("ntfs_copy_disk_identity_revalidation_failed", "La identidad, capacidad, bus o tabla no coincide con la enumeración previa; no se copió contenido.")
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
		report.addFinding("ntfs_copy_partition_reference_mismatch", "La firma, número o rango LBA no coincide con una única partición física.")
		return report, nil
	}
	if err := ctx.Err(); err != nil {
		report.Status = NTFSInspectionPartial
		report.addFinding("ntfs_copy_cancelled", "La copia se canceló antes de abrir el volumen NTFS.")
		return report, err
	}

	diskReader := windowsPhysicalDiskReaderAt{ctx: ctx, handle: handle, size: capacity}
	partitionReader := boundedPartitionReaderAt{
		source: diskReader,
		start:  partitionOffset,
		length: partitionBytes,
	}
	volume, err := ntfsread.OpenReadOnly(partitionReader, partitionBytes)
	if err != nil {
		report.Status = NTFSInspectionUnsupported
		report.addFinding("ntfs_copy_volume_open_failed", "No se pudo abrir la partición seleccionada como NTFS en modo read-only.")
		return report, nil
	}
	copied, digest, copyErr := volume.CopyStream(ctx, identity, streamName, destination, maximumBytes)
	closeErr := volume.Close()
	report.BytesCopied = copied
	if copyErr != nil {
		switch {
		case errors.Is(copyErr, ntfsread.ErrCopyLimit), errors.Is(copyErr, ntfsread.ErrStreamUnreadable):
			report.Status = NTFSInspectionUnsupported
			report.addFinding("ntfs_copy_stream_unsupported", "El stream supera el límite o no es legible en el estado actual del volumen (por ejemplo, EFS sin claves o WOF/CompactOS).")
		case errors.Is(copyErr, ntfsread.ErrIdentityChanged):
			report.Status = NTFSInspectionPartial
			report.addFinding("ntfs_copy_mft_identity_changed", "El número de secuencia MFT ya no coincide con el archivo seleccionado.")
		case errors.Is(copyErr, context.Canceled), errors.Is(copyErr, context.DeadlineExceeded):
			report.Status = NTFSInspectionPartial
			report.addFinding("ntfs_copy_cancelled", "La copia se interrumpió; el destino debe descartarse.")
		default:
			report.Status = NTFSInspectionPartial
			report.addFinding("ntfs_copy_stream_failed", "La lectura del stream terminó antes de completar una copia verificable; el destino debe descartarse.")
		}
	} else if closeErr != nil {
		report.Status = NTFSInspectionPartial
		report.addFinding("ntfs_copy_volume_close_failed", "No se pudo cerrar el lector NTFS correctamente.")
	} else {
		report.Status = NTFSInspectionAvailable
		report.SHA256 = digest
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
		downgradeNTFSStreamCopy(&report, "ntfs_copy_post_read_revalidation_failed",
			"La identidad, geometría o tabla del disco no pudo revalidarse después de la copia; el destino debe descartarse.")
		if afterErr != nil && copyErr == nil {
			copyErr = afterErr
		}
	}
	if validationErr := ValidateNTFSStreamCopyReport(report); validationErr != nil {
		report.Status = NTFSInspectionPartial
		report.addFinding("ntfs_copy_report_validation_failed", "El informe de copia no superó el contrato read-only.")
		if copyErr == nil {
			copyErr = validationErr
		}
	}
	if copyErr != nil {
		return report, copyErr
	}
	return report, nil
}
