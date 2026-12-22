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
      source: "ntfs_inspection_and_timeline",
      status: !input.ntfsPreview && !input.ntfsEvidenceReport ? NOT_COLLECTED : ntfsExact ? "correlated" : "not_correlated",
      relation: ntfsExact ? "exact_disk_fingerprint_scheme_partition_and_lba_range" : "selection_guard_not_satisfied",
    },
    {
      source: "windows_offline_discovery",
      status: windowsOfflineCaptured ? "captured_unlinked" : NOT_COLLECTED,
      relation: "not_correlated_to_physical_partition",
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
    (ntfsExact ? 1 : 0);

  const reportsForFlags = [
    disk,
    input.uefiBootReport,
    input.uefiBootMapReport,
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
        status: windowsOfflineCaptured ? "captured_unlinked" : NOT_COLLECTED,
        relation: "not_correlated_to_physical_partition",
        reason: "La captura actual identifica el volumen mediante volume_ref/letras y selection_id, pero no entrega aquí un vínculo físico exacto de extents + huella + rango LBA. No se correlaciona por letra, etiqueta ni ruta.",
        discovery: input.windowsOfflineDiscovery ?? null,
        selection: input.windowsOfflineSelection ?? null,
        registry_metadata: input.windowsOfflineMetadata ?? null,
        evtx_probe: input.windowsOfflineEVTX ?? null,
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
    privacy_notice: "La huella estable del disco es un identificador pseudónimo correlacionable. Trate el expediente como evidencia técnica sensible; las capturas Windows offline incluidas se conservan separadas del disco físico mientras no exista una relación de extents verificada.",
    scope_note: "El expediente reúne evidencia disponible en esta sesión de Field Desktop. Una sección ausente significa no recolectada, no que la condición no exista. Los estados parciales y las relaciones no verificadas se conservan explícitamente. No equivale a un diagnóstico final ni demuestra que el equipo pueda iniciar.",
  };
}
