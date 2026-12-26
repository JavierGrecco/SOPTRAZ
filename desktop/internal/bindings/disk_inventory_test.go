package bindings

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/ntfsread"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/partitionplan"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func physicalDiskTestEnumeration() diskinventory.PhysicalDiskEnumeration {
	return diskinventory.PhysicalDiskEnumeration{
		CollectionStatus: diskinventory.CollectionOK,
		Disks: []diskinventory.PhysicalDiskCandidate{{
			DiskNumber: 2,
			Device: diskinventory.PhysicalDevice{
				Name: "PhysicalDrive2", DeviceInstanceID: "windows:physicaldrive:2",
				StableID:       "sha256:" + strings.Repeat("a", 64),
				IdentitySource: "serial", CapacityBytes: 1 << 40,
			},
			Vendor: "Vendor", Model: "SSD", BusType: 17,
			IdentityVerified: true, PhysicalBusSupported: true,
		}},
		Findings: []diskinventory.Finding{},
	}
}

func physicalDiskTestInventory() diskinventory.PhysicalDiskPartitionInventory {
	candidate := physicalDiskTestEnumeration().Disks[0]
	return diskinventory.PhysicalDiskPartitionInventory{
		Device:                  candidate.Device,
		BusType:                 candidate.BusType,
		LogicalSectorSizeBytes:  512,
		PhysicalSectorSizeBytes: 4096,
		DiskSizeBytes:           candidate.Device.CapacityBytes,
		PartitionTable: diskinventory.PartitionTable{
			Scheme:                 diskinventory.PartitionSchemeGPT,
			Status:                 diskinventory.PartitionTableValid,
			Integrity:              diskinventory.PartitionIntegrityGPTBothCopies,
			LogicalSectorSizeBytes: 512,
			DiskSizeBytes:          candidate.Device.CapacityBytes,
			Partitions: []diskinventory.PartitionTableEntry{{
				Number:     1,
				TypeGUID:   "EBD0A0A2-B9E5-4433-87C0-68B6B72699C7",
				UniqueGUID: "04030201-0605-0807-090a-0b0c0d0e0f10",
				FirstLBA:   2048,
				LastLBA:    4095,
				SizeBytes:  1 << 20,
			}},
			Findings: []diskinventory.Finding{},
		},
		CollectionStatus:      diskinventory.CollectionOK,
		IdentityVerified:      true,
		PhysicalBusSupported:  true,
		ReadOnlyHandle:        true,
		ExclusiveAccessProven: false,
		MutationsApplied:      false,
		Findings:              []diskinventory.Finding{},
	}
}

func physicalDiskPartitionPlanTestInventory() diskinventory.PhysicalDiskPartitionInventory {
	inventory := physicalDiskTestInventory()
	inventory.PartitionTable.DiskGUID = "11111111-2222-3333-4444-555555555555"
	inventory.PartitionTable.TotalSectors = inventory.DiskSizeBytes / uint64(inventory.LogicalSectorSizeBytes)
	inventory.PartitionTable.BackupEntriesChecked = true
	inventory.PartitionTable.BackupEntriesMatch = true
	inventory.PartitionTable.Partitions[0].FirstLBA = 2048
	inventory.PartitionTable.Partitions[0].LastLBA = 534527
	inventory.PartitionTable.Partitions[0].SizeBytes = (534527 - 2048 + 1) * uint64(inventory.LogicalSectorSizeBytes)
	inventory.PartitionTable.Partitions = append(inventory.PartitionTable.Partitions, diskinventory.PartitionTableEntry{
		Number: 2, TypeGUID: "ebd0a0a2-b9e5-4433-87c0-68b6b72699c7",
		UniqueGUID: "bbbbbbbb-cccc-dddd-eeee-ffffffffffff",
		FirstLBA:   600000, LastLBA: 700000,
		SizeBytes: (700000 - 600000 + 1) * uint64(inventory.LogicalSectorSizeBytes),
	})
	return inventory
}

func startPhysicalDiskBinding(t *testing.T,
	enumerate func(context.Context) (diskinventory.PhysicalDiskEnumeration, error),
	inspect func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error),
) *DiskInventoryBinding {
	t.Helper()
	binding := NewDiskInventoryBindingWithProviders(enumerate, inspect)
	if err := binding.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	return binding
}

// testEncodeGPTGUID converts the canonical GUID fields to GPT's on-disk
// little-endian representation.
func testEncodeGPTGUID(value string) []byte {
	parts := strings.Split(value, "-")
	if len(parts) != 5 {
		panic("invalid GPT fixture GUID")
	}
	first, err := strconv.ParseUint(parts[0], 16, 32)
	if err != nil {
		panic(err)
	}
	second, err := strconv.ParseUint(parts[1], 16, 16)
	if err != nil {
		panic(err)
	}
	third, err := strconv.ParseUint(parts[2], 16, 16)
	if err != nil {
		panic(err)
	}
	tail, err := hex.DecodeString(parts[3] + parts[4])
	if err != nil || len(tail) != 8 {
		panic("invalid GPT fixture GUID tail")
	}
	encoded := make([]byte, 16)
	binary.LittleEndian.PutUint32(encoded[0:4], uint32(first))
	binary.LittleEndian.PutUint16(encoded[4:6], uint16(second))
	binary.LittleEndian.PutUint16(encoded[6:8], uint16(third))
	copy(encoded[8:16], tail)
	return encoded
}

func testBuildGPTHeader(current, backup, entries, firstUsable, lastUsable uint64, entriesCRC uint32) []byte {
	header := make([]byte, 512)
	copy(header[:8], []byte("EFI PART"))
	binary.LittleEndian.PutUint32(header[8:12], 0x00010000)
	binary.LittleEndian.PutUint32(header[12:16], 92)
	binary.LittleEndian.PutUint64(header[24:32], current)
	binary.LittleEndian.PutUint64(header[32:40], backup)
	binary.LittleEndian.PutUint64(header[40:48], firstUsable)
	binary.LittleEndian.PutUint64(header[48:56], lastUsable)
	copy(header[56:72], testEncodeGPTGUID("11111111-2222-3333-4444-555555555555"))
	binary.LittleEndian.PutUint64(header[72:80], entries)
	binary.LittleEndian.PutUint32(header[80:84], 8)
	binary.LittleEndian.PutUint32(header[84:88], 128)
	binary.LittleEndian.PutUint32(header[88:92], entriesCRC)
	binary.LittleEndian.PutUint32(header[16:20], crc32.ChecksumIEEE(header[:92]))
	return header
}

func testGPTMetadataBackupArchive(t *testing.T, stableID string) diskinventory.GPTMetadataBackup {
	t.Helper()
	manifest := diskinventory.GPTMetadataBackupManifest{
		SchemaVersion:         diskinventory.GPTMetadataBackupSchemaVersion,
		CapturedAt:            time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC),
		Purpose:               "gpt_metadata_preservation",
		SourceStableID:        stableID,
		DiskGUID:              "11111111-2222-3333-4444-555555555555",
		DiskSizeBytes:         100 * 512,
		LogicalSectorSize:     512,
		PhysicalSectorSize:    4096,
		BusType:               17,
		PartitionCount:        1,
		GPTIntegrity:          diskinventory.PartitionIntegrityGPTBothCopies,
		FirstUsableLBA:        34,
		LastUsableLBA:         96,
		PrimaryEntriesLBA:     2,
		BackupEntriesLBA:      97,
		GPTEntryCount:         8,
		GPTEntrySize:          128,
		ReadOnlySource:        true,
		ExclusiveAccessProven: false,
		MutationsApplied:      false,
		RestoreEnabled:        false,
		DiskWritesEnabled:     false,
		ScopeNote:             "Test backup only. No restore or disk writes.",
		Regions:               []diskinventory.GPTMetadataBackupRegion{},
	}
	regionSpec := []struct {
		name, path string
		start      uint64
		sectors    uint64
		valid      uint64
		seed       byte
	}{
		{"protective_mbr", "raw/protective-mbr.bin", 0, 1, 512, 1},
		{"primary_header", "raw/gpt-primary-header.bin", 1, 1, 512, 2},
		{"primary_entries", "raw/gpt-primary-entries.bin", 2, 2, 1024, 3},
		{"backup_entries", "raw/gpt-backup-entries.bin", 97, 2, 1024, 4},
		{"backup_header", "raw/gpt-backup-header.bin", 99, 1, 512, 5},
	}
	payloads := make(map[string][]byte, len(regionSpec))
	protectiveMBR := make([]byte, 512)
	protectiveMBR[446+4] = 0xEE
	binary.LittleEndian.PutUint32(protectiveMBR[446+8:446+12], 1)
	binary.LittleEndian.PutUint32(protectiveMBR[446+12:446+16], 99)
	protectiveMBR[510], protectiveMBR[511] = 0x55, 0xAA

	entries := make([]byte, 8*128)
	copy(entries[0:16], testEncodeGPTGUID("ebd0a0a2-b9e5-4433-87c0-68b6b72699c7"))
	copy(entries[16:32], testEncodeGPTGUID("bbbbbbbb-cccc-dddd-eeee-ffffffffffff"))
	binary.LittleEndian.PutUint64(entries[32:40], 34)
	binary.LittleEndian.PutUint64(entries[40:48], 40)
	entriesCRC := crc32.ChecksumIEEE(entries)

	primaryHeader := testBuildGPTHeader(1, 99, 2, 34, 96, entriesCRC)
	backupHeader := testBuildGPTHeader(99, 1, 97, 34, 96, entriesCRC)
	rawRegions := map[string][]byte{
		"protective_mbr":  protectiveMBR,
		"primary_header":  primaryHeader,
		"primary_entries": append([]byte(nil), entries...),
		"backup_entries":  append([]byte(nil), entries...),
		"backup_header":   backupHeader,
	}
	for _, spec := range regionSpec {
		raw := rawRegions[spec.name]
		digest := sha256.Sum256(raw)
		manifest.Regions = append(manifest.Regions, diskinventory.GPTMetadataBackupRegion{
			Name: spec.name, ArchivePath: spec.path, StartLBA: spec.start,
			SectorCount: spec.sectors, ValidBytes: spec.valid,
			CapturedBytes: uint64(len(raw)), SHA256: hex.EncodeToString(digest[:]),
		})
		payloads[spec.path] = raw
	}
	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	add := func(name string, raw []byte) {
		t.Helper()
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write(raw); err != nil {
			t.Fatal(err)
		}
	}
	add("manifest.json", manifestBytes)
	for _, spec := range regionSpec {
		add(spec.path, payloads[spec.path])
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	archive := append([]byte(nil), buffer.Bytes()...)
	digest := sha256.Sum256(archive)
	backup := diskinventory.GPTMetadataBackup{
		Manifest: manifest, Archive: archive,
		ArchiveBytes: uint64(len(archive)), ArchiveSHA256: hex.EncodeToString(digest[:]),
	}
	if err := diskinventory.ValidateGPTMetadataBackup(backup); err != nil {
		t.Fatalf("test GPT archive is invalid: %v", err)
	}
	return backup
}

