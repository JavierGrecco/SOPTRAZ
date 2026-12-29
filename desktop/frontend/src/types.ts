export interface OrganizationBusinessContext {
  data_sensitivity: string;
  removable_media_policy: string;
  shared_resource_role: string;
  central_log_strategy: string;
  target_central_retention_days: number;
}
export type OrganizationControlIntentLevel = "required" | "preferred" | "optional" | "not_required" | "review";
export interface OrganizationControlIntent {
  control_id: string;
  intent: OrganizationControlIntentLevel;
  rationale: string;
  scope_reference?: string;
}
export interface OrganizationProfile {
  schema_version: string;
  id: string;
  name: string;
  version: string;
  base_profile: string;
  context: OrganizationBusinessContext;
  controls?: OrganizationControlIntent[];
}
export interface OrganizationProfileRecord {
  profile: OrganizationProfile;
  updated_at: Date | string;
}
export interface OrganizationContextConsideration {
  id: string;
  priority: string;
  title: string;
  context: string;
  recommendation: string;
  rationale: string;
  validation_steps: string[];
  related_controls: string[];
}
export interface SecurityCenterRequest {
  profile: string;
  organization_profile?: OrganizationProfile;
  window_hours: number;
  limit: number;
  include_processes: boolean;
  process_collection_acknowledged: boolean;
}
export interface SecurityCenterJob {
  id: string;
  status: "running" | "completed" | "cancelled";
  started_at: Date | string;
  finished_at?: Date | string;
  report?: SecurityCenterReport;
}
export interface SecurityCenterReport {
  generated_at: Date | string;
  request: SecurityCenterRequest;
  current_posture: SecurityPostureReport;
  historical_evidence: SecurityEvidenceReport;
}
export interface SecurityPostureReport {
  generated_at: Date | string;
  platform: string;
  profile: string;
  profile_name: string;
  source?: string;
  policy_scope?: string;
  collection_status: string;
  organization_profile?: {
    id: string;
    name: string;
    version: string;
    base_profile: string;
    context: OrganizationBusinessContext;
    verification_status: string;
  };
  organization_context_considerations?: OrganizationContextConsideration[];
  controls: SecurityControl[];
  warnings: string[];
  execution_enabled: boolean;
  mutations_applied: boolean;
  scope_note: string;
  privacy_note: string;
}
export interface SecurityControl {
  id: string;
  name: string;
  current_state: string;
  recommendation_coverage: string;
  success_audited?: boolean;
  failure_audited?: boolean;
  suggested_success_audit?: boolean;
  suggested_failure_audit?: boolean;
  recommendation: string;
  reason: string;
  what_it_records: string;
  operational_impact: string;
  privacy_considerations: string;
  prerequisites: string;
  organization_intent?: string;
  organization_alignment?: string;
  organization_rationale?: string;
  organization_scope_reference?: string;
}
export interface SecurityEvidenceReport {
  generated_at: Date | string;
  window_hours: number;
  limit: number;
  profile: string;
  profile_name: string;
  include_processes: boolean;
  event_ids_queried: number[];
  source?: string;
  collection_status: string;
  inspected_count: number;
  returned_count: number;
  truncated: boolean;
  oldest_event_at?: Date | string;
  newest_event_at?: Date | string;
  events: SecurityEvidenceEvent[];
  warnings: SecurityEvidenceWarning[];
  mutations_applied: boolean;
  execution_enabled: boolean;
  privacy_notice: string;
  scope_note: string;
}
export interface SecurityEvidenceEvent {
  event_id: number;
  record_id?: number;
  time_created: Date | string;
  previous_time?: Date | string;
  new_time?: Date | string;
  category: string;
  severity: string;
  summary: string;
  recommendation: string;
  actor?: SecurityIdentity;
  target?: SecurityIdentity;
  source_address?: string;
  workstation?: string;
  process_name?: string;
  parent_process_name?: string;
}
export interface SecurityIdentity { sid?: string; name?: string; domain?: string; }
export interface SecurityEvidenceWarning { code: string; count: number; message: string; }

