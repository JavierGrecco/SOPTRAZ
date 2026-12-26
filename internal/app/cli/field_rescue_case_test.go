package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/uefiboot"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsoffline"
)

const fieldRescueOtherFingerprint = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

type fieldRescueTestFirmwareSource struct{}

func (fieldRescueTestFirmwareSource) FirmwareType(context.Context) (string, error) {
	return uefiboot.FirmwareBIOS, nil
}

func (fieldRescueTestFirmwareSource) ReadVariable(context.Context, string) ([]byte, error) {
	return nil, uefiboot.ErrVariableNotFound
}

type fieldRescueTestOfflineSource struct {
	snapshot windowsoffline.Snapshot
	err      error
}

func (source fieldRescueTestOfflineSource) Snapshot(context.Context) (windowsoffline.Snapshot, error) {
	return source.snapshot, source.err
}

func TestFieldRescueCaseEmitsPartialVersionedJSONAndKeepsMissingEvidenceExplicit(t *testing.T) {
	enumeration := validSelectionEnumeration()
	inventory := validPhysicalDiskPartitionInventory()
	var stdout, stderr bytes.Buffer
	code := runFieldRescueCaseWithProviders(
		[]string{
			"field-rescue-case", "--select",
			"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "--json",
		},
		&stdout, &stderr,
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			return enumeration, nil
		},
		func(_ context.Context, number uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
			if number != 2 {
				t.Fatalf("inspected disk number %d, want selected physical disk 2", number)
			}
			return inventory, nil
		},
		fieldRescueTestFirmwareSource{},
		fieldRescueTestOfflineSource{err: windowsoffline.ErrUnsupported},
	)
	if code != 0 {
		t.Fatalf("field-rescue-case failed: code=%d stderr=%q", code, stderr.String())
	}
	var report map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("invalid case JSON: %v", err)
	}
	if report["schema_version"] != "1.0.0" || report["report_type"] != "soptraz-field-rescue-case" ||
		report["coverage_status"] != "partial" {
		t.Fatalf("unexpected case envelope: %#v", report)
	}
	target, ok := report["target"].(map[string]any)
	if !ok || target["stable_id"] != enumeration.Disks[0].Device.StableID ||
		target["partition_scheme"] != diskinventory.PartitionSchemeGPT {
		t.Fatalf("target was not bound to the selected physical disk: %#v", report["target"])
	}
	sections, ok := report["sections"].(map[string]any)
	if !ok {
		t.Fatalf("case sections missing: %#v", report["sections"])
	}
	ntfs, ok := sections["ntfs"].(map[string]any)
	if !ok || ntfs["status"] != "not_collected" {
		t.Fatalf("NTFS absence was not preserved as not_collected: %#v", sections["ntfs"])
	}
	offline, ok := sections["windows_offline"].(map[string]any)
	if !ok || offline["status"] != windowsoffline.StatusUnsupported {
		t.Fatalf("unsupported offline source was not explicit: %#v", sections["windows_offline"])
	}
	registry, ok := offline["registry_metadata"].([]any)
	if !ok || len(registry) != 0 {
		t.Fatalf("Registry metadata should be empty without a correlated installation: %#v", sections["windows_offline"])
	}
	safety, ok := report["safety"].(map[string]any)
	if !ok || safety["case_collection_performed_disk_io"] != true ||
		safety["case_export_performed_disk_writes"] != false ||
		safety["physical_read_only_proven"] != false ||
		safety["exclusive_access_proven"] != false {
		t.Fatalf("case made unsafe guarantees or hid collection I/O: %#v", report["safety"])
	}
}

func TestFieldRescueCaseRejectsIncompleteEnumerationBeforeDiskInspection(t *testing.T) {
	enumeration := validSelectionEnumeration()
	enumeration.CollectionStatus = diskinventory.CollectionPartial
	inspected := false
	var stdout, stderr bytes.Buffer
	code := runFieldRescueCaseWithProviders(
		[]string{
			"field-rescue-case", "--select",
			"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "--json",
		},
		&stdout, &stderr,
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			return enumeration, nil
		},
		func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
			inspected = true
			return validPhysicalDiskPartitionInventory(), nil
		},
		fieldRescueTestFirmwareSource{},
		fieldRescueTestOfflineSource{err: windowsoffline.ErrUnsupported},
	)
	if code != 1 || inspected || !strings.Contains(stderr.String(), "cobertura incompleta") {
		t.Fatalf("incomplete inventory must prevent disk access: code=%d inspected=%t stderr=%q", code, inspected, stderr.String())
	}
}