func TestExportPhysicalDiskGPTMetadataBackupVerifiesDifferentDiskAndReadback(t *testing.T) {
	stableID := "sha256:" + strings.Repeat("a", 64)
	backup := testGPTMetadataBackupArchive(t, stableID)
	directory := t.TempDir()
	destination := filepath.Join(directory, "SOPTRAZ-GPT-METADATA.zip")
	verifyCalls := 0
	captureCalls := 0
	binding := startPhysicalDiskBinding(
		t,
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			return physicalDiskTestEnumeration(), nil
		},
		func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
			return physicalDiskTestInventory(), nil
		},
	)
	binding.captureGPTBackup = func(_ context.Context, candidate diskinventory.PhysicalDiskCandidate) (diskinventory.GPTMetadataBackup, error) {
		captureCalls++
		if candidate.Device.StableID != stableID || candidate.DiskNumber != 2 {
			t.Fatalf("unexpected source candidate: %#v", candidate)
		}
		return backup, nil
	}
	binding.chooseNTFSExportPath = func(filename string) (string, error) {
		if !strings.Contains(filename, stableID[len(stableID)-12:]) {
			t.Fatalf("backup filename omits disk fingerprint suffix: %q", filename)
		}
		return destination, nil
	}
	// The closure intentionally compares the supplied directory to the path
	// chosen above, rather than trusting any path from the caller.
	binding.verifyExportDestination = func(_ context.Context, source, suppliedDirectory string) error {
		verifyCalls++
		if source != stableID || suppliedDirectory != directory {
			t.Fatalf("unexpected destination verification arguments: %q %q", source, suppliedDirectory)
		}
		return nil
	}

	result, err := binding.ExportPhysicalDiskGPTMetadataBackup(stableID)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "completed" || result.DestinationPath != destination ||
		!result.DestinationVerifiedDifferentDisk || result.RestoreEnabled || result.DiskWritesEnabled ||
		result.ArchiveSHA256 != backup.ArchiveSHA256 || result.ArchiveBytes != backup.ArchiveBytes ||
		verifyCalls != 2 || captureCalls != 1 {
		t.Fatalf("unexpected GPT backup export result: %#v verify=%d capture=%d", result, verifyCalls, captureCalls)
	}
	readBack, err := os.ReadFile(destination)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(readBack, backup.Archive) {
		t.Fatal("exported file does not match the validated archive bytes")
	}
	info, err := os.Stat(destination)
	if err != nil {
		t.Fatal(err)
	}
	if !info.Mode().IsRegular() {
		t.Fatalf("backup destination is not a regular file: %v", info.Mode())
	}
}

func TestExportPhysicalDiskGPTMetadataBackupRemovesFileWhenPostCheckFails(t *testing.T) {
	stableID := "sha256:" + strings.Repeat("a", 64)
	backup := testGPTMetadataBackupArchive(t, stableID)
	directory := t.TempDir()
	destination := filepath.Join(directory, "backup.zip")
	verifyCalls := 0
	binding := startPhysicalDiskBinding(
		t,
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			return physicalDiskTestEnumeration(), nil
		},
		func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
			return physicalDiskTestInventory(), nil
		},
	)
	binding.captureGPTBackup = func(context.Context, diskinventory.PhysicalDiskCandidate) (diskinventory.GPTMetadataBackup, error) {
		return backup, nil
	}
	binding.chooseNTFSExportPath = func(string) (string, error) { return destination, nil }
	binding.verifyExportDestination = func(context.Context, string, string) error {
		verifyCalls++
		if verifyCalls == 2 {
			return ErrNTFSExportDestinationUnverified
		}
		return nil
	}
	if _, err := binding.ExportPhysicalDiskGPTMetadataBackup(stableID); err == nil {
		t.Fatal("post-write destination verification failure was accepted")
	}
	if _, err := os.Stat(destination); !os.IsNotExist(err) {
		t.Fatalf("partial file was not removed after destination verification failure: %v", err)
	}
}

func TestExportPhysicalDiskGPTMetadataBackupNeverOverwritesExistingFile(t *testing.T) {
	stableID := "sha256:" + strings.Repeat("a", 64)
	backup := testGPTMetadataBackupArchive(t, stableID)
	directory := t.TempDir()
	destination := filepath.Join(directory, "backup.zip")
	original := []byte("existing technician data")
	if err := os.WriteFile(destination, original, 0o600); err != nil {
		t.Fatal(err)
	}
	binding := startPhysicalDiskBinding(
		t,
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			return physicalDiskTestEnumeration(), nil
		},
		func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
			return physicalDiskTestInventory(), nil
		},
	)
	binding.captureGPTBackup = func(context.Context, diskinventory.PhysicalDiskCandidate) (diskinventory.GPTMetadataBackup, error) {
		return backup, nil
	}
	binding.chooseNTFSExportPath = func(string) (string, error) { return destination, nil }
	binding.verifyExportDestination = func(context.Context, string, string) error { return nil }
	if _, err := binding.ExportPhysicalDiskGPTMetadataBackup(stableID); err == nil {
		t.Fatal("existing destination was overwritten")
	}
	readBack, err := os.ReadFile(destination)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(readBack, original) {
		t.Fatal("preexisting destination contents changed")
	}
}
func TestDiskInventoryBindingRequiresStartup(t *testing.T) {
	binding := NewDiskInventoryBinding()
	if _, err := binding.GetPhysicalDiskEnumeration(); err != ErrBindingNotStarted {
		t.Fatalf("enumeration error = %v", err)
	}
	if _, err := binding.InspectPhysicalDiskPartitionsByIdentity("sha256:" + strings.Repeat("a", 64)); err != ErrBindingNotStarted {
		t.Fatalf("inspection error = %v", err)
	}
}

func TestDiskInventoryBindingEnumeratesAndInspectsReadOnly(t *testing.T) {
	inspectedNumber := uint32(0)
	enumerate := func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
		return physicalDiskTestEnumeration(), nil
	}
	inspect := func(_ context.Context, number uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
		inspectedNumber = number
		return physicalDiskTestInventory(), nil
	}
	binding := startPhysicalDiskBinding(t, enumerate, inspect)
	report, err := binding.GetPhysicalDiskEnumeration()
	if err != nil || report.CollectionStatus != diskinventory.CollectionOK || len(report.Disks) != 1 {
		t.Fatalf("enumeration=%+v error=%v", report, err)
	}
	partitionReport, err := binding.InspectPhysicalDiskPartitionsByIdentity("sha256:" + strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	if inspectedNumber != 2 || partitionReport.CollectionStatus != diskinventory.CollectionOK ||
		!partitionReport.ReadOnlyHandle || partitionReport.MutationsApplied ||
		partitionReport.ExclusiveAccessProven {
		t.Fatalf("unexpected partition result: number=%d report=%+v", inspectedNumber, partitionReport)
	}
}

