import test from "node:test";
import assert from "node:assert/strict";
import { buildPhysicalRescueCase } from "./physical-rescue-case.mjs";

const fingerprint = "sha256:" + "a".repeat(64);
const otherFingerprint = "sha256:" + "b".repeat(64);

function makeDisk() {
  return {
    device: { name: "PhysicalDrive0", stable_id: fingerprint, capacity_bytes: 20_000_000 },
    disk_size_bytes: 20_000_000,
    logical_sector_size_bytes: 512,
    collection_status: "ok",
    identity_verified: true,
    physical_bus_supported: true,
    read_only_handle: true,
    exclusive_access_proven: false,
    mutations_applied: false,
    partition_table: {
      scheme: "gpt",
      status: "valid",
      partitions: [
        { number: 1, first_lba: 2048, last_lba: 4095, type_guid: "ebd0a0a2-b9e5-4433-87c0-68b6b72699c7" },
        { number: 3, first_lba: 8192, last_lba: 9999, type_guid: "0fc63daf-8483-4772-8e79-3d69d8477de4" },
      ],
    },
  };
}

function makeNTFSPreview(overrides = {}) {
  return {
    inspection: {
      status: "available",
      disk_fingerprint: fingerprint,
      partition_scheme: "gpt",
      partition_number: 3,
      partition_first_lba: 8192,
      partition_last_lba: 9999,
      read_only_handle: true,
      exclusive_access_proven: false,
      mutations_applied: false,
      physical_read_only_proven: false,
      scan_report: { filesystem: "NTFS", volume_bytes: 900_000 },
    },
    entries: [],
    index_entries: [],
    entries_truncated: false,
    index_entries_truncated: false,
    ...overrides,
  };
}

function makeEFI() {
  return {
    status: "available",
    disk_fingerprint: fingerprint,
    partition_scheme: "gpt",
    partition_number: 1,
    partition_first_lba: 2048,
    partition_last_lba: 4095,
    read_only_handle: true,
    exclusive_access_proven: false,
    mutations_applied: false,
    filesystem_report: {
      status: "available",
      mutations_applied: false,
      volume_mounted: false,
      files_executed: false,
    },
    bcd_store_report: {
      mutations_applied: false,
      disk_writes_enabled: false,
      tools_invoked: false,
    },
  };
}

function makePartitionMatch(overrides = {}) {
  return {
    disk_number: 0,
    disk_fingerprint: fingerprint,
    partition_scheme: "gpt",
    partition_number: 1,
    partition_first_lba: 2048,
    partition_last_lba: 4095,
    ...overrides,
  };
}