export interface PCCheckJob {
  id: string;
  status: "running" | "completed" | "cancelled";
  started_at: Date | string;
  finished_at?: Date | string;
  report?: PCCheckReport;
}
export interface PCCheckStorageReport {
  schema_version: string;
  generated_at: Date | string;
  status: string;
  device: { model?: string; firmware?: string; type?: string; protocol?: string };
  source: { provider?: string; version?: string };
  smart_available?: boolean | null;
  smart_enabled?: boolean | null;
  smart_passed?: boolean | null;
  device_health_data_available: boolean;
  ata_thresholds_available: boolean;
  attributes_truncated: boolean;
  ata_attribute_alerts?: Array<{
    id: number; name?: string; current?: number | null; worst?: number | null;
    threshold?: number | null; condition: string; severity: string;
  }> | null;
  nvme?: {
    critical_warning?: number | null;
    temperature_celsius?: number | null;
    available_spare_percent?: number | null;
    available_spare_threshold_percent?: number | null;
    percentage_used_estimate?: number | null;
    media_errors?: number | null;
    error_log_entries?: number | null;
    power_on_hours?: number | null;
    unsafe_shutdowns?: number | null;
  } | null;
  findings: Array<{ code: string; severity: string; title: string; description: string }> | null;
  scope_note: string;
  privacy_note: string;
  preservation_plan: {
    priority: string; title: string; reason: string; execution_enabled: boolean;
    keep_source_read_only: boolean; recommend_disk_image: boolean; mapfile_required: boolean;
  };
}
export interface PCCheckReport {
  schema_version: string;
  generated_at: Date | string;
  status: string;
  summary: string;
  host: PCCheckHostSummary;
  memory: PCCheckMemory;
  volumes: PCCheckVolume[] | null;
  processes: PCCheckProcessSummary;
  services: PCCheckServiceSummary;
  device_errors?: PCCheckDeviceErrorSummary | null;
  battery?: PCCheckBatteryReport | null;
  thermal?: PCCheckThermalReport | null;
  event_logs?: PCCheckEventLogSummary | null;
  storage?: PCCheckStorageReport | null;
  graphics?: PCCheckGraphicsReport | null;
  collections: PCCheckCollectionSummary;
  findings: PCCheckFinding[] | null;
  triage?: PCCheckTriageStep[] | null;
  mutations_applied: boolean;
  active_network_tests: boolean;
  scope_note: string;
  interpretation_note: string;
}
export interface PCCheckGraphicsAdapter {
  name: string;
  vendor?: string;
  vendor_id?: string;
  device_id?: string;
  driver_name?: string;
  driver_version?: string;
  driver_layer?: string;
  unified_memory?: boolean | null;
  apis: string[] | null;
  pnp_problem_code?: number | null;
}
export interface PCCheckGraphicsReport {
  schema_version: string;
  generated_at: Date | string;
  collection_status: string;
  source?: string;
  adapter_count: number;
  adapters: PCCheckGraphicsAdapter[] | null;
  acceleration_status: string;
  warnings: PCCheckWarning[] | null;
  mutations_applied: boolean;
  scope_note: string;
  interpretation_note: string;
}
export interface PCCheckHostSummary {
  os?: string;
  platform?: string;
  platform_version?: string;
  architecture?: string;
  cpu_model?: string;
  physical_cores?: number | null;
  logical_cores?: number | null;
}
export interface PCCheckMemory {
  available: boolean;
  total_bytes: number;
  available_bytes: number;
  used_bytes: number;
  used_percent: number;
  swap_available: boolean;
  swap_total_bytes: number;
  swap_used_bytes: number;
  swap_used_percent: number;
}
export interface PCCheckVolume {
  mount_point: string;
  file_system?: string;
  total_bytes: number;
  free_bytes: number;
  used_bytes: number;
  used_percent: number;
}
export interface PCCheckProcessSummary {
  total: number;
  inspected: number;
  returned: number;
  limit: number;
  truncated: boolean;
}
export interface PCCheckServiceSummary {
  inspected: number;
  returned: number;
  limit: number;
  truncated: boolean;
}
export interface PCCheckDeviceErrorItem {
  name: string;
  class?: string;
  problem_code: number;
  problem_name: string;
}
export interface PCCheckDeviceErrorSummary {
  inspected: number;
  returned: number;
  limit: number;
  truncated: boolean;
  issues: PCCheckDeviceErrorItem[] | null;
}
export interface PCCheckBatteryReport {
  collection_status: string;
  power_source: string;
  battery_present?: boolean | null;
  battery_count: number;
  batteries: PCCheckBattery[] | null;
  warnings: PCCheckWarning[] | null;
  mutations_applied: boolean;
  scope_note: string;
  interpretation_note: string;
}
export interface PCCheckBattery {
  name: string;
  state: string;
  charge_percent?: number | null;
  is_charging?: boolean | null;
}
export interface PCCheckThermalReport {
  collection_status: string;
  system_thermal_state: string;
  sensor_count: number;
  sensors: PCCheckThermalSensor[] | null;
  warnings: PCCheckWarning[] | null;
  mutations_applied: boolean;
  scope_note: string;
  interpretation_note: string;
}
export interface PCCheckThermalSensor {
  name: string;
  temperature_celsius: number;
}
export interface PCCheckEventLogSummary {
  collection_status: string;
  window_hours: number;
  inspected_count: number;
  returned_count: number;
  truncated: boolean;
  category_counts: Record<string, number> | null;
  recent: PCCheckEvent[] | null;
  boot_sequence?: PCCheckWindowsBootSequenceSummary | null;
}
export interface PCCheckWindowsBootSequenceSummary {
  status: string;
  window_hours: number;
  boot_start_markers: number;
  normal_shutdown_markers: number;
  planned_shutdown_requests: number;
  unexpected_shutdown_markers: number;
  bugcheck_markers: number;
  repeated_unexpected_restart_pattern: boolean;
  restart_markers: PCCheckWindowsRestartMarker[];
  summary: string;
  interpretation_note: string;
}
export interface PCCheckWindowsRestartMarker {
  time_created: Date | string;
  kind: string;
  provider: string;
  event_id?: number;
  related_signal_count: number;
  related_signals: PCCheckWindowsRestartRelatedSignal[];
  related_signals_truncated: boolean;
}
export interface PCCheckWindowsRestartRelatedSignal {
  time_created: Date | string;
  category: string;
  provider: string;
  event_id?: number;
}
export interface PCCheckEvent {
  channel: string;
  provider: string;
  native_category?: string;
  event_id?: number;
  level: number;
  severity: string;
  record_id?: number;
  time_created?: Date | string | null;
  category: string;
  summary: string;
  recommendation: string;
}
export interface PCCheckCollectionSummary {
  system: string;
  processes: string;
  services: string;
  device_errors?: string;
  battery?: string;
  thermal?: string;
  event_logs?: string;
  storage?: string;
  graphics?: string;
}
export interface PCCheckFinding {
  code: string;
  severity: string;
  category: string;
  title: string;
  evidence: string;
  recommendation: string;
}

export interface PCCheckTriageStep {
  order: number;
  priority: "immediate" | "high" | "review" | "verify" | string;
  severity: string;
  category: string;
  title: string;
  reason: string;
  finding_count: number;
  finding_codes: string[];
  checks: string[];
  execution_enabled: boolean;
}
export interface PCCheckWarning {
  code: string;
  count: number;
  message: string;
}

export interface ProcessActivityJob {
  id: string;
  status: "running" | "completed" | "cancelled";
  interval_seconds: number;
  limit: number;
  started_at: Date | string;
  finished_at?: Date | string;
  report?: ProcessActivityReport;
}
export interface ProcessActivityReport {
  schema_version: string;
  generated_at: Date | string;
  collection_status: string;
  requested_interval_seconds: number;
  elapsed_seconds: number;
  logical_cpu_count: number;
  first_process_count: number;
  second_process_count: number;
  first_inspected_count: number;
  second_inspected_count: number;
  started_process_count: number;
  finished_process_count: number;
  pid_reuse_count: number;
  returned_count: number;
  limit: number;
  truncated: boolean;
  processes: ProcessActivityItem[] | null;
  warnings: ProcessActivityWarning[] | null;
  mutations_applied: boolean;
  privacy_notice: string;
  scope_note: string;
  gpu_activity?: GPUActivityReport | null;
}
export interface GPUActivityReport {
  source?: string;
  collection_status: string;
  previous_collection_status?: string;
  current_collection_status?: string;
  previous_inspected_processes?: number;
  current_inspected_processes?: number;
  previous_inspected_fds?: number;
  current_inspected_fds?: number;
  matched_clients?: number;
  enumerated_instances?: number;
  returned_instances?: number;
  activities: GPUProcessActivity[] | null;
  warnings: GPUActivityWarning[] | null;
  scope_note: string;
}
export interface GPUProcessActivity {
  pid: number;
  name: string;
  pci_address?: string;
  adapter_id?: string;
  busy_time_available: boolean;
  driver: string;
  engine: string;
  busy_nanoseconds_delta: number;
  capacity: number;
  utilization_percent: number;
  client_count: number;
  client_scoped: boolean;
}
export interface GPUActivityWarning {
  code: string;
  count: number;
  message: string;
}
export interface ProcessActivityItem {
  pid: number;
  name: string;
  interval_state: string;
  cpu_percent_total_capacity?: number;
  cpu_user_delta_seconds?: number;
  cpu_system_delta_seconds?: number;
  rss_bytes?: number;
  rss_delta_bytes?: number;
  io_counter_scope?: string;
  process_io_read_bytes_delta?: number;
  process_io_write_bytes_delta?: number;
  process_io_read_bytes_per_second?: number;
  process_io_write_bytes_per_second?: number;
  disk_io_read_bytes_delta?: number;
  disk_io_write_bytes_delta?: number;
  disk_io_read_bytes_per_second?: number;
  disk_io_write_bytes_per_second?: number;
}
export interface ProcessActivityWarning {
  code: string;
  count: number;
  message: string;
}

