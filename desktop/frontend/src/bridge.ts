import { ActivityReviewBinding, CleanupBinding, DiskInventoryBinding, UEFIBootBinding, USNJournalBinding, LogFileBinding, PCCheckBinding, ProcessActivityBinding, RescueReadinessBinding, SecurityCenterBinding, SystemActivityBinding, WindowsOfflineDiscoveryBinding, WindowsMigrationPlanBinding } from "../bindings/github.com/JavierGrecco/SOPTRAZ/desktop/internal/bindings";
import type { ActivityReviewJob, CleanupReport, OrganizationProfile, OrganizationProfileRecord, PCCheckJob, PhysicalDiskEnumeration, PhysicalGPTMetadataBackupResult, PhysicalMBRMetadataBackupResult, PhysicalPartitionMetadataComparisonResult, PhysicalPartitionPlan, PhysicalDiskPartitionInventory, PhysicalNTFSScanPreview, PhysicalNTFSDirectoryResponse, PhysicalNTFSExportResult, PhysicalNTFSBatchExportRequest, PhysicalNTFSBatchExportResponse, EFIFileSystemInspection, UEFIBootMapReport, UEFIBootReport, BCDBootConfigurationReport, BCDBootPartitionMapReport, ProcessActivityJob, RescueReadinessReport, RescueReadinessRequest, SecurityCenterJob, SecurityCenterRequest, SystemActivityJob, WindowsMaintenanceReport, WindowsOfflineDiscoveryReport, WindowsOfflineEVTXProbeReport, WindowsOfflineRegistryMetadataBundleReport, WindowsOfflineSelectionReport, WindowsMigrationRestorePlanReport, USNJournalRequest, USNJournalResponse, LogFileRequest, LogFileResponse, NTFSEvidenceReport } from "./types";
import { WindowsMaintenanceBinding } from "../bindings/github.com/JavierGrecco/SOPTRAZ/desktop/internal/bindings";

interface PCCheckAPI {
  StartPCCheck(): Promise<PCCheckJob>;
  StartPCCheckWithStorageCapture(rawJSON: string): Promise<PCCheckJob>;
  GetPCCheckJob(id: string): Promise<PCCheckJob>;
  CancelPCCheck(id: string): Promise<void>;
}
interface ProcessActivityAPI {
  StartProcessActivity(intervalSeconds: number, limit: number): Promise<ProcessActivityJob>;
  GetProcessActivityJob(id: string): Promise<ProcessActivityJob>;
  CancelProcessActivity(id: string): Promise<void>;
}
interface ActivityReviewAPI {
  StartActivityReview(intervalSeconds: number, limit: number): Promise<ActivityReviewJob>;
  GetActivityReviewJob(id: string): Promise<ActivityReviewJob>;
  CancelActivityReview(id: string): Promise<void>;
}
interface SystemActivityAPI {
  StartSystemActivity(intervalSeconds: number): Promise<SystemActivityJob>;
  GetSystemActivityJob(id: string): Promise<SystemActivityJob>;
  CancelSystemActivity(id: string): Promise<void>;
}
interface SecurityCenterAPI {
  StartSecurityCenter(request: SecurityCenterRequest): Promise<SecurityCenterJob>;
  GetSecurityCenterJob(id: string): Promise<SecurityCenterJob>;
  CancelSecurityCenter(id: string): Promise<void>;
  ListOrganizationProfiles(): Promise<OrganizationProfileRecord[]>;
  SaveOrganizationProfile(profile: OrganizationProfile): Promise<OrganizationProfileRecord>;
  ImportOrganizationProfile(rawJSON: string): Promise<OrganizationProfileRecord>;
  DeleteOrganizationProfile(id: string, version: string): Promise<void>;
}

const pcCheckBinding = PCCheckBinding as unknown as PCCheckAPI;
const securityCenterBinding = SecurityCenterBinding as unknown as SecurityCenterAPI;
const processActivityBinding = ProcessActivityBinding as unknown as ProcessActivityAPI;
const systemActivityBinding = SystemActivityBinding as unknown as SystemActivityAPI;
const activityReviewBinding = ActivityReviewBinding as unknown as ActivityReviewAPI;

