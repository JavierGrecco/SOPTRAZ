package diskinventory

import (
	"encoding/hex"
	"errors"
	"strings"
)

var (
	ErrInvalidPhysicalDiskFingerprint       = errors.New("invalid physical disk fingerprint")
	ErrPhysicalDiskEnumerationIncomplete   = errors.New("physical disk enumeration is incomplete")
	ErrPhysicalDiskSelectionNotFound        = errors.New("physical disk fingerprint was not found")
	ErrPhysicalDiskSelectionAmbiguous       = errors.New("physical disk fingerprint is ambiguous")
	ErrPhysicalDiskSelectionUnverified      = errors.New("physical disk identity or transport is not verified")
)

// ValidPhysicalDiskFingerprint accepts only the canonical pseudonymized
// SHA-256 identifier used by the physical disk inventory.
func ValidPhysicalDiskFingerprint(value string) bool {
	const prefix = "sha256:"
	if len(value) != len(prefix)+hex.EncodedLen(32) ||
		!strings.HasPrefix(value, prefix) ||
		value != strings.ToLower(value) {
		return false
	}
	decoded := make([]byte, hex.DecodedLen(len(value)-len(prefix)))
	_, err := hex.Decode(decoded, []byte(value[len(prefix):]))
	return err == nil
}

// SelectPhysicalDiskCandidate applies the shared fail-closed selection rules
// used by CLI and Desktop before a disk number is passed to the inspector.
func SelectPhysicalDiskCandidate(
	enumeration PhysicalDiskEnumeration,
	stableID string,
) (PhysicalDiskCandidate, error) {
	if !ValidPhysicalDiskFingerprint(stableID) {
		return PhysicalDiskCandidate{}, ErrInvalidPhysicalDiskFingerprint
	}
	if enumeration.CollectionStatus != CollectionOK {
		return PhysicalDiskCandidate{}, ErrPhysicalDiskEnumerationIncomplete
	}

	matches := make([]PhysicalDiskCandidate, 0, 1)
	for _, candidate := range enumeration.Disks {
		if candidate.Device.StableID == stableID {
			matches = append(matches, candidate)
		}
	}
	switch len(matches) {
	case 0:
		return PhysicalDiskCandidate{}, ErrPhysicalDiskSelectionNotFound
	case 1:
		// Continue with identity and transport checks below.
	default:
		return PhysicalDiskCandidate{}, ErrPhysicalDiskSelectionAmbiguous
	}

	candidate := matches[0]
	if !candidate.IdentityVerified ||
		!candidate.PhysicalBusSupported ||
		candidate.Device.StableID == "" ||
		candidate.Device.CapacityBytes == 0 ||
		candidate.DiskNumber > 4095 {
		return PhysicalDiskCandidate{}, ErrPhysicalDiskSelectionUnverified
	}
	return candidate, nil
}

// DiskSelectionMatchesInventory verifies that the read-only partition
// inspection still refers to the same device selected from the enumeration.
func DiskSelectionMatchesInventory(
	candidate PhysicalDiskCandidate,
	report PhysicalDiskPartitionInventory,
) bool {
	return report.IdentityVerified &&
		report.PhysicalBusSupported &&
		report.ReadOnlyHandle &&
		!report.ExclusiveAccessProven &&
		!report.MutationsApplied &&
		report.Device.StableID == candidate.Device.StableID &&
		report.Device.IdentitySource == candidate.Device.IdentitySource &&
		report.Device.CapacityBytes == candidate.Device.CapacityBytes &&
		report.DiskSizeBytes == candidate.Device.CapacityBytes &&
		report.BusType == candidate.BusType &&
		report.Device.Name == candidate.Device.Name &&
		report.Device.DeviceInstanceID == candidate.Device.DeviceInstanceID
}
