package diskinventory

import (
	"context"
	"errors"
	"math"
	"strconv"
	"strings"
	"time"
)

const (
	WindowsVolumeBackingSchemaVersion = "1.0.0"

	WindowsVolumeBackingCorrelated    = "correlated"
	WindowsVolumeBackingPartial       = "partial"
	WindowsVolumeBackingNotCorrelated = "not_correlated"
	WindowsVolumeBackingUnavailable   = "unavailable"
	WindowsVolumeBackingUnsupported   = "unsupported"

	WindowsVolumeExtentMatchedUnique = "matched_unique"
	WindowsVolumeExtentUnresolved    = "unresolved"

	MaxWindowsVolumeBackingExtents = 128
	MaxWindowsVolumeBackingVolumes = 128
)

// WindowsVolumeDiskExtent is one extent returned by
// IOCTL_VOLUME_GET_VOLUME_DISK_EXTENTS. DiskNumber is a transient locator;
// StableID from the revalidated inventory is the identity used in reports.
type WindowsVolumeDiskExtent struct {
	DiskNumber     uint32
	StartingOffset uint64
	ExtentLength   uint64
}

// WindowsVolumeBackingExtent records how one Windows volume extent was
// resolved against an exact partition on a revalidated physical disk.
type WindowsVolumeBackingExtent struct {
	Index                  int    `json:"index"`
	DiskNumber             uint32 `json:"disk_number"`
	StartingOffset         uint64 `json:"starting_offset_bytes"`
	ExtentLength           uint64 `json:"extent_length_bytes"`
	Status                 string `json:"status"`
	DiskFingerprint        string `json:"disk_fingerprint,omitempty"`
	PartitionScheme        string `json:"partition_scheme,omitempty"`
	LogicalSectorSizeBytes uint32 `json:"logical_sector_size_bytes,omitempty"`
	PartitionNumber        uint32 `json:"partition_number,omitempty"`
	PartitionFirstLBA      uint64 `json:"partition_first_lba,omitempty"`
	PartitionLastLBA       uint64 `json:"partition_last_lba,omitempty"`
}

// WindowsVolumeBackingReport deliberately separates an exact topology match
// from a mere volume-to-disk observation. Correlated means every reported
// extent matched exactly one full partition after identity revalidation.
type WindowsVolumeBackingReport struct {
	SchemaVersion          string                       `json:"schema_version"`
	GeneratedAt            time.Time                    `json:"generated_at"`
	VolumeRef              string                       `json:"volume_ref"`
	Status                 string                       `json:"status"`
	EnumerationStatus      string                       `json:"disk_enumeration_status"`
	DisksInspected         int                          `json:"disks_inspected"`
	Extents                []WindowsVolumeBackingExtent `json:"extents"`
	CoverageComplete       bool                         `json:"coverage_complete"`
	MutationsApplied       bool                         `json:"mutations_applied"`
	DiskWritesEnabled      bool                         `json:"disk_writes_enabled"`
	PhysicalReadOnlyProven bool                         `json:"physical_read_only_proven"`
	ExclusiveAccessProven  bool                         `json:"exclusive_access_proven"`
	ToolsInvoked           bool                         `json:"tools_invoked"`
	Findings               []Finding                    `json:"findings"`
	ScopeNote              string                       `json:"scope_note"`
}

func newWindowsVolumeBackingReport(volumeRef string) WindowsVolumeBackingReport {
	return WindowsVolumeBackingReport{
		SchemaVersion:          WindowsVolumeBackingSchemaVersion,
		GeneratedAt:            time.Now().UTC().Round(0),
		VolumeRef:              volumeRef,
		Status:                 WindowsVolumeBackingUnavailable,
		EnumerationStatus:      CollectionUnavailable,
		Extents:                []WindowsVolumeBackingExtent{},
		Findings:               []Finding{},
		MutationsApplied:       false,
		DiskWritesEnabled:      false,
		PhysicalReadOnlyProven: false,
		ExclusiveAccessProven:  false,
		ToolsInvoked:           false,
		ScopeNote:              "Relación de solo lectura entre IOCTL_VOLUME_GET_VOLUME_DISK_EXTENTS y tablas GPT/MBR físicas revalidadas. Solo se declara correlación cuando cada extensión coincide exactamente con una partición completa, por huella estable, esquema y límites LBA. Los números de disco son localizadores temporales, no identidades. No monta, desbloquea, escribe, repara ni cambia particiones. Un handle compartido de consulta no demuestra exclusividad ni protección física frente a otros escritores. La captura de extents y las tablas de particiones no forman una transacción atómica frente a hotplug o cambios externos; cualquier operación posterior debe volver a enumerar y revalidar el objetivo.",
	}
}