func TestFieldRescueCaseRejectsUnknownAndDuplicateArguments(t *testing.T) {
	for _, args := range [][]string{
		{"field-rescue-case", "--select", "PhysicalDrive2", "--json"},
		{"field-rescue-case", "--select", "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "--select", "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},
		{"field-rescue-case", "--select", "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "--unexpected"},
	} {
		var stdout, stderr bytes.Buffer
		code := runFieldRescueCaseWithProviders(
			args, &stdout, &stderr,
			func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
				return validSelectionEnumeration(), nil
			},
			func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
				return validPhysicalDiskPartitionInventory(), nil
			},
			fieldRescueTestFirmwareSource{},
			fieldRescueTestOfflineSource{err: errors.New("not reached")},
		)
		if code != 2 {
			t.Fatalf("invalid arguments should return 2: args=%q code=%d stderr=%q", args, code, stderr.String())
		}
	}
}

func TestFieldRescuePartitionForExtentRequiresExactByteAndLBARange(t *testing.T) {
	inventory := validPhysicalDiskPartitionInventory()
	partition := inventory.PartitionTable.Partitions[0]
	extent := diskinventory.WindowsVolumeBackingExtent{
		DiskFingerprint:        inventory.Device.StableID,
		PartitionScheme:        inventory.PartitionTable.Scheme,
		LogicalSectorSizeBytes: inventory.LogicalSectorSizeBytes,
		PartitionNumber:        partition.Number,
		PartitionFirstLBA:      partition.FirstLBA,
		PartitionLastLBA:       partition.LastLBA,
		StartingOffset:         partition.FirstLBA * uint64(inventory.LogicalSectorSizeBytes),
		ExtentLength:           partition.SizeBytes,
	}
	if found, ok := fieldRescuePartitionForExtent(extent, inventory); !ok || found.Number != partition.Number {
		t.Fatalf("exact partition extent did not resolve: found=%#v ok=%t", found, ok)
	}
	extent.ExtentLength--
	if _, ok := fieldRescuePartitionForExtent(extent, inventory); ok {
		t.Fatal("extent with a mismatched byte length was accepted")
	}
	extent.ExtentLength = partition.SizeBytes
	extent.PartitionLastLBA--
	if _, ok := fieldRescuePartitionForExtent(extent, inventory); ok {
		t.Fatal("extent with a mismatched LBA boundary was accepted")
	}
}

