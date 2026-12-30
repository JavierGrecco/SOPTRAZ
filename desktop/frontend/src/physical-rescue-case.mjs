import { buildPhysicalNTFSJournalSelection } from "./physical-ntfs-selection.mjs";

const NOT_COLLECTED = "not_collected";

function hasStableFingerprint(value) {
  return typeof value === "string" && /^sha256:[0-9a-f]{64}$/.test(value);
}

function diskIdentityIsCorrelatable(disk) {
  return Boolean(
    disk &&
    disk.collection_status === "ok" &&
    disk.identity_verified === true &&
    disk.physical_bus_supported === true &&
    disk.read_only_handle === true &&
    disk.exclusive_access_proven === false &&
    disk.mutations_applied === false &&
    disk.partition_table?.status === "valid" &&
    hasStableFingerprint(disk.device?.stable_id)
  );
}

function exactPartitionFor(disk, identity) {
  if (!diskIdentityIsCorrelatable(disk) || !identity) return null;
  if (identity.disk_fingerprint !== disk.device.stable_id) return null;
  if (identity.partition_scheme !== disk.partition_table.scheme) return null;

  const number = identity.partition_number;
  const first = identity.partition_first_lba;
  const last = identity.partition_last_lba;
  if (
    !Number.isSafeInteger(number) || number <= 0 ||
    !Number.isSafeInteger(first) || first < 0 ||
    !Number.isSafeInteger(last) || last < first
  ) return null;

  const matches = (disk.partition_table.partitions ?? []).filter((entry) => entry.number === number);
  if (matches.length !== 1) return null;
  const partition = matches[0];
  if (
    !Number.isSafeInteger(partition.first_lba) ||
    !Number.isSafeInteger(partition.last_lba) ||
    partition.first_lba !== first ||
    partition.last_lba !== last
  ) return null;
  return partition;
}

function isSafeEFIInspection(report) {
  const filesystem = report?.filesystem_report;
  const bcd = report?.bcd_store_report;
  return Boolean(
    report &&
    (report.status === "available" || report.status === "partial") &&
    report.read_only_handle === true &&
    report.exclusive_access_proven === false &&
    report.mutations_applied === false &&
    report.physical_read_only_proven !== true &&
    filesystem &&
    filesystem.mutations_applied === false &&
    filesystem.volume_mounted === false &&
    filesystem.files_executed === false &&
    (!bcd || (
      bcd.mutations_applied === false &&
      bcd.disk_writes_enabled === false &&
      bcd.tools_invoked === false
    ))
  );
}

function volumeExtentsHaveNoOverlaps(extents) {
  for (let index = 0; index < extents.length; index++) {
    const current = extents[index];
    const currentEnd = current.starting_offset_bytes + current.extent_length_bytes;
    for (let previousIndex = 0; previousIndex < index; previousIndex++) {
      const previous = extents[previousIndex];
      const previousEnd = previous.starting_offset_bytes + previous.extent_length_bytes;
      if (
        previous.disk_number === current.disk_number &&
        previous.starting_offset_bytes < currentEnd &&
        current.starting_offset_bytes < previousEnd
      ) return false;
    }
  }
  return true;
}

function volumeExtentByteRangeIsExact(extent) {
  const sector = extent?.logical_sector_size_bytes;
  const first = extent?.partition_first_lba;
  const last = extent?.partition_last_lba;
  if (
    (sector !== 512 && sector !== 4096) ||
    !Number.isSafeInteger(first) || first < 0 ||
    !Number.isSafeInteger(last) || last < first
  ) return false;
  const sectorCount = last - first + 1;
  const expectedStart = first * sector;
  const expectedLength = sectorCount * sector;
  return Number.isSafeInteger(expectedStart) &&
    Number.isSafeInteger(expectedLength) &&
    Number.isSafeInteger(expectedStart + expectedLength) &&
    extent.starting_offset_bytes === expectedStart &&
    extent.extent_length_bytes === expectedLength;
}