func (report *WindowsVolumeBackingReport) addFinding(code, severity, message string) {
	if report == nil || len(report.Findings) >= 32 {
		return
	}
	report.Findings = append(report.Findings, Finding{Code: code, Severity: severity, Message: message})
}

// CorrelateWindowsVolumeDiskExtents is the testable, fail-closed part of the
// Windows volume resolver. The caller supplies the native extent snapshot,
// a complete physical-disk enumeration and a fresh read-only partition
// inspection callback. No matching is made by drive letter or volume name.
func CorrelateWindowsVolumeDiskExtents(
	ctx context.Context,
	volumeRef string,
	extents []WindowsVolumeDiskExtent,
	enumeration PhysicalDiskEnumeration,
	inspect func(context.Context, uint32) (PhysicalDiskPartitionInventory, error),
) WindowsVolumeBackingReport {
	report := newWindowsVolumeBackingReport(volumeRef)
	report.EnumerationStatus = enumeration.CollectionStatus
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		report.Status = WindowsVolumeBackingPartial
		report.addFinding("windows_volume_backing_cancelled", "blocker", "La correlación se canceló antes de inspeccionar los discos.")
		return report
	}
	if len(extents) == 0 || len(extents) > MaxWindowsVolumeBackingExtents {
		report.Status = WindowsVolumeBackingNotCorrelated
		report.addFinding("windows_volume_backing_extent_count_invalid", "blocker", "La respuesta de extents está vacía o supera el límite admitido.")
		return report
	}
	if enumeration.CollectionStatus != CollectionOK || len(enumeration.Disks) == 0 {
		report.Status = WindowsVolumeBackingNotCorrelated
		report.addFinding("windows_volume_backing_disk_enumeration_incomplete", "blocker", "La enumeración física está incompleta o no presentó discos; no se declara ninguna relación.")
		for index, extent := range extents {
			report.Extents = append(report.Extents, WindowsVolumeBackingExtent{
				Index: index, DiskNumber: extent.DiskNumber, StartingOffset: extent.StartingOffset,
				ExtentLength: extent.ExtentLength, Status: WindowsVolumeExtentUnresolved,
			})
		}
		return report
	}
	if inspect == nil {
		report.Status = WindowsVolumeBackingUnavailable
		report.addFinding("windows_volume_backing_inspector_unavailable", "blocker", "No está disponible el lector físico de tablas de particiones.")
		return report
	}

	type cachedInspection struct {
		report PhysicalDiskPartitionInventory
		err    error
	}
	cache := make(map[uint32]cachedInspection)
	seenPartitions := make(map[string]int)
	allMatched := true
	seenDiskNumbers := make(map[uint32]struct{}, len(enumeration.Disks))
	for _, candidate := range enumeration.Disks {
		if _, exists := seenDiskNumbers[candidate.DiskNumber]; exists {
			allMatched = false
			report.addFinding("windows_volume_backing_duplicate_disk_number", "blocker", "La enumeración contiene números temporales de disco duplicados.")
		}
		seenDiskNumbers[candidate.DiskNumber] = struct{}{}
	}

	for index, extent := range extents {
		entry := WindowsVolumeBackingExtent{
			Index: index, DiskNumber: extent.DiskNumber, StartingOffset: extent.StartingOffset,
			ExtentLength: extent.ExtentLength, Status: WindowsVolumeExtentUnresolved,
		}
		report.Extents = append(report.Extents, entry)
		current := &report.Extents[len(report.Extents)-1]
		if err := ctx.Err(); err != nil {
			allMatched = false
			report.addFinding("windows_volume_backing_interrupted", "blocker", "La inspección se interrumpió; quedan extensiones sin verificar.")
			continue
		}
		if extent.DiskNumber > 4095 || extent.ExtentLength == 0 ||
			extent.StartingOffset > math.MaxUint64-extent.ExtentLength {
			allMatched = false
			report.addFinding("windows_volume_backing_extent_invalid", "blocker", "Una extensión contiene un número de disco o límites byte inválidos.")
			continue
		}
		overlaps := false
		for previousIndex, previous := range extents[:index] {
			// Previous entries are checked as the loop advances, but an invalid
			// prior extent must never overflow while evaluating this overlap.
			if previous.DiskNumber == extent.DiskNumber &&
				previous.ExtentLength > 0 &&
				previous.StartingOffset <= math.MaxUint64-previous.ExtentLength &&
				previous.StartingOffset < extent.StartingOffset+extent.ExtentLength &&
				extent.StartingOffset < previous.StartingOffset+previous.ExtentLength {
				allMatched = false
				overlaps = true
				report.addFinding("windows_volume_backing_extent_overlap", "blocker", "Dos extensiones del mismo disco se superponen; no se infiere una topología única.")
				previousEntry := &report.Extents[previousIndex]
				previousEntry.Status = WindowsVolumeExtentUnresolved
				previousEntry.DiskFingerprint = ""
				previousEntry.PartitionScheme = ""
				previousEntry.LogicalSectorSizeBytes = 0
				previousEntry.PartitionNumber = 0
				previousEntry.PartitionFirstLBA = 0
				previousEntry.PartitionLastLBA = 0
			}
		}
		if overlaps {
			current.Status = WindowsVolumeExtentUnresolved
			continue
		}

		var candidates []PhysicalDiskCandidate
		for _, candidate := range enumeration.Disks {
			if candidate.DiskNumber == extent.DiskNumber {
				candidates = append(candidates, candidate)
			}
		}
		if len(candidates) != 1 {
			allMatched = false
			report.addFinding("windows_volume_backing_disk_number_unresolved", "blocker", "El localizador temporal de disco del extent no tiene una única interfaz física.")
			continue
		}
		candidate := candidates[0]
		selected, selectErr := SelectPhysicalDiskCandidate(enumeration, candidate.Device.StableID)
		if selectErr != nil || selected.DiskNumber != extent.DiskNumber {
			allMatched = false
			report.addFinding("windows_volume_backing_identity_unverified", "blocker", "La identidad estable del disco no se puede resolver de manera única en el inventario completo.")
			continue
		}

		cached, exists := cache[extent.DiskNumber]
		if !exists {
			inventory, inspectErr := inspect(ctx, extent.DiskNumber)
			cached = cachedInspection{report: inventory, err: inspectErr}
			cache[extent.DiskNumber] = cached
			if inspectErr == nil {
				report.DisksInspected++
			}
		}
		if cached.err != nil {
			allMatched = false
			report.addFinding("windows_volume_backing_partition_inspection_failed", "blocker", "No se pudo releer la tabla física del disco asociado al extent.")
			continue
		}
		inventory := cached.report
		if !DiskSelectionMatchesInventory(candidate, inventory) ||
			inventory.CollectionStatus != CollectionOK ||
			inventory.PartitionTable.Status != PartitionTableValid ||
			(inventory.PartitionTable.Scheme != PartitionSchemeGPT && inventory.PartitionTable.Scheme != PartitionSchemeMBR) ||
			inventory.LogicalSectorSizeBytes != 512 && inventory.LogicalSectorSizeBytes != 4096 ||
			inventory.DiskSizeBytes == 0 ||
			inventory.PartitionTable.DiskSizeBytes != inventory.DiskSizeBytes ||
			inventory.PartitionTable.LogicalSectorSizeBytes != inventory.LogicalSectorSizeBytes ||
			inventory.PartitionTable.TotalSectors != inventory.DiskSizeBytes/uint64(inventory.LogicalSectorSizeBytes) {
			allMatched = false
			report.addFinding("windows_volume_backing_partition_revalidation_failed", "blocker", "La identidad, el handle de consulta o la tabla física no superaron la revalidación.")
			continue
		}
		if extent.StartingOffset > inventory.DiskSizeBytes ||
			extent.ExtentLength > inventory.DiskSizeBytes-extent.StartingOffset {
			allMatched = false
			report.addFinding("windows_volume_backing_extent_out_of_bounds", "blocker", "Una extensión excede la capacidad revalidada del disco físico.")
			continue
		}

		sector := uint64(inventory.LogicalSectorSizeBytes)
		matches := make([]PartitionTableEntry, 0, 1)
		for _, partition := range inventory.PartitionTable.Partitions {
			if partition.LastLBA < partition.FirstLBA ||
				partition.LastLBA >= inventory.PartitionTable.TotalSectors ||
				partition.FirstLBA > math.MaxUint64/sector {
				continue
			}
			sectorCount := partition.LastLBA - partition.FirstLBA + 1
			if sectorCount == 0 || sectorCount > math.MaxUint64/sector {
				continue
			}
			startBytes := partition.FirstLBA * sector
			sizeBytes := sectorCount * sector
			if sizeBytes != partition.SizeBytes {
				continue
			}
			if startBytes == extent.StartingOffset && sizeBytes == extent.ExtentLength {
				matches = append(matches, partition)
			}
		}
		if len(matches) != 1 {
			allMatched = false
			code := "windows_volume_backing_partition_not_exact"
			message := "La extensión no coincide exactamente con los límites de una partición completa; no se vincula por solapamiento."
			if len(matches) > 1 {
				code = "windows_volume_backing_partition_ambiguous"
				message = "La extensión coincide con más de una entrada física; no se elige automáticamente."
			}
			report.addFinding(code, "blocker", message)
			continue
		}
		partition := matches[0]
		partitionKey := candidate.Device.StableID + ":" + inventory.PartitionTable.Scheme + ":" +
			strconv.FormatUint(uint64(partition.Number), 10) + ":" +
			strconv.FormatUint(partition.FirstLBA, 10) + ":" +
			strconv.FormatUint(partition.LastLBA, 10)
		if _, duplicate := seenPartitions[partitionKey]; duplicate {
			allMatched = false
			report.addFinding("windows_volume_backing_duplicate_partition", "blocker", "Dos extensiones reclaman la misma partición física; no se declara correlación.")
			continue
		}
		seenPartitions[partitionKey] = index

		current.Status = WindowsVolumeExtentMatchedUnique
		current.DiskFingerprint = candidate.Device.StableID
		current.PartitionScheme = inventory.PartitionTable.Scheme
		current.LogicalSectorSizeBytes = inventory.LogicalSectorSizeBytes
		current.PartitionNumber = partition.Number
		current.PartitionFirstLBA = partition.FirstLBA
		current.PartitionLastLBA = partition.LastLBA
	}
	report.CoverageComplete = allMatched && len(report.Extents) == len(extents)
	if report.CoverageComplete {
		report.Status = WindowsVolumeBackingCorrelated
	} else if len(report.Extents) > 0 {
		report.Status = WindowsVolumeBackingPartial
	} else {
		report.Status = WindowsVolumeBackingNotCorrelated
	}
	return report
}