func TestDiskInventoryBindingPartitionPlanRequiresStartup(t *testing.T) {
	binding := NewDiskInventoryBinding()
	if _, err := binding.PreviewPhysicalDiskPartitionPlan(
		"sha256:"+strings.Repeat("a", 64), 536576, 16<<20, partitionplan.TypeWindowsData,
	); err != ErrBindingNotStarted {
		t.Fatalf("partition plan error = %v", err)
	}
}

func TestDiskInventoryBindingBuildsReadOnlyPartitionPlan(t *testing.T) {
	inspectedNumber := uint32(0)
	binding := startPhysicalDiskBinding(
		t,
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			return physicalDiskTestEnumeration(), nil
		},
		func(_ context.Context, number uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
			inspectedNumber = number
			return physicalDiskPartitionPlanTestInventory(), nil
		},
	)
	plan, err := binding.PreviewPhysicalDiskPartitionPlan(
		"sha256:"+strings.Repeat("a", 64), 536576, 16<<20, partitionplan.TypeWindowsData,
	)
	if err != nil {
		t.Fatal(err)
	}
	if inspectedNumber != 2 || plan.Status != partitionplan.StatusReview ||
		plan.PlannedPartition == nil || plan.FreeGap == nil ||
		plan.PlannedPartition.FirstLBA != 536576 ||
		plan.PlannedPartition.LastLBA != 569343 ||
		plan.PlannedPartition.EntrySlotAssigned ||
		plan.PlannedPartition.FilesystemState != "not_created" ||
		plan.ExecutionEnabled || plan.DiskWritesEnabled || plan.MutationsApplied ||
		plan.ExclusiveAccessProven {
		t.Fatalf("unexpected partition preview: inspected=%d plan=%+v", inspectedNumber, plan)
	}
}

func TestDiskInventoryBindingPartitionPlanBlocksRevalidationMismatch(t *testing.T) {
	binding := startPhysicalDiskBinding(
		t,
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			return physicalDiskTestEnumeration(), nil
		},
		func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
			inventory := physicalDiskPartitionPlanTestInventory()
			inventory.BusType++
			return inventory, nil
		},
	)
	plan, err := binding.PreviewPhysicalDiskPartitionPlan(
		"sha256:"+strings.Repeat("a", 64), 536576, 16<<20, partitionplan.TypeWindowsData,
	)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Status != partitionplan.StatusBlocked || plan.IdentityVerified ||
		plan.PlannedPartition != nil || plan.FreeGap != nil ||
		len(plan.After) != len(plan.Before) ||
		!hasPartitionPlanBindingFinding(plan, "disk_selection_revalidation_failed") {
		t.Fatalf("identity mismatch was not blocked: %+v", plan)
	}
}

func TestDiskInventoryBindingPartitionPlanRejectsInvalidRequestBeforeEnumeration(t *testing.T) {
	enumerated := false
	binding := startPhysicalDiskBinding(
		t,
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			enumerated = true
			return physicalDiskTestEnumeration(), nil
		},
		func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
			t.Fatal("invalid plan request reached partition inspection")
			return diskinventory.PhysicalDiskPartitionInventory{}, nil
		},
	)
	if _, err := binding.PreviewPhysicalDiskPartitionPlan(
		"PhysicalDrive2", 536576, 16<<20, partitionplan.TypeWindowsData,
	); err == nil {
		t.Fatal("unstable disk identifier was accepted")
	}
	if enumerated {
		t.Fatal("invalid request reached physical enumeration")
	}
}

func hasPartitionPlanBindingFinding(plan partitionplan.Plan, code string) bool {
	for _, finding := range plan.Findings {
		if finding.Code == code {
			return true
		}
	}
	return false
}

func TestDiskInventoryBindingBlocksPartialOrAmbiguousEnumeration(t *testing.T) {
	inspectCalled := false
	enumerate := func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
		report := physicalDiskTestEnumeration()
		report.CollectionStatus = diskinventory.CollectionPartial
		return report, nil
	}
	inspect := func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
		inspectCalled = true
		return physicalDiskTestInventory(), nil
	}
	binding := startPhysicalDiskBinding(t, enumerate, inspect)
	if _, err := binding.InspectPhysicalDiskPartitionsByIdentity("sha256:" + strings.Repeat("a", 64)); !errors.Is(err, diskinventory.ErrPhysicalDiskEnumerationIncomplete) {
		t.Fatalf("error=%v, want incomplete enumeration", err)
	}
	if inspectCalled {
		t.Fatal("partial enumeration reached the disk inspector")
	}
}

func TestDiskInventoryBindingPreservesIdentityRevalidationFailureAsPartial(t *testing.T) {
	enumerate := func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
		return physicalDiskTestEnumeration(), nil
	}
	inspect := func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
		report := physicalDiskTestInventory()
		report.Device.StableID = "sha256:" + strings.Repeat("b", 64)
		return report, nil
	}
	binding := startPhysicalDiskBinding(t, enumerate, inspect)
	report, err := binding.InspectPhysicalDiskPartitionsByIdentity("sha256:" + strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	if report.CollectionStatus != diskinventory.CollectionPartial || report.IdentityVerified ||
		len(report.Findings) != 1 || report.Findings[0].Code != "windows_disk_selection_revalidation_failed" {
		t.Fatalf("identity mismatch was not blocked: %+v", report)
	}
}

func TestDiskInventoryBindingNTFSPreviewUsesFreshPartitionIdentity(t *testing.T) {
	binding := startPhysicalDiskBinding(
		t,
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			return physicalDiskTestEnumeration(), nil
		},
		func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
			return physicalDiskTestInventory(), nil
		},
	)
	called := false
	binding.inspectNTFS = func(
		_ context.Context,
		selection diskinventory.NTFSPartitionSelection,
		options ntfsread.ScanOptions,
		emit diskinventory.NTFSInspectionEmitter,
		indexEmit diskinventory.NTFSIndexInspectionEmitter,
	) (diskinventory.NTFSPartitionInspection, error) {
		called = true
		if selection.DiskFingerprint != "sha256:"+strings.Repeat("a", 64) ||
			selection.PartitionScheme != diskinventory.PartitionSchemeGPT ||
			selection.PartitionNumber != 1 || selection.PartitionFirstLBA != 2048 ||
			selection.PartitionLastLBA != 4095 || len(selection.PartitionSignatureSHA256) != 64 ||
			!options.IncludeIndexes || !options.IncludeDeleted {
			t.Fatalf("unexpected physical NTFS selection/options: %+v %+v", selection, options)
		}
		if err := emit(ntfsread.Entry{Path: "/Windows", Type: "directory"}); err != nil {
			t.Fatal(err)
		}
		if err := indexEmit(ntfsread.DirectoryIndexEvidence{DirectoryPath: "/", Name: "Windows"}); err != nil {
			t.Fatal(err)
		}
		return diskinventory.NTFSPartitionInspection{
			Status:            diskinventory.NTFSInspectionUnavailable,
			DiskFingerprint:   selection.DiskFingerprint,
			PartitionScheme:   selection.PartitionScheme,
			PartitionNumber:   selection.PartitionNumber,
			PartitionFirstLBA: selection.PartitionFirstLBA,
			PartitionLastLBA:  selection.PartitionLastLBA,
			ScanReport: ntfsread.ScanReport{
				SchemaVersion:       ntfsread.SchemaVersion,
				Status:              ntfsread.StatusUnavailable,
				Filesystem:          "NTFS",
				ChangeJournalStatus: "unknown",
				LibraryReadOnly:     true,
				Warnings:            []ntfsread.Finding{},
			},
			ReadOnlyHandle:         false,
			ExclusiveAccessProven:  false,
			MutationsApplied:       false,
			PhysicalReadOnlyProven: false,
			Findings:               []diskinventory.Finding{},
		}, nil
	}
	preview, err := binding.InspectPhysicalDiskPartitionNTFSByIdentity(
		"sha256:"+strings.Repeat("a", 64), 1, 2048, 4095,
	)
	if err != nil {
		t.Fatal(err)
	}
	if !called || len(preview.Entries) != 1 || len(preview.IndexEntries) != 1 ||
		preview.Entries[0].Path != "/Windows" || preview.IndexEntries[0].Name != "Windows" {
		t.Fatalf("unexpected NTFS preview: called=%t preview=%+v", called, preview)
	}
}

func TestDiskInventoryBindingNTFSPreviewRejectsUnknownPartitionBeforeNTFSOpen(t *testing.T) {
	binding := startPhysicalDiskBinding(
		t,
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			return physicalDiskTestEnumeration(), nil
		},
		func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
			return physicalDiskTestInventory(), nil
		},
	)
	called := false
	binding.inspectNTFS = func(context.Context, diskinventory.NTFSPartitionSelection, ntfsread.ScanOptions, diskinventory.NTFSInspectionEmitter, diskinventory.NTFSIndexInspectionEmitter) (diskinventory.NTFSPartitionInspection, error) {
		called = true
		return diskinventory.NTFSPartitionInspection{}, nil
	}
	if _, err := binding.InspectPhysicalDiskPartitionNTFSByIdentity("sha256:"+strings.Repeat("a", 64), 9, 9000, 9999); err == nil {
		t.Fatal("unknown partition was accepted")
	}
	if called {
		t.Fatal("unknown partition reached NTFS provider")
	}
}