export const pcCheckAPI: PCCheckAPI = {
  StartPCCheck: () => pcCheckBinding.StartPCCheck(),
  StartPCCheckWithStorageCapture: (rawJSON) => pcCheckBinding.StartPCCheckWithStorageCapture(rawJSON),
  GetPCCheckJob: (id) => pcCheckBinding.GetPCCheckJob(id),
  CancelPCCheck: (id) => pcCheckBinding.CancelPCCheck(id),
};

export const securityCenterAPI: SecurityCenterAPI = {
  StartSecurityCenter: (request) => securityCenterBinding.StartSecurityCenter(request),
  GetSecurityCenterJob: (id) => securityCenterBinding.GetSecurityCenterJob(id),
  CancelSecurityCenter: (id) => securityCenterBinding.CancelSecurityCenter(id),
  ListOrganizationProfiles: () => securityCenterBinding.ListOrganizationProfiles(),
  SaveOrganizationProfile: (profile) => securityCenterBinding.SaveOrganizationProfile(profile),
  ImportOrganizationProfile: (rawJSON) => securityCenterBinding.ImportOrganizationProfile(rawJSON),
  DeleteOrganizationProfile: (id, version) => securityCenterBinding.DeleteOrganizationProfile(id, version),
};

export const processActivityAPI: ProcessActivityAPI = {
  StartProcessActivity: (intervalSeconds, limit) => processActivityBinding.StartProcessActivity(intervalSeconds, limit),
  GetProcessActivityJob: (id) => processActivityBinding.GetProcessActivityJob(id),
  CancelProcessActivity: (id) => processActivityBinding.CancelProcessActivity(id),
};

export const systemActivityAPI: SystemActivityAPI = {
  StartSystemActivity: (intervalSeconds) => systemActivityBinding.StartSystemActivity(intervalSeconds),
  GetSystemActivityJob: (id) => systemActivityBinding.GetSystemActivityJob(id),
  CancelSystemActivity: (id) => systemActivityBinding.CancelSystemActivity(id),
};


export const activityReviewAPI: ActivityReviewAPI = {
  StartActivityReview: (intervalSeconds, limit) => activityReviewBinding.StartActivityReview(intervalSeconds, limit),
  GetActivityReviewJob: (id) => activityReviewBinding.GetActivityReviewJob(id),
  CancelActivityReview: (id) => activityReviewBinding.CancelActivityReview(id),
};


interface WindowsMigrationPlanAPI {
  BuildWindowsMigrationRestorePlan(bundleDirectory: string): Promise<WindowsMigrationRestorePlanReport>;
}

const windowsMigrationPlanBinding = WindowsMigrationPlanBinding as unknown as WindowsMigrationPlanAPI;

export const windowsMigrationPlanAPI: WindowsMigrationPlanAPI = {
  BuildWindowsMigrationRestorePlan: (bundleDirectory) => windowsMigrationPlanBinding.BuildWindowsMigrationRestorePlan(bundleDirectory),
};

interface WindowsMaintenanceAPI {
  GetWindowsMaintenanceReport(): Promise<WindowsMaintenanceReport>;
}

const windowsMaintenanceBinding = WindowsMaintenanceBinding as unknown as WindowsMaintenanceAPI;

export const windowsMaintenanceAPI: WindowsMaintenanceAPI = {
  GetWindowsMaintenanceReport: () => windowsMaintenanceBinding.GetWindowsMaintenanceReport(),
};

interface CleanupAPI {
  GetCleanupReport(): Promise<CleanupReport>;
}

const cleanupBinding = CleanupBinding as unknown as CleanupAPI;

export const cleanupAPI: CleanupAPI = {
  GetCleanupReport: () => cleanupBinding.GetCleanupReport(),
};

interface RescueReadinessAPI {
  GetRescueReadinessReport(request: RescueReadinessRequest): Promise<RescueReadinessReport>;
}