export interface SystemActivityJob {
  id: string;
  status: "running" | "completed" | "cancelled";
  interval_seconds: number;
  started_at: Date | string;
  finished_at?: Date | string;
  report?: SystemActivityReport;
}
export interface SystemActivityReport {
  schema_version: string;
  generated_at: Date | string;
  collection_status: string;
  requested_interval_seconds: number;
  elapsed_seconds: number;
  cpu: SystemActivityCPU;
  memory: SystemActivityMemory;
  swap: SystemActivitySwap;
  memory_pressure?: SystemActivityMemoryPressure;
  disk_counter_scope: string;
  disk_scope_note: string;
  disk_timing_note: string;
  disks: SystemActivityDisk[] | null;
  network_scope_note: string;
  network_interfaces: SystemActivityNetwork[] | null;
  warnings: SystemActivityWarning[] | null;
  mutations_applied: boolean;
  privacy_notice: string;
  interpretation_note: string;
}

export interface SystemActivityMemoryPressureLevel {
  avg10_percent?: number;
  avg60_percent?: number;
  avg300_percent?: number;
  total_stall_microseconds: number;
  stall_delta_microseconds?: number;
  stall_percent_of_interval?: number;
}
export interface SystemActivityMemoryPressure {
  status: "available" | "partial" | "unavailable" | "unsupported";
  source?: string;
  some?: SystemActivityMemoryPressureLevel;
  full?: SystemActivityMemoryPressureLevel;
  note: string;
}

export interface SystemActivityCPU {
  available: boolean;
  utilization_percent?: number;
  user_percent?: number;
  system_percent?: number;
  io_wait_percent?: number;
}
export interface SystemActivityMemory {
  available: boolean;
  total_bytes?: number;
  used_bytes?: number;
  available_bytes?: number;
  used_percent?: number;
  available_delta_bytes?: number;
  used_delta_bytes?: number;
  used_percent_delta?: number;
}
export interface SystemActivitySwap {
  available: boolean;
  total_bytes?: number;
  used_bytes?: number;
  free_bytes?: number;
  used_percent?: number;
  used_delta_bytes?: number;
  used_percent_delta?: number;
}
export interface SystemActivityDisk {
  name: string;
  counter_scope: string;
  baseline_available: boolean;
  read_bytes_per_second?: number;
  write_bytes_per_second?: number;
  read_operations_per_second?: number;
  write_operations_per_second?: number;
  read_time_ms_per_operation?: number;
  write_time_ms_per_operation?: number;
}
export interface SystemActivityNetwork {
  name: string;
  baseline_available: boolean;
  receive_bytes_per_second?: number;
  send_bytes_per_second?: number;
  receive_packets_per_second?: number;
  send_packets_per_second?: number;
  receive_errors_delta?: number;
  send_errors_delta?: number;
  receive_drops_delta?: number;
  send_drops_delta?: number;
}
export interface SystemActivityWarning {
  source: string;
  code: string;
  count: number;
  message: string;
}

export interface ActivityReviewJob {
  id: string;
  status: "running" | "completed" | "cancelled";
  interval_seconds: number;
  limit: number;
  started_at: Date | string;
  finished_at?: Date | string;
  report?: ActivityReviewReport;
}
export interface ActivityReviewReport {
  schema_version: string;
  generated_at: Date | string;
  collection_status: string;
  alignment: ActivityReviewAlignment;
  measurements: ActivityReviewMeasurements;
  trend?: ActivityReviewTrend;
  observations: ActivityReviewObservation[] | null;
  recommendations: ActivityReviewRecommendation[] | null;
  warnings: ActivityReviewWarning[] | null;
  mutations_applied: boolean;
  thresholds_note: string;
  scope_note: string;
  interpretation_note: string;
}

export interface ActivityReviewMeasurements {
  cpu_utilization_percent?: number;
  memory_used_percent?: number;
  swap_used_percent?: number;
}
export interface ActivityReviewMetricTrend {
  sample_count: number;
  first_percent: number;
  latest_percent: number;
  minimum_percent: number;
  maximum_percent: number;
  change_percentage_points: number;
}
export interface ActivityReviewValueTrend {
  sample_count: number;
  first_value: number;
  latest_value: number;
  minimum_value: number;
  maximum_value: number;
  change_value: number;
}
export interface ActivityReviewDiskTrend {
  name: string;
  counter_scope: string;
  read_bytes_per_second?: ActivityReviewValueTrend;
  write_bytes_per_second?: ActivityReviewValueTrend;
  read_operations_per_second?: ActivityReviewValueTrend;
  write_operations_per_second?: ActivityReviewValueTrend;
  read_time_ms_per_operation?: ActivityReviewValueTrend;
  write_time_ms_per_operation?: ActivityReviewValueTrend;
}
export interface ActivityReviewNetworkTrend {
  name: string;
  receive_bytes_per_second?: ActivityReviewValueTrend;
  send_bytes_per_second?: ActivityReviewValueTrend;
  receive_packets_per_second?: ActivityReviewValueTrend;
  send_packets_per_second?: ActivityReviewValueTrend;
}
export interface ActivityReviewTrend {
  sample_count: number;
  started_at: Date | string;
  finished_at: Date | string;
  cpu?: ActivityReviewMetricTrend;
  memory?: ActivityReviewMetricTrend;
  swap?: ActivityReviewMetricTrend;
  disks?: ActivityReviewDiskTrend[];
  network_interfaces?: ActivityReviewNetworkTrend[];
  note: string;
}

export interface ActivityReviewAlignment {
  status: string;
  system_started_at?: Date | string;
  system_finished_at?: Date | string;
  process_started_at?: Date | string;
  process_finished_at?: Date | string;
  overlap_seconds: number;
  coverage_percent: number;
  required_coverage_percent: number;
  note: string;
}
export interface ActivityReviewObservation {
  code: string;
  severity: string;
  category: string;
  title: string;
  evidence: string;
  interpretation: string;
  processes: ActivityReviewObservedProcess[] | null;
}
export interface ActivityReviewObservedProcess {
  pid: number;
  name: string;
  cpu_percent?: number;
  rss_bytes?: number;
}
export interface ActivityReviewRecommendation {
  id: string;
  priority: string;
  title: string;
  reason: string;
  steps: string[] | null;
}
export interface ActivityReviewWarning {
  source: string;
  code: string;
  count: number;
  message: string;
}

export interface WindowsOptimizationServiceRecommendation {
  id: string;
  service_name: string;
  display_name: string;
  presence: string;
  current_state: string;
  current_start_mode: string;
  configuration_status: string;
  delayed_auto_start?: boolean | null;
  trigger_start?: boolean | null;
  dependencies: string[];
  dependencies_known: boolean;
  dependent_service_count: number;
  dependent_services_known: boolean;
  review_status: string;
  what_it_does: string;
  recommended_decision: string;
  expected_performance: string;
  consequences: string;
  when_to_review: string;
  risk: string;
  profiles: string[];
  execution_enabled: boolean;
}

export interface WindowsOptimizationReport {
  schema_version: string;
  generated_at: Date | string;
  status: string;
  windows: {
    family: string;
    release: string;
    edition?: string;
    architecture?: string;
    build: number;
    revision?: number;
    recognized: boolean;
    support_note: string;
  };
  service_collection: string;
  service_config_warnings: string[];
  recommendations: WindowsOptimizationServiceRecommendation[];
  do_not_disable: Array<{ service_name: string; reason: string }>;
  profile_guidance: string[];
  execution_enabled: boolean;
  mutations_applied: boolean;
  scope_note: string;
  performance_note: string;
}