func TestDiskInventoryBindingNTFSExportVerifiesSeparateDestinationAndSHA256(t *testing.T) {
	payload := []byte("verified NTFS export")
	digest := sha256.Sum256(payload)
	destinationPath := filepath.Join(t.TempDir(), "recovered.bin")
	binding := startPhysicalDiskBinding(
		t,
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			return physicalDiskTestEnumeration(), nil
		},
		func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
			return physicalDiskTestInventory(), nil
		},
	)
	verified, copied := false, false
	binding.chooseNTFSExportPath = func(filename string) (string, error) {
		if filename != "SOPTRAZ-MFT-55-7.bin" {
			t.Fatalf("unexpected suggested filename %q", filename)
		}
		return destinationPath, nil
	}
	binding.verifyExportDestination = func(_ context.Context, stableID, directory string) error {
		if stableID != "sha256:"+strings.Repeat("a", 64) || directory != filepath.Dir(destinationPath) {
			t.Fatalf("unexpected destination verification: id=%s directory=%s", stableID, directory)
		}
		verified = true
		return nil
	}
	binding.copyNTFSStream = func(
		_ context.Context,
		selection diskinventory.NTFSPartitionSelection,
		identity ntfsread.FileIdentity,
		streamName string,
		writer io.Writer,
		maximumBytes uint64,
	) (diskinventory.NTFSStreamCopyReport, error) {
		copied = true
		if selection.PartitionNumber != 1 || selection.PartitionFirstLBA != 2048 ||
			selection.PartitionLastLBA != 4095 || identity.RecordNumber != 55 ||
			identity.SequenceNumber != 7 || streamName != "" || maximumBytes != physicalNTFSExportMaxBytes {
			t.Fatalf("unexpected export parameters: selection=%+v identity=%+v stream=%q max=%d",
				selection, identity, streamName, maximumBytes)
		}
		if _, err := writer.Write(payload); err != nil {
			return diskinventory.NTFSStreamCopyReport{}, err
		}
		return diskinventory.NTFSStreamCopyReport{
			Status:                 diskinventory.NTFSInspectionAvailable,
			DiskFingerprint:        selection.DiskFingerprint,
			PartitionScheme:        selection.PartitionScheme,
			PartitionNumber:        selection.PartitionNumber,
			PartitionFirstLBA:      selection.PartitionFirstLBA,
			PartitionLastLBA:       selection.PartitionLastLBA,
			Identity:               identity,
			BytesCopied:            uint64(len(payload)),
			SHA256:                 hex.EncodeToString(digest[:]),
			ReadOnlyHandle:         true,
			ExclusiveAccessProven:  false,
			MutationsApplied:       false,
			PhysicalReadOnlyProven: false,
			Findings:               []diskinventory.Finding{},
		}, nil
	}
	result, err := binding.ExportPhysicalDiskPartitionNTFSFileByIdentity(
		"sha256:"+strings.Repeat("a", 64), 1, 2048, 4095, 55, 7, 20,
	)
	if err != nil {
		t.Fatal(err)
	}
	if !verified || !copied || result.DestinationPath != destinationPath ||
		result.CopyReport.SHA256 != hex.EncodeToString(digest[:]) {
		t.Fatalf("unexpected export result: verified=%t copied=%t result=%+v", verified, copied, result)
	}
	actual, err := os.ReadFile(destinationPath)
	if err != nil || string(actual) != string(payload) {
		t.Fatalf("exported file=%q error=%v", actual, err)
	}
}

func TestDiskInventoryBindingNTFSExportDiscardsPreviewSizeMismatch(t *testing.T) {
	payload := []byte("changed")
	digest := sha256.Sum256(payload)
	destinationPath := filepath.Join(t.TempDir(), "changed-size.bin")
	binding := startPhysicalDiskBinding(
		t,
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			return physicalDiskTestEnumeration(), nil
		},
		func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
			return physicalDiskTestInventory(), nil
		},
	)
	binding.chooseNTFSExportPath = func(string) (string, error) { return destinationPath, nil }
	binding.verifyExportDestination = func(context.Context, string, string) error { return nil }
	binding.copyNTFSStream = func(
		_ context.Context,
		selection diskinventory.NTFSPartitionSelection,
		identity ntfsread.FileIdentity,
		_ string,
		writer io.Writer,
		_ uint64,
	) (diskinventory.NTFSStreamCopyReport, error) {
		if _, err := writer.Write(payload); err != nil {
			return diskinventory.NTFSStreamCopyReport{}, err
		}
		return diskinventory.NTFSStreamCopyReport{
			Status:                 diskinventory.NTFSInspectionAvailable,
			DiskFingerprint:        selection.DiskFingerprint,
			PartitionScheme:        selection.PartitionScheme,
			PartitionNumber:        selection.PartitionNumber,
			PartitionFirstLBA:      selection.PartitionFirstLBA,
			PartitionLastLBA:       selection.PartitionLastLBA,
			Identity:               identity,
			BytesCopied:            uint64(len(payload)),
			SHA256:                 hex.EncodeToString(digest[:]),
			ReadOnlyHandle:         true,
			ExclusiveAccessProven:  false,
			MutationsApplied:       false,
			PhysicalReadOnlyProven: false,
			Findings:               []diskinventory.Finding{},
		}, nil
	}
	_, err := binding.ExportPhysicalDiskPartitionNTFSFileByIdentity(
		"sha256:"+strings.Repeat("a", 64), 1, 2048, 4095, 55, 7, uint64(len(payload)+1),
	)
	if err == nil || !strings.Contains(err.Error(), "no coincide con el tamaño observado") {
		t.Fatalf("mismatched export error = %v", err)
	}
	if _, err := os.Stat(destinationPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("mismatched-size destination was not removed: %v", err)
	}
}

func TestDiskInventoryBindingNTFSExportRejectsOversizedPreviewBeforeEnumeration(t *testing.T) {
	enumerationCalled := false
	binding := startPhysicalDiskBinding(
		t,
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			enumerationCalled = true
			return physicalDiskTestEnumeration(), nil
		},
		func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
			t.Fatal("partition inspection ran for an oversized preview")
			return diskinventory.PhysicalDiskPartitionInventory{}, nil
		},
	)
	_, err := binding.ExportPhysicalDiskPartitionNTFSFileByIdentity(
		"sha256:"+strings.Repeat("a", 64), 1, 2048, 4095, 55, 7, physicalNTFSExportMaxBytes+1,
	)
	if err == nil || !strings.Contains(err.Error(), "límite de exportación") {
		t.Fatalf("oversized preview error = %v", err)
	}
	if enumerationCalled {
		t.Fatal("physical inventory ran before rejecting an oversized preview")
	}
}

func TestDiskInventoryBindingNTFSExportBlocksSameDiskBeforeCreatingFile(t *testing.T) {
	destinationPath := filepath.Join(t.TempDir(), "must-not-exist.bin")
	binding := startPhysicalDiskBinding(
		t,
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			return physicalDiskTestEnumeration(), nil
		},
		func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
			return physicalDiskTestInventory(), nil
		},
	)
	copied := false
	binding.chooseNTFSExportPath = func(string) (string, error) { return destinationPath, nil }
	binding.verifyExportDestination = func(context.Context, string, string) error {
		return ErrNTFSExportDestinationSamePhysicalDisk
	}
	binding.copyNTFSStream = func(context.Context, diskinventory.NTFSPartitionSelection, ntfsread.FileIdentity, string, io.Writer, uint64) (diskinventory.NTFSStreamCopyReport, error) {
		copied = true
		return diskinventory.NTFSStreamCopyReport{}, nil
	}
	if _, err := binding.ExportPhysicalDiskPartitionNTFSFileByIdentity(
		"sha256:"+strings.Repeat("a", 64), 1, 2048, 4095, 55, 7, 20,
	); !errors.Is(err, ErrNTFSExportDestinationSamePhysicalDisk) {
		t.Fatalf("export error=%v, want same physical disk rejection", err)
	}
	if copied {
		t.Fatal("copy provider was called for a destination on the source disk")
	}
	if _, err := os.Stat(destinationPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("destination was created before topology verification: %v", err)
	}
}