const rescueReadinessBinding = RescueReadinessBinding as unknown as RescueReadinessAPI;

export const rescueReadinessAPI: RescueReadinessAPI = {
  GetRescueReadinessReport: (request) => rescueReadinessBinding.GetRescueReadinessReport(request),
};

interface WindowsOfflineDiscoveryAPI {
  GetWindowsOfflineDiscoveryReport(): Promise<WindowsOfflineDiscoveryReport>;
  SelectWindowsOfflineInstallation(selectionID: string): Promise<WindowsOfflineSelectionReport>;
  ReadWindowsOfflineRegistryMetadata(selectionID: string): Promise<WindowsOfflineRegistryMetadataBundleReport>;
  ProbeWindowsOfflineEVTX(selectionID: string, channel: string): Promise<WindowsOfflineEVTXProbeReport>;
}

const windowsOfflineDiscoveryBinding = WindowsOfflineDiscoveryBinding as unknown as WindowsOfflineDiscoveryAPI;

export const windowsOfflineDiscoveryAPI: WindowsOfflineDiscoveryAPI = {
  GetWindowsOfflineDiscoveryReport: () => windowsOfflineDiscoveryBinding.GetWindowsOfflineDiscoveryReport(),
  SelectWindowsOfflineInstallation: (selectionID) => windowsOfflineDiscoveryBinding.SelectWindowsOfflineInstallation(selectionID),
  ReadWindowsOfflineRegistryMetadata: (selectionID) => windowsOfflineDiscoveryBinding.ReadWindowsOfflineRegistryMetadata(selectionID),
  ProbeWindowsOfflineEVTX: (selectionID, channel) => windowsOfflineDiscoveryBinding.ProbeWindowsOfflineEVTX(selectionID, channel),
};


interface DiskInventoryAPI {
  GetPhysicalDiskEnumeration(): Promise<PhysicalDiskEnumeration>;
  PreviewPhysicalDiskPartitionPlan(stableID: string, startLBA: number, sizeBytes: number, partitionType: string): Promise<PhysicalPartitionPlan>;
  ExportPhysicalDiskGPTMetadataBackup(stableID: string): Promise<PhysicalGPTMetadataBackupResult>;
  ExportPhysicalDiskMBRMetadataBackup(stableID: string): Promise<PhysicalMBRMetadataBackupResult>;
  ComparePhysicalDiskPartitionMetadataBackups(): Promise<PhysicalPartitionMetadataComparisonResult>;
  InspectPhysicalDiskPartitionsByIdentity(stableID: string): Promise<PhysicalDiskPartitionInventory>;
  InspectPhysicalDiskPartitionNTFSByIdentity(
    stableID: string,
    partitionNumber: number,
    partitionFirstLBA: number,
    partitionLastLBA: number,
  ): Promise<PhysicalNTFSScanPreview>;
  ListPhysicalDiskPartitionNTFSDirectoryByIdentity(
    stableID: string,
    partitionNumber: number,
    partitionFirstLBA: number,
    partitionLastLBA: number,
    directoryRecord: number,
    directorySequence: number,
    offset: number,
    limit: number,
  ): Promise<PhysicalNTFSDirectoryResponse>;
  CancelPhysicalDiskPartitionNTFSDirectoryScan(): Promise<void>;
  ExportPhysicalDiskPartitionNTFSBatchByIdentity(
    stableID: string,
    partitionNumber: number,
    partitionFirstLBA: number,
    partitionLastLBA: number,
    files: PhysicalNTFSBatchExportRequest[],
  ): Promise<PhysicalNTFSBatchExportResponse>;
  CancelPhysicalDiskPartitionNTFSBatchExport(): Promise<void>;
  ExportPhysicalDiskPartitionNTFSFileByIdentity(
    stableID: string,
    partitionNumber: number,
    partitionFirstLBA: number,
    partitionLastLBA: number,
    recordNumber: number,
    sequenceNumber: number,
    expectedSize: number,
  ): Promise<PhysicalNTFSExportResult>;
  ScanPhysicalDiskPartitionNTFSUSNJournalByIdentity(
    stableID: string,
    partitionNumber: number,
    partitionFirstLBA: number,
    partitionLastLBA: number,
    since: string,
  ): Promise<USNJournalResponse>;
  CancelPhysicalDiskPartitionNTFSUSNJournalScan(): Promise<void>;
  ScanPhysicalDiskPartitionNTFSLogFileByIdentity(
    stableID: string,
    partitionNumber: number,
    partitionFirstLBA: number,
    partitionLastLBA: number,
  ): Promise<LogFileResponse>;
  CancelPhysicalDiskPartitionNTFSLogFileScan(): Promise<void>;
  BuildNTFSEvidenceReport(inputJSON: string): Promise<NTFSEvidenceReport>;
}

