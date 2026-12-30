package diskinventory

import (
	"errors"
	"fmt"
)

const WindowsRunningSystemDiskSchemaVersion = "1.0.0"

const (
	WindowsRunningSystemDiskReady       = "ready"
	WindowsRunningSystemDiskBlocked     = "blocked"
	WindowsRunningSystemDiskUnavailable = "unavailable"
)

type WindowsRunningSystemDiskReport struct {
	SchemaVersion                      string                       `json:"schema_version"`
	VolumeRef                          string                       `json:"volume_ref,omitempty"`
	Status                             string                       `json:"status"`
	SourcePhysicalDiskStableID         string                       `json:"source_physical_disk_stable_id,omitempty"`
	PhysicalDiskCount                  uint32                       `json:"physical_disk_count"`
	ExtentCount                        uint32                       `json:"extent_count"`
	Extents                            []WindowsVolumeBackingExtent `json:"extents"`
	ReadyForSeparatePhysicalDiskExport bool                         `json:"ready_for_separate_physical_disk_export"`
	MutationsApplied                   bool                         `json:"mutations_applied"`
	DiskWritesEnabled                  bool                         `json:"disk_writes_enabled"`
	PhysicalReadOnlyProven             bool                         `json:"physical_read_only_proven"`
	ExclusiveAccessProven              bool                         `json:"exclusive_access_proven"`
	Findings                           []Finding                    `json:"findings"`
	ScopeNote                          string                       `json:"scope_note"`
}

func newWindowsRunningSystemDiskBaseReport() WindowsRunningSystemDiskReport {
	return WindowsRunningSystemDiskReport{
		SchemaVersion:          WindowsRunningSystemDiskSchemaVersion,
		Status:                 WindowsRunningSystemDiskBlocked,
		Extents:                []WindowsVolumeBackingExtent{},
		Findings:               []Finding{},
		MutationsApplied:       false,
		DiskWritesEnabled:      false,
		PhysicalReadOnlyProven: false,
		ExclusiveAccessProven:  false,
		ScopeNote:              "Identifica el volumen que contiene el directorio Windows en ejecución y su topología física exacta. Solo habilita la preparación de exportación hacia otro disco cuando todas las extensiones están correlacionadas con particiones completas de una única huella física. No identifica por sí solo la ESP, partición de arranque, WinRE ni todos los discos de los que depende el arranque; no demuestra exclusividad frente a otros escritores, no exporta drivers y no escribe.",
	}
}