// ValidateWindowsVolumeBackingReport validates the serialized contract before
// a Windows offline discovery result is retained as physical evidence.
func ValidateWindowsVolumeBackingReport(report WindowsVolumeBackingReport, expectedVolumeRef string) error {
	if report.SchemaVersion != WindowsVolumeBackingSchemaVersion ||
		report.VolumeRef == "" || report.VolumeRef != expectedVolumeRef ||
		len(report.Extents) > MaxWindowsVolumeBackingExtents ||
		report.MutationsApplied || report.DiskWritesEnabled || report.PhysicalReadOnlyProven ||
		report.ExclusiveAccessProven || report.ToolsInvoked {
		return errors.New("Windows volume backing report violates its bounded read-only contract")
	}
	switch report.Status {
	case WindowsVolumeBackingCorrelated, WindowsVolumeBackingPartial,
		WindowsVolumeBackingNotCorrelated, WindowsVolumeBackingUnavailable,
		WindowsVolumeBackingUnsupported:
	default:
		return errors.New("Windows volume backing report has an unknown status")
	}
	matched := 0
	seen := make(map[string]struct{}, len(report.Extents))
	for index, extent := range report.Extents {
		if extent.Index != index || extent.DiskNumber > 4095 ||
			extent.ExtentLength == 0 || extent.StartingOffset > math.MaxUint64-extent.ExtentLength {
			return errors.New("Windows volume backing extent is invalid")
		}
		for _, previous := range report.Extents[:index] {
			if previous.DiskNumber == extent.DiskNumber &&
				previous.StartingOffset < extent.StartingOffset+extent.ExtentLength &&
				extent.StartingOffset < previous.StartingOffset+previous.ExtentLength {
				return errors.New("Windows volume backing extents overlap")
			}
		}
		if extent.Status == WindowsVolumeExtentUnresolved {
			if extent.DiskFingerprint != "" || extent.PartitionScheme != "" ||
				extent.LogicalSectorSizeBytes != 0 || extent.PartitionNumber != 0 ||
				extent.PartitionFirstLBA != 0 || extent.PartitionLastLBA != 0 {
				return errors.New("unmatched Windows volume extent carries a physical identity")
			}
			continue
		}
		if extent.Status != WindowsVolumeExtentMatchedUnique {
			return errors.New("Windows volume extent has an unknown match status")
		}
		if !ValidPhysicalDiskFingerprint(extent.DiskFingerprint) ||
			(extent.PartitionScheme != PartitionSchemeGPT && extent.PartitionScheme != PartitionSchemeMBR) ||
			(extent.LogicalSectorSizeBytes != 512 && extent.LogicalSectorSizeBytes != 4096) ||
			extent.PartitionNumber == 0 || extent.PartitionLastLBA < extent.PartitionFirstLBA {
			return errors.New("matched Windows volume extent lacks a valid exact partition identity")
		}
		sector := uint64(extent.LogicalSectorSizeBytes)
		if extent.PartitionFirstLBA > math.MaxUint64/sector {
			return errors.New("matched Windows volume extent LBA start overflows bytes")
		}
		sectorCount := extent.PartitionLastLBA - extent.PartitionFirstLBA + 1
		if sectorCount == 0 || sectorCount > math.MaxUint64/sector ||
			extent.PartitionFirstLBA*sector != extent.StartingOffset ||
			sectorCount*sector != extent.ExtentLength {
			return errors.New("matched Windows volume extent byte range does not equal its partition LBA range")
		}
		key := extent.DiskFingerprint + ":" + extent.PartitionScheme + ":" +
			strconv.FormatUint(uint64(extent.PartitionNumber), 10) + ":" +
			strconv.FormatUint(extent.PartitionFirstLBA, 10) + ":" +
			strconv.FormatUint(extent.PartitionLastLBA, 10)
		if _, exists := seen[key]; exists {
			return errors.New("Windows volume backing report repeats a physical partition")
		}
		seen[key] = struct{}{}
		matched++
	}
	if report.Status == WindowsVolumeBackingCorrelated {
		if len(report.Extents) == 0 || !report.CoverageComplete || matched != len(report.Extents) ||
			report.EnumerationStatus != CollectionOK || report.DisksInspected <= 0 {
			return errors.New("correlated Windows volume backing report has incomplete extent coverage")
		}
	} else if report.CoverageComplete {
		return errors.New("incomplete Windows volume backing report claims complete coverage")
	}
	return nil
}