function makeInputs(overrides = {}) {
  const match = makePartitionMatch();
  return {
    generatedAt: "2026-12-22T12:00:00.000Z",
    diskInventory: makeDisk(),
    uefiBootReport: {
      status: "available",
      mutations_applied: false,
      firmware_writes_enabled: false,
      boot_order: ["0001"],
      options: [],
      findings: [],
    },
    uefiBootMapReport: {
      status: "available",
      mutations_applied: false,
      references: [
        { boot_option: "Boot0001", status: "matched_unique", matches: [match] },
        { boot_option: "Boot0002", status: "matched_unique", matches: [makePartitionMatch({ disk_fingerprint: otherFingerprint })] },
        { boot_option: "Boot0003", status: "matched_unique", matches: [makePartitionMatch({ partition_last_lba: 7000 })] },
      ],
    },
    efiFileSystemReports: { "efi-key": makeEFI() },
    bcdPartitionMapReports: {
      "efi-key": {
        status: "available",
        mutations_applied: false,
        references: [
          { object_guid: "{BCD}", status: "matched_unique", matches: [match] },
          { object_guid: "{OTHER}", status: "matched_unique", matches: [makePartitionMatch({ disk_fingerprint: otherFingerprint })] },
        ],
      },
    },
    ntfsPreview: makeNTFSPreview(),
    ntfsJournalSelection: {
      stable_id: fingerprint,
      partition_number: 3,
      first_lba: 8192,
      last_lba: 9999,
    },
    ntfsEvidenceReport: { status: "available", physical_read_only_proven: false, mutations_applied: false },
    ntfsUSN: { report: { status: "available" }, events: [] },
    ntfsLogFile: { report: { status: "available" }, records: [], transactions: [] },
    windowsOfflineDiscovery: {
      status: "available",
      installations: [{ id: "selection-test", volume_ref: "Volume{test}", windows_directory: "Windows" }],
      volumes: [{ volume_ref: "Volume{test}", drive_letters: ["D:"], physical_backing: {
        schema_version: "1.0.0",
        volume_ref: "Volume{test}",
        status: "correlated",
        disk_enumeration_status: "ok",
        disks_inspected: 1,
        coverage_complete: true,
        mutations_applied: false,
        disk_writes_enabled: false,
        physical_read_only_proven: false,
        exclusive_access_proven: false,
        tools_invoked: false,
        findings: [],
        extents: [{
          index: 0,
          disk_number: 0,
          starting_offset_bytes: 4 * 1024 * 1024,
          extent_length_bytes: 925_696,
          status: "matched_unique",
          disk_fingerprint: fingerprint,
          partition_scheme: "gpt",
          logical_sector_size_bytes: 512,
          partition_number: 3,
          partition_first_lba: 8192,
          partition_last_lba: 9999,
        }],
      } }],
    },
    windowsOfflineSelection: {
      selected: true,
      status: "available",
      mutations_applied: false,
      disk_writes_enabled: false,
      tools_invoked: false,
      selection_id: "selection-test",
      installation: { id: "selection-test", volume_ref: "Volume{test}", windows_directory: "Windows" },
      volume: { volume_ref: "Volume{test}", drive_letters: ["D:"], physical_backing: {
        schema_version: "1.0.0",
        volume_ref: "Volume{test}",
        status: "correlated",
        disk_enumeration_status: "ok",
        disks_inspected: 1,
        coverage_complete: true,
        mutations_applied: false,
        disk_writes_enabled: false,
        physical_read_only_proven: false,
        exclusive_access_proven: false,
        tools_invoked: false,
        findings: [],
        extents: [{
          index: 0,
          disk_number: 0,
          starting_offset_bytes: 4 * 1024 * 1024,
          extent_length_bytes: 925_696,
          status: "matched_unique",
          disk_fingerprint: fingerprint,
          partition_scheme: "gpt",
          logical_sector_size_bytes: 512,
          partition_number: 3,
          partition_first_lba: 8192,
          partition_last_lba: 9999,
        }],
      } },
    },
    ...overrides,
  };
}

test("assembles a single case and keeps exact disk, EFI/BCD and NTFS correlations", () => {
  const report = buildPhysicalRescueCase(makeInputs());
  assert.equal(report.report_type, "soptraz-field-rescue-case");
  assert.equal(report.target.stable_id, fingerprint);
  assert.deepEqual(report.target.selected_partition, {
    number: 3,
    first_lba: 8192,
    last_lba: 9999,
    filesystem: "NTFS",
    volume_bytes: 900_000,
  });
  assert.equal(report.sections.uefi_partition_map.report.references.length, 1);
  assert.equal(report.sections.efi_filesystem_inspections.reports.length, 1);
  assert.equal(report.sections.bcd_partition_maps.reports.length, 1);
  assert.equal(report.sections.bcd_partition_maps.reports[0].report.references.length, 1);
  assert.equal(report.sections.ntfs.status, "correlated");
  assert.equal(report.sections.windows_offline.status, "correlated");
  assert.equal(report.coverage.exact_disk_links, 5);
  assert.equal(report.safety.physical_read_only_proven, false);
  assert.equal(report.safety.exclusive_access_proven, false);
});