func TestFieldRescueDoesNotScanSpannedNTFSVolumeAsStandalonePartitions(t *testing.T) {
	enumeration := validSelectionEnumeration()
	selected := enumeration.Disks[0]
	inventory := validPhysicalDiskPartitionInventory()
	partition := inventory.PartitionTable.Partitions[0]
	extent := diskinventory.WindowsVolumeBackingExtent{
		Index:                  0,
		DiskNumber:             selected.DiskNumber,
		StartingOffset:         partition.FirstLBA * uint64(inventory.LogicalSectorSizeBytes),
		ExtentLength:           partition.SizeBytes,
		Status:                 diskinventory.WindowsVolumeExtentMatchedUnique,
		DiskFingerprint:        selected.Device.StableID,
		PartitionScheme:        inventory.PartitionTable.Scheme,
		LogicalSectorSizeBytes: inventory.LogicalSectorSizeBytes,
		PartitionNumber:        partition.Number,
		PartitionFirstLBA:      partition.FirstLBA,
		PartitionLastLBA:       partition.LastLBA,
	}
	volumeRef := "Volume{test}"
	secondExtent := diskinventory.WindowsVolumeBackingExtent{
		Index: 1, DiskNumber: 3, StartingOffset: 1 << 20, ExtentLength: 1 << 20,
		Status:                 diskinventory.WindowsVolumeExtentMatchedUnique,
		DiskFingerprint:        fieldRescueOtherFingerprint,
		PartitionScheme:        diskinventory.PartitionSchemeGPT,
		LogicalSectorSizeBytes: 512,
		PartitionNumber:        1, PartitionFirstLBA: 2048, PartitionLastLBA: 4095,
	}
	backing := diskinventory.WindowsVolumeBackingReport{
		SchemaVersion:          diskinventory.WindowsVolumeBackingSchemaVersion,
		GeneratedAt:            time.Unix(1, 0).UTC(),
		VolumeRef:              volumeRef,
		Status:                 diskinventory.WindowsVolumeBackingCorrelated,
		EnumerationStatus:      diskinventory.CollectionOK,
		DisksInspected:         2,
		Extents:                []diskinventory.WindowsVolumeBackingExtent{extent, secondExtent},
		CoverageComplete:       true,
		MutationsApplied:       false,
		DiskWritesEnabled:      false,
		PhysicalReadOnlyProven: false,
		ExclusiveAccessProven:  false,
		ToolsInvoked:           false,
		Findings:               []diskinventory.Finding{},
	}
	rawBacking, err := json.Marshal(backing)
	if err != nil {
		t.Fatalf("marshal test backing: %v", err)
	}
	volume := windowsoffline.Volume{Ref: volumeRef, FileSystem: "NTFS", PhysicalBacking: rawBacking}
	installation := windowsoffline.Installation{ID: "win-test", VolumeRef: volumeRef}
	multiExtentReport := windowsoffline.Report{
		Status:        windowsoffline.StatusAvailable,
		Volumes:       []windowsoffline.Volume{volume},
		Installations: []windowsoffline.Installation{installation},
	}
	if got := fieldRescueCorrelatedWindowsInstallations(multiExtentReport, selected, inventory); len(got) != 0 {
		t.Fatalf("multi-extent Windows volume must not be presented as fully correlated to one target disk: %#v", got)
	}
	singleBacking := backing
	singleBacking.DisksInspected = 1
	singleBacking.Extents = []diskinventory.WindowsVolumeBackingExtent{extent}
	singleRawBacking, err := json.Marshal(singleBacking)
	if err != nil {
		t.Fatalf("marshal single-extent backing: %v", err)
	}
	singleVolume := windowsoffline.Volume{Ref: volumeRef, FileSystem: "NTFS", PhysicalBacking: singleRawBacking}
	singleExtentReport := windowsoffline.Report{
		Status:        windowsoffline.StatusAvailable,
		Volumes:       []windowsoffline.Volume{singleVolume},
		Installations: []windowsoffline.Installation{installation},
	}
	if got := fieldRescueCorrelatedWindowsInstallations(singleExtentReport, selected, inventory); len(got) != 1 {
		t.Fatalf("single exact physical extent should correlate: %#v", got)
	}
	installations := []map[string]any{{
		"installation":   installation,
		"volume":         volume,
		"backing":        backing,
		"target_extents": []diskinventory.WindowsVolumeBackingExtent{extent},
	}}
	reports, status, correlated, mutations, diskWrites := fieldRescueCollectNTFSEvidence(
		context.Background(), installations, selected, inventory,
	)
	if status != "partial" || correlated != 0 || mutations || diskWrites || len(reports) != 1 {
		t.Fatalf("spanned volume should be retained without standalone NTFS scanning: status=%s correlated=%d mutations=%t diskWrites=%t reports=%#v",
			status, correlated, mutations, diskWrites, reports)
	}
	if reports[0]["status"] != "not_collected" {
		t.Fatalf("spanned volume status = %#v, want not_collected", reports[0])
	}
	registryReports, registryStatus, registryLinks, registryMutations, registryWrites, registryTools :=
		fieldRescueCollectRegistryMetadata(context.Background(), nil, installations, selected, inventory)
	if registryStatus != "not_collected" || registryLinks != 0 ||
		registryMutations || registryWrites || registryTools || len(registryReports) != 1 ||
		registryReports[0]["status"] != "not_collected" {
		t.Fatalf("spanned volume must not trigger Registry acquisition or target correlation: status=%s links=%d reports=%#v",
			registryStatus, registryLinks, registryReports)
	}
}

func TestFieldRescueRegistryMetadataRemainsUncollectedWithoutInstallations(t *testing.T) {
	reports, status, linked, mutations, diskWrites, toolsInvoked := fieldRescueCollectRegistryMetadata(
		context.Background(), nil, nil, diskinventory.PhysicalDiskCandidate{},
		diskinventory.PhysicalDiskPartitionInventory{},
	)
	if len(reports) != 0 || status != "not_collected" || linked != 0 ||
		mutations || diskWrites || toolsInvoked {
		t.Fatalf("empty installation set should perform no Registry work: reports=%#v status=%s linked=%d", reports, status, linked)
	}
}