func TestDiskInventoryBindingNTFSExportDiscardsPartialFile(t *testing.T) {
	destinationPath := filepath.Join(t.TempDir(), "partial.bin")
	binding := startPhysicalDiskBinding(
		t,
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			return physicalDiskTestEnumeration(), nil
		},
		func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
			return physicalDiskTestInventory(), nil
		},
	)
	binding.chooseNTFSExportPath = func(string) (string, error) { return destinationPath, nil }
	binding.verifyExportDestination = func(context.Context, string, string) error { return nil }
	binding.copyNTFSStream = func(_ context.Context, selection diskinventory.NTFSPartitionSelection, identity ntfsread.FileIdentity, _ string, writer io.Writer, _ uint64) (diskinventory.NTFSStreamCopyReport, error) {
		if _, err := writer.Write([]byte("partial")); err != nil {
			return diskinventory.NTFSStreamCopyReport{}, err
		}
		return diskinventory.NTFSStreamCopyReport{
			Status:                 diskinventory.NTFSInspectionPartial,
			DiskFingerprint:        selection.DiskFingerprint,
			PartitionScheme:        selection.PartitionScheme,
			PartitionNumber:        selection.PartitionNumber,
			PartitionFirstLBA:      selection.PartitionFirstLBA,
			PartitionLastLBA:       selection.PartitionLastLBA,
			Identity:               identity,
			BytesCopied:            uint64(len("partial")),
			ReadOnlyHandle:         true,
			MutationsApplied:       false,
			ExclusiveAccessProven:  false,
			PhysicalReadOnlyProven: false,
			Findings:               []diskinventory.Finding{},
		}, errors.New("synthetic partial copy")
	}
	if _, err := binding.ExportPhysicalDiskPartitionNTFSFileByIdentity(
		"sha256:"+strings.Repeat("a", 64), 1, 2048, 4095, 55, 7, uint64(len("partial")),
	); err == nil {
		t.Fatal("partial export unexpectedly succeeded")
	}
	if _, err := os.Stat(destinationPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("partial destination was not removed: %v", err)
	}
}

func TestDiskInventoryBindingNTFSExportCancelDoesNotVerifyOrCopy(t *testing.T) {
	binding := startPhysicalDiskBinding(
		t,
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			return physicalDiskTestEnumeration(), nil
		},
		func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
			return physicalDiskTestInventory(), nil
		},
	)
	verified, copied := false, false
	binding.chooseNTFSExportPath = func(string) (string, error) { return "", nil }
	binding.verifyExportDestination = func(context.Context, string, string) error { verified = true; return nil }
	binding.copyNTFSStream = func(context.Context, diskinventory.NTFSPartitionSelection, ntfsread.FileIdentity, string, io.Writer, uint64) (diskinventory.NTFSStreamCopyReport, error) {
		copied = true
		return diskinventory.NTFSStreamCopyReport{}, nil
	}
	result, err := binding.ExportPhysicalDiskPartitionNTFSFileByIdentity(
		"sha256:"+strings.Repeat("a", 64), 1, 2048, 4095, 55, 7, 0,
	)
	if err != nil || result.DestinationPath != "" || verified || copied {
		t.Fatalf("cancel should be a no-op: result=%+v error=%v verified=%t copied=%t", result, err, verified, copied)
	}
}

func TestDiskInventoryBindingNTFSExportNeverOverwritesExistingFile(t *testing.T) {
	destinationPath := filepath.Join(t.TempDir(), "existing.bin")
	original := []byte("keep the original file")
	if err := os.WriteFile(destinationPath, original, 0o600); err != nil {
		t.Fatal(err)
	}
	binding := startPhysicalDiskBinding(
		t,
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			return physicalDiskTestEnumeration(), nil
		},
		func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
			return physicalDiskTestInventory(), nil
		},
	)
	binding.chooseNTFSExportPath = func(string) (string, error) { return destinationPath, nil }
	binding.verifyExportDestination = func(context.Context, string, string) error { return nil }
	copyCalled := false
	binding.copyNTFSStream = func(context.Context, diskinventory.NTFSPartitionSelection, ntfsread.FileIdentity, string, io.Writer, uint64) (diskinventory.NTFSStreamCopyReport, error) {
		copyCalled = true
		return diskinventory.NTFSStreamCopyReport{}, nil
	}
	if _, err := binding.ExportPhysicalDiskPartitionNTFSFileByIdentity(
		"sha256:"+strings.Repeat("a", 64), 1, 2048, 4095, 55, 7, 20,
	); err == nil {
		t.Fatal("export unexpectedly overwrote an existing destination")
	}
	if copyCalled {
		t.Fatal("copy provider ran despite the pre-existing destination")
	}
	actual, err := os.ReadFile(destinationPath)
	if err != nil || string(actual) != string(original) {
		t.Fatalf("existing file changed: content=%q error=%v", actual, err)
	}
}

func TestDiskInventoryBindingScansPhysicalUSNFromVerifiedSelection(t *testing.T) {
	binding := startPhysicalDiskBinding(
		t,
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			return physicalDiskTestEnumeration(), nil
		},
		func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
			return physicalDiskTestInventory(), nil
		},
	)
	called := false
	binding.scanPhysicalUSN = func(
		_ context.Context,
		selection diskinventory.NTFSPartitionSelection,
		options ntfsread.USNScanOptions,
		emit func(ntfsread.USNEvent) error,
	) (ntfsread.USNScanReport, error) {
		called = true
		if selection.PartitionNumber != 1 || selection.PartitionFirstLBA != 2048 ||
			selection.PartitionLastLBA != 4095 || options.MaxBytes != physicalNTFSUSNMaxBytes ||
			options.MaxRecords != physicalNTFSUSNMaxRecords ||
			!options.Since.Equal(time.Date(2026, 12, 20, 10, 30, 0, 0, time.UTC)) {
			t.Fatalf("unexpected physical USN scan arguments: selection=%+v options=%+v", selection, options)
		}
		if err := emit(ntfsread.USNEvent{USN: 42, Name: "notes.txt"}); err != nil {
			t.Fatal(err)
		}
		return ntfsread.USNScanReport{
			SchemaVersion: ntfsread.USNSchemaVersion, Status: ntfsread.StatusAvailable,
			RecordsEmitted: 1, LibraryReadOnly: true, DiskWritesEnabled: false,
		}, nil
	}
	response, err := binding.ScanPhysicalDiskPartitionNTFSUSNJournalByIdentity(
		"sha256:"+strings.Repeat("a", 64), 1, 2048, 4095, "2026-12-20T10:30:00Z",
	)
	if err != nil {
		t.Fatal(err)
	}
	if !called || response.Report.RecordsEmitted != 1 || len(response.Events) != 1 || response.Events[0].USN != 42 {
		t.Fatalf("unexpected physical USN response: called=%t response=%+v", called, response)
	}
}

func TestDiskInventoryBindingScansPhysicalLogFileFromVerifiedSelection(t *testing.T) {
	binding := startPhysicalDiskBinding(
		t,
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			return physicalDiskTestEnumeration(), nil
		},
		func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
			return physicalDiskTestInventory(), nil
		},
	)
	called := false
	binding.scanPhysicalLogFile = func(
		_ context.Context,
		selection diskinventory.NTFSPartitionSelection,
		options ntfsread.LogFileScanOptions,
		emitRecord func(ntfsread.LogFileEvent) error,
		emitTransaction func(ntfsread.LogFileTransaction) error,
	) (ntfsread.LogFileScanReport, error) {
		called = true
		if selection.PartitionNumber != 1 || selection.PartitionFirstLBA != 2048 ||
			selection.PartitionLastLBA != 4095 || options.MaxBytes != physicalNTFSLogMaxBytes ||
			options.MaxRecords != physicalNTFSLogMaxRecords {
			t.Fatalf("unexpected physical $LogFile scan arguments: selection=%+v options=%+v", selection, options)
		}
		if err := emitRecord(ntfsread.LogFileEvent{LSN: "0x10", RedoOperation: "InitializeFileRecordSegment"}); err != nil {
			t.Fatal(err)
		}
		if err := emitTransaction(ntfsread.LogFileTransaction{ID: 7, FirstLSN: "0x10", LastLSN: "0x18"}); err != nil {
			t.Fatal(err)
		}
		return ntfsread.LogFileScanReport{
			SchemaVersion: ntfsread.LogFileSchemaVersion, Status: ntfsread.StatusAvailable,
			RecordsEmitted: 1, TransactionsGrouped: 1, LibraryReadOnly: true,
			DiskWritesEnabled: false,
		}, nil
	}
	response, err := binding.ScanPhysicalDiskPartitionNTFSLogFileByIdentity(
		"sha256:"+strings.Repeat("a", 64), 1, 2048, 4095,
	)
	if err != nil {
		t.Fatal(err)
	}
	if !called || response.Report.RecordsEmitted != 1 || len(response.Records) != 1 ||
		len(response.Transactions) != 1 || response.Records[0].LSN != "0x10" {
		t.Fatalf("unexpected physical $LogFile response: called=%t response=%+v", called, response)
	}
}

func TestDiskInventoryBindingPhysicalJournalRejectsInvalidSelectionBeforeProvider(t *testing.T) {
	binding := startPhysicalDiskBinding(
		t,
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			return physicalDiskTestEnumeration(), nil
		},
		func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
			return physicalDiskTestInventory(), nil
		},
	)
	called := false
	binding.scanPhysicalUSN = func(
		context.Context,
		diskinventory.NTFSPartitionSelection,
		ntfsread.USNScanOptions,
		func(ntfsread.USNEvent) error,
	) (ntfsread.USNScanReport, error) {
		called = true
		return ntfsread.USNScanReport{}, nil
	}
	_, err := binding.ScanPhysicalDiskPartitionNTFSUSNJournalByIdentity(
		"not-a-fingerprint", 1, 2048, 4095, "",
	)
	if err == nil || called {
		t.Fatalf("invalid selection reached provider: called=%t err=%v", called, err)
	}
}