test("does not attach NTFS timeline when selection identity or LBA differs", () => {
  const inputs = makeInputs({
    ntfsJournalSelection: {
      stable_id: otherFingerprint,
      partition_number: 3,
      first_lba: 8192,
      last_lba: 9999,
    },
  });
  const report = buildPhysicalRescueCase(inputs);
  assert.equal(report.sections.ntfs.status, "not_correlated");
  assert.equal(report.sections.ntfs.correlated_timeline, null);
  assert.equal(report.sections.ntfs.usn_journal, null);
  assert.equal(report.sections.ntfs.unlinked_capture.status, "not_correlated");
});

test("rejects ambiguous partitions and stale EFI or UEFI LBA references", () => {
  const disk = makeDisk();
  disk.partition_table.partitions.push(
    { number: 1, first_lba: 5000, last_lba: 6000 },
    { number: 3, first_lba: 12000, last_lba: 13000 },
  );
  const report = buildPhysicalRescueCase(makeInputs({ diskInventory: disk }));
  assert.equal(report.sections.uefi_partition_map.status, "not_correlated");
  assert.equal(report.sections.efi_filesystem_inspections.status, "not_correlated");
  assert.equal(report.sections.bcd_partition_maps.status, "not_correlated");
  assert.equal(report.sections.ntfs.status, "not_correlated");
  assert.equal(report.coverage.exact_disk_links, 0);
});

test("keeps Windows offline selection separate when physical extents are unavailable", () => {
  const inputs = makeInputs();
  delete inputs.windowsOfflineDiscovery.volumes[0].physical_backing;
  delete inputs.windowsOfflineSelection.volume.physical_backing;
  const report = buildPhysicalRescueCase(inputs);
  assert.equal(report.sections.windows_offline.status, "captured_unlinked");
  assert.equal(report.sections.windows_offline.relation, "not_correlated_to_physical_partition");
  assert.match(report.sections.windows_offline.reason, /No se correlaciona por letra/);
});

test("reports mutation flags without claiming physical read-only or exclusive access", () => {
  const report = buildPhysicalRescueCase(makeInputs({
    uefiBootReport: { status: "partial", mutations_applied: true, firmware_writes_enabled: false },
  }));
  assert.equal(report.safety.mutation_state, "mutations_reported");
  assert.equal(report.safety.mutations_reported_by_any_source, true);
  assert.equal(report.safety.physical_read_only_proven, false);
  assert.equal(report.safety.exclusive_access_proven, false);
  assert.equal(report.safety.case_export_performed_disk_io, false);
});

test("marks absent sources as not_collected rather than as clean or empty", () => {
  const report = buildPhysicalRescueCase({ diskInventory: null });
  assert.equal(report.sections.uefi_firmware.status, "not_collected");
  assert.equal(report.sections.uefi_partition_map.status, "not_collected");
  assert.equal(report.sections.ntfs.status, "not_collected");
  assert.equal(report.coverage_status, "partial");
});

test("rejects duplicate exact matches in a firmware or BCD reference", () => {
  const inputs = makeInputs();
  const duplicate = makePartitionMatch();
  inputs.uefiBootMapReport.references[0].matches.push(duplicate);
  inputs.bcdPartitionMapReports["efi-key"].references[0].matches.push(duplicate);
  const report = buildPhysicalRescueCase(inputs);
  assert.equal(report.sections.uefi_partition_map.status, "not_correlated");
  assert.equal(report.sections.bcd_partition_maps.status, "not_correlated");
  assert.equal(report.coverage.exact_disk_links, 3);
});


test("never downgrades globally ambiguous UEFI or BCD references to unique target matches", () => {
  const inputs = makeInputs();
  inputs.uefiBootMapReport.references[0].status = "ambiguous";
  inputs.bcdPartitionMapReports["efi-key"].references[0].status = "ambiguous";
  const report = buildPhysicalRescueCase(inputs);
  assert.equal(report.sections.uefi_partition_map.status, "not_correlated");
  assert.equal(report.sections.uefi_partition_map.report.references.length, 0);
  assert.equal(report.sections.bcd_partition_maps.status, "not_correlated");
  assert.equal(report.sections.bcd_partition_maps.reports.length, 0);
  assert.equal(report.coverage.exact_disk_links, 3);
});


