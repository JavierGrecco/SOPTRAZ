package diskinventory

import "testing"

func testPhysicalDiskCandidate(number uint32, stableID string) PhysicalDiskCandidate {
	return PhysicalDiskCandidate{
		DiskNumber: number,
		Device: PhysicalDevice{
			Name: "PhysicalDrive", DeviceInstanceID: "windows:physicaldrive",
			StableID: stableID, IdentitySource: "vpd83", CapacityBytes: 1 << 40,
		},
		Vendor: "Vendor", Model: "Model", BusType: 17,
		IdentityVerified: true, PhysicalBusSupported: true,
	}
}

func TestMergePhysicalDiskCandidateDeduplicatesMatchingInterfacePaths(t *testing.T) {
	report := newPhysicalDiskEnumeration()
	candidate := testPhysicalDiskCandidate(0, "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	mergePhysicalDiskCandidate(&report, candidate)
	mergePhysicalDiskCandidate(&report, candidate)
	if len(report.Disks) != 1 || report.CollectionStatus != CollectionOK || len(report.Findings) != 0 {
		t.Fatalf("matching interface paths were not deduplicated: %#v", report)
	}
}

func TestMergePhysicalDiskCandidateBlocksConflictingDiskNumber(t *testing.T) {
	report := newPhysicalDiskEnumeration()
	first := testPhysicalDiskCandidate(3, "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	second := testPhysicalDiskCandidate(3, "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")
	mergePhysicalDiskCandidate(&report, first)
	mergePhysicalDiskCandidate(&report, second)
	if len(report.Disks) != 1 || report.CollectionStatus != CollectionPartial ||
		len(report.Findings) != 1 || report.Findings[0].Code != "windows_disk_number_conflicting_interfaces" {
		t.Fatalf("conflicting disk mapping was not blocked: %#v", report)
	}
}

func TestMergePhysicalDiskCandidateBlocksDuplicateStableIdentityAcrossNumbers(t *testing.T) {
	report := newPhysicalDiskEnumeration()
	stableID := "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	mergePhysicalDiskCandidate(&report, testPhysicalDiskCandidate(1, stableID))
	mergePhysicalDiskCandidate(&report, testPhysicalDiskCandidate(2, stableID))
	if len(report.Disks) != 2 || report.CollectionStatus != CollectionPartial ||
		len(report.Findings) != 1 || report.Findings[0].Code != "windows_duplicate_physical_identity" {
		t.Fatalf("duplicate identity was not preserved and blocked: %#v", report)
	}
}

func TestMergePhysicalDiskCandidateSortsOnlyAtFinalization(t *testing.T) {
	report := newPhysicalDiskEnumeration()
	for _, candidate := range []PhysicalDiskCandidate{
		testPhysicalDiskCandidate(8, "sha256:8888888888888888888888888888888888888888888888888888888888888888"),
		testPhysicalDiskCandidate(2, "sha256:2222222222222222222222222222222222222222222222222222222222222222"),
		testPhysicalDiskCandidate(5, "sha256:5555555555555555555555555555555555555555555555555555555555555555"),
	} {
		mergePhysicalDiskCandidate(&report, candidate)
	}
	sortPhysicalDiskCandidates(report.Disks)
	if report.Disks[0].DiskNumber != 2 || report.Disks[1].DiskNumber != 5 || report.Disks[2].DiskNumber != 8 {
		t.Fatalf("disks were not sorted by transient number: %#v", report.Disks)
	}
}

func TestMergePhysicalDiskCandidateRetainsUnverifiedIdentityWithoutPromoting(t *testing.T) {
	report := newPhysicalDiskEnumeration()
	candidate := testPhysicalDiskCandidate(4, "")
	candidate.IdentityVerified = false
	candidate.Device.IdentitySource = "unknown"
	mergePhysicalDiskCandidate(&report, candidate)
	if len(report.Disks) != 1 || report.CollectionStatus != CollectionOK {
		t.Fatalf("diagnostic evidence should be retained pending provider finding: %#v", report)
	}
}
