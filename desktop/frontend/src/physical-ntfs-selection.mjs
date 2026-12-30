export function buildPhysicalNTFSJournalSelection(report, preview) {
  const inspection = preview?.inspection;
  const scan = inspection?.scan_report;
  const device = report?.device;
  const table = report?.partition_table;
  const partitionNumber = inspection?.partition_number;

  if (
    !report?.identity_verified ||
    !report.physical_bus_supported ||
    report.collection_status !== "ok" ||
    !report.read_only_handle ||
    report.exclusive_access_proven ||
    report.mutations_applied ||
    table?.status !== "valid" ||
    !device?.stable_id ||
    inspection?.status !== "available" && inspection?.status !== "partial" ||
    inspection.disk_fingerprint !== device.stable_id ||
    inspection.partition_scheme !== table.scheme ||
    !Number.isSafeInteger(partitionNumber) ||
    partitionNumber <= 0 ||
    !Number.isSafeInteger(scan?.volume_bytes) ||
    scan.filesystem !== "NTFS" ||
    scan.volume_bytes <= 0 ||
    inspection.read_only_handle !== true ||
    inspection.exclusive_access_proven ||
    inspection.mutations_applied ||
    inspection.physical_read_only_proven
  ) {
    return null;
  }

  const matches = (table.partitions ?? []).filter((partition) => partition.number === partitionNumber);
  if (matches.length !== 1) return null;

  const [partition] = matches;
  if (
    !Number.isSafeInteger(partition.first_lba) ||
    !Number.isSafeInteger(partition.last_lba) ||
    partition.last_lba < partition.first_lba ||
    inspection.partition_first_lba !== partition.first_lba ||
    inspection.partition_last_lba !== partition.last_lba
  ) {
    return null;
  }

  return {
    stable_id: device.stable_id,
    partition_number: partition.number,
    first_lba: partition.first_lba,
    last_lba: partition.last_lba,
  };
}