test("correlates Windows offline only through complete exact volume extents", () => {
  const report = buildPhysicalRescueCase(makeInputs());
  assert.equal(report.sections.windows_offline.status, "correlated");
  assert.equal(report.sections.windows_offline.relation, "exact_volume_extents_to_selected_physical_partitions");
  assert.equal(report.sections.windows_offline.selection.selection_id, "selection-test");
  assert.equal(report.sections.windows_offline.registry_metadata, null);
  assert.equal(report.sections.windows_offline.evtx_probe, null);
});

test("keeps Windows offline unlinked when one volume extent is not matched", () => {
  const inputs = makeInputs();
  const volume = inputs.windowsOfflineSelection.volume;
  volume.physical_backing.extents.push({
    index: 1,
    disk_number: 9,
    starting_offset_bytes: 0,
    extent_length_bytes: 4096,
    status: "unresolved",
  });
  volume.physical_backing.status = "partial";
  volume.physical_backing.coverage_complete = false;
  inputs.windowsOfflineDiscovery.volumes[0].physical_backing = volume.physical_backing;
  const report = buildPhysicalRescueCase(inputs);
  assert.equal(report.sections.windows_offline.status, "captured_unlinked");
  assert.equal(report.sections.windows_offline.selection, null);
});

test("does not attach stale Registry or EVTX captures from a different installation selection", () => {
  const inputs = makeInputs({
    windowsOfflineMetadata: { selection: { selection_id: "older-selection" }, status: "available" },
    windowsOfflineEVTX: { selection: { selection_id: "older-selection" }, status: "available" },
  });
  const report = buildPhysicalRescueCase(inputs);
  assert.equal(report.sections.windows_offline.status, "correlated");
  assert.equal(report.sections.windows_offline.registry_metadata, null);
  assert.equal(report.sections.windows_offline.evtx_probe, null);
});


test("does not correlate Windows offline when a backing extent byte range disagrees with its partition LBAs", () => {
  const inputs = makeInputs();
  inputs.windowsOfflineSelection.volume.physical_backing.extents[0].extent_length_bytes -= 512;
  inputs.windowsOfflineDiscovery.volumes[0].physical_backing = inputs.windowsOfflineSelection.volume.physical_backing;
  const report = buildPhysicalRescueCase(inputs);
  assert.equal(report.sections.windows_offline.status, "captured_unlinked");
  assert.equal(report.sections.windows_offline.selection, null);
});


test("uses the fresh Windows offline selection backing when the earlier discovery snapshot is missing it", () => {
  const inputs = makeInputs();
  delete inputs.windowsOfflineDiscovery.volumes[0].physical_backing;
  const report = buildPhysicalRescueCase(inputs);
  assert.equal(report.sections.windows_offline.status, "correlated");
  assert.equal(report.sections.windows_offline.selection.selection_id, "selection-test");
});

test("does not preserve an older discovery link after the current Windows selection becomes uncorrelated", () => {
  const inputs = makeInputs();
  inputs.windowsOfflineSelection.volume.physical_backing.extents[0].extent_length_bytes -= 512;
  const report = buildPhysicalRescueCase(inputs);
  assert.equal(report.sections.windows_offline.status, "captured_unlinked");
  assert.equal(report.sections.windows_offline.selection, null);
  assert.equal(report.sections.windows_offline.registry_metadata, null);
});