function exactVolumeExtentForTarget(disk, extent) {
  const partition = exactPartitionFor(disk, {
    disk_fingerprint: extent?.disk_fingerprint,
    partition_scheme: extent?.partition_scheme,
    partition_number: extent?.partition_number,
    partition_first_lba: extent?.partition_first_lba,
    partition_last_lba: extent?.partition_last_lba,
  });
  const sector = disk?.logical_sector_size_bytes;
  if (
    !partition ||
    !Number.isSafeInteger(sector) ||
    sector <= 0 ||
    extent.logical_sector_size_bytes !== sector
  ) return null;
  const sectorCount = partition.last_lba - partition.first_lba + 1;
  const expectedStart = partition.first_lba * sector;
  const expectedLength = sectorCount * sector;
  if (
    !Number.isSafeInteger(expectedStart) ||
    !Number.isSafeInteger(expectedLength) ||
    !Number.isSafeInteger(expectedStart + expectedLength) ||
    extent.starting_offset_bytes !== expectedStart ||
    extent.extent_length_bytes !== expectedLength
  ) return null;
  return partition;
}

function matchesSelection(left, right) {
  return Boolean(
    left && right &&
    left.stable_id === right.stable_id &&
    left.partition_number === right.partition_number &&
    left.first_lba === right.first_lba &&
    left.last_lba === right.last_lba
  );
}

function filteredReferences(references, disk) {
  const result = [];
  for (const reference of references ?? []) {
    // The native map has already considered every physical disk. Never turn an
    // ambiguous global match into a unique match by filtering out other disks.
    if (reference.status !== "matched_unique" || (reference.matches ?? []).length !== 1) continue;
    const matches = reference.matches.filter((match) => exactPartitionFor(disk, match));
    if (matches.length === 1) result.push({ ...reference, matches });
  }
  return result;
}

function section(status, relation, report = null, extra = {}) {
  return { status, relation, report, ...extra };
}

function correlatedPartitionMetadataComparison(snapshot, disk) {
  const comparison = snapshot?.comparison;
  if (
    snapshot?.status !== "compared" ||
    comparison?.status !== "compared" ||
    !diskIdentityIsCorrelatable(disk) ||
    comparison.source_stable_id !== disk.device.stable_id ||
    comparison.disk_size_bytes !== disk.disk_size_bytes ||
    comparison.logical_sector_size_bytes !== disk.logical_sector_size_bytes ||
    comparison.restore_enabled !== false ||
    comparison.disk_writes_enabled !== false ||
    !Array.isArray(comparison.range_matches) ||
    !Array.isArray(comparison.mbr_only) ||
    !Array.isArray(comparison.gpt_only) ||
    comparison.matched_range_count !== comparison.range_matches.length ||
    comparison.mbr_data_partition_count !== comparison.range_matches.length + comparison.mbr_only.length ||
    comparison.gpt_partition_count !== comparison.range_matches.length + comparison.gpt_only.length
  ) return null;

  const validSide = (partition) =>
    partition && Number.isSafeInteger(partition.number) && partition.number > 0 &&
    Number.isSafeInteger(partition.first_lba) && partition.first_lba >= 0 &&
    Number.isSafeInteger(partition.last_lba) && partition.last_lba >= partition.first_lba;
  const allPartitions = [
    ...comparison.range_matches.flatMap((match) => [match.mbr, match.gpt]),
    ...comparison.mbr_only,
    ...comparison.gpt_only,
  ];
  if (!allPartitions.every(validSide)) return null;

  const currentScheme = disk.partition_table.scheme;
  if (currentScheme !== "mbr" && currentScheme !== "gpt") return null;
  const archivedCurrentSide = currentScheme === "mbr"
    ? [...comparison.range_matches.map((match) => match.mbr), ...comparison.mbr_only]
    : [...comparison.range_matches.map((match) => match.gpt), ...comparison.gpt_only];
  const currentPartitions = (disk.partition_table.partitions ?? [])
    .filter((partition) => currentScheme !== "mbr" || partition.is_extended !== true)
    .slice()
    .sort((left, right) => left.first_lba - right.first_lba || left.number - right.number);
  archivedCurrentSide.sort((left, right) => left.first_lba - right.first_lba || left.number - right.number);
  if (archivedCurrentSide.length !== currentPartitions.length) return null;
  for (let index = 0; index < currentPartitions.length; index++) {
    const archived = archivedCurrentSide[index];
    const current = currentPartitions[index];
    if (archived.number !== current.number ||
        archived.first_lba !== current.first_lba ||
        archived.last_lba !== current.last_lba) return null;
    if (currentScheme === "mbr" && archived.mbr_type !== current.mbr_type) return null;
    if (currentScheme === "gpt" && archived.gpt_type_guid !== current.type_guid) return null;
  }
  return comparison;
}


