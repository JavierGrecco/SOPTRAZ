package diskinventory

import (
	"errors"
	"strings"
	"testing"
)

func selectionTestCandidate() PhysicalDiskCandidate {
	return PhysicalDiskCandidate{
		DiskNumber: 2,
		Device: PhysicalDevice{
			Name: "PhysicalDrive2", DeviceInstanceID: "windows:physicaldrive:2",
			StableID:       "sha256:" + strings.Repeat("a", 64),
			IdentitySource: "serial", CapacityBytes: 1 << 40,
		},
		Vendor: "Vendor", Model: "SSD", BusType: 17,
		IdentityVerified: true, PhysicalBusSupported: true,
	}
}

func selectionTestEnumeration() PhysicalDiskEnumeration {
	return PhysicalDiskEnumeration{
		CollectionStatus: CollectionOK,
		Disks:            []PhysicalDiskCandidate{selectionTestCandidate()},
		Findings:         []Finding{},
	}
}

func TestSelectPhysicalDiskCandidateRequiresCompleteEnumeration(t *testing.T) {
	report := selectionTestEnumeration()
	report.CollectionStatus = CollectionPartial
	if _, err := SelectPhysicalDiskCandidate(report, selectionTestCandidate().Device.StableID); !errors.Is(err, ErrPhysicalDiskEnumerationIncomplete) {
		t.Fatalf("error = %v, want incomplete enumeration", err)
	}
}

func TestSelectPhysicalDiskCandidateRequiresUniqueVerifiedIdentity(t *testing.T) {
	report := selectionTestEnumeration()
	selected, err := SelectPhysicalDiskCandidate(report, selectionTestCandidate().Device.StableID)
	if err != nil {
		t.Fatal(err)
	}
	if selected.DiskNumber != 2 || selected.Device.StableID != selectionTestCandidate().Device.StableID {
		t.Fatalf("unexpected selected candidate: %+v", selected)
	}

	duplicate := selected
	duplicate.DiskNumber = 3
	report.Disks = append(report.Disks, duplicate)
	if _, err := SelectPhysicalDiskCandidate(report, selected.Device.StableID); !errors.Is(err, ErrPhysicalDiskSelectionAmbiguous) {
		t.Fatalf("error = %v, want ambiguous selection", err)
	}

	report = selectionTestEnumeration()
	report.Disks[0].IdentityVerified = false
	if _, err := SelectPhysicalDiskCandidate(report, selected.Device.StableID); !errors.Is(err, ErrPhysicalDiskSelectionUnverified) {
		t.Fatalf("error = %v, want unverified selection", err)
	}
}

func TestSelectPhysicalDiskCandidateRejectsMissingOrMalformedFingerprint(t *testing.T) {
	report := selectionTestEnumeration()
	if _, err := SelectPhysicalDiskCandidate(report, "sha256:"+strings.Repeat("b", 64)); !errors.Is(err, ErrPhysicalDiskSelectionNotFound) {
		t.Fatalf("error = %v, want not found", err)
	}
	if _, err := SelectPhysicalDiskCandidate(report, "sha256:BAD"); !errors.Is(err, ErrInvalidPhysicalDiskFingerprint) {
		t.Fatalf("error = %v, want invalid fingerprint", err)
	}
}

func TestDiskSelectionMatchesInventoryRequiresSameReadOnlyDevice(t *testing.T) {
	candidate := selectionTestCandidate()
	report := PhysicalDiskPartitionInventory{
		Device:                candidate.Device,
		BusType:               candidate.BusType,
		DiskSizeBytes:         candidate.Device.CapacityBytes,
		CollectionStatus:      CollectionOK,
		IdentityVerified:      true,
		PhysicalBusSupported:  true,
		ReadOnlyHandle:        true,
		ExclusiveAccessProven: false,
		MutationsApplied:      false,
	}
	if !DiskSelectionMatchesInventory(candidate, report) {
		t.Fatal("matching read-only inventory was rejected")
	}
	report.Device.StableID = "sha256:" + strings.Repeat("b", 64)
	if DiskSelectionMatchesInventory(candidate, report) {
		t.Fatal("changed physical identity was accepted")
	}
}