export interface WindowsStartupEntry {
  source: string;
  name: string;
  kind: string;
  scope: string;
  registry_view: string;
  value_type: string;
  approval_state: string;
}

export interface WindowsScheduledTask {
  name: string;
  task_enabled: boolean;
  task_enabled_known: boolean;
  boot_trigger_count: number;
  enabled_boot_trigger_count: number;
  logon_trigger_count: number;
  enabled_logon_trigger_count: number;
  boot_trigger_enabled_known: boolean;
  logon_trigger_enabled_known: boolean;
  triggers_complete: boolean;
}

export interface WindowsStartupReport {
  schema_version: string;
  generated_at: Date | string;
  status: string;
  inspected_keys: number;
  missing_keys: number;
  inspected_folders: number;
  missing_folders: number;
  inspected_task_folders: number;
  inspected_tasks: number;
  unclassified_tasks: number;
  entry_count: number;
  scheduled_task_count: number;
  truncated: boolean;
  entries: WindowsStartupEntry[];
  scheduled_tasks: WindowsScheduledTask[];
  warnings: Array<{ code: string; message: string }>;
  execution_enabled: boolean;
  mutations_applied: boolean;
  privacy_notice: string;
  scope_note: string;
}

export interface WindowsMaintenanceReport {
  schema_version: string;
  generated_at: Date | string;
  platform: string;
  status: string;
  optimization?: WindowsOptimizationReport | null;
  startup?: WindowsStartupReport | null;
  warnings: string[];
  execution_enabled: boolean;
  mutations_applied: boolean;
  scope_note: string;
}

export interface CleanupCandidate {
  id: string;
  root_id: string;
  category: string;
  relative_path: string;
  size_bytes: number;
  modified_at: Date | string;
  age_seconds: number;
}

export interface CleanupReport {
  schema_version: string;
  generated_at: Date | string;
  platform: string;
  status: string;
  roots_inspected: number;
  inspected_entries: number;
  excluded_entries: number;
  candidate_count: number;
  potential_bytes: number;
  truncated: boolean;
  roots: Array<{ id: string; category: string; status: string; entries: number; candidates: number }>;
  candidates: CleanupCandidate[];
  warnings: Array<{ code: string; message: string }>;
  execution_enabled: boolean;
  mutations_applied: boolean;
  scope_note: string;
  privacy_note: string;
}

export type RescueScenario = "no-power" | "no-post" | "no-display" | "boot-loop" | "no-boot" | "storage-failure";
export type RescueTargetOS = "windows" | "linux" | "macos" | "unknown";
export type RescueArchitecture = "x64" | "arm64" | "unknown";
export type RescueDataPriority = "preserve" | "reinstall" | "unknown";
export type RescueEncryption = "none" | "bitlocker" | "filevault" | "luks" | "unknown";
export type RescueBootMode = "uefi" | "legacy" | "unknown";
export type RescueSecureBoot = "enabled" | "disabled" | "unknown";

export interface RescueReadinessRequest {
  scenario: RescueScenario;
  target_os: RescueTargetOS;
  architecture: RescueArchitecture;
  data_priority: RescueDataPriority;
  encryption: RescueEncryption;
  boot_mode: RescueBootMode;
  secure_boot: RescueSecureBoot;
  battery_swollen: boolean;
  liquid_damage: boolean;
  smoke_or_smell: boolean;
  unusual_heat: boolean;
  electrical_damage: boolean;
}

export interface RescueMediaOption {
  id: string;
  name: string;
  state: string;
  reason: string;
  source_url?: string;
  warnings?: string[];
}

export interface RescueChecklistItem {
  id: string;
  title: string;
  detail: string;
  risk: string;
}

export interface RescueReadinessReport {
  schema_version: string;
  status: string;
  scenario: RescueScenario;
  target_os: RescueTargetOS;
  architecture: RescueArchitecture;
  data_priority: RescueDataPriority;
  encryption: RescueEncryption;
  boot_mode: RescueBootMode;
  secure_boot: RescueSecureBoot;
  summary: string;
  media_options: RescueMediaOption[];
  checklist: RescueChecklistItem[];
  stop_reasons: string[];
  warnings: string[];
  usb_write_enabled: boolean;
  external_tools_invoked: boolean;
  disk_writes_enabled: boolean;
  mutations_applied: boolean;
}


export interface WindowsVolumeBackingExtent {
  index: number;
  disk_number: number;
  starting_offset_bytes: number;
  extent_length_bytes: number;
  status: string;
  disk_fingerprint?: string;
  partition_scheme?: string;
  logical_sector_size_bytes?: number;
  partition_number?: number;
  partition_first_lba?: number;
  partition_last_lba?: number;
}

export interface WindowsVolumeBackingReport {
  schema_version: string;
  generated_at: Date | string;
  volume_ref: string;
  status: string;
  disk_enumeration_status: string;
  disks_inspected: number;
  extents: WindowsVolumeBackingExtent[];
  coverage_complete: boolean;
  mutations_applied: boolean;
  disk_writes_enabled: boolean;
  physical_read_only_proven: boolean;
  exclusive_access_proven: boolean;
  tools_invoked: boolean;
  findings: DiskInventoryFinding[];
  scope_note: string;
}

export interface WindowsOfflineDiscoveryVolume {
  volume_ref: string;
  file_system: string;
  drive_letters: string[];
  inspection_status: string;
  root_entries_inspected: number;
  root_entries_truncated: boolean;
  physical_backing?: WindowsVolumeBackingReport;
}

export interface WindowsOfflineInstallation {
  id: string;
  volume_ref: string;
  windows_directory: string;
  status: string;
  system_hive_present: boolean;
  software_hive_present: boolean;
  kernel_image_present: boolean;
  core_library_present: boolean;
}

export interface WindowsOfflineDiscoveryWarning {
  code: string;
  message: string;
}

export interface WindowsOfflineDiscoveryReport {
  schema_version: string;
  generated_at: Date | string;
  status: string;
  inspected_volumes: number;
  volume_count: number;
  installation_count: number;
  truncated: boolean;
  volumes: WindowsOfflineDiscoveryVolume[];
  installations: WindowsOfflineInstallation[];
  warnings: WindowsOfflineDiscoveryWarning[];
  mutations_applied: boolean;
  disk_writes_enabled: boolean;
  tools_invoked: boolean;
  privacy_notice: string;
  scope_note: string;
}


export interface WindowsOfflineSelectionReport {
  schema_version: string;
  generated_at: Date | string;
  status: string;
  selected: boolean;
  selection_id: string;
  installation: WindowsOfflineInstallation;
  volume: WindowsOfflineDiscoveryVolume;
  warnings: WindowsOfflineDiscoveryWarning[];
  mutations_applied: boolean;
  disk_writes_enabled: boolean;
  tools_invoked: boolean;
  privacy_notice: string;
  scope_note: string;
}