function summarizeMutationReporting(reports) {
  const candidates = reports.filter((value) => value && typeof value === "object");
  const observed = candidates.some((value) => value.mutations_applied === true);
  const reported = candidates.some((value) => value.mutations_applied === false);
  const writesEnabled = candidates.some((value) =>
    value.disk_writes_enabled === true ||
    value.firmware_writes_enabled === true ||
    value.execution_enabled === true
  );
  return {
    mutation_state: observed
      ? "mutations_reported"
      : reported
        ? "no_mutations_reported_by_attached_sources"
        : "not_assessed",
    mutations_reported_by_any_source: observed,
    disk_writes_enabled_reported_by_any_source: writesEnabled,
  };
}

export function buildPhysicalRescueCase(input = {}) {
  const disk = input.diskInventory ?? null;
  const stableID = disk?.device?.stable_id ?? null;
  const canCorrelateDisk = diskIdentityIsCorrelatable(disk);

  const uefiReferences = filteredReferences(input.uefiBootMapReport?.references, disk);
  const uefiMap = input.uefiBootMapReport
    ? {
        ...input.uefiBootMapReport,
        references: uefiReferences,
      }
    : null;

  const efiReports = Object.entries(input.efiFileSystemReports ?? {});
  const exactEFI = efiReports.filter(([, report]) =>
    canCorrelateDisk &&
    exactPartitionFor(disk, report) !== null &&
    isSafeEFIInspection(report)
  );
  const exactEFIKeys = new Set(exactEFI.map(([key]) => key));

  const bcdReports = Object.entries(input.bcdPartitionMapReports ?? {});
  const exactBCD = bcdReports
    .filter(([key, report]) => {
      if (!exactEFIKeys.has(key) || report?.mutations_applied !== false) return false;
      return filteredReferences(report.references, disk).length > 0;
    })
    .map(([key, report]) => ({
      efi_inspection_key: key,
      report: {
        ...report,
        references: filteredReferences(report.references, disk),
      },
    }));

  const validatedPartitionMetadataComparison = correlatedPartitionMetadataComparison(input.partitionMetadataComparison, disk);
  const validatedNTFSSelection = buildPhysicalNTFSJournalSelection(disk, input.ntfsPreview ?? null);
  const ntfsSelection = matchesSelection(validatedNTFSSelection, input.ntfsJournalSelection)
    ? validatedNTFSSelection
    : null;
  const ntfsExact = Boolean(ntfsSelection);

  const windowsOfflineCaptured = Boolean(
    input.windowsOfflineDiscovery ||
    input.windowsOfflineSelection ||
    input.windowsOfflineMetadata ||
    input.windowsOfflineEVTX
  );

  function correlatedVolumeBacking(volume) {
    const backing = volume?.physical_backing;
    if (
      !volume ||
      !backing ||
      backing.status !== "correlated" ||
      backing.coverage_complete !== true ||
      backing.volume_ref !== volume.volume_ref ||
      backing.disk_enumeration_status !== "ok" ||
      !Number.isSafeInteger(backing.disks_inspected) ||
      backing.disks_inspected <= 0 ||
      backing.mutations_applied !== false ||
      backing.disk_writes_enabled !== false ||
      backing.physical_read_only_proven !== false ||
      backing.exclusive_access_proven !== false ||
      backing.tools_invoked !== false ||
      !Array.isArray(backing.extents) ||
      backing.extents.length === 0 ||
      backing.extents.length > 128 ||
      !volumeExtentsHaveNoOverlaps(backing.extents) ||
      backing.extents.some((extent, index) =>
        extent.index !== index ||
        extent.status !== "matched_unique" ||
        !Number.isSafeInteger(extent.disk_number) ||
        extent.disk_number < 0 ||
        extent.disk_number > 4095 ||
        !Number.isSafeInteger(extent.starting_offset_bytes) ||
        extent.starting_offset_bytes < 0 ||
        !Number.isSafeInteger(extent.extent_length_bytes) ||
        extent.extent_length_bytes <= 0 ||
        typeof extent.disk_fingerprint !== "string" ||
        !/^sha256:[0-9a-f]{64}$/.test(extent.disk_fingerprint) ||
        (extent.partition_scheme !== "gpt" && extent.partition_scheme !== "mbr") ||
        (extent.logical_sector_size_bytes !== 512 && extent.logical_sector_size_bytes !== 4096) ||
        !Number.isSafeInteger(extent.partition_number) ||
        extent.partition_number <= 0 ||
        !Number.isSafeInteger(extent.partition_first_lba) ||
        extent.partition_first_lba < 0 ||
        !Number.isSafeInteger(extent.partition_last_lba) ||
        extent.partition_last_lba < extent.partition_first_lba ||
        !volumeExtentByteRangeIsExact(extent)
      )
    ) return null;

    const targetExtents = backing.extents.filter((extent) =>
      extent.disk_fingerprint === disk?.device?.stable_id &&
      exactVolumeExtentForTarget(disk, extent) !== null
    );
    return targetExtents.length > 0 ? { backing, targetExtents } : null;
  }

  const discoveryInstallations = input.windowsOfflineDiscovery?.installations ?? [];
  const discoveryVolumes = input.windowsOfflineDiscovery?.volumes ?? [];
  const correlatedWindowsInstallations = [];
  for (const installation of discoveryInstallations) {
    const volume = discoveryVolumes.find((candidate) =>
      candidate.volume_ref === installation.volume_ref
    );
    const correlated = correlatedVolumeBacking(volume);
    if (correlated) {
      correlatedWindowsInstallations.push({
        installation,
        volume,
        backing: correlated.backing,
        target_extents: correlated.targetExtents,
      });
    }
  }

  const selectedOfflineWasReported = input.windowsOfflineSelection?.selected === true;
  const selectedOffline = selectedOfflineWasReported &&
    (input.windowsOfflineSelection.status === "available" || input.windowsOfflineSelection.status === "partial") &&
    input.windowsOfflineSelection.mutations_applied === false &&
    input.windowsOfflineSelection.disk_writes_enabled === false &&
    input.windowsOfflineSelection.tools_invoked === false
    ? input.windowsOfflineSelection
    : null;
  const selectedBacking = selectedOffline
    ? correlatedVolumeBacking(selectedOffline.volume)
    : null;
  const selectedWindowsLink = selectedOffline &&
    selectedBacking &&
    selectedOffline.selection_id === selectedOffline.installation?.id &&
    selectedOffline.installation?.volume_ref === selectedOffline.volume?.volume_ref
    ? {
        installation: selectedOffline.installation,
        volume: selectedOffline.volume,
        backing: selectedBacking.backing,
        target_extents: selectedBacking.targetExtents,
      }
    : null;

  // A freshly revalidated selection is authoritative. Do not let an older
  // discovery snapshot keep a link alive when the current selection failed.
  const effectiveWindowsInstallations = selectedOfflineWasReported
    ? (selectedWindowsLink ? [selectedWindowsLink] : [])
    : correlatedWindowsInstallations;
  const windowsOfflineCorrelated = canCorrelateDisk && effectiveWindowsInstallations.length > 0;
  const windowsLinkedExtentKeys = new Set();
  for (const item of effectiveWindowsInstallations) {
    for (const extent of item.target_extents) {
      windowsLinkedExtentKeys.add([
        item.volume.volume_ref,
        extent.disk_fingerprint,
        extent.partition_scheme,
        extent.partition_number,
        extent.partition_first_lba,
        extent.partition_last_lba,
      ].join(":"));
    }
  }
  const selectedRegistryCapture = input.windowsOfflineMetadata?.selection;
  const selectedEVTXCapture = input.windowsOfflineEVTX?.selection;
  const safeWindowsMetadata = selectedWindowsLink &&
    selectedRegistryCapture?.selected === true &&
    selectedRegistryCapture.selection_id === selectedOffline.selection_id &&
    selectedRegistryCapture.installation?.id === selectedOffline.installation?.id &&
    selectedRegistryCapture.volume?.volume_ref === selectedOffline.volume?.volume_ref &&
    input.windowsOfflineMetadata.mutations_applied === false &&
    input.windowsOfflineMetadata.disk_writes_enabled === false &&
    input.windowsOfflineMetadata.tools_invoked === false
    ? input.windowsOfflineMetadata
    : null;
  const safeWindowsEVTX = selectedWindowsLink &&
    selectedEVTXCapture?.selected === true &&
    selectedEVTXCapture.selection_id === selectedOffline.selection_id &&
    selectedEVTXCapture.installation?.id === selectedOffline.installation?.id &&
    selectedEVTXCapture.volume?.volume_ref === selectedOffline.volume?.volume_ref &&
    input.windowsOfflineEVTX.mutations_applied === false &&
    input.windowsOfflineEVTX.disk_writes_enabled === false &&
    input.windowsOfflineEVTX.source_volume_writes_enabled === false
    ? input.windowsOfflineEVTX
    : null;
  const sourceCoverage = [
    {
      source: "physical_disk_inventory",
      status: disk ? (disk.collection_status || "unknown") : NOT_COLLECTED,
      relation: "selected_target_disk",
    },
    {
      source: "uefi_firmware",
      status: input.uefiBootReport?.status ?? NOT_COLLECTED,
      relation: "firmware_global_state",
    },
    {
      source: "uefi_partition_map",
      status: !input.uefiBootMapReport ? NOT_COLLECTED : uefiReferences.length ? "correlated" : "not_correlated",
      relation: uefiReferences.length ? "exact_disk_fingerprint_and_partition_range" : "no_exact_target_match",
      matched_references: uefiReferences.length,
    },
    {
      source: "efi_filesystem_inspections",
      status: exactEFI.length ? "correlated" : efiReports.length ? "not_correlated" : NOT_COLLECTED,
      relation: "exact_disk_fingerprint_scheme_partition_and_lba_range",
      matched_inspections: exactEFI.length,
    },
    {
      source: "bcd_partition_maps",
      status: exactBCD.length ? "correlated" : bcdReports.length ? "not_correlated" : NOT_COLLECTED,
      relation: "exact_efi_inspection_then_exact_gpt_partition_match",
      matched_maps: exactBCD.length,
    },
    {
      source: "partition_metadata_snapshot_comparison",
      status: !input.partitionMetadataComparison
        ? NOT_COLLECTED
        : validatedPartitionMetadataComparison ? "correlated" : "captured_unlinked",
      relation: "same_source_fingerprint_geometry_and_current_partition_table",
    },
    {
      source: "ntfs_inspection_and_timeline",
      status: !input.ntfsPreview && !input.ntfsEvidenceReport ? NOT_COLLECTED : ntfsExact ? "correlated" : "not_correlated",
      relation: ntfsExact ? "exact_disk_fingerprint_scheme_partition_and_lba_range" : "selection_guard_not_satisfied",
    },
    {
      source: "windows_offline_discovery",
      status: !windowsOfflineCaptured ? NOT_COLLECTED : windowsOfflineCorrelated ? "correlated" : "captured_unlinked",
      relation: windowsOfflineCorrelated ? "exact_volume_extents_to_selected_physical_partitions" : "not_correlated_to_physical_partition",
      matched_installations: effectiveWindowsInstallations.length,
      matched_target_extents: windowsLinkedExtentKeys.size,
    },
    {
      source: "rescue_readiness_guidance",
      status: input.rescueGuidance ? (input.rescueGuidance.status || "captured") : NOT_COLLECTED,
      relation: "case_level_guidance",
    },
  ];

  const capturedSections = sourceCoverage.filter((entry) => entry.status !== NOT_COLLECTED).length;
  const unlinkedSections = sourceCoverage.filter((entry) =>
    entry.status === "not_correlated" || entry.status === "captured_unlinked"
  ).length;
  const exactDiskLinks =
    uefiReferences.length +
    exactEFI.length +
    exactBCD.length +
    (ntfsExact ? 1 : 0) +
    windowsLinkedExtentKeys.size;

  const reportsForFlags = [
    disk,
    input.uefiBootReport,
    input.uefiBootMapReport,
    input.partitionMetadataComparison?.comparison,
    ...exactEFI.map(([, report]) => report),
    ...exactEFI.map(([, report]) => report.filesystem_report),
    ...exactEFI.map(([, report]) => report.bcd_store_report),
    ...exactBCD.map((entry) => entry.report),
    ntfsExact ? input.ntfsPreview?.inspection : null,
    ntfsExact ? input.ntfsEvidenceReport : null,
    ntfsExact ? input.ntfsUSN : null,
    ntfsExact ? input.ntfsLogFile : null,
    input.windowsOfflineDiscovery,
    input.windowsOfflineSelection,
    input.windowsOfflineMetadata,
    input.windowsOfflineEVTX,
    input.rescueGuidance,
  ];
  const mutationReporting = summarizeMutationReporting(reportsForFlags);

  const selectedPartition = ntfsExact
    ? {
        number: ntfsSelection.partition_number,
        first_lba: ntfsSelection.first_lba,
        last_lba: ntfsSelection.last_lba,
        filesystem: input.ntfsPreview.inspection.scan_report.filesystem,
        volume_bytes: input.ntfsPreview.inspection.scan_report.volume_bytes,
      }
    : null;

  const unmatchedEFIReports = efiReports.length - exactEFI.length;
  const unmatchedBCDReports = bcdReports.length - exactBCD.length;
  const ntfsUnlinkedCapture = input.ntfsPreview && !ntfsExact
    ? {
        status: "not_correlated",
        reason: "La muestra NTFS no superó la revalidación exacta de huella, esquema, número de partición y rango LBA, o no se confirmó el handle de lectura.",
        inspection: input.ntfsPreview.inspection,
      }
    : null;

  return {
    schema_version: "1.0.0",
    report_type: "soptraz-field-rescue-case",
    generated_at: input.generatedAt ?? new Date().toISOString(),
    case_status: "diagnostic_snapshot",
    coverage_status: "partial",
    target: {
      stable_id: hasStableFingerprint(stableID) ? stableID : null,
      name: disk?.device?.name ?? null,
      capacity_bytes: disk?.disk_size_bytes ?? disk?.device?.capacity_bytes ?? null,
      partition_scheme: disk?.partition_table?.scheme ?? null,
      partition_table_status: disk?.partition_table?.status ?? NOT_COLLECTED,
      collection_status: disk?.collection_status ?? NOT_COLLECTED,
      identity_verified: disk?.identity_verified === true,
      physical_bus_supported: disk?.physical_bus_supported === true,
      selected_partition: selectedPartition,
    },
    coverage: {
      captured_sections: capturedSections,
      exact_disk_links: exactDiskLinks,
      unlinked_sections: unlinkedSections,
      sources: sourceCoverage,
    },
    sections: {
      physical_disk_inventory: section(
        disk ? (disk.collection_status || "unknown") : NOT_COLLECTED,
        "selected_target_disk",
        disk
      ),
      partition_metadata_comparison: section(
        !input.partitionMetadataComparison
          ? NOT_COLLECTED
          : validatedPartitionMetadataComparison ? "correlated" : "captured_unlinked",
        "same_source_fingerprint_geometry_and_current_partition_table",
        validatedPartitionMetadataComparison,
        {
          mbr_backup_name: input.partitionMetadataComparison?.mbr_backup_name ?? null,
          gpt_backup_name: input.partitionMetadataComparison?.gpt_backup_name ?? null,
        }
      ),
      uefi_firmware: section(
        input.uefiBootReport?.status ?? NOT_COLLECTED,
        "firmware_global_state",
        input.uefiBootReport ?? null
      ),
      uefi_partition_map: section(
        !input.uefiBootMapReport ? NOT_COLLECTED : uefiReferences.length ? "correlated" : "not_correlated",
        uefiReferences.length ? "exact_disk_fingerprint_and_partition_range" : "no_exact_target_match",
        uefiMap,
        { matched_references: uefiReferences.length }
      ),
      efi_filesystem_inspections: {
        status: exactEFI.length ? "correlated" : efiReports.length ? "not_correlated" : NOT_COLLECTED,
        relation: "exact_disk_fingerprint_scheme_partition_and_lba_range",
        reports: exactEFI.map(([key, report]) => ({ inspection_key: key, report })),
        unmatched_report_count: unmatchedEFIReports,
      },
      bcd_partition_maps: {
        status: exactBCD.length ? "correlated" : bcdReports.length ? "not_correlated" : NOT_COLLECTED,
        relation: "exact_efi_inspection_then_exact_gpt_partition_match",
        reports: exactBCD,
        unmatched_report_count: unmatchedBCDReports,
      },
      ntfs: {
        status: !input.ntfsPreview && !input.ntfsEvidenceReport
          ? NOT_COLLECTED
          : ntfsExact
            ? "correlated"
            : "not_correlated",
        relation: ntfsExact
          ? "exact_disk_fingerprint_scheme_partition_and_lba_range"
          : "selection_guard_not_satisfied",
        physical_inspection: ntfsExact ? input.ntfsPreview : null,
        correlated_timeline: ntfsExact ? input.ntfsEvidenceReport ?? null : null,
        usn_journal: ntfsExact ? input.ntfsUSN ?? null : null,
        logfile: ntfsExact ? input.ntfsLogFile ?? null : null,
        unlinked_capture: ntfsUnlinkedCapture,
      },
      windows_offline: {
        status: !windowsOfflineCaptured ? NOT_COLLECTED : windowsOfflineCorrelated ? "correlated" : "captured_unlinked",
        relation: windowsOfflineCorrelated
          ? "exact_volume_extents_to_selected_physical_partitions"
          : "not_correlated_to_physical_partition",
        reason: windowsOfflineCorrelated
          ? "La instalación seleccionada está vinculada a una o más particiones del disco objetivo mediante extents exactos, identidad SHA-256 y límites LBA revalidados. Se conservan todos los discos que respaldan el volumen."
          : "La captura Windows offline permanece separada: no se encontró una relación completa y exacta entre todos los extents del volumen y las particiones físicas del disco objetivo. No se correlaciona por letra, etiqueta ni ruta.",
        correlated_installations: effectiveWindowsInstallations.map((item) => ({
          installation: item.installation,
          volume: item.volume,
          backing: item.backing,
          target_extents: item.target_extents,
        })),
        discovery: input.windowsOfflineDiscovery ?? null,
        selection: selectedWindowsLink ? selectedOffline : null,
        registry_metadata: safeWindowsMetadata,
        evtx_probe: safeWindowsEVTX,
      },
      rescue_readiness: section(
        input.rescueGuidance ? (input.rescueGuidance.status || "captured") : NOT_COLLECTED,
        "case_level_guidance",
        input.rescueGuidance ?? null,
        { request: input.rescueRequest ?? null }
      ),
    },
    safety: {
      case_export_performed_disk_io: false,
      case_export_performed_disk_writes: false,
      repairs_authorized: false,
      partition_changes_authorized: false,
      physical_read_only_proven: false,
      exclusive_access_proven: false,
      ...mutationReporting,
      scope_note: "Este expediente ensambla capturas existentes; no vuelve a leer discos ni ejecuta herramientas. Los handles read-only de los parsers no prueban protección física frente a otros escritores ni exclusividad. La exportación no autoriza reparaciones, formateo, borrado ni cambios de arranque.",
    },
    privacy_notice: "El expediente incluye referencias Volume GUID, letras de unidad y huellas SHA-256 pseudonimizadas que permiten correlacionar capturas. Trátelo como evidencia técnica sensible. Windows offline solo se atribuye al disco seleccionado cuando todos los extents del volumen tienen una relación física exacta y revalidada.",
    scope_note: "El expediente reúne evidencia disponible en esta sesión de Field Desktop. Una sección ausente significa no recolectada, no que la condición no exista. Los estados parciales y las relaciones no verificadas se conservan explícitamente. No equivale a un diagnóstico final ni demuestra que el equipo pueda iniciar.",
  };
}