type DiskInventoryBindingAPI = Omit<DiskInventoryAPI, "BuildNTFSEvidenceReport"> & {
  BuildNTFSEvidenceReport(inputJSON: string): Promise<string>;
};

const diskInventoryBinding = DiskInventoryBinding as unknown as DiskInventoryBindingAPI;

export const diskInventoryAPI: DiskInventoryAPI = {
  GetPhysicalDiskEnumeration: () => diskInventoryBinding.GetPhysicalDiskEnumeration(),
  PreviewPhysicalDiskPartitionPlan: (stableID, startLBA, sizeBytes, partitionType) =>
    diskInventoryBinding.PreviewPhysicalDiskPartitionPlan(stableID, startLBA, sizeBytes, partitionType),
  ExportPhysicalDiskGPTMetadataBackup: (stableID) => diskInventoryBinding.ExportPhysicalDiskGPTMetadataBackup(stableID),
  ExportPhysicalDiskMBRMetadataBackup: (stableID) => diskInventoryBinding.ExportPhysicalDiskMBRMetadataBackup(stableID),
  ComparePhysicalDiskPartitionMetadataBackups: () => diskInventoryBinding.ComparePhysicalDiskPartitionMetadataBackups(),
  InspectPhysicalDiskPartitionsByIdentity: (stableID) => diskInventoryBinding.InspectPhysicalDiskPartitionsByIdentity(stableID),
  InspectPhysicalDiskPartitionNTFSByIdentity: (stableID, partitionNumber, partitionFirstLBA, partitionLastLBA) =>
    diskInventoryBinding.InspectPhysicalDiskPartitionNTFSByIdentity(stableID, partitionNumber, partitionFirstLBA, partitionLastLBA),
  ListPhysicalDiskPartitionNTFSDirectoryByIdentity: (stableID, partitionNumber, partitionFirstLBA, partitionLastLBA, directoryRecord, directorySequence, offset, limit) =>
    diskInventoryBinding.ListPhysicalDiskPartitionNTFSDirectoryByIdentity(stableID, partitionNumber, partitionFirstLBA, partitionLastLBA, directoryRecord, directorySequence, offset, limit),
  CancelPhysicalDiskPartitionNTFSDirectoryScan: () =>
    diskInventoryBinding.CancelPhysicalDiskPartitionNTFSDirectoryScan(),
  ExportPhysicalDiskPartitionNTFSBatchByIdentity: (stableID, partitionNumber, partitionFirstLBA, partitionLastLBA, files) =>
    diskInventoryBinding.ExportPhysicalDiskPartitionNTFSBatchByIdentity(stableID, partitionNumber, partitionFirstLBA, partitionLastLBA, files),
  CancelPhysicalDiskPartitionNTFSBatchExport: () =>
    diskInventoryBinding.CancelPhysicalDiskPartitionNTFSBatchExport(),
  ExportPhysicalDiskPartitionNTFSFileByIdentity: (stableID, partitionNumber, partitionFirstLBA, partitionLastLBA, recordNumber, sequenceNumber, expectedSize) =>
    diskInventoryBinding.ExportPhysicalDiskPartitionNTFSFileByIdentity(stableID, partitionNumber, partitionFirstLBA, partitionLastLBA, recordNumber, sequenceNumber, expectedSize),
  ScanPhysicalDiskPartitionNTFSUSNJournalByIdentity: (stableID, partitionNumber, partitionFirstLBA, partitionLastLBA, since) =>
    diskInventoryBinding.ScanPhysicalDiskPartitionNTFSUSNJournalByIdentity(stableID, partitionNumber, partitionFirstLBA, partitionLastLBA, since),
  CancelPhysicalDiskPartitionNTFSUSNJournalScan: () =>
    diskInventoryBinding.CancelPhysicalDiskPartitionNTFSUSNJournalScan(),
  ScanPhysicalDiskPartitionNTFSLogFileByIdentity: (stableID, partitionNumber, partitionFirstLBA, partitionLastLBA) =>
    diskInventoryBinding.ScanPhysicalDiskPartitionNTFSLogFileByIdentity(stableID, partitionNumber, partitionFirstLBA, partitionLastLBA),
  CancelPhysicalDiskPartitionNTFSLogFileScan: () =>
    diskInventoryBinding.CancelPhysicalDiskPartitionNTFSLogFileScan(),
  BuildNTFSEvidenceReport: async (inputJSON) => {
    const raw = await diskInventoryBinding.BuildNTFSEvidenceReport(inputJSON);
    return JSON.parse(raw) as NTFSEvidenceReport;
  },
};