// ErrWindowsVolumePartitionNotSeparate indicates that a proposed staging
// volume is the source volume or resolves to one of the source partitions.
var ErrWindowsVolumePartitionNotSeparate = errors.New("destination is not a distinct partition from the Windows source volume")

// ErrWindowsVolumePartitionNotSameDisk indicates that the lower-assurance
// same-disk staging policy was requested but the destination is not on the
// same uniquely identified physical disk as the source Windows volume.
var ErrWindowsVolumePartitionNotSameDisk = errors.New("destination partition is not on the selected source physical disk")

// ValidateWindowsSeparatePartitionVolumeBackings proves that the source
// Windows volume and a destination volume are distinct, exactly correlated
// partitions on one and the same physical disk. This is a staging guarantee,
// not an independent-backup guarantee: a failure of the physical disk affects
// both partitions.
func ValidateWindowsSeparatePartitionVolumeBackings(
	sourceVolumeRef string,
	source WindowsVolumeBackingReport,
	destinationVolumeRef string,
	destination WindowsVolumeBackingReport,
	sourceStableID string,
) error {
	if sourceVolumeRef == "" || destinationVolumeRef == "" ||
		strings.EqualFold(sourceVolumeRef, destinationVolumeRef) {
		return ErrWindowsVolumePartitionNotSeparate
	}
	if !ValidPhysicalDiskFingerprint(sourceStableID) ||
		ValidateWindowsVolumeBackingReport(source, sourceVolumeRef) != nil ||
		ValidateWindowsVolumeBackingReport(destination, destinationVolumeRef) != nil ||
		source.Status != WindowsVolumeBackingCorrelated ||
		destination.Status != WindowsVolumeBackingCorrelated ||
		len(source.Extents) == 0 || len(destination.Extents) == 0 {
		return ErrExportDestinationUnverified
	}

	sourcePartitions := make(map[string]struct{}, len(source.Extents))
	sourceRanges := make([]WindowsVolumeBackingExtent, 0, len(source.Extents))
	for _, extent := range source.Extents {
		if extent.Status != WindowsVolumeExtentMatchedUnique ||
			extent.DiskFingerprint != sourceStableID {
			return ErrWindowsVolumePartitionNotSameDisk
		}
		key := windowsVolumePartitionIdentity(extent)
		if key == "" {
			return ErrExportDestinationUnverified
		}
		sourcePartitions[key] = struct{}{}
		sourceRanges = append(sourceRanges, extent)
	}

	for _, extent := range destination.Extents {
		if extent.Status != WindowsVolumeExtentMatchedUnique ||
			extent.DiskFingerprint != sourceStableID {
			return ErrWindowsVolumePartitionNotSameDisk
		}
		key := windowsVolumePartitionIdentity(extent)
		if key == "" {
			return ErrExportDestinationUnverified
		}
		if _, overlaps := sourcePartitions[key]; overlaps {
			return ErrWindowsVolumePartitionNotSeparate
		}
		for _, sourceRange := range sourceRanges {
			if extent.StartingOffset < sourceRange.StartingOffset+sourceRange.ExtentLength &&
				sourceRange.StartingOffset < extent.StartingOffset+extent.ExtentLength {
				return ErrWindowsVolumePartitionNotSeparate
			}
		}
	}
	return nil
}

func windowsVolumePartitionIdentity(extent WindowsVolumeBackingExtent) string {
	if !ValidPhysicalDiskFingerprint(extent.DiskFingerprint) ||
		(extent.PartitionScheme != PartitionSchemeGPT && extent.PartitionScheme != PartitionSchemeMBR) ||
		extent.PartitionNumber == 0 || extent.PartitionLastLBA < extent.PartitionFirstLBA {
		return ""
	}
	return extent.DiskFingerprint + ":" + extent.PartitionScheme + ":" +
		strconv.FormatUint(uint64(extent.PartitionNumber), 10) + ":" +
		strconv.FormatUint(extent.PartitionFirstLBA, 10) + ":" +
		strconv.FormatUint(extent.PartitionLastLBA, 10)
}