func TestDiskInventoryBindingListsPhysicalNTFSDirectoryByIdentity(t *testing.T) {
	binding := startPhysicalDiskBinding(
		t,
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			return physicalDiskTestEnumeration(), nil
		},
		func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
			return physicalDiskTestInventory(), nil
		},
	)
	called := false
	binding.scanPhysicalDirectory = func(
		_ context.Context,
		selection diskinventory.NTFSPartitionSelection,
		directory ntfsread.FileIdentity,
		options ntfsread.DirectoryScanOptions,
		emit func(ntfsread.Entry) error,
	) (ntfsread.DirectoryScanReport, error) {
		called = true
		if selection.DiskFingerprint != "sha256:"+strings.Repeat("a", 64) ||
			selection.PartitionNumber != 1 || selection.PartitionFirstLBA != 2048 ||
			selection.PartitionLastLBA != 4095 ||
			directory != (ntfsread.FileIdentity{RecordNumber: 5, SequenceNumber: 1}) ||
			options.Offset != 100 || options.Limit != 2 ||
			options.MaxVisited != physicalNTFSDirectoryVisits {
			t.Fatalf("unexpected physical directory request: selection=%+v directory=%+v options=%+v", selection, directory, options)
		}
		if err := emit(ntfsread.Entry{
			Identity: ntfsread.FileIdentity{RecordNumber: 6, SequenceNumber: 4},
			Path:     "/Windows/notes.txt", Type: "file",
		}); err != nil {
			t.Fatal(err)
		}
		return ntfsread.DirectoryScanReport{
			SchemaVersion: "1.0.0", Status: ntfsread.StatusAvailable,
			Directory: directory, Offset: options.Offset, NextOffset: 101,
			Limit: options.Limit, EntriesEmitted: 1, HasMore: true,
			LibraryReadOnly: true, DiskWritesEnabled: false,
		}, nil
	}
	response, err := binding.ListPhysicalDiskPartitionNTFSDirectoryByIdentity(
		"sha256:"+strings.Repeat("a", 64), 1, 2048, 4095, 5, 1, 100, 2,
	)
	if err != nil {
		t.Fatal(err)
	}
	if !called || len(response.Entries) != 1 || response.Entries[0].Path != "/Windows/notes.txt" ||
		response.Report.Status != ntfsread.StatusAvailable || !response.Report.HasMore ||
		response.Report.NextOffset != 101 {
		t.Fatalf("unexpected directory response: called=%t response=%+v", called, response)
	}
}

func TestDiskInventoryBindingRejectsUnsafeDirectoryPageBeforeProvider(t *testing.T) {
	binding := startPhysicalDiskBinding(
		t,
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			return physicalDiskTestEnumeration(), nil
		},
		func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
			return physicalDiskTestInventory(), nil
		},
	)
	called := false
	binding.scanPhysicalDirectory = func(context.Context, diskinventory.NTFSPartitionSelection, ntfsread.FileIdentity, ntfsread.DirectoryScanOptions, func(ntfsread.Entry) error) (ntfsread.DirectoryScanReport, error) {
		called = true
		return ntfsread.DirectoryScanReport{}, nil
	}
	_, err := binding.ListPhysicalDiskPartitionNTFSDirectoryByIdentity(
		"sha256:"+strings.Repeat("a", 64), 1, 2048, 4095, 5, 1, ntfsread.MaxDirectoryOffset+1, 20,
	)
	if !errors.Is(err, ntfsread.ErrDirectoryOptionsInvalid) || called {
		t.Fatalf("unsafe offset reached physical provider: called=%t error=%v", called, err)
	}
}

func TestDiskInventoryBindingDirectoryScanCanBeCancelled(t *testing.T) {
	binding := startPhysicalDiskBinding(
		t,
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			return physicalDiskTestEnumeration(), nil
		},
		func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
			return physicalDiskTestInventory(), nil
		},
	)
	started := make(chan struct{})
	binding.scanPhysicalDirectory = func(ctx context.Context, _ diskinventory.NTFSPartitionSelection, directory ntfsread.FileIdentity, _ ntfsread.DirectoryScanOptions, _ func(ntfsread.Entry) error) (ntfsread.DirectoryScanReport, error) {
		close(started)
		<-ctx.Done()
		return ntfsread.DirectoryScanReport{
			SchemaVersion: "1.0.0", Status: ntfsread.StatusPartial, Directory: directory,
			LibraryReadOnly: true, DiskWritesEnabled: false,
		}, ctx.Err()
	}
	result := make(chan error, 1)
	go func() {
		_, err := binding.ListPhysicalDiskPartitionNTFSDirectoryByIdentity(
			"sha256:"+strings.Repeat("a", 64), 1, 2048, 4095, 5, 1, 0, 100,
		)
		result <- err
	}()
	<-started
	if err := binding.CancelPhysicalDiskPartitionNTFSDirectoryScan(); err != nil {
		t.Fatalf("cancel directory scan: %v", err)
	}
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled directory scan error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("directory scan did not observe cancellation")
	}
}

func TestDiskInventoryBindingExportsVerifiedNTFSBatchToOneDirectory(t *testing.T) {
	payloads := map[uint64][]byte{
		55: []byte("first recovered payload"),
		56: []byte("second recovered payload"),
	}
	destinationDirectory := t.TempDir()
	binding := startPhysicalDiskBinding(
		t,
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			return physicalDiskTestEnumeration(), nil
		},
		func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
			return physicalDiskTestInventory(), nil
		},
	)
	folderSelections, destinationChecks := 0, 0
	binding.chooseNTFSExportDirectory = func() (string, error) {
		folderSelections++
		return destinationDirectory, nil
	}
	binding.verifyExportDestination = func(_ context.Context, stableID, directory string) error {
		destinationChecks++
		if stableID != "sha256:"+strings.Repeat("a", 64) || directory != destinationDirectory {
			t.Fatalf("unexpected batch destination verification: id=%s directory=%s", stableID, directory)
		}
		return nil
	}
	binding.copyNTFSStream = func(
		_ context.Context,
		selection diskinventory.NTFSPartitionSelection,
		identity ntfsread.FileIdentity,
		streamName string,
		writer io.Writer,
		maximumBytes uint64,
	) (diskinventory.NTFSStreamCopyReport, error) {
		payload, ok := payloads[identity.RecordNumber]
		if !ok || identity.SequenceNumber == 0 || streamName != "" ||
			maximumBytes != physicalNTFSExportMaxBytes || selection.PartitionNumber != 1 {
			t.Fatalf("unexpected batch stream request: identity=%+v stream=%q max=%d", identity, streamName, maximumBytes)
		}
		if _, err := writer.Write(payload); err != nil {
			return diskinventory.NTFSStreamCopyReport{}, err
		}
		digest := sha256.Sum256(payload)
		return diskinventory.NTFSStreamCopyReport{
			Status:                 diskinventory.NTFSInspectionAvailable,
			DiskFingerprint:        selection.DiskFingerprint,
			PartitionScheme:        selection.PartitionScheme,
			PartitionNumber:        selection.PartitionNumber,
			PartitionFirstLBA:      selection.PartitionFirstLBA,
			PartitionLastLBA:       selection.PartitionLastLBA,
			Identity:               identity,
			BytesCopied:            uint64(len(payload)),
			SHA256:                 hex.EncodeToString(digest[:]),
			ReadOnlyHandle:         true,
			ExclusiveAccessProven:  false,
			MutationsApplied:       false,
			PhysicalReadOnlyProven: false,
			Findings:               []diskinventory.Finding{},
		}, nil
	}
	response, err := binding.ExportPhysicalDiskPartitionNTFSBatchByIdentity(
		"sha256:"+strings.Repeat("a", 64), 1, 2048, 4095,
		[]PhysicalNTFSBatchExportRequest{
			{RecordNumber: 55, SequenceNumber: 7, ExpectedSize: uint64(len(payloads[55]))},
			{RecordNumber: 56, SequenceNumber: 9, ExpectedSize: uint64(len(payloads[56]))},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if response.Status != "completed" || response.FilesRequested != 2 ||
		response.FilesExported != 2 || response.BytesExported != uint64(len(payloads[55])+len(payloads[56])) ||
		len(response.Files) != 2 || folderSelections != 1 || destinationChecks != 5 {
		t.Fatalf("unexpected batch export result: response=%+v folderSelections=%d destinationChecks=%d",
			response, folderSelections, destinationChecks)
	}
	for _, file := range response.Files {
		actual, readErr := os.ReadFile(file.DestinationPath)
		if readErr != nil || string(actual) != string(payloads[file.Identity.RecordNumber]) {
			t.Fatalf("exported file %s = %q, error=%v", file.DestinationPath, actual, readErr)
		}
		if file.SHA256 == "" || file.BytesCopied != uint64(len(actual)) {
			t.Fatalf("batch file report is incomplete: %+v", file)
		}
	}
}

func TestDiskInventoryBindingNTFSBatchKeepsCompletedFilesOnLaterFailure(t *testing.T) {
	destinationDirectory := t.TempDir()
	firstPayload := []byte("verified first file")
	binding := startPhysicalDiskBinding(
		t,
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			return physicalDiskTestEnumeration(), nil
		},
		func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
			return physicalDiskTestInventory(), nil
		},
	)
	binding.chooseNTFSExportDirectory = func() (string, error) { return destinationDirectory, nil }
	binding.verifyExportDestination = func(context.Context, string, string) error { return nil }
	binding.copyNTFSStream = func(
		_ context.Context,
		selection diskinventory.NTFSPartitionSelection,
		identity ntfsread.FileIdentity,
		_ string,
		writer io.Writer,
		_ uint64,
	) (diskinventory.NTFSStreamCopyReport, error) {
		if identity.RecordNumber == 56 {
			_, _ = writer.Write([]byte("incomplete"))
			return diskinventory.NTFSStreamCopyReport{}, errors.New("synthetic second-file read failure")
		}
		if _, err := writer.Write(firstPayload); err != nil {
			return diskinventory.NTFSStreamCopyReport{}, err
		}
		digest := sha256.Sum256(firstPayload)
		return diskinventory.NTFSStreamCopyReport{
			Status:                 diskinventory.NTFSInspectionAvailable,
			DiskFingerprint:        selection.DiskFingerprint,
			PartitionScheme:        selection.PartitionScheme,
			PartitionNumber:        selection.PartitionNumber,
			PartitionFirstLBA:      selection.PartitionFirstLBA,
			PartitionLastLBA:       selection.PartitionLastLBA,
			Identity:               identity,
			BytesCopied:            uint64(len(firstPayload)),
			SHA256:                 hex.EncodeToString(digest[:]),
			ReadOnlyHandle:         true,
			ExclusiveAccessProven:  false,
			MutationsApplied:       false,
			PhysicalReadOnlyProven: false,
			Findings:               []diskinventory.Finding{},
		}, nil
	}
	response, err := binding.ExportPhysicalDiskPartitionNTFSBatchByIdentity(
		"sha256:"+strings.Repeat("a", 64), 1, 2048, 4095,
		[]PhysicalNTFSBatchExportRequest{
			{RecordNumber: 55, SequenceNumber: 7, ExpectedSize: uint64(len(firstPayload))},
			{RecordNumber: 56, SequenceNumber: 9, ExpectedSize: uint64(len("incomplete"))},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if response.Status != "partial" || response.FilesExported != 1 ||
		response.FailedIdentity == nil || response.FailedIdentity.RecordNumber != 56 || response.Error == "" {
		t.Fatalf("second-file error did not produce an explicit partial result: %+v", response)
	}
	firstPath := filepath.Join(destinationDirectory, "SOPTRAZ-MFT-55-7.bin")
	if actual, readErr := os.ReadFile(firstPath); readErr != nil || string(actual) != string(firstPayload) {
		t.Fatalf("completed first file was not preserved: data=%q error=%v", actual, readErr)
	}
	secondPath := filepath.Join(destinationDirectory, "SOPTRAZ-MFT-56-9.bin")
	if _, statErr := os.Stat(secondPath); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("incomplete second file was not removed: %v", statErr)
	}
}