interface UEFIBootAPI {
  GetUEFIBootReport(): Promise<UEFIBootReport>;
  GetUEFIBootMap(): Promise<UEFIBootMapReport>;
  CorrelateBCDBootPartitions(configuration: BCDBootConfigurationReport): Promise<BCDBootPartitionMapReport>;
  InspectEFIFileSystem(
    diskFingerprint: string,
    partitionScheme: string,
    partitionNumber: number,
    partitionFirstLBA: number,
    partitionLastLBA: number,
    partitionSignatureSHA256: string,
    paths: string[],
  ): Promise<EFIFileSystemInspection>;
}

const uefiBootBinding = UEFIBootBinding as unknown as UEFIBootAPI;

export const uefiBootAPI: UEFIBootAPI = {
  GetUEFIBootReport: () => uefiBootBinding.GetUEFIBootReport(),
  GetUEFIBootMap: () => uefiBootBinding.GetUEFIBootMap(),
  CorrelateBCDBootPartitions: (configuration) => uefiBootBinding.CorrelateBCDBootPartitions(configuration),
  InspectEFIFileSystem: (
    diskFingerprint,
    partitionScheme,
    partitionNumber,
    partitionFirstLBA,
    partitionLastLBA,
    partitionSignatureSHA256,
    paths,
  ) => uefiBootBinding.InspectEFIFileSystem(
    diskFingerprint,
    partitionScheme,
    partitionNumber,
    partitionFirstLBA,
    partitionLastLBA,
    partitionSignatureSHA256,
    paths,
  ),
};


interface USNJournalAPI {
  ScanUSNJournal(request: USNJournalRequest): Promise<USNJournalResponse>;
  CancelUSNJournalScan(): Promise<void>;
}
const usnJournalBinding = USNJournalBinding as unknown as USNJournalAPI;
export const usnJournalAPI: USNJournalAPI = {
  ScanUSNJournal: (request) => usnJournalBinding.ScanUSNJournal(request),
  CancelUSNJournalScan: () => usnJournalBinding.CancelUSNJournalScan(),
};


interface LogFileAPI {
  ScanLogFile(request: LogFileRequest): Promise<LogFileResponse>;
  CancelLogFileScan(): Promise<void>;
}
const logFileBinding = LogFileBinding as unknown as LogFileAPI;
export const logFileAPI: LogFileAPI = {
  ScanLogFile: (request) => logFileBinding.ScanLogFile(request),
  CancelLogFileScan: () => logFileBinding.CancelLogFileScan(),
};
