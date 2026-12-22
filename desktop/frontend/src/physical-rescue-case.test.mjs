import test from "node:test";
import assert from "node:assert/strict";
import { buildPhysicalRescueCase } from "./physical-rescue-case.mjs";

const fingerprint = "sha256:" + "a".repeat(64);
const otherFingerprint = "sha256:" + "b".repeat(64);

function makeDisk() {
  return {
    device: { name: "PhysicalDrive0", stable_id: fingerprint, capacity_bytes: 20_000_000 },
    disk_size_bytes: 20_000_000,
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
        { number: 1, first_lba: 2048, last_lba: 4095 },
        { number: 3, first_lba: 8192, last_lba: 9999 },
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
      volumes: [{ volume_ref: "Volume{test}", drive_letters: ["D:"] }],
    },
    windowsOfflineSelection: {
      selected: true,
      selection_id: "selection-test",
      volume: { volume_ref: "Volume{test}", drive_letters: ["D:"] },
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
  assert.equal(report.sections.windows_offline.status, "captured_unlinked");
  assert.equal(report.coverage.exact_disk_links, 4);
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
  const report = buildPhysicalRescueCase(makeInputs());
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
  assert.equal(report.coverage.exact_disk_links, 2);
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
  assert.equal(report.coverage.exact_disk_links, 2);
});