func TestDiskInventoryBindingRejectsUnsafeNTFSBatchBeforeFolderPicker(t *testing.T) {
	binding := startPhysicalDiskBinding(
		t,
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			return physicalDiskTestEnumeration(), nil
		},
		func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
			return physicalDiskTestInventory(), nil
		},
	)
	folderPickerCalls := 0
	binding.chooseNTFSExportDirectory = func() (string, error) {
		folderPickerCalls++
		return t.TempDir(), nil
	}
	base := PhysicalNTFSBatchExportRequest{RecordNumber: 55, SequenceNumber: 7, ExpectedSize: 1}
	tooLarge := PhysicalNTFSBatchExportRequest{RecordNumber: 56, SequenceNumber: 8, ExpectedSize: physicalNTFSExportMaxBytes + 1}
	_, err := binding.ExportPhysicalDiskPartitionNTFSBatchByIdentity(
		"sha256:"+strings.Repeat("a", 64), 1, 2048, 4095, []PhysicalNTFSBatchExportRequest{base, tooLarge},
	)
	if err == nil || folderPickerCalls != 0 {
		t.Fatalf("oversized file reached folder picker: calls=%d error=%v", folderPickerCalls, err)
	}
	duplicate := base
	_, err = binding.ExportPhysicalDiskPartitionNTFSBatchByIdentity(
		"sha256:"+strings.Repeat("a", 64), 1, 2048, 4095, []PhysicalNTFSBatchExportRequest{base, duplicate},
	)
	if err == nil || folderPickerCalls != 0 {
		t.Fatalf("duplicate MFT identity reached folder picker: calls=%d error=%v", folderPickerCalls, err)
	}
	tooMany := make([]PhysicalNTFSBatchExportRequest, physicalNTFSBatchExportMaxFiles+1)
	for i := range tooMany {
		tooMany[i] = PhysicalNTFSBatchExportRequest{RecordNumber: uint64(i + 1), SequenceNumber: 1, ExpectedSize: 1}
	}
	_, err = binding.ExportPhysicalDiskPartitionNTFSBatchByIdentity(
		"sha256:"+strings.Repeat("a", 64), 1, 2048, 4095, tooMany,
	)
	if err == nil || folderPickerCalls != 0 {
		t.Fatalf("oversized item count reached folder picker: calls=%d error=%v", folderPickerCalls, err)
	}
}

func TestDiskInventoryBindingRejectsNTFSBatchOverFiveGiBBeforeFolderPicker(t *testing.T) {
	binding := startPhysicalDiskBinding(
		t,
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			return physicalDiskTestEnumeration(), nil
		},
		func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
			return physicalDiskTestInventory(), nil
		},
	)
	folderPickerCalls := 0
	binding.chooseNTFSExportDirectory = func() (string, error) {
		folderPickerCalls++
		return t.TempDir(), nil
	}
	requests := make([]PhysicalNTFSBatchExportRequest, 6)
	for i := range requests {
		requests[i] = PhysicalNTFSBatchExportRequest{
			RecordNumber: uint64(100 + i), SequenceNumber: 1,
			ExpectedSize: physicalNTFSExportMaxBytes,
		}
	}
	_, err := binding.ExportPhysicalDiskPartitionNTFSBatchByIdentity(
		"sha256:"+strings.Repeat("a", 64), 1, 2048, 4095, requests,
	)
	if err == nil || !strings.Contains(err.Error(), "límite total") || folderPickerCalls != 0 {
		t.Fatalf("aggregate size over 5 GiB reached folder picker: calls=%d error=%v", folderPickerCalls, err)
	}
}

func TestDiskInventoryBindingRejectsParallelNTFSBatchWhileSingleExportRuns(t *testing.T) {
	binding := startPhysicalDiskBinding(
		t,
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			return physicalDiskTestEnumeration(), nil
		},
		func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
			return physicalDiskTestInventory(), nil
		},
	)
	started := make(chan struct{})
	release := make(chan struct{})
	binding.chooseNTFSExportPath = func(string) (string, error) {
		close(started)
		<-release
		return "", nil
	}
	binding.chooseNTFSExportDirectory = func() (string, error) {
		t.Fatal("batch folder picker must not run while single export is active")
		return "", nil
	}
	result := make(chan error, 1)
	go func() {
		_, err := binding.ExportPhysicalDiskPartitionNTFSFileByIdentity(
			"sha256:"+strings.Repeat("a", 64), 1, 2048, 4095, 55, 7, 10,
		)
		result <- err
	}()
	<-started
	_, batchErr := binding.ExportPhysicalDiskPartitionNTFSBatchByIdentity(
		"sha256:"+strings.Repeat("a", 64), 1, 2048, 4095,
		[]PhysicalNTFSBatchExportRequest{{RecordNumber: 55, SequenceNumber: 7, ExpectedSize: 10}},
	)
	if batchErr == nil || !strings.Contains(batchErr.Error(), "ya hay una exportación NTFS") {
		t.Fatalf("parallel batch export error = %v", batchErr)
	}
	close(release)
	if err := <-result; err != nil {
		t.Fatal(err)
	}
}