export interface RegistryMetadataField {
  name: string;
  expected_type: string;
  state: string;
  string_value?: string;
  dword_value?: number;
}

export interface RegistryMetadataReport {
  schema_version: string;
  generated_at: Date | string;
  hive: string;
  status: string;
  snapshot_size_bytes: number;
  snapshot_sha256?: string;
  structural_status: string;
  fields: RegistryMetadataField[];
  warnings: WindowsOfflineDiscoveryWarning[];
  mutations_applied: boolean;
  disk_writes_enabled: boolean;
  tools_invoked: boolean;
  scope_note: string;
}

export interface WindowsOfflineRegistryMetadataBundleReport {
  schema_version: string;
  generated_at: Date | string;
  status: string;
  selection: WindowsOfflineSelectionReport;
  software: RegistryMetadataReport;
  system: RegistryMetadataReport;
  warnings: WindowsOfflineDiscoveryWarning[];
  mutations_applied: boolean;
  disk_writes_enabled: boolean;
  tools_invoked: boolean;
  scope_note: string;
}


export interface OfflineEVTXStagedFileInfo {
  channel: string;
  source_file_name: string;
  file_size_bytes: number;
  snapshot_sha256: string;
}

export interface OfflineEVTXEventSummary {
  timestamp?: string;
  category: string;
  provider: string;
  event_id: number;
  level: string;
  record_id?: number;
  bugcheck_code?: string;
}

export interface OfflineEVTXProbeReport {
  schema_version: string;
  generated_at: Date | string;
  status: string;
  platform: string;
  architecture: string;
  file_size_bytes: number;
  api_available: boolean;
  query_succeeded: boolean;
  event_retrieved: boolean;
  event_rendered: boolean;
  event_closed: boolean;
  query_closed: boolean;
  query_completed: boolean;
  no_events: boolean;
  events_inspected: number;
  events_matched: number;
  parse_failures: number;
  truncated: boolean;
  analysis_status: "not_started" | "available" | "partial" | "no_events" | "no_matching_events";
  events: OfflineEVTXEventSummary[];
  error_stage?: string;
  warnings: WindowsOfflineDiscoveryWarning[];
  mutations_applied: boolean;
  disk_writes_enabled: boolean;
  tools_invoked: boolean;
  scope_note: string;
}

export interface WindowsOfflineEVTXProbeReport {
  schema_version: string;
  generated_at: Date | string;
  status: string;
  selection: WindowsOfflineSelectionReport;
  channel: string;
  staged_file: OfflineEVTXStagedFileInfo;
  probe: OfflineEVTXProbeReport;
  warnings: WindowsOfflineDiscoveryWarning[];
  mutations_applied: boolean;
  disk_writes_enabled: boolean;
  source_volume_writes_enabled: boolean;
  staging_copy_created: boolean;
  tools_invoked: boolean;
  scope_note: string;
}

export interface MigrationRestorePlanItem {
  artifact_id: string;
  category: string;
  relative_path: string;
  size_bytes: number;
  sha256: string;
  signature_status: string;
  license_status: string;
  disposition: string;
  blockers: string[];
  technician_next_step: string;
}

export interface WindowsMigrationRestorePlanReport {
  status: string;
  manifest_schema_version: string;
  bundle_created_at: string;
  source_disk_fingerprint: string;
  destination_scope: string;
  destination_disk_count: number;
  artifacts_verified: number;
  bytes_verified: number;
  driver_files: number;
  installer_files: number;
  user_data_files: number;
  inventory_reports: number;
  items: MigrationRestorePlanItem[];
  target_compatibility: string;
  execution_enabled: boolean;
  automatic_restore_enabled: boolean;
  mutations_applied: boolean;
  warnings: WindowsOfflineDiscoveryWarning[];
}


export interface PhysicalDiskDevice {
  name?: string;
  device_instance_id?: string;
  stable_id?: string;
  identity_source?: string;
  capacity_bytes?: number;
}

export interface DiskInventoryFinding {
  code: string;
  severity: string;
  message: string;
}

export interface PhysicalDiskCandidate {
  disk_number: number;
  device: PhysicalDiskDevice;
  vendor?: string;
  model?: string;
  bus_type: number;
  identity_verified: boolean;
  physical_bus_supported: boolean;
}

export interface PhysicalDiskEnumeration {
  collection_status: string;
  disks: PhysicalDiskCandidate[];
  findings: DiskInventoryFinding[];
}

export interface PhysicalPartitionEntry {
  number: number;
  type_guid?: string;
  unique_guid?: string;
  mbr_type?: number;
  first_lba: number;
  last_lba: number;
  size_bytes: number;
  name?: string;
  type_label?: string;
  role_hint?: string;
  role_evidence?: string;
}

export interface PhysicalPartitionTable {
  scheme: string;
  status: string;
  integrity: string;
  logical_sector_size_bytes: number;
  disk_size_bytes: number;
  total_sectors: number;
  disk_guid?: string;
  primary_header_status?: string;
  backup_header_status?: string;
  backup_entries_checked?: boolean;
  backup_entries_match?: boolean;
  partitions: PhysicalPartitionEntry[];
  findings: DiskInventoryFinding[];
}

export interface PhysicalGPTMetadataBackupRegion {
  name: string;
  archive_path: string;
  start_lba: number;
  sector_count: number;
  valid_bytes: number;
  captured_bytes: number;
  sha256: string;
}

export interface PhysicalGPTMetadataBackupManifest {
  schema_version: string;
  captured_at: string;
  purpose: string;
  source_stable_id: string;
  disk_guid: string;
  disk_size_bytes: number;
  logical_sector_size_bytes: number;
  physical_sector_size_bytes: number;
  bus_type: number;
  partition_count: number;
  gpt_integrity: string;
  first_usable_lba: number;
  last_usable_lba: number;
  primary_entries_lba: number;
  backup_entries_lba: number;
  gpt_entry_count: number;
  gpt_entry_size_bytes: number;
  read_only_source: boolean;
  exclusive_access_proven: boolean;
  mutations_applied: boolean;
  restore_enabled: boolean;
  disk_writes_enabled: boolean;
  regions: PhysicalGPTMetadataBackupRegion[];
  scope_note: string;
}

export interface PhysicalGPTMetadataBackupResult {
  status: string;
  manifest: PhysicalGPTMetadataBackupManifest;
  archive_bytes: number;
  archive_sha256: string;
  destination_path?: string;
  destination_verified_different_disk: boolean;
  restore_enabled: boolean;
  disk_writes_enabled: boolean;
}

export interface PhysicalMBRMetadataBackupRegion {
  name: string;
  archive_path: string;
  start_lba: number;
  sector_count: number;
  captured_bytes: number;
  sha256: string;
}

export interface PhysicalMBRMetadataBackupManifest {
  schema_version: string;
  captured_at: string;
  purpose: string;
  source_stable_id: string;
  disk_size_bytes: number;
  logical_sector_size_bytes: number;
  physical_sector_size_bytes: number;
  bus_type: number;
  mbr_disk_signature_sha256?: string;
  partition_count: number;
  logical_partition_count: number;
  ebr_count: number;
  read_only_source: boolean;
  exclusive_access_proven: boolean;
  mutations_applied: boolean;
  restore_enabled: boolean;
  disk_writes_enabled: boolean;
  regions: PhysicalMBRMetadataBackupRegion[];
  scope_note: string;
}