// EvaluateWindowsRunningSystemDisk accepts a Volume GUID backing report only
// when every extent is correlated to one exact partition and all extents
// belong to one stable physical disk. This deliberately blocks multi-disk
// Windows system volumes until the destination verifier can exclude every
// source disk in a single operation.
func EvaluateWindowsRunningSystemDisk(
	volumeRef string,
	backing WindowsVolumeBackingReport,
) WindowsRunningSystemDiskReport {
	report := WindowsRunningSystemDiskReport{
		SchemaVersion:          WindowsRunningSystemDiskSchemaVersion,
		VolumeRef:              volumeRef,
		Status:                 WindowsRunningSystemDiskBlocked,
		Extents:                []WindowsVolumeBackingExtent{},
		Findings:               []Finding{},
		MutationsApplied:       false,
		DiskWritesEnabled:      false,
		PhysicalReadOnlyProven: false,
		ExclusiveAccessProven:  false,
		ScopeNote:              "Identifica el volumen que contiene el directorio Windows en ejecución y su topología física exacta. Solo habilita la preparación de exportación hacia otro disco cuando todas las extensiones están correlacionadas con particiones completas de una única huella física. No identifica por sí solo la ESP, partición de arranque, WinRE ni todos los discos de los que depende el arranque; no demuestra exclusividad frente a otros escritores, no exporta drivers y no escribe.",
	}
	if volumeRef == "" || backing.VolumeRef != volumeRef {
		report.Status = WindowsRunningSystemDiskUnavailable
		report.addFinding("windows_system_volume_reference_mismatch", "blocker",
			"El resolvedor de extents no devolvió exactamente el Volume GUID del directorio Windows activo.")
		return report
	}
	if err := ValidateWindowsVolumeBackingReport(backing, volumeRef); err != nil {
		report.Status = WindowsRunningSystemDiskUnavailable
		report.addFinding("windows_system_volume_backing_invalid", "blocker",
			"El informe de extents no satisface el contrato de identidad, cobertura y solo lectura.")
		return report
	}
	report.Extents = append([]WindowsVolumeBackingExtent(nil), backing.Extents...)
	report.ExtentCount = uint32(len(backing.Extents))
	if backing.Status != WindowsVolumeBackingCorrelated || !backing.CoverageComplete {
		report.addFinding("windows_system_volume_backing_incomplete", "blocker",
			"El volumen Windows activo no está correlacionado completamente con particiones físicas exactas; se bloquea el destino de exportación.")
		return report
	}
	physicalDisks := make(map[string]struct{}, len(backing.Extents))
	for _, extent := range backing.Extents {
		if extent.Status != WindowsVolumeExtentMatchedUnique ||
			!ValidPhysicalDiskFingerprint(extent.DiskFingerprint) {
			report.addFinding("windows_system_volume_extent_unresolved", "blocker",
				"Una extensión del volumen Windows no tiene una huella física única y verificable.")
			return report
		}
		physicalDisks[extent.DiskFingerprint] = struct{}{}
	}
	report.PhysicalDiskCount = uint32(len(physicalDisks))
	if len(physicalDisks) != 1 {
		report.addFinding("windows_system_volume_spans_multiple_physical_disks", "blocker",
			"El volumen Windows activo abarca más de un disco físico; el exportador actual solo puede excluir un disco de origen y no habilita el destino.")
		return report
	}
	for stableID := range physicalDisks {
		report.SourcePhysicalDiskStableID = stableID
	}
	report.Status = WindowsRunningSystemDiskReady
	report.ReadyForSeparatePhysicalDiskExport = true
	return report
}

func (report *WindowsRunningSystemDiskReport) addFinding(code, severity, message string) {
	if report == nil || len(report.Findings) >= 16 {
		return
	}
	report.Findings = append(report.Findings, Finding{
		Code: code, Severity: severity, Message: message,
	})
}

// ValidateWindowsRunningSystemDiskReport protects the serialized boundary
// before another module uses its source disk identity for destination checks.
func ValidateWindowsRunningSystemDiskReport(report WindowsRunningSystemDiskReport, expectedVolumeRef string) error {
	if report.SchemaVersion != WindowsRunningSystemDiskSchemaVersion ||
		report.VolumeRef != expectedVolumeRef ||
		report.MutationsApplied || report.DiskWritesEnabled ||
		report.PhysicalReadOnlyProven || report.ExclusiveAccessProven ||
		len(report.Extents) > MaxWindowsVolumeBackingExtents ||
		report.ExtentCount != uint32(len(report.Extents)) {
		return errors.New("running Windows system disk report violates its bounded read-only contract")
	}
	switch report.Status {
	case WindowsRunningSystemDiskReady:
		if !report.ReadyForSeparatePhysicalDiskExport ||
			report.PhysicalDiskCount != 1 ||
			!ValidPhysicalDiskFingerprint(report.SourcePhysicalDiskStableID) ||
			report.ExtentCount == 0 {
			return errors.New("ready running Windows system disk report lacks one verified source disk")
		}
		for _, extent := range report.Extents {
			if extent.Status != WindowsVolumeExtentMatchedUnique ||
				extent.DiskFingerprint != report.SourcePhysicalDiskStableID {
				return errors.New("ready running Windows system disk report contains an unresolved or different physical disk")
			}
		}
	case WindowsRunningSystemDiskBlocked, WindowsRunningSystemDiskUnavailable:
		if report.ReadyForSeparatePhysicalDiskExport || report.SourcePhysicalDiskStableID != "" {
			return errors.New("blocked running Windows system disk report exposes a destination source identity")
		}
	default:
		return fmt.Errorf("unknown running Windows system disk status %q", report.Status)
	}
	return nil
}
