import type {
  BCDBootPartitionMapReport,
  EFIFileSystemInspection,
  NTFSEvidenceReport,
  PhysicalDiskPartitionInventory,
  PhysicalPartitionMetadataComparisonResult,
  PhysicalNTFSJournalSelection,
  PhysicalNTFSScanPreview,
  RescueReadinessReport,
  RescueReadinessRequest,
  UEFIBootMapReport,
  UEFIBootReport,
  WindowsOfflineDiscoveryReport,
  WindowsOfflineEVTXProbeReport,
  WindowsOfflineRegistryMetadataBundleReport,
  WindowsOfflineSelectionReport,
  USNJournalResponse,
  LogFileResponse,
} from "./types";

export interface PhysicalRescueCaseCoverage {
  captured_sections: number;
  exact_disk_links: number;
  unlinked_sections: number;
  sources: Array<{
    source: string;
    status: string;
    relation: string;
    matched_references?: number;
    matched_inspections?: number;
    matched_maps?: number;
    matched_installations?: number;
    matched_target_extents?: number;
  }>;
}

export interface PhysicalRescueCaseReport {
  schema_version: string;
  report_type: "soptraz-field-rescue-case";
  generated_at: string;
  case_status: "diagnostic_snapshot";
  coverage_status: "partial";
  target: {
    stable_id: string | null;
    name: string | null;
    capacity_bytes: number | null;
    partition_scheme: string | null;
    partition_table_status: string;
    collection_status: string;
    identity_verified: boolean;
    physical_bus_supported: boolean;
    selected_partition: {
      number: number;
      first_lba: number;
      last_lba: number;
      filesystem: string;
      volume_bytes: number;
    } | null;
  };
  coverage: PhysicalRescueCaseCoverage;
  sections: Record<string, unknown>;
  safety: {
    case_export_performed_disk_io: false;
    case_export_performed_disk_writes: false;
    repairs_authorized: false;
    partition_changes_authorized: false;
    physical_read_only_proven: false;
    exclusive_access_proven: false;
    mutation_state: string;
    mutations_reported_by_any_source: boolean;
    disk_writes_enabled_reported_by_any_source: boolean;
    scope_note: string;
  };
  privacy_notice: string;
  scope_note: string;
}

export function buildPhysicalRescueCase(input: {
  generatedAt?: string;
  diskInventory: PhysicalDiskPartitionInventory | null;
  uefiBootReport?: UEFIBootReport | null;
  uefiBootMapReport?: UEFIBootMapReport | null;
  efiFileSystemReports?: Record<string, EFIFileSystemInspection>;
  bcdPartitionMapReports?: Record<string, BCDBootPartitionMapReport>;
  ntfsPreview?: PhysicalNTFSScanPreview | null;
  ntfsJournalSelection?: PhysicalNTFSJournalSelection | null;
  ntfsUSN?: USNJournalResponse | null;
  ntfsLogFile?: LogFileResponse | null;
  ntfsEvidenceReport?: NTFSEvidenceReport | null;
  partitionMetadataComparison?: PhysicalPartitionMetadataComparisonResult | null;
  windowsOfflineDiscovery?: WindowsOfflineDiscoveryReport | null;
  windowsOfflineSelection?: WindowsOfflineSelectionReport | null;
  windowsOfflineMetadata?: WindowsOfflineRegistryMetadataBundleReport | null;
  windowsOfflineEVTX?: WindowsOfflineEVTXProbeReport | null;
  rescueGuidance?: RescueReadinessReport | null;
  rescueRequest?: RescueReadinessRequest | null;
}): PhysicalRescueCaseReport;
