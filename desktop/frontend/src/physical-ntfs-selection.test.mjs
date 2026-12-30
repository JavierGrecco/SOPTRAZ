import assert from "node:assert/strict";
import test from "node:test";
import { buildPhysicalNTFSJournalSelection } from "./physical-ntfs-selection.mjs";

function fixture() {
  const stableID = "sha256:" + "a".repeat(64);
  return {
    report: {
      device: { stable_id: stableID },
      collection_status: "ok",
      identity_verified: true,
      physical_bus_supported: true,
      read_only_handle: true,
      exclusive_access_proven: false,
      mutations_applied: false,
      partition_table: {
        status: "valid",
        scheme: "GPT",
        partitions: [{ number: 3, first_lba: 2048, last_lba: 4095 }],
      },
    },
    preview: {
      inspection: {
        status: "partial",
        disk_fingerprint: stableID,
        partition_scheme: "GPT",
        partition_number: 3,
        partition_first_lba: 2048,
        partition_last_lba: 4095,
        read_only_handle: true,
        exclusive_access_proven: false,
        mutations_applied: false,
        physical_read_only_proven: false,
        scan_report: { filesystem: "NTFS", volume_bytes: 1024 },
      },
    },
  };
}

test("accepts only the exact revalidated physical NTFS partition", () => {
  const { report, preview } = fixture();
  assert.deepEqual(buildPhysicalNTFSJournalSelection(report, preview), {
    stable_id: report.device.stable_id,
    partition_number: 3,
    first_lba: 2048,
    last_lba: 4095,
  });
});

for (const [name, mutate] of [
  ["disk fingerprint", (report, preview) => { preview.inspection.disk_fingerprint = "sha256:" + "b".repeat(64); }],
  ["partition scheme", (_report, preview) => { preview.inspection.partition_scheme = "MBR"; }],
  ["partition number", (_report, preview) => { preview.inspection.partition_number = 4; }],
  ["first LBA", (_report, preview) => { preview.inspection.partition_first_lba = 2049; }],
  ["last LBA", (_report, preview) => { preview.inspection.partition_last_lba = 4096; }],
  ["unverified read-only handle", (_report, preview) => { preview.inspection.read_only_handle = false; }],
  ["partial disk inventory", (report) => { report.collection_status = "partial"; }],
]) {
  test("rejects a mismatched " + name, () => {
    const { report, preview } = fixture();
    mutate(report, preview);
    assert.equal(buildPhysicalNTFSJournalSelection(report, preview), null);
  });
}

test("rejects ambiguous duplicate partition numbers", () => {
  const { report, preview } = fixture();
  report.partition_table.partitions.push({ number: 3, first_lba: 2048, last_lba: 4095 });
  assert.equal(buildPhysicalNTFSJournalSelection(report, preview), null);
});

test("rejects LBA values outside JavaScript's exact integer range", () => {
  const { report, preview } = fixture();
  report.partition_table.partitions[0].last_lba = Number.MAX_SAFE_INTEGER + 1;
  preview.inspection.partition_last_lba = Number.MAX_SAFE_INTEGER + 1;
  assert.equal(buildPhysicalNTFSJournalSelection(report, preview), null);
});
