export interface SecurityCenterRequest {
  profile: string;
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
  recommendation: string;
  reason: string;
  what_it_records: string;
  operational_impact: string;
  privacy_considerations: string;
  prerequisites: string;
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
