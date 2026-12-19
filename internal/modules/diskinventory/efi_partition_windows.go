//go:build windows

package diskinventory

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	"golang.org/x/sys/windows"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/bcdinspection"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/efifs"
)

func inspectPhysicalPartitionEFIPathsNative(
	ctx context.Context,
	selection EFIFileSystemSelection,
	paths []string,
) EFIFileSystemInspection {
	report := newEFIFileSystemInspection(selection)
	if ctx == nil {
		ctx = context.Background()
	}
	enumeration, err := EnumeratePhysicalDisks(ctx)
	if err != nil {
		report.Status = EFIInspectionUnavailable
		report.addEFIInspectionFinding("efi_disk_enumeration_failed", "No se pudo enumerar el disco físico para abrir la partición EFI.")
		return report
	}
	candidate, err := SelectPhysicalDiskCandidate(enumeration, selection.DiskFingerprint)
	if err != nil {
		report.Status = EFIInspectionPartial
		report.addEFIInspectionFinding("efi_disk_selection_not_verified", "La huella física no identifica un único disco completamente enumerado, verificado y compatible.")
		return report
	}
	if candidate.Device.CapacityBytes == 0 || candidate.DiskNumber > 4095 {
		report.Status = EFIInspectionPartial
		report.addEFIInspectionFinding("efi_disk_selection_invalid", "La capacidad o el número temporal del disco no son válidos.")
		return report
	}

	path := fmt.Sprintf("\\\\.\\PhysicalDrive%d", candidate.DiskNumber)
	handle, err := openWindowsReadOnlyQueryHandle(path)
	if err != nil {
		report.Status = EFIInspectionUnavailable
		report.addEFIInspectionFinding("efi_disk_open_failed", "Windows no pudo abrir el disco seleccionado con acceso de solo lectura.")
		return report
	}
	defer windows.CloseHandle(handle)

	capacity, descriptor, stableID, identitySource, identityOK, logicalSector, physicalSector, table, err :=
		readWindowsEFIPhysicalSnapshot(ctx, handle, candidate.DiskNumber)
	if err != nil {
		report.Status = EFIInspectionUnavailable
		report.addEFIInspectionFinding("efi_disk_snapshot_failed", "No se pudo obtener una captura verificable de identidad, geometría y tabla de particiones del disco.")
		return report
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
	if !identityOK || !busSupported || stableID != candidate.Device.StableID ||
		identitySource != candidate.Device.IdentitySource ||
		capacity != candidate.Device.CapacityBytes ||
		descriptor.BusType != candidate.BusType ||
		!DiskSelectionMatchesInventory(candidate, inventory) ||
		table.Status != PartitionTableValid {
		report.Status = EFIInspectionPartial
		report.addEFIInspectionFinding("efi_disk_identity_revalidation_failed", "La identidad, capacidad, bus o integridad de la tabla no coincide con el inventario previo; no se leyó la partición.")
		return report
	}

	_, partitionOffset, partitionBytes, err :=
		matchEFIFileSystemPartition(table, logicalSector, selection)
	if err != nil {
		report.Status = EFIInspectionPartial
		report.addEFIInspectionFinding("efi_partition_reference_mismatch", "La firma, número o rango LBA de la referencia UEFI no coincide con una única partición física.")
		return report
	}

	report.ReadOnlyHandle = true
	reader := windowsPhysicalDiskReaderAt{
		ctx:    ctx,
		handle: handle,
		size:   capacity,
	}
	partitionReader := boundedPartitionReaderAt{
		source: reader,
		start:  partitionOffset,
		length: partitionBytes,
	}
	report.FilesystemReport = efifs.InspectEFIPaths(ctx, partitionReader, partitionBytes, paths)
	report.Status = mapEFIInspectionStatus(report.FilesystemReport.Status)
	if requestsWindowsBootManagerPath(paths) {
		bcdReport := bcdinspection.InspectWindowsBCDStore(ctx, partitionReader, partitionBytes)
		report.BCDStoreReport = &bcdReport
	}

	if err := ctx.Err(); err != nil {
		downgradeEFIInspection(&report, "efi_partition_inspection_cancelled", "La consulta se canceló antes de completar la revalidación posterior; los resultados observados permanecen parciales.")
		return report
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
		downgradeEFIInspection(&report, "efi_partition_post_read_revalidation_failed", "La identidad, geometría o tabla del disco no pudo revalidarse sobre el mismo handle después de la inspección FAT; las conclusiones se degradaron a parciales.")
	}
	return report
}

func readWindowsEFIPhysicalSnapshot(
	ctx context.Context,
	handle windows.Handle,
	diskNumber uint32,
) (
	uint64,
	windowsStorageDescriptor,
	string,
	string,
	bool,
	uint32,
	uint32,
	PartitionTable,
	error,
) {
	capacity, err := queryWindowsDiskLength(ctx, handle)
	if err != nil {
		return 0, windowsStorageDescriptor{}, "", "", false, 0, 0, PartitionTable{}, err
	}
	descriptorData, err := queryWindowsStorageProperty(ctx, handle, windowsStorageDeviceProperty)
	if err != nil {
		return 0, windowsStorageDescriptor{}, "", "", false, 0, 0, PartitionTable{}, err
	}
	descriptor, err := parseWindowsStorageDeviceDescriptor(descriptorData)
	if err != nil {
		return 0, windowsStorageDescriptor{}, "", "", false, 0, 0, PartitionTable{}, err
	}
	stableID, identitySource, identityOK, err := windowsIdentityFingerprint(ctx, handle, descriptor)
	if err != nil {
		return 0, windowsStorageDescriptor{}, "", "", false, 0, 0, PartitionTable{}, err
	}
	if !identityOK {
		identitySource = "unknown"
	}
	alignmentData, err := queryWindowsStorageProperty(ctx, handle, windowsStorageAccessAlignmentProperty)
	if err != nil {
		return 0, windowsStorageDescriptor{}, "", "", false, 0, 0, PartitionTable{}, err
	}
	logicalSector, physicalSector, err := parseWindowsStorageAccessAlignment(alignmentData)
	if err != nil {
		return 0, windowsStorageDescriptor{}, "", "", false, 0, 0, PartitionTable{}, err
	}
	table, err := ParsePartitionTable(
		windowsPhysicalDiskReaderAt{ctx: ctx, handle: handle, size: capacity},
		logicalSector,
		capacity,
	)
	if err != nil {
		return 0, windowsStorageDescriptor{}, "", "", false, 0, 0, PartitionTable{}, err
	}
	_ = diskNumber // retained in signature to keep call sites explicit about the selected transient handle
	return capacity, descriptor, stableID, identitySource, identityOK, logicalSector, physicalSector, table, nil
}

func mapEFIInspectionStatus(status string) string {
	switch status {
	case efifs.StatusAvailable:
		return EFIInspectionAvailable
	case efifs.StatusPartial:
		return EFIInspectionPartial
	case efifs.StatusUnsupported:
		return EFIInspectionUnsupported
	case efifs.StatusCorrupt:
		return EFIInspectionCorrupt
	default:
		return EFIInspectionUnavailable
	}
}

func requestsWindowsBootManagerPath(paths []string) bool {
	const windowsBootManagerPath = "EFI\\Microsoft\\Boot\\bootmgfw.efi"
	for _, path := range paths {
		cleaned := strings.TrimLeft(strings.ReplaceAll(strings.TrimSpace(path), "/", "\\"), "\\")
		if strings.EqualFold(cleaned, windowsBootManagerPath) {
			return true
		}
	}
	return false
}