export interface PhysicalMBRMetadataBackupResult {
  status: string;
  manifest: PhysicalMBRMetadataBackupManifest;
  archive_bytes: number;
  archive_sha256: string;
  destination_path?: string;
  destination_verified_different_disk: boolean;
  restore_enabled: boolean;
  disk_writes_enabled: boolean;
}

export interface PartitionMetadataBackupPartition {
  scheme: "mbr" | "gpt";
  number: number;
  first_lba: number;
  last_lba: number;
  size_bytes: number;
  mbr_type?: number;
  gpt_type_guid?: string;
  is_logical?: boolean;
  role_hint?: string;
}
export interface PartitionMetadataBackupRangeMatch {
  mbr: PartitionMetadataBackupPartition;
  gpt: PartitionMetadataBackupPartition;
}
export interface PartitionMetadataBackupComparison {
  status: string;
  schema_version: string;
  source_stable_id: string;
  disk_size_bytes: number;
  logical_sector_size_bytes: number;
  mbr_captured_at: Date | string;
  gpt_captured_at: Date | string;
  capture_chronology: string;
  mbr_data_partition_count: number;
  mbr_logical_partition_count: number;
  gpt_partition_count: number;
  matched_range_count: number;
  range_matches: PartitionMetadataBackupRangeMatch[];
  mbr_only: PartitionMetadataBackupPartition[];
  gpt_only: PartitionMetadataBackupPartition[];
  layout_ranges_identical: boolean;
  restore_enabled: boolean;
  disk_writes_enabled: boolean;
  scope_note: string;
}
export interface PhysicalPartitionMetadataComparisonResult {
  status: string;
  comparison: PartitionMetadataBackupComparison;
  mbr_backup_name?: string;
  gpt_backup_name?: string;
  restore_enabled: boolean;
  disk_writes_enabled: boolean;
}

export interface PhysicalPartitionPlanFinding {
  code: string;
  severity: string;
  message: string;
}

export interface PhysicalPartitionPlanRange {
  number?: number;
  first_lba: number;
  last_lba: number;
  size_bytes: number;
  type_guid?: string;
  role_hint?: string;
  is_new: boolean;
}

export interface PhysicalPartitionPlan {
  schema_version: string;
  generated_at: string;
  status: string;
  operation: string;
  target_stable_id?: string;
  disk_guid?: string;
  disk_size_bytes?: number;
  logical_sector_size_bytes?: number;
  alignment_bytes: number;
  free_gap?: { first_lba: number; last_lba: number; size_bytes: number };
  planned_partition?: {
    first_lba: number;
    last_lba: number;
    size_bytes: number;
    type_guid: string;
    partition_type: string;
    role_hint: string;
    entry_slot_assigned: boolean;
    filesystem_state: string;
  };
  before: PhysicalPartitionPlanRange[];
  after: PhysicalPartitionPlanRange[];
  identity_verified: boolean;
  inventory_fresh: boolean;
  exclusive_access_proven: boolean;
  execution_enabled: boolean;
  disk_writes_enabled: boolean;
  mutations_applied: boolean;
  findings: PhysicalPartitionPlanFinding[];
  scope_note: string;
}

export interface PhysicalDiskPartitionInventory {
  device: PhysicalDiskDevice;
  bus_type: number;
  logical_sector_size_bytes: number;
  physical_sector_size_bytes: number;
  disk_size_bytes: number;
  partition_table: PhysicalPartitionTable;
  collection_status: string;
  identity_verified: boolean;
  physical_bus_supported: boolean;
  read_only_handle: boolean;
  exclusive_access_proven: boolean;
  mutations_applied: boolean;
  findings: DiskInventoryFinding[];
}

export interface PhysicalNTFSJournalSelection {
  stable_id: string;
  partition_number: number;
  first_lba: number;
  last_lba: number;
}

export interface PhysicalNTFSScanFinding {
  code: string;
  message: string;
}

export interface PhysicalNTFSScanEntry {
  identity: { record_number: number; sequence_number: number };
  path: string;
  path_status: string;
  name?: string;
  parent_reference?: number;
  parent_sequence?: number;
  type: string;
  deleted: boolean;
  size_bytes?: number;
  created_at?: string;
  modified_at?: string;
  mft_changed_at?: string;
  accessed_at?: string;
  names?: Array<{
    name: string;
    namespace: string;
    parent_reference: number;
    parent_sequence: number;
    created_at?: string;
    modified_at?: string;
    mft_changed_at?: string;
    accessed_at?: string;
  }>;
  wsl_linux_metadata?: {
    source: string;
    mode_string: string;
    uid: number;
    gid: number;
    permissions: number;
  };
  warnings?: PhysicalNTFSScanFinding[];
}

export interface PhysicalNTFSIndexEvidence {
  source: string;
  directory: { record_number: number; sequence_number: number };
  directory_path: string;
  target: { record_number: number; sequence_number: number };
  name: string;
  mft_state: string;
  target_type: string;
  residual: boolean;
  parent_matches_directory: boolean;
}

export interface NTFSEvidenceSourceCoverage {
  status: string;
  observed_records: number;
  represented_records: number;
  truncated: boolean;
  scope_note?: string;
}

export interface NTFSEvidenceIdentity {
  record_number: number;
  sequence_number: number;
}

export interface NTFSEvidenceTimelineRow {
  key: string;
  source: string;
  title: string;
  timestamp?: string;
  timestamp_source?: string;
  temporal_kind: string;
  order_label?: string;
  order_value?: string;
  identity?: NTFSEvidenceIdentity;
  parent_identity?: NTFSEvidenceIdentity;
  name?: string;
  path?: string;
  path_semantics?: string;
  detail: string;
  related_sources?: string[];
  parent_related_sources?: string[];
}

export interface NTFSEvidenceReport {
  schema_version: string;
  generated_at: string;
  status: string;
  sources: Record<string, NTFSEvidenceSourceCoverage>;
  rows: NTFSEvidenceTimelineRow[];
  log_transactions: LogFileTransaction[];
  rows_omitted: number;
  library_read_only: boolean;
  disk_writes_enabled: boolean;
  physical_read_only_proven: boolean;
  mutations_applied: boolean;
  warnings: PhysicalNTFSScanFinding[];
  scope_note: string;
}

export interface NTFSEvidenceReportInput {
  mft_entries: PhysicalNTFSScanEntry[];
  mft_report?: {
    status: string;
    entries_visited: number;
    mft_records_unreported?: number;
    mft_records_unparsed?: number;
    library_read_only?: boolean;
    disk_writes_enabled?: boolean;
    warnings?: PhysicalNTFSScanFinding[];
    scope_note?: string;
  } | null;
  mft_truncated?: boolean;
  index_entries: PhysicalNTFSIndexEvidence[];
  index_report?: {
    status: string;
    index_entries_visited: number;
    index_entries_emitted: number;
    mft_records_unreported?: number;
    library_read_only?: boolean;
    disk_writes_enabled?: boolean;
    warnings?: PhysicalNTFSScanFinding[];
    scope_note?: string;
  } | null;
  index_truncated?: boolean;
  usn_events: USNJournalEvent[];
  usn_report?: USNJournalReport | null;
  log_records: LogFileEvent[];
  log_transactions: LogFileTransaction[];
  log_report?: LogFileReport | null;
}