func testMBRMetadataBackupArchive(t *testing.T, stableID string) diskinventory.MBRMetadataBackup {
	t.Helper()
	disk := make([]byte, 100*512)
	mbr := disk[:512]
	copy(mbr[440:444], []byte{0x12, 0x34, 0x56, 0x78})
	primary := mbr[446:462]
	primary[4] = 0x07
	binary.LittleEndian.PutUint32(primary[8:12], 1)
	binary.LittleEndian.PutUint32(primary[12:16], 10)
	extended := mbr[462:478]
	extended[4] = 0x0F
	binary.LittleEndian.PutUint32(extended[8:12], 20)
	binary.LittleEndian.PutUint32(extended[12:16], 61)
	mbr[510], mbr[511] = 0x55, 0xAA
	ebr := disk[20*512 : 21*512]
	logical := ebr[446:462]
	logical[4] = 0x83
	binary.LittleEndian.PutUint32(logical[8:12], 1)
	binary.LittleEndian.PutUint32(logical[12:16], 16)
	ebr[510], ebr[511] = 0x55, 0xAA

	table, err := diskinventory.ParsePartitionTable(bytes.NewReader(disk), 512, uint64(len(disk)))
	if err != nil || table.Status != diskinventory.PartitionTableValid {
		t.Fatalf("test MBR/EBR table invalid: table=%#v error=%v", table, err)
	}
	candidate := physicalDiskTestEnumeration().Disks[0]
	candidate.Device.StableID = stableID
	candidate.Device.CapacityBytes = uint64(len(disk))
	inventory := diskinventory.PhysicalDiskPartitionInventory{
		Device:                  candidate.Device,
		BusType:                 candidate.BusType,
		LogicalSectorSizeBytes:  512,
		PhysicalSectorSizeBytes: 4096,
		DiskSizeBytes:           uint64(len(disk)),
		PartitionTable:          table,
		CollectionStatus:        diskinventory.CollectionOK,
		IdentityVerified:        true,
		PhysicalBusSupported:    true,
		ReadOnlyHandle:          true,
		ExclusiveAccessProven:   false,
		MutationsApplied:        false,
		Findings:                []diskinventory.Finding{},
	}
	backup, err := diskinventory.BuildMBRMetadataBackup(context.Background(), bytes.NewReader(disk), inventory)
	if err != nil {
		t.Fatal(err)
	}
	return backup
}

func TestExportPhysicalDiskMBRMetadataBackupVerifiesDifferentDiskAndReadback(t *testing.T) {
	stableID := "sha256:" + strings.Repeat("a", 64)
	backup := testMBRMetadataBackupArchive(t, stableID)
	directory := t.TempDir()
	destination := filepath.Join(directory, "SOPTRAZ-MBR-EBR-METADATA.zip")
	verifyCalls := 0
	captureCalls := 0
	binding := startPhysicalDiskBinding(
		t,
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			return physicalDiskTestEnumeration(), nil
		},
		func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
			return physicalDiskTestInventory(), nil
		},
	)
	binding.captureMBRBackup = func(_ context.Context, candidate diskinventory.PhysicalDiskCandidate) (diskinventory.MBRMetadataBackup, error) {
		captureCalls++
		if candidate.Device.StableID != stableID || candidate.DiskNumber != 2 {
			t.Fatalf("unexpected source candidate: %#v", candidate)
		}
		return backup, nil
	}
	binding.chooseNTFSExportPath = func(filename string) (string, error) {
		if !strings.Contains(filename, stableID[len(stableID)-12:]) ||
			!strings.HasPrefix(filename, "SOPTRAZ-MBR-EBR-METADATA-") {
			t.Fatalf("backup filename does not identify MBR/EBR and source: %q", filename)
		}
		return destination, nil
	}
	binding.verifyExportDestination = func(_ context.Context, source, suppliedDirectory string) error {
		verifyCalls++
		if source != stableID || suppliedDirectory != directory {
			t.Fatalf("unexpected destination verification arguments: %q %q", source, suppliedDirectory)
		}
		return nil
	}

	result, err := binding.ExportPhysicalDiskMBRMetadataBackup(stableID)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "completed" || result.DestinationPath != destination ||
		!result.DestinationVerifiedDifferentDisk || result.RestoreEnabled || result.DiskWritesEnabled ||
		result.ArchiveSHA256 != backup.ArchiveSHA256 || result.ArchiveBytes != backup.ArchiveBytes ||
		result.Manifest.EBRCount != 1 || result.Manifest.LogicalPartitionCount != 1 ||
		verifyCalls != 2 || captureCalls != 1 {
		t.Fatalf("unexpected MBR/EBR backup export result: %#v verify=%d capture=%d", result, verifyCalls, captureCalls)
	}
	readBack, err := os.ReadFile(destination)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(readBack, backup.Archive) {
		t.Fatal("exported MBR/EBR archive differs from validated archive bytes")
	}
}

func TestExportPhysicalDiskMBRMetadataBackupRemovesFileWhenPostCheckFails(t *testing.T) {
	stableID := "sha256:" + strings.Repeat("a", 64)
	backup := testMBRMetadataBackupArchive(t, stableID)
	directory := t.TempDir()
	destination := filepath.Join(directory, "backup-mbr.zip")
	verifyCalls := 0
	binding := startPhysicalDiskBinding(
		t,
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			return physicalDiskTestEnumeration(), nil
		},
		func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
			return physicalDiskTestInventory(), nil
		},
	)
	binding.captureMBRBackup = func(context.Context, diskinventory.PhysicalDiskCandidate) (diskinventory.MBRMetadataBackup, error) {
		return backup, nil
	}
	binding.chooseNTFSExportPath = func(string) (string, error) { return destination, nil }
	binding.verifyExportDestination = func(context.Context, string, string) error {
		verifyCalls++
		if verifyCalls == 2 {
			return ErrNTFSExportDestinationUnverified
		}
		return nil
	}
	if _, err := binding.ExportPhysicalDiskMBRMetadataBackup(stableID); err == nil {
		t.Fatal("post-write destination verification failure was accepted")
	}
	if _, err := os.Stat(destination); !os.IsNotExist(err) {
		t.Fatalf("partial MBR/EBR file was not removed after destination verification failure: %v", err)
	}
}

func TestExportPhysicalDiskMBRMetadataBackupNeverOverwritesExistingFile(t *testing.T) {
	stableID := "sha256:" + strings.Repeat("a", 64)
	backup := testMBRMetadataBackupArchive(t, stableID)
	directory := t.TempDir()
	destination := filepath.Join(directory, "backup-mbr.zip")
	original := []byte("existing technician data")
	if err := os.WriteFile(destination, original, 0o600); err != nil {
		t.Fatal(err)
	}
	binding := startPhysicalDiskBinding(
		t,
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			return physicalDiskTestEnumeration(), nil
		},
		func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
			return physicalDiskTestInventory(), nil
		},
	)
	binding.captureMBRBackup = func(context.Context, diskinventory.PhysicalDiskCandidate) (diskinventory.MBRMetadataBackup, error) {
		return backup, nil
	}
	binding.chooseNTFSExportPath = func(string) (string, error) { return destination, nil }
	binding.verifyExportDestination = func(context.Context, string, string) error { return nil }
	if _, err := binding.ExportPhysicalDiskMBRMetadataBackup(stableID); err == nil {
		t.Fatal("existing MBR/EBR destination was overwritten")
	}
	readBack, err := os.ReadFile(destination)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(readBack, original) {
		t.Fatal("preexisting MBR/EBR destination contents changed")
	}
}


func TestComparePhysicalDiskPartitionMetadataBackupsUsesValidatedLocalFiles(t *testing.T) {
	stableID := "sha256:" + strings.Repeat("a", 64)
	mbrBackup := testMBRMetadataBackupArchive(t, stableID)
	gptBackup := testGPTMetadataBackupArchive(t, stableID)
	root := t.TempDir()
	mbrPath := filepath.Join(root, "before-mbr.zip")
	gptPath := filepath.Join(root, "after-gpt.zip")
	if err := os.WriteFile(mbrPath, mbrBackup.Archive, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(gptPath, gptBackup.Archive, 0o600); err != nil {
		t.Fatal(err)
	}
	paths := []string{mbrPath, gptPath}
	titles := []string{}
	binding := startPhysicalDiskBinding(t, nil, nil)
	binding.chooseMetadataBackupPath = func(title string) (string, error) {
		titles = append(titles, title)
		if len(paths) == 0 {
			t.Fatal("unexpected third file selection")
		}
		path := paths[0]
		paths = paths[1:]
		return path, nil
	}
	result, err := binding.ComparePhysicalDiskPartitionMetadataBackups()
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "compared" || result.Comparison.Status != "compared" ||
		result.Comparison.SourceStableID != stableID ||
		result.Comparison.DiskSizeBytes != 100*512 ||
		result.RestoreEnabled || result.DiskWritesEnabled ||
		result.Comparison.RestoreEnabled || result.Comparison.DiskWritesEnabled ||
		result.MBRBackupName != filepath.Base(mbrPath) ||
		result.GPTBackupName != filepath.Base(gptPath) ||
		len(titles) != 2 || len(paths) != 0 {
		t.Fatalf("unexpected local archive comparison result: %#v titles=%v", result, titles)
	}
}

func TestComparePhysicalDiskPartitionMetadataBackupsTreatsPickerCancellationAsNoOp(t *testing.T) {
	calls := 0
	binding := startPhysicalDiskBinding(t, nil, nil)
	binding.chooseMetadataBackupPath = func(string) (string, error) {
		calls++
		return "", nil
	}
	result, err := binding.ComparePhysicalDiskPartitionMetadataBackups()
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "cancelled" || calls != 1 || result.Comparison.Status != "rejected" {
		t.Fatalf("picker cancellation did not remain a no-op: result=%#v calls=%d", result, calls)
	}
}