test("does not correlate a forged volume topology with overlapping extents on a secondary disk", () => {
  const inputs = makeInputs();
  const backing = inputs.windowsOfflineSelection.volume.physical_backing;
  backing.disks_inspected = 2;
  const duplicateRange = {
    index: 1,
    disk_number: 7,
    starting_offset_bytes: 1 << 20,
    extent_length_bytes: 1 << 20,
    status: "matched_unique",
    disk_fingerprint: otherFingerprint,
    partition_scheme: "gpt",
    logical_sector_size_bytes: 512,
    partition_number: 1,
    partition_first_lba: 2048,
    partition_last_lba: 4095,
  };
  backing.extents.push(
    duplicateRange,
    { ...duplicateRange, index: 2, starting_offset_bytes: (1 << 20) + 512, extent_length_bytes: 4095 * 512, partition_number: 2, partition_first_lba: 2049, partition_last_lba: 6143 },
  );
  inputs.windowsOfflineDiscovery.volumes[0].physical_backing = backing;
  const report = buildPhysicalRescueCase(inputs);
  assert.equal(report.sections.windows_offline.status, "captured_unlinked");
  assert.equal(report.sections.windows_offline.selection, null);
});


test("links an MBR/GPT snapshot comparison only when source, geometry and the current partition table agree", () => {
  const comparison = {
    status: "compared",
    schema_version: "1.0.0",
    source_stable_id: fingerprint,
    disk_size_bytes: 20_000_000,
    logical_sector_size_bytes: 512,
    mbr_captured_at: "2026-12-20T12:00:00.000Z",
    gpt_captured_at: "2026-12-21T12:00:00.000Z",
    capture_chronology: "mbr_before_gpt",
    mbr_data_partition_count: 2,
    mbr_logical_partition_count: 1,
    gpt_partition_count: 2,
    matched_range_count: 2,
    range_matches: [
      {
        mbr: { scheme: "mbr", number: 1, first_lba: 2048, last_lba: 4095, size_bytes: 1_048_576, mbr_type: 7 },
        gpt: { scheme: "gpt", number: 1, first_lba: 2048, last_lba: 4095, size_bytes: 1_048_576, gpt_type_guid: "ebd0a0a2-b9e5-4433-87c0-68b6b72699c7" },
      },
      {
        mbr: { scheme: "mbr", number: 5, first_lba: 8192, last_lba: 9999, size_bytes: 925_696, mbr_type: 0x83, is_logical: true },
        gpt: { scheme: "gpt", number: 3, first_lba: 8192, last_lba: 9999, size_bytes: 925_696, gpt_type_guid: "0fc63daf-8483-4772-8e79-3d69d8477de4" },
      },
    ],
    mbr_only: [],
    gpt_only: [],
    layout_ranges_identical: true,
    restore_enabled: false,
    disk_writes_enabled: false,
    scope_note: "LBA ranges only.",
  };
  const report = buildPhysicalRescueCase(makeInputs({
    partitionMetadataComparison: {
      status: "compared",
      mbr_backup_name: "before.zip",
      gpt_backup_name: "after.zip",
      comparison,
    },
  }));
  assert.equal(report.sections.partition_metadata_comparison.status, "correlated");
  assert.equal(report.sections.partition_metadata_comparison.report.source_stable_id, fingerprint);
  assert.equal(report.coverage.sources.find((item) => item.source === "partition_metadata_snapshot_comparison").status, "correlated");
});

test("keeps a partition archive comparison unlinked when its physical identity differs", () => {
  const report = buildPhysicalRescueCase(makeInputs({
    partitionMetadataComparison: {
      status: "compared",
      comparison: {
        status: "compared",
        source_stable_id: otherFingerprint,
        disk_size_bytes: 20_000_000,
        logical_sector_size_bytes: 512,
        matched_range_count: 0,
        range_matches: [],
        mbr_only: [],
        gpt_only: [],
        mbr_data_partition_count: 0,
        gpt_partition_count: 0,
        restore_enabled: false,
        disk_writes_enabled: false,
      },
    },
  }));
  assert.equal(report.sections.partition_metadata_comparison.status, "captured_unlinked");
  assert.equal(report.sections.partition_metadata_comparison.report, null);
  assert.equal(report.coverage.sources.find((item) => item.source === "partition_metadata_snapshot_comparison").status, "captured_unlinked");
});