export interface PhysicalNTFSBatchExportRequest {
  record_number: number;
  sequence_number: number;
  expected_size: number;
}

export interface PhysicalNTFSBatchExportFile {
  identity: { record_number: number; sequence_number: number };
  bytes_copied: number;
  sha256: string;
  destination_path: string;
}

export interface PhysicalNTFSBatchExportResponse {
  status: "completed" | "partial" | "cancelled" | "rejected" | string;
  destination_directory?: string;
  files_requested: number;
  files_exported: number;
  bytes_exported: number;
  files: PhysicalNTFSBatchExportFile[];
  failed_identity?: { record_number: number; sequence_number: number };
  error?: string;
}

export interface PhysicalNTFSExportResult {
  copy_report: {
    status: string;
    disk_fingerprint: string;
    partition_scheme: string;
    partition_number: number;
    partition_first_lba: number;
    partition_last_lba: number;
    identity: { record_number: number; sequence_number: number };
    stream_name: string;
    bytes_copied: number;
    sha256: string;
    read_only_handle: boolean;
    exclusive_access_proven: boolean;
    mutations_applied: boolean;
    physical_read_only_proven: boolean;
    findings: DiskInventoryFinding[];
  };
  destination_path: string;
}

export interface PhysicalNTFSDirectoryResponse {
  report: {
    schema_version: string;
    generated_at: string;
    status: string;
    directory: { record_number: number; sequence_number: number };
    directory_path: string;
    offset: number;
    next_offset: number;
    limit: number;
    index_entries_visited: number;
    entries_skipped_unavailable: number;
    entries_skipped_inactive: number;
    sequence_mismatches: number;
    parent_mismatches: number;
    entries_emitted: number;
    has_more: boolean;
    visit_limit_reached: boolean;
    library_read_only: boolean;
    disk_writes_enabled: boolean;
    physical_read_only_proven: boolean;
    warnings: PhysicalNTFSScanFinding[];
    scope_note: string;
  };
  entries: PhysicalNTFSScanEntry[];
}

export interface PhysicalNTFSScanPreview {
  inspection: {
    status: string;
    disk_fingerprint?: string;
    partition_scheme?: string;
    partition_number?: number;
    partition_first_lba?: number;
    partition_last_lba?: number;
    scan_report: {
      status: string;
      filesystem: string;
      volume_bytes: number;
      entries_visited: number;
      mft_records_advertised: number;
      mft_records_unparsed?: number;
      mft_records_unreported?: number;
      library_read_only?: boolean;
      disk_writes_enabled?: boolean;
      files_observed: number;
      directories_observed: number;
      deleted_entries_observed: number;
      alternate_streams_observed: number;
      unreadable_streams_observed: number;
      change_journal_status: string;
      wsl_linux_metadata_entries_observed: number;
      warnings: PhysicalNTFSScanFinding[];
      scope_note: string;
    };
    index_scan_report?: {
      status: string;
      directories_discovered: number;
      directories_visited: number;
      index_entries_visited: number;
      index_entries_emitted: number;
      mft_records_unreported?: number;
      library_read_only?: boolean;
      disk_writes_enabled?: boolean;
      index_entries_from_residual: number;
      residual_enabled: boolean;
      residual_directories_skipped: number;
      warnings: PhysicalNTFSScanFinding[];
      scope_note: string;
    };
    read_only_handle: boolean;
    exclusive_access_proven: boolean;
    mutations_applied: boolean;
    physical_read_only_proven: boolean;
    findings: DiskInventoryFinding[];
  };
  entries: PhysicalNTFSScanEntry[];
  index_entries: PhysicalNTFSIndexEvidence[];
  entries_truncated: boolean;
  index_entries_truncated: boolean;
  scan_warning?: string;
}

export interface UEFIBootFinding {
  code: string;
  message: string;
}

export interface UEFIBootDevicePathNode {
  instance: number;
  kind: string;
  partition_number?: number;
  partition_start_lba?: number;
  partition_size_lba?: number;
  partition_signature_type?: string;
  partition_signature_sha256?: string;
  path?: string;
}

export interface UEFIBootOption {
  number: string;
  order_index: number;
  active: boolean;
  description: string;
  loader_family: string;
  device_path: UEFIBootDevicePathNode[];
  optional_data_present: boolean;
}

export interface UEFIBootReport {
  schema_version: string;
  generated_at: Date | string;
  status: string;
  firmware_type: string;
  boot_current?: string;
  boot_next?: string;
  boot_order: string[];
  options: UEFIBootOption[];
  findings: UEFIBootFinding[];
  mutations_applied: boolean;
  firmware_writes_enabled: boolean;
  scope_note: string;
  privacy_notice: string;
}

export interface UEFIBootMapFinding {
  code: string;
  message: string;
}

export interface UEFIBootPartitionMatch {
  disk_number: number;
  disk_fingerprint: string;
  disk_model?: string;
  partition_scheme: string;
  partition_number: number;
  partition_first_lba: number;
  partition_last_lba: number;
  partition_name?: string;
  partition_type_label?: string;
  partition_role_hint?: string;
}

export interface UEFIBootPartitionReference {
  boot_option: string;
  description: string;
  loader_family: string;
  firmware_entry_active: boolean;
  current: boolean;
  next: boolean;
  device_path_instance: number;
  efi_path?: string;
  partition_number: number;
  partition_start_lba: number;
  partition_size_lba: number;
  signature_type: string;
  signature_sha256?: string;
  status: string;
  matches: UEFIBootPartitionMatch[];
}

export interface UEFIBootMapReport {
  schema_version: string;
  generated_at: Date | string;
  status: string;
  firmware_report: UEFIBootReport;
  disk_enumeration_status: string;
  disks_inspected: number;
  references: UEFIBootPartitionReference[];
  findings: UEFIBootMapFinding[];
  mutations_applied: boolean;
}


export interface EFIFileSystemArtifact {
  path: string;
  role: string;
  status: string;
  size_bytes?: number;
  attributes?: number;
  cluster?: number;
  directory?: boolean;
}

export interface EFIFileSystemReportFinding {
  code: string;
  message: string;
}

export interface EFIFileSystemReport {
  schema_version: string;
  status: string;
  fat_type: string;
  bytes_per_sector?: number;
  sectors_per_cluster?: number;
  cluster_bytes?: number;
  cluster_count?: number;
  partition_bytes: number;
  volume_bytes?: number;
  artifacts: EFIFileSystemArtifact[];
  findings: EFIFileSystemReportFinding[];
  volume_mounted: boolean;
  files_executed: boolean;
  mutations_applied: boolean;
  scope_note: string;
}

export interface EFIFileSystemInspectionFinding {
  code: string;
  severity: string;
  message: string;
}

