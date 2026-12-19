package diskinventory

import (
	"context"
	"sort"
)

// MaxEnumeratedPhysicalDisks bounds the number of physical devices exposed
// by the read-only discovery report.
const MaxEnumeratedPhysicalDisks = 256

// PhysicalDiskCandidate describes a disk interface resolved to a transient
// PhysicalDrive number. StableID is pseudonymized and may be empty when the
// native adapter cannot establish a reliable identity.
type PhysicalDiskCandidate struct {
	DiskNumber           uint32         `json:"disk_number"`
	Device               PhysicalDevice `json:"device"`
	Vendor               string         `json:"vendor"`
	Model                string         `json:"model"`
	BusType              uint32         `json:"bus_type"`
	IdentityVerified     bool           `json:"identity_verified"`
	PhysicalBusSupported bool           `json:"physical_bus_supported"`
}

// PhysicalDiskEnumeration is a read-only snapshot of discoverable physical
// disk interfaces. It is not an authorization to modify any device.
type PhysicalDiskEnumeration struct {
	CollectionStatus string                  `json:"collection_status"`
	Disks            []PhysicalDiskCandidate `json:"disks"`
	Findings         []Finding                `json:"findings"`
}

// EnumeratePhysicalDisks enumerates physical storage on the current platform.
func EnumeratePhysicalDisks(ctx context.Context) (PhysicalDiskEnumeration, error) {
	return enumeratePhysicalDisksNative(ctx)
}

func newPhysicalDiskEnumeration() PhysicalDiskEnumeration {
	return PhysicalDiskEnumeration{
		CollectionStatus: CollectionOK,
		Disks:            []PhysicalDiskCandidate{},
		Findings:         []Finding{},
	}
}

func (report *PhysicalDiskEnumeration) markPartial(code, severity, message string) {
	if report.CollectionStatus == CollectionOK {
		report.CollectionStatus = CollectionPartial
	}
	report.Findings = append(report.Findings, Finding{
		Code: code, Severity: severity, Message: message,
	})
}

func mergePhysicalDiskCandidate(report *PhysicalDiskEnumeration, candidate PhysicalDiskCandidate) {
	for _, existing := range report.Disks {
		if existing.DiskNumber == candidate.DiskNumber {
			if !samePhysicalDiskCandidate(existing, candidate) {
				report.markPartial(
					"windows_disk_number_conflicting_interfaces",
					"blocker",
					"Dos interfaces asociaron el mismo número temporal de disco con metadatos incompatibles; la selección queda bloqueada.",
				)
			}
			return
		}
		if candidate.IdentityVerified && existing.IdentityVerified &&
			candidate.Device.StableID != "" &&
			candidate.Device.StableID == existing.Device.StableID {
			report.markPartial(
				"windows_duplicate_physical_identity",
				"blocker",
				"Dos números temporales de disco publicaron la misma identidad física; puede existir multipath o una identidad duplicada y la selección queda bloqueada.",
			)
		}
	}
	if len(report.Disks) >= MaxEnumeratedPhysicalDisks {
		report.markPartial(
			"windows_physical_disk_limit_reached",
			"blocker",
			"La cantidad de discos supera el límite de inventario admitido; la lista queda incompleta.",
		)
		return
	}
	report.Disks = append(report.Disks, candidate)
}

func samePhysicalDiskCandidate(left, right PhysicalDiskCandidate) bool {
	return left.Device.StableID == right.Device.StableID &&
		left.Device.IdentitySource == right.Device.IdentitySource &&
		left.Device.CapacityBytes == right.Device.CapacityBytes &&
		left.Vendor == right.Vendor &&
		left.Model == right.Model &&
		left.BusType == right.BusType &&
		left.IdentityVerified == right.IdentityVerified &&
		left.PhysicalBusSupported == right.PhysicalBusSupported
}

func sortPhysicalDiskCandidates(disks []PhysicalDiskCandidate) {
	sort.Slice(disks, func(i, j int) bool {
		return disks[i].DiskNumber < disks[j].DiskNumber
	})
}