export interface BCDBootDeviceReference {
  element_id: "11000001" | "21000001";
  state: "available" | "missing" | "partial" | "unsupported";
  device_type?: number;
  data_size_bytes?: number;
  additional_options_guid?: string;
  raw_partition_style_code?: number;
  partition_scheme?: "gpt";
  disk_guid?: string;
  partition_guid?: string;
}

export interface BCDBootObject {
  id: string;
  state: "available" | "missing" | "partial";
  object_type?: number;
  description?: string;
  application_path?: string;
  device?: BCDBootDeviceReference;
  os_device?: BCDBootDeviceReference;
}
export interface BCDBootConfigurationWarning {
  code: string;
  message: string;
}
export interface BCDBootConfigurationReport {
  schema_version: string;
  status: "available" | "partial" | "unsupported" | "unavailable";
  boot_manager: BCDBootObject;
  default_object_guid?: string;
  display_order: string[];
  entries: BCDBootObject[];
  warnings: BCDBootConfigurationWarning[];
  mutations_applied: boolean;
  disk_writes_enabled: boolean;
  tools_invoked: boolean;
  scope_note: string;
}

export interface BCDBootPartitionReference {
  object_guid: string;
  object_description?: string;
  application_path?: string;
  element_id: "11000001" | "21000001";
  role: "boot_application_partition" | "windows_root_partition";
  bcd_state: "available" | "missing" | "partial" | "unsupported";
  disk_guid?: string;
  partition_guid?: string;
  status: string;
  matches: UEFIBootPartitionMatch[];
}

export interface BCDBootPartitionMapReport {
  schema_version: string;
  generated_at: Date | string;
  status: "available" | "partial" | "unsupported";
  bcd_configuration_status: "available" | "partial" | "unsupported" | "unavailable";
  disk_enumeration_status: string;
  disks_inspected: number;
  references: BCDBootPartitionReference[];
  findings: UEFIBootMapFinding[];
  mutations_applied: boolean;
  scope_note: string;
}
export interface BCDStoreInspectionReport {
  schema_version: string;
  generated_at: string;
  status: string;
  path: string;
  file_size_bytes?: number;
  snapshot_sha256?: string;
  registry_hive_status: string;
  configuration?: BCDBootConfigurationReport;
  findings: EFIFileSystemReportFinding[];
  mutations_applied: boolean;
  disk_writes_enabled: boolean;
  tools_invoked: boolean;
  scope_note: string;
}

export interface EFIFileSystemInspection {
  status: string;
  disk_fingerprint?: string;
  partition_scheme?: string;
  partition_number?: number;
  partition_first_lba?: number;
  partition_last_lba?: number;
  filesystem_report: EFIFileSystemReport;
  bcd_store_report?: BCDStoreInspectionReport;
  read_only_handle: boolean;
  exclusive_access_proven: boolean;
  mutations_applied: boolean;
  findings: EFIFileSystemInspectionFinding[];
}


export interface USNJournalRequest {
  source_path: string;
  offset: number;
  size: number;
  since?: string;
  max_bytes?: number;
  max_records?: number;
}
export interface USNIdentity {
  record_number: number;
  sequence_number: number;
}
export interface USNJournalEvent {
  usn: string;
  major_version: number;
  minor_version: number;
  timestamp?: string;
  timestamp_available: boolean;
  file: USNIdentity;
  parent: USNIdentity;
  name?: string;
  directory: boolean;
  reason_bits: number;
  reasons: string[];
  current_mft_state: string;
  current_path?: string;
  parent_mft_state: string;
}
export interface USNJournalFinding {
  code: string;
  severity?: string;
  message: string;
}
export interface USNJournalReport {
  schema_version: string;
  generated_at: string;
  status: string;
  volume_bytes: number;
  journal_bytes: number;
  bytes_read: number;
  max_bytes: number;
  max_records: number;
  since?: string;
  first_allocated_offset: number;
  sparse_bytes_skipped: number;
  sparse_gaps_observed: number;
  records_parsed: number;
  records_emitted: number;
  records_before_window: number;
  records_with_unknown_timestamp: number;
  records_v4: number;
  records_malformed: number;
  incomplete_tail_bytes: number;
  usn_order_regressions: number;
  usn_duplicate_values: number;
  first_usn?: string;
  last_usn?: string;
  earliest_observed_at?: string;
  latest_observed_at?: string;
  mft_current_matches: number;
  mft_sequence_mismatches: number;
  mft_inactive_matches: number;
  mft_unavailable: number;
  byte_limit_reached: boolean;
  record_limit_reached: boolean;
  library_read_only: boolean;
  disk_writes_enabled: boolean;
  physical_read_only_proven: boolean;
  warnings: USNJournalFinding[];
  scope_note: string;
}
export interface USNJournalResponse {
  report: USNJournalReport;
  events: USNJournalEvent[];
}


export interface LogFileRequest {
  source_path: string;
  offset: number;
  size: number;
  max_bytes?: number;
  max_records?: number;
}
export interface LogFileIdentity {
  record_number: number;
  sequence_number: number;
}
export interface LogFileTarget {
  identity: LogFileIdentity;
  attribute_type: string;
  attribute_name?: string;
  attribute_slot_in_use: boolean;
  open_lsn?: string;
}
export interface LogFileEvent {
  lsn: string;
  client_previous_lsn: string;
  client_undo_next_lsn: string;
  record_type: string;
  transaction_id: number;
  redo_operation: string;
  undo_operation: string;
  target_attribute: number;
  target_vcn: string;
  mft_cluster_index: number;
  record_offset: number;
  attribute_offset: number;
  redo_data_bytes: number;
  undo_data_bytes: number;
  touched_cluster_count: number;
  target?: LogFileTarget;
  target_mft_state: string;
  current_path?: string;
}
export interface LogFileTransaction {
  id: number;
  first_lsn: string;
  last_lsn: string;
  record_count: number;
  operations: string[];
  committed: boolean;
  forgotten: boolean;
  window_state: string;
}
export interface LogFileFinding {
  code: string;
  message: string;
}
export interface LogFileReport {
  schema_version: string;
  generated_at: string;
  status: string;
  volume_bytes: number;
  log_file_bytes: number;
  max_bytes: number;
  max_records: number;
  log_page_size: number;
  current_lsn?: string;
  chkdsk_lsn?: string;
  restart_open_count: number;
  restart_area_available: boolean;
  bytes_scanned: number;
  bytes_scanned_measured: boolean;
  records_parsed: number;
  records_emitted: number;
  client_records: number;
  restart_records: number;
  transactions_grouped: number;
  transactions_open_at_window: number;
  transactions_committed: number;
  transactions_forgotten: number;
  attributes_resolved: number;
  attributes_unresolved: number;
  mft_current_matches: number;
  mft_sequence_mismatches: number;
  mft_inactive_matches: number;
  mft_unavailable: number;
  sparse_bytes: number;
  sparse_regions: number;
  record_limit_reached: boolean;
  library_read_only: boolean;
  disk_writes_enabled: boolean;
  physical_read_only_proven: boolean;
  warnings: LogFileFinding[];
  scope_note: string;
}
export interface LogFileResponse {
  report: LogFileReport;
  records: LogFileEvent[];
  transactions: LogFileTransaction[];
}
