import { useEffect, useMemo, useState } from "react";
import { cleanupAPI, diskInventoryAPI, rescueReadinessAPI, uefiBootAPI, windowsOfflineDiscoveryAPI, windowsMigrationPlanAPI } from "./bridge";
import { buildPhysicalNTFSJournalSelection } from "./physical-ntfs-selection.mjs";
import { buildPhysicalRescueCase } from "./physical-rescue-case.mjs";
import type { CleanupReport, PhysicalDiskEnumeration, PhysicalGPTMetadataBackupResult, PhysicalMBRMetadataBackupResult, PhysicalPartitionMetadataComparisonResult, PhysicalPartitionPlan, PhysicalPartitionEntry, PhysicalDiskPartitionInventory, PhysicalNTFSScanPreview, PhysicalNTFSDirectoryResponse, PhysicalNTFSScanEntry, PhysicalNTFSExportResult, PhysicalNTFSBatchExportRequest, PhysicalNTFSBatchExportResponse, PhysicalNTFSJournalSelection, USNJournalResponse, LogFileResponse, RegistryMetadataField, RescueReadinessReport, RescueReadinessRequest, EFIFileSystemInspection, UEFIBootMapReport, UEFIBootPartitionMatch, UEFIBootPartitionReference, UEFIBootReport, BCDBootPartitionMapReport, WindowsOfflineDiscoveryReport, WindowsOfflineEVTXProbeReport, WindowsOfflineRegistryMetadataBundleReport, WindowsOfflineSelectionReport, WindowsMigrationRestorePlanReport, NTFSEvidenceReport, NTFSEvidenceReportInput } from "./types";
import "./toolbox.css";
import USNJournalPanel from "./USNJournalPanel";
import LogFilePanel from "./LogFilePanel";
import NTFSCorrelatedTimelinePanel from "./NTFSCorrelatedTimelinePanel";

type Tab = "catalog" | "packs";
type ToolStatus = "available" | "partial" | "development" | "planned" | "blocked";
const physicalNTFSExportMaxBytes = 1024 * 1024 * 1024;
const physicalNTFSBatchExportMaxFiles = 50;
const physicalNTFSBatchExportMaxBytes = 5 * 1024 * 1024 * 1024;
type Destination = "maintenance" | "diagnosis";
type PhysicalNTFSDirectoryLocation = { identity: { record_number: number; sequence_number: number }; name: string; path: string };

function physicalNTFSIdentityKey(entry: PhysicalNTFSScanEntry): string {
  return entry.identity.record_number + ":" + entry.identity.sequence_number;
}

function efiFileSystemInspectionKey(
  reference: UEFIBootPartitionReference,
  match: UEFIBootPartitionMatch,
): string {
  return [
    reference.boot_option,
    reference.device_path_instance,
    match.disk_fingerprint,
    match.partition_scheme,
    match.partition_number,
    match.partition_first_lba,
    match.partition_last_lba,
  ].join(":");
}

type CatalogItem = {
  id: string;
  category: string;
  title: string;
  status: ToolStatus;
  summary: string;
  current: string;
  next: string;
  destination?: Destination;
};

const catalogItems: CatalogItem[] = [
  {
    id: "pc-check",
    category: "Diagnóstico",
    title: "Diagnóstico integral del equipo",
    status: "available",
    summary: "Reúne sistema, recursos, procesos, servicios, batería, térmica, dispositivos y eventos según la cobertura de cada plataforma.",
    current: "El flujo nativo de solo lectura ya existe en Field. Los estados parciales y no soportados se muestran como tales.",
    next: "Ampliar la correlación entre hallazgos, mediciones y casos técnicos.",
    destination: "diagnosis",
  },
  {
    id: "windows-offline-discovery",
    category: "Recuperación",
    title: "Descubrimiento Windows offline",
    status: "partial",
    summary: "Enumera volúmenes GUID visibles y localiza instalaciones Windows probables sin asumir que el sistema está en C:.",
    current: "Esta rama integra descubrimiento y selección revalidada en CLI/Toolbox, adquisición nativa de SOFTWARE/SYSTEM por handles relativos y captura cancelable con límite de 256 MiB por hive. Rechaza reparse points, comprueba identidad/tamaño/fechas y extrae solo nueve campos permitidos. La cabeza 1e16a19 aprobó CI 7/7 y Desktop 4/4; aún no está integrada en main ni validada con hives reales de WinPE. No desbloquea BitLocker.",
    next: "Validar hives y eventos Windows reales autorizados, comparar el parser con Windows Event Log y probar WinRE/WinPE x64/ARM64. Luego completar SrtTrail, CBS/DISM, SetupAPI y Panther. No leer LOG/LOG1/LOG2 ni habilitar reparación, montaje, desbloqueo o escritura.",
  },
  {
    id: "field-rescue",
    category: "Recuperación",
    title: "Asistente de recuperación y rescate",
    status: "partial",
    summary: "Orienta el rescate preboot y permite inspeccionar discos físicos, particiones GPT/MBR, UEFI/EFI/BCD y evidencia NTFS en modo de solo lectura.",
    current: "En esta rama, Toolbox ofrece inventario físico Windows/WinPE, una vista previa GPT de creación de particiones, respaldo ZIP verificable de los cinco bloques de metadatos GPT en otro disco físico y una vista previa NTFS limitada: registros MFT, candidatos eliminados como metadatos, streams ADS y evidencia $I30 activa/residual. El respaldo solo admite GPT completo; no restaura ni modifica el origen. El planificador usa el mismo motor que la CLI y vuelve a validar huella, bus y capacidad. La selección NTFS se deriva de una huella del disco y una firma/rango de partición revalidados. No crea USB, no descarga controladores ni repara.",
    next: "Consolidar un entorno WinPE propio y el explorador/exportador de archivos con destino verificado. Después, bajo gates TUF, supervisor, copia de seguridad y pruebas físicas, preparar las operaciones autorizadas de reparación de arranque y particiones. Hoy no modifica BCD/GRUB ni crea, elimina o formatea particiones.",
  },
  {
    id: "windows-maintenance",
    category: "Optimización",
    title: "Optimización e inicio de Windows",
    status: "development",
    summary: "Inspecciona servicios, dependencias, modos de inicio y entradas automáticas; explica utilidad, riesgos y cuándo revisar cada ajuste.",
    current: "El informe read-only y su vista Desktop están en esta rama de trabajo; todavía no forman parte de main.",
    next: "Completar pruebas en Windows cliente y VM, ampliar la cobertura con evidencia y preparar medición antes/después. No aplica cambios.",
    destination: "maintenance",
  },
  {
    id: "cleanup",
    category: "Limpieza",
    title: "Limpieza segura y espacio recuperable",
    status: "development",
    summary: "Inspecciona el temporal privado del usuario, enumera archivos regulares antiguos y mide su tamaño sin abrir contenidos ni modificar el equipo.",
    current: "El primer analizador read-only está integrado en esta rama. La cobertura depende de poder demostrar que la raíz temporal es privada y local.",
    next: "Ampliar raíces privadas aprobadas y probar la vista previa en equipos reales. No hay borrado ni limpieza de cachés generales.",
  },
  {
    id: "performance",
    category: "Rendimiento",
    title: "Baseline y perfiles de rendimiento",
    status: "development",
    summary: "Combina mediciones locales de sistema y procesos para orientar al técnico sobre CPU, memoria, swap, disco, red y GPU según la cobertura real.",
    current: "systemactivity, processactivity y Activity Review ya muestran CPU/RAM/swap y tendencias de disco/red cuando hay tres o más capturas completas compatibles. La CI general y Desktop aprobó la cabeza e920ef3 en Windows, Linux, macOS ARM e Intel. Todavía no hay una sesión guiada persistente ni comparación formal antes/después.",
    next: "Completar tendencias de E/S por proceso y GPU por motor, guiar capturas por síntoma, persistir sesiones locales con retención y comparar el mismo escenario/energía/fuentes antes y después. No ejecutar benchmarks ni ajustes automáticos.",
  },
  {
    id: "oem-drivers",
    category: "Drivers OEM",
    title: "Diagnóstico y actualización de drivers del fabricante",
    status: "planned",
    summary: "Identificará hardware y versión instalada para orientar al paquete oficial compatible con el modelo, revisión, sistema y arquitectura.",
    current: "El inventario de dispositivos aporta señales, pero no existe un catálogo OEM ni un actualizador firmado integrado.",
    next: "Priorizar paquetes oficiales de Dell, Lenovo, HP, ASUS, Acer, Intel, AMD y NVIDIA. Verificar publisher, firma, compatibilidad y rollback. No usar catálogos genéricos ni automatizar BIOS/firmware.",
  },
  {
    id: "printers",
    category: "Impresoras",
    title: "Diagnóstico de impresoras y cola",
    status: "planned",
    summary: "Revisará impresoras instaladas, estado de cola, trabajos atascados y servicio de impresión para localizar el origen del problema.",
    current: "No hay un módulo completo de cola de impresión en la Toolbox.",
    next: "Implementar inventario read-only primero. Después, permitir cancelar un trabajo o reiniciar el servicio solo con aprobación y verificación del resultado.",
  },
  {
    id: "storage",
    category: "Discos",
    title: "Salud de discos y almacenamiento",
    status: "partial",
    summary: "Combina inventario nativo, análisis de capturas SMART/NVMe y señales de volumen sin convertir datos ausentes en un diagnóstico sano.",
    current: "El CLI enumera discos físicos Windows por huella pseudónima y lee tablas GPT/MBR con revalidación; esta rama incorpora esa vista al Toolbox Field. Sigue siendo solo lectura y no demuestra exclusividad. smartctl todavía no se ejecuta desde SOPTRAZ y la identidad física sigue limitada por plataforma.",
    next: "Validar el panel con SSD internos/externos, USB bridges y escenarios RAID/multipath; luego completar el Tool Pack smartmontools y correlacionar sus datos con la evidencia Field. No habilitar escrituras ni reparaciones hasta cerrar identidad, rollback y autorización.",
    destination: "diagnosis",
  },
  {
    id: "network",
    category: "Red",
    title: "Diagnóstico de red local",
    status: "partial",
    summary: "DNS y conectividad TCP explícitos ya están disponibles; la suite de rendimiento y captura se reserva para packs adicionales.",
    current: "El diagnóstico nativo tiene cobertura básica. iperf2, MTR y TShark no están incorporados como paquetes ejecutables.",
    next: "Mantener red detrás de la estabilidad local y evaluar cada herramienta con peer explícito, consentimiento, límites y licencias.",
  },
  {
    id: "case-workspace",
    category: "Diagnóstico",
    title: "Expediente técnico y paquete de evidencias",
    status: "planned",
    summary: "Un caso local que reúne el síntoma, la línea temporal, las capturas, las fuentes, las limitaciones y las acciones registradas en un paquete portable para entregar a otro técnico.",
    current: "Está especificado en la Issue #147. Todavía no existe un expediente persistente ni una exportación portable.",
    next: "Reutilizar los recolectores existentes; crear un paquete versionado con JSON, HTML autocontenido, hashes y vista previa de privacidad. No incorporar secretos ni sincronizar a la nube por defecto.",
  },
  {
    id: "directory-services",
    category: "Identidades",
    title: "Identidades y administración de directorios",
    status: "planned",
    summary: "Asistente guiado para diagnosticar y administrar accesos en AD DS, Entra, Samba AD y FreeIPA, diferenciando las capacidades reales de cada proveedor.",
    current: "La investigación funcional y de arquitectura está registrada en la Issue #145. No hay conexión a directorios ni operaciones habilitadas todavía.",
    next: "Empezar por descubrimiento y salud read-only, inventario de usuarios/grupos/equipos, pertenencias y diagnóstico de DNS/Kerberos/LDAP/SSO. Los cambios requerirán delegación mínima, vista previa y aprobación explícita.",
  },
];

const categories = ["Todas", "Diagnóstico", "Recuperación", "Identidades", "Limpieza", "Optimización", "Rendimiento", "Drivers OEM", "Impresoras", "Discos", "Red"];
const statusText: Record<ToolStatus, string> = {
  available: "Disponible",
  partial: "Parcial",
  development: "En desarrollo",
  planned: "Planificado",
  blocked: "Bloqueado por seguridad",
};
const osqueryTargets = [
  ["Windows x64", "Asset upstream fijado"],
  ["Windows ARM64", "Asset upstream fijado"],
  ["Linux x64", "Asset upstream fijado"],
  ["Linux ARM64", "Asset upstream fijado"],
  ["macOS ARM64", "Asset upstream fijado"],
  ["macOS x64 / Intel", "No publicado en la versión fijada"],
];

function StatusPill({ status }: { status: ToolStatus }) {
  return <span className={"tb-status " + status}><i aria-hidden="true"/>{statusText[status]}</span>;
}

function cleanupRootLabel(root: { id: string; category: string }): string {
  if (root.id === "user-temp" && root.category === "user_temporary") {
    return "Temporales privados del usuario";
  }
  if (root.category === "user_temporary") return "Temporales del usuario";
  return "Carpeta no clasificada";
}

function rescueOutcomeLabel(status: string): string {
  if (status === "preservation_first") return "Preservación de datos primero";
  if (status === "stop_and_escalate") return "Detener y derivar";
  return "Orientación inicial";
}

function rescueMediaStateLabel(state: string): string {
  const labels: Record<string, string> = {
    recommended: "Recomendado",
    optional: "Opcional",
    conditional: "Condicional",
    not_applicable: "No corresponde",
    not_recommended: "No recomendado",
  };
  return labels[state] ?? "Revisar";
}

function cleanupRootStatusLabel(status: string): string {
  switch (status) {
    case "available": return "Completa";
    case "partial": return "Parcial";
    case "unavailable": return "No disponible";
    case "unsupported": return "No soportada";
    default: return "No verificada";
  }
}

function PackStage({ state, title, detail }: { state: "done" | "pending" | "blocked"; title: string; detail: string }) {
  const label = state === "done" ? "Fijado" : state === "blocked" ? "Bloqueado" : "Pendiente";
  return <li className={"tb-stage " + state}>
    <span className="tb-stage-mark" aria-hidden="true">{state === "done" ? "✓" : state === "blocked" ? "!" : "○"}</span>
    <div><strong>{title}</strong><p>{detail}</p></div>
    <small>{label}</small>
  </li>;
}

export default function ToolboxPage({
  hidden,
  onOpenMaintenance,
  onOpenDiagnosis,
}: {
  hidden: boolean;
  onOpenMaintenance: () => void;
  onOpenDiagnosis: () => void;
}) {
  const [tab, setTab] = useState<Tab>("catalog");
  const [query, setQuery] = useState("");
  const [category, setCategory] = useState("Todas");
  const [cleanupReport, setCleanupReport] = useState<CleanupReport | null>(null);
  const [cleanupBusy, setCleanupBusy] = useState(false);
  const [cleanupError, setCleanupError] = useState<string | null>(null);
  const [rescueRequest, setRescueRequest] = useState<RescueReadinessRequest>({
    scenario: "no-boot",
    target_os: "unknown",
    architecture: "unknown",
    data_priority: "preserve",
    encryption: "unknown",
    boot_mode: "unknown",
    secure_boot: "unknown",
    battery_swollen: false,
    liquid_damage: false,
    smoke_or_smell: false,
    unusual_heat: false,
    electrical_damage: false,
  });
  const [rescueReport, setRescueReport] = useState<RescueReadinessReport | null>(null);
  const [rescueBusy, setRescueBusy] = useState(false);
  const [rescueError, setRescueError] = useState<string | null>(null);
  const [windowsOfflineReport, setWindowsOfflineReport] = useState<WindowsOfflineDiscoveryReport | null>(null);
  const [windowsOfflineBusy, setWindowsOfflineBusy] = useState(false);
  const [windowsOfflineError, setWindowsOfflineError] = useState<string | null>(null);
  const [windowsOfflineSelection, setWindowsOfflineSelection] = useState<WindowsOfflineSelectionReport | null>(null);
  const [windowsOfflineSelectionBusy, setWindowsOfflineSelectionBusy] = useState<string | null>(null);
  const [windowsOfflineMetadata, setWindowsOfflineMetadata] = useState<WindowsOfflineRegistryMetadataBundleReport | null>(null);
  const [windowsOfflineMetadataBusy, setWindowsOfflineMetadataBusy] = useState(false);
  const [windowsOfflineMetadataError, setWindowsOfflineMetadataError] = useState<string | null>(null);
  const [windowsOfflineEVTXChannel, setWindowsOfflineEVTXChannel] = useState<"System" | "Application">("System");
  const [windowsOfflineEVTXReport, setWindowsOfflineEVTXReport] = useState<WindowsOfflineEVTXProbeReport | null>(null);
  const [windowsOfflineEVTXBusy, setWindowsOfflineEVTXBusy] = useState(false);
  const [windowsOfflineEVTXError, setWindowsOfflineEVTXError] = useState<string | null>(null);
  const [migrationBundlePath, setMigrationBundlePath] = useState("");
  const [migrationPlanReport, setMigrationPlanReport] = useState<WindowsMigrationRestorePlanReport | null>(null);
  const [migrationPlanBusy, setMigrationPlanBusy] = useState(false);
  const [migrationPlanError, setMigrationPlanError] = useState<string | null>(null);
  const [physicalDiskEnumeration, setPhysicalDiskEnumeration] = useState<PhysicalDiskEnumeration | null>(null);
  const [physicalDiskBusy, setPhysicalDiskBusy] = useState(false);
  const [physicalDiskError, setPhysicalDiskError] = useState<string | null>(null);
  const [physicalDiskPartitionReport, setPhysicalDiskPartitionReport] = useState<PhysicalDiskPartitionInventory | null>(null);
  const [physicalDiskPartitionBusy, setPhysicalDiskPartitionBusy] = useState<string | null>(null);
  const [physicalDiskPartitionError, setPhysicalDiskPartitionError] = useState<string | null>(null);
  const [partitionPlanStartLBA, setPartitionPlanStartLBA] = useState("");
  const [partitionPlanSizeMiB, setPartitionPlanSizeMiB] = useState("16");
  const [partitionPlanType, setPartitionPlanType] = useState<"windows-data" | "linux-filesystem">("windows-data");
  const [partitionPlanReport, setPartitionPlanReport] = useState<PhysicalPartitionPlan | null>(null);
  const [partitionPlanBusy, setPartitionPlanBusy] = useState(false);
  const [partitionPlanError, setPartitionPlanError] = useState<string | null>(null);
  const [gptMetadataBackupBusy, setGPTMetadataBackupBusy] = useState(false);
  const [gptMetadataBackupResult, setGPTMetadataBackupResult] = useState<PhysicalGPTMetadataBackupResult | null>(null);
  const [gptMetadataBackupError, setGPTMetadataBackupError] = useState<string | null>(null);
  const [mbrMetadataBackupBusy, setMBRMetadataBackupBusy] = useState(false);
  const [mbrMetadataBackupResult, setMBRMetadataBackupResult] = useState<PhysicalMBRMetadataBackupResult | null>(null);
  const [mbrMetadataBackupError, setMBRMetadataBackupError] = useState<string | null>(null);
  const [partitionMetadataComparisonBusy, setPartitionMetadataComparisonBusy] = useState(false);
  const [partitionMetadataComparisonResult, setPartitionMetadataComparisonResult] = useState<PhysicalPartitionMetadataComparisonResult | null>(null);
  const [partitionMetadataComparisonError, setPartitionMetadataComparisonError] = useState<string | null>(null);
  const [physicalNTFSPreview, setPhysicalNTFSPreview] = useState<PhysicalNTFSScanPreview | null>(null);
  const [physicalNTFSBusy, setPhysicalNTFSBusy] = useState<string | null>(null);
  const [physicalNTFSError, setPhysicalNTFSError] = useState<string | null>(null);
  const [physicalNTFSExportBusy, setPhysicalNTFSExportBusy] = useState<string | null>(null);
  const [physicalNTFSExportResult, setPhysicalNTFSExportResult] = useState<PhysicalNTFSExportResult | null>(null);
  const [physicalNTFSExportError, setPhysicalNTFSExportError] = useState<string | null>(null);
  const [physicalNTFSSearch, setPhysicalNTFSSearch] = useState("");
  const [physicalNTFSTypeFilter, setPhysicalNTFSTypeFilter] = useState<"all" | "files" | "directories">("all");
  const [physicalNTFSStateFilter, setPhysicalNTFSStateFilter] = useState<"all" | "active" | "deleted">("all");
  const [physicalNTFSDirectoryStack, setPhysicalNTFSDirectoryStack] = useState<PhysicalNTFSDirectoryLocation[]>([]);
  const [physicalNTFSDirectoryPage, setPhysicalNTFSDirectoryPage] = useState<PhysicalNTFSDirectoryResponse | null>(null);
  const [physicalNTFSDirectoryOffsets, setPhysicalNTFSDirectoryOffsets] = useState<number[]>([0]);
  const [physicalNTFSDirectoryBusy, setPhysicalNTFSDirectoryBusy] = useState(false);
  const [physicalNTFSDirectoryError, setPhysicalNTFSDirectoryError] = useState<string | null>(null);
  const [physicalNTFSDirectorySearch, setPhysicalNTFSDirectorySearch] = useState("");
  const [physicalNTFSDirectorySelectedKeys, setPhysicalNTFSDirectorySelectedKeys] = useState<string[]>([]);
  const [physicalNTFSBatchExportBusy, setPhysicalNTFSBatchExportBusy] = useState(false);
  const [physicalNTFSBatchExportResult, setPhysicalNTFSBatchExportResult] = useState<PhysicalNTFSBatchExportResponse | null>(null);
  const [physicalNTFSBatchExportError, setPhysicalNTFSBatchExportError] = useState<string | null>(null);
  const [physicalNTFSUSNTimeline, setPhysicalNTFSUSNTimeline] = useState<USNJournalResponse | null>(null);
  const [physicalNTFSLogTimeline, setPhysicalNTFSLogTimeline] = useState<LogFileResponse | null>(null);
  const [physicalNTFSEvidenceReport, setPhysicalNTFSEvidenceReport] = useState<NTFSEvidenceReport | null>(null);
  const [physicalNTFSEvidenceBusy, setPhysicalNTFSEvidenceBusy] = useState(false);
  const [physicalNTFSEvidenceError, setPhysicalNTFSEvidenceError] = useState<string | null>(null);
  const [fieldRescueCaseExportError, setFieldRescueCaseExportError] = useState<string | null>(null);
  const [fieldRescueCaseExportSummary, setFieldRescueCaseExportSummary] = useState<{ captured_sections: number; exact_disk_links: number; unlinked_sections: number } | null>(null);
  const [uefiBootReport, setUEFIBootReport] = useState<UEFIBootReport | null>(null);
  const [uefiBootMapReport, setUEFIBootMapReport] = useState<UEFIBootMapReport | null>(null);
  const [uefiBootBusy, setUEFIBootBusy] = useState(false);
  const [uefiBootError, setUEFIBootError] = useState<string | null>(null);
  const [efiFileSystemReports, setEFIFileSystemReports] = useState<Record<string, EFIFileSystemInspection>>({});
  const [bcdBootPartitionMapReports, setBCDBootPartitionMapReports] = useState<Record<string, BCDBootPartitionMapReport>>({});
  const [bcdBootPartitionMapErrors, setBCDBootPartitionMapErrors] = useState<Record<string, string>>({});
  const [efiFileSystemBusyKey, setEFIFileSystemBusyKey] = useState<string | null>(null);
  const [efiFileSystemError, setEFIFileSystemError] = useState<string | null>(null);
  const physicalNTFSFilteredEntries = useMemo(() => {
    const query = physicalNTFSSearch.trim().toLowerCase();
    return (physicalNTFSPreview?.entries ?? []).filter((entry) => {
      const matchesSearch = !query || entry.path.toLowerCase().includes(query) ||
        String(entry.identity.record_number).includes(query) ||
        String(entry.identity.sequence_number).includes(query);
      const matchesType = physicalNTFSTypeFilter === "all" ||
        (physicalNTFSTypeFilter === "files" && entry.type === "file") ||
        (physicalNTFSTypeFilter === "directories" && entry.type === "directory");
      const matchesState = physicalNTFSStateFilter === "all" ||
        (physicalNTFSStateFilter === "active" && !entry.deleted) ||
        (physicalNTFSStateFilter === "deleted" && entry.deleted);
      return matchesSearch && matchesType && matchesState;
    });
  }, [physicalNTFSPreview, physicalNTFSSearch, physicalNTFSTypeFilter, physicalNTFSStateFilter]);
  const physicalNTFSDirectoryFilteredEntries = useMemo(() => {
    const query = physicalNTFSDirectorySearch.trim().toLowerCase();
    return (physicalNTFSDirectoryPage?.entries ?? []).filter((entry) =>
      !query || entry.path.toLowerCase().includes(query) || String(entry.identity.record_number).includes(query)
    );
  }, [physicalNTFSDirectoryPage, physicalNTFSDirectorySearch]);
  const physicalNTFSDirectorySelectedEntries = useMemo(() => {
    const selected = new Set(physicalNTFSDirectorySelectedKeys);
    return (physicalNTFSDirectoryPage?.entries ?? []).filter((entry) => selected.has(physicalNTFSIdentityKey(entry)));
  }, [physicalNTFSDirectoryPage, physicalNTFSDirectorySelectedKeys]);
  const physicalNTFSDirectorySelectedBytes = useMemo(() =>
    physicalNTFSDirectorySelectedEntries.reduce((total, entry) => total + (entry.size_bytes ?? 0), 0),
    [physicalNTFSDirectorySelectedEntries]
  );

  useEffect(() => {
    let current = true;
    const input: NTFSEvidenceReportInput = {
      mft_entries: physicalNTFSPreview?.entries ?? [],
      mft_report: physicalNTFSPreview?.inspection.scan_report ?? null,
      mft_truncated: physicalNTFSPreview?.entries_truncated ?? false,
      index_entries: physicalNTFSPreview?.index_entries ?? [],
      index_report: physicalNTFSPreview?.inspection.index_scan_report ?? null,
      index_truncated: physicalNTFSPreview?.index_entries_truncated ?? false,
      usn_events: physicalNTFSUSNTimeline?.events ?? [],
      usn_report: physicalNTFSUSNTimeline?.report ?? null,
      log_records: physicalNTFSLogTimeline?.records ?? [],
      log_transactions: physicalNTFSLogTimeline?.transactions ?? [],
      log_report: physicalNTFSLogTimeline?.report ?? null,
    };
    const hasEvidence = !!physicalNTFSPreview || !!physicalNTFSUSNTimeline || !!physicalNTFSLogTimeline;
    if (!hasEvidence) {
      setPhysicalNTFSEvidenceReport(null);
      setPhysicalNTFSEvidenceError(null);
      setPhysicalNTFSEvidenceBusy(false);
      return () => { current = false; };
    }
    setPhysicalNTFSEvidenceBusy(true);
    setPhysicalNTFSEvidenceError(null);
    diskInventoryAPI.BuildNTFSEvidenceReport(JSON.stringify(input))
      .then(report => {
        if (current) setPhysicalNTFSEvidenceReport(report);
      })
      .catch(cause => {
        if (current) {
          setPhysicalNTFSEvidenceReport(null);
          setPhysicalNTFSEvidenceError(cause instanceof Error ? cause.message : "No se pudo construir el informe correlacionado NTFS.");
        }
      })
      .finally(() => {
        if (current) setPhysicalNTFSEvidenceBusy(false);
      });
    return () => { current = false; };
  }, [physicalNTFSPreview, physicalNTFSUSNTimeline, physicalNTFSLogTimeline]);
  const encryptionOptions = rescueRequest.target_os === "windows"
    ? [{ value: "unknown", label: "No sé" }, { value: "none", label: "Sin cifrado" }, { value: "bitlocker", label: "BitLocker" }]
    : rescueRequest.target_os === "macos"
      ? [{ value: "unknown", label: "No sé" }, { value: "none", label: "Sin cifrado" }, { value: "filevault", label: "FileVault" }]
      : rescueRequest.target_os === "linux"
        ? [{ value: "unknown", label: "No sé" }, { value: "none", label: "Sin cifrado" }, { value: "luks", label: "LUKS" }]
        : [{ value: "unknown", label: "No sé" }, { value: "none", label: "Sin cifrado" }];

  const filteredItems = useMemo(() => {
    const normalized = query.trim().toLocaleLowerCase("es");
    return catalogItems.filter((item) => {
      const matchesCategory = category === "Todas" || item.category === category;
      const searchText = [item.title, item.category, item.summary, item.current, item.next].join(" ").toLocaleLowerCase("es");
      return matchesCategory && (!normalized || searchText.includes(normalized));
    });
  }, [category, query]);

  const physicalNTFSJournalSelection = useMemo<PhysicalNTFSJournalSelection | null>(
    () => buildPhysicalNTFSJournalSelection(physicalDiskPartitionReport, physicalNTFSPreview),
    [physicalDiskPartitionReport, physicalNTFSPreview],
  );

  function exportPhysicalRescueCase() {
    if (!physicalDiskPartitionReport) return;
    setFieldRescueCaseExportError(null);
    try {
      const report = buildPhysicalRescueCase({
        generatedAt: new Date().toISOString(),
        diskInventory: physicalDiskPartitionReport,
        uefiBootReport,
        uefiBootMapReport,
        efiFileSystemReports,
        bcdPartitionMapReports: bcdBootPartitionMapReports,
        ntfsPreview: physicalNTFSPreview,
        ntfsJournalSelection: physicalNTFSJournalSelection,
        ntfsUSN: physicalNTFSUSNTimeline,
        ntfsLogFile: physicalNTFSLogTimeline,
        ntfsEvidenceReport: physicalNTFSEvidenceReport,
        partitionMetadataComparison: partitionMetadataComparisonResult,
        windowsOfflineDiscovery: windowsOfflineReport,
        windowsOfflineSelection,
        windowsOfflineMetadata,
        windowsOfflineEVTX: windowsOfflineEVTXReport,
        rescueGuidance: rescueReport,
        rescueRequest,
      });
      const serialized = JSON.stringify(report, null, 2);
      const blob = new Blob([serialized], { type: "application/json;charset=utf-8" });
      if (blob.size > 64 * 1024 * 1024) {
        throw new Error("El expediente supera el límite de exportación de 64 MiB. Reducí las muestras o exportá los informes por separado.");
      }
      const url = URL.createObjectURL(blob);
      const anchor = document.createElement("a");
      const stamp = new Date().toISOString().replace(/[:.]/g, "-");
      const fingerprintSuffix = (physicalDiskPartitionReport.device.stable_id || "sin-huella").slice(-8);
      anchor.href = url;
      anchor.download = "soptraz-field-rescue-" + stamp + "-" + fingerprintSuffix + ".json";
      document.body.appendChild(anchor);
      anchor.click();
      anchor.remove();
      window.setTimeout(() => URL.revokeObjectURL(url), 1000);
      setFieldRescueCaseExportSummary({
        captured_sections: report.coverage.captured_sections,
        exact_disk_links: report.coverage.exact_disk_links,
        unlinked_sections: report.coverage.unlinked_sections,
      });
    } catch (cause) {
      setFieldRescueCaseExportError(cause instanceof Error ? cause.message : "No se pudo crear el expediente de rescate.");
    }
  }

  async function loadPhysicalNTFSDirectory(
    location: PhysicalNTFSDirectoryLocation,
    stack: PhysicalNTFSDirectoryLocation[],
    offset: number,
    offsets: number[],
  ) {
    const selection = physicalNTFSJournalSelection;
    if (!selection) {
      setPhysicalNTFSDirectoryError("El disco o la partición dejaron de estar verificados. Volvé a inspeccionar el volumen.");
      return;
    }
    setPhysicalNTFSDirectoryBusy(true);
    setPhysicalNTFSDirectorySelectedKeys([]);
    setPhysicalNTFSBatchExportResult(null);
    setPhysicalNTFSBatchExportError(null);
    setPhysicalNTFSDirectoryError(null);
    try {
      const page = await diskInventoryAPI.ListPhysicalDiskPartitionNTFSDirectoryByIdentity(
        selection.stable_id,
        selection.partition_number,
        selection.first_lba,
        selection.last_lba,
        location.identity.record_number,
        location.identity.sequence_number,
        offset,
        100,
      );
      setPhysicalNTFSDirectoryStack(stack);
      setPhysicalNTFSDirectoryPage(page);
      setPhysicalNTFSDirectoryOffsets(offsets);
      setPhysicalNTFSDirectorySearch("");
    } catch (cause) {
      setPhysicalNTFSDirectoryError(cause instanceof Error ? cause.message : "No se pudo consultar la carpeta NTFS seleccionada.");
    } finally {
      setPhysicalNTFSDirectoryBusy(false);
    }
  }

  async function openPhysicalNTFSExplorer() {
    const root = physicalNTFSPreview?.entries.find((entry) =>
      !entry.deleted && entry.type === "directory" && entry.path === "/"
    );
    if (!root) {
      setPhysicalNTFSDirectoryError("No se encontró una identidad MFT activa y verificable para la carpeta raíz dentro de la muestra inicial.");
      return;
    }
    const location: PhysicalNTFSDirectoryLocation = {
      identity: root.identity, name: "Raíz", path: "/",
    };
    await loadPhysicalNTFSDirectory(location, [location], 0, [0]);
  }

  async function openPhysicalNTFSChildDirectory(entry: PhysicalNTFSScanEntry) {
    if (entry.deleted || entry.type !== "directory") return;
    const parent = physicalNTFSDirectoryStack[physicalNTFSDirectoryStack.length - 1];
    if (!parent) return;
    const name = entry.path.split("/").filter(Boolean).pop() ?? "Carpeta";
    const location: PhysicalNTFSDirectoryLocation = {
      identity: entry.identity, name, path: entry.path,
    };
    await loadPhysicalNTFSDirectory(location, [...physicalNTFSDirectoryStack, location], 0, [0]);
  }

  async function navigatePhysicalNTFSBreadcrumb(index: number) {
    const stack = physicalNTFSDirectoryStack.slice(0, index + 1);
    const location = stack[stack.length - 1];
    if (!location) return;
    await loadPhysicalNTFSDirectory(location, stack, 0, [0]);
  }

  async function nextPhysicalNTFSDirectoryPage() {
    const location = physicalNTFSDirectoryStack[physicalNTFSDirectoryStack.length - 1];
    const nextOffset = physicalNTFSDirectoryPage?.report.next_offset;
    if (!location || nextOffset === undefined || !physicalNTFSDirectoryPage?.report.has_more) return;
    await loadPhysicalNTFSDirectory(
      location, physicalNTFSDirectoryStack, nextOffset,
      [...physicalNTFSDirectoryOffsets, nextOffset],
    );
  }

  async function previousPhysicalNTFSDirectoryPage() {
    const location = physicalNTFSDirectoryStack[physicalNTFSDirectoryStack.length - 1];
    if (!location || physicalNTFSDirectoryOffsets.length < 2) return;
    const offsets = physicalNTFSDirectoryOffsets.slice(0, -1);
    await loadPhysicalNTFSDirectory(location, physicalNTFSDirectoryStack, offsets[offsets.length - 1], offsets);
  }

  async function cancelPhysicalNTFSDirectoryQuery() {
    try {
      await diskInventoryAPI.CancelPhysicalDiskPartitionNTFSDirectoryScan();
    } catch (cause) {
      setPhysicalNTFSDirectoryError(cause instanceof Error ? cause.message : "No se pudo cancelar la consulta del directorio.");
    }
  }

  function closePhysicalNTFSExplorer() {
    setPhysicalNTFSDirectoryStack([]);
    setPhysicalNTFSDirectoryPage(null);
    setPhysicalNTFSDirectoryOffsets([0]);
    setPhysicalNTFSDirectorySearch("");
    setPhysicalNTFSDirectorySelectedKeys([]);
    setPhysicalNTFSBatchExportResult(null);
    setPhysicalNTFSBatchExportError(null);
    setPhysicalNTFSDirectoryError(null);
  }

  async function inspectTemporaryFiles() {
    setCleanupBusy(true);
    setCleanupError(null);
    try {
      const next = await cleanupAPI.GetCleanupReport();
      setCleanupReport(next);
    } catch (cause) {
      setCleanupError(cause instanceof Error ? cause.message : "No se pudo inspeccionar la carpeta temporal.");
    } finally {
      setCleanupBusy(false);
    }
  }

  function updateRescueField<K extends keyof RescueReadinessRequest>(field: K, value: RescueReadinessRequest[K]) {
    setRescueRequest((current) => ({ ...current, [field]: value }));
    setRescueReport(null);
    setRescueError(null);
  }

  function changeRescueOS(value: RescueReadinessRequest["target_os"]) {
    setRescueRequest((current) => ({ ...current, target_os: value, encryption: "unknown" }));
    setRescueReport(null);
    setRescueError(null);
  }

  async function generateRescueReadiness() {
    setRescueBusy(true);
    setRescueError(null);
    setRescueReport(null);
    try {
      const report = await rescueReadinessAPI.GetRescueReadinessReport(rescueRequest);
      setRescueReport(report);
    } catch (cause) {
      setRescueError(cause instanceof Error ? cause.message : "No se pudo generar la orientación de recuperación.");
    } finally {
      setRescueBusy(false);
    }
  }

  function clearPhysicalNTFSTimelineEvidence() {
    setPhysicalNTFSUSNTimeline(null);
    setPhysicalNTFSLogTimeline(null);
    setPhysicalNTFSEvidenceReport(null);
    setPhysicalNTFSEvidenceError(null);
    setPhysicalNTFSEvidenceBusy(false);
  }

  async function discoverPhysicalDisks() {
    clearPhysicalNTFSTimelineEvidence();
    setPhysicalDiskBusy(true);
    setPhysicalDiskError(null);
    setPhysicalDiskEnumeration(null);
    setPhysicalDiskPartitionReport(null);
    setPhysicalDiskPartitionError(null);
    setGPTMetadataBackupResult(null);
    setGPTMetadataBackupError(null);
    setMBRMetadataBackupResult(null);
    setMBRMetadataBackupError(null);
    setPartitionPlanReport(null);
    setPartitionPlanError(null);
    setPhysicalNTFSPreview(null);
    setPhysicalNTFSError(null);
    setPhysicalNTFSBusy(null);
    setPhysicalNTFSDirectorySelectedKeys([]);
    setPhysicalNTFSBatchExportResult(null);
    setPhysicalNTFSBatchExportError(null);
    setPhysicalNTFSExportResult(null);
    setPhysicalNTFSExportError(null);
    setPhysicalNTFSExportBusy(null);
    try {
      const report = await diskInventoryAPI.GetPhysicalDiskEnumeration();
      setPhysicalDiskEnumeration(report);
    } catch (cause) {
      setPhysicalDiskError(cause instanceof Error ? cause.message : "No se pudo enumerar los discos físicos. Esta vista requiere Windows o WinPE.");
    } finally {
      setPhysicalDiskBusy(false);
    }
  }

  async function inspectPhysicalDiskPartitions(stableID: string) {
    clearPhysicalNTFSTimelineEvidence();
    setPhysicalDiskPartitionBusy(stableID);
    setPartitionPlanReport(null);
    setPartitionPlanError(null);
    setGPTMetadataBackupResult(null);
    setGPTMetadataBackupError(null);
    setMBRMetadataBackupResult(null);
    setMBRMetadataBackupError(null);
    setPhysicalDiskPartitionError(null);
    setPhysicalDiskPartitionReport(null);
    setPhysicalNTFSPreview(null);
    setPhysicalNTFSError(null);
    setPhysicalNTFSDirectoryStack([]);
    setPhysicalNTFSDirectoryPage(null);
    setPhysicalNTFSDirectoryOffsets([0]);
    setPhysicalNTFSDirectoryError(null);
    setPhysicalNTFSDirectorySelectedKeys([]);
    setPhysicalNTFSBatchExportResult(null);
    setPhysicalNTFSBatchExportError(null);
    setPhysicalNTFSExportResult(null);
    setPhysicalNTFSExportError(null);
    setPhysicalNTFSExportBusy(null);
    try {
      const report = await diskInventoryAPI.InspectPhysicalDiskPartitionsByIdentity(stableID);
      setPhysicalDiskPartitionReport(report);
    } catch (cause) {
      setPhysicalDiskPartitionError(cause instanceof Error ? cause.message : "No se pudo revalidar e inspeccionar el disco seleccionado.");
    } finally {
      setPhysicalDiskPartitionBusy(null);
    }
  }

  async function previewPhysicalDiskPartitionPlan() {
    const selected = physicalDiskPartitionReport;
    const stableID = selected?.device.stable_id;
    if (!selected || !stableID || !selected.identity_verified || !selected.physical_bus_supported) {
      setPartitionPlanError("El disco no tiene una identidad física revalidada; no se puede calcular el plan.");
      return;
    }
    const startText = partitionPlanStartLBA.trim();
    const sizeText = partitionPlanSizeMiB.trim();
    if (!/^[0-9]+$/.test(startText) || !/^[0-9]+$/.test(sizeText)) {
      setPartitionPlanError("Ingresá un LBA inicial y un tamaño entero en MiB.");
      return;
    }
    const startLBA = Number(startText);
    const sizeMiB = Number(sizeText);
    const sizeBytes = sizeMiB * 1024 * 1024;
    if (!Number.isSafeInteger(startLBA) || startLBA < 1 ||
      !Number.isSafeInteger(sizeMiB) || sizeMiB < 1 ||
      !Number.isSafeInteger(sizeBytes) || sizeBytes < 1) {
      setPartitionPlanError("La geometría supera el rango numérico seguro o contiene valores no válidos.");
      return;
    }

    setPartitionPlanBusy(true);
    setPartitionPlanError(null);
    setPartitionPlanReport(null);
    try {
      const report = await diskInventoryAPI.PreviewPhysicalDiskPartitionPlan(
        stableID, startLBA, sizeBytes, partitionPlanType,
      );
      setPartitionPlanReport(report);
    } catch (cause) {
      setPartitionPlanError(cause instanceof Error
        ? cause.message
        : "No se pudo volver a validar el disco y calcular la vista previa.");
    } finally {
      setPartitionPlanBusy(false);
    }
  }

  async function exportPhysicalGPTMetadataBackup() {
    const selected = physicalDiskPartitionReport;
    const stableID = selected?.device.stable_id;
    if (!selected || !stableID || !selected.identity_verified ||
      !selected.physical_bus_supported || selected.collection_status !== "ok" ||
      selected.partition_table.scheme !== "gpt" ||
      selected.partition_table.status !== "valid" ||
      selected.partition_table.integrity !== "gpt_primary_and_backup_crc_verified" ||
      !selected.partition_table.backup_entries_checked ||
      !selected.partition_table.backup_entries_match) {
      setGPTMetadataBackupError("El respaldo requiere identidad verificada e integridad comprobada de ambas copias GPT.");
      return;
    }

    setGPTMetadataBackupBusy(true);
    setGPTMetadataBackupError(null);
    setGPTMetadataBackupResult(null);
    try {
      const report = await diskInventoryAPI.ExportPhysicalDiskGPTMetadataBackup(stableID);
      setGPTMetadataBackupResult(report);
      if (report.status === "cancelled") {
        setGPTMetadataBackupError("Se canceló la selección del destino; no se creó ningún archivo.");
      }
    } catch (cause) {
      setGPTMetadataBackupError(cause instanceof Error
        ? cause.message
        : "No se pudo crear y verificar el respaldo de metadatos GPT.");
    } finally {
      setGPTMetadataBackupBusy(false);
    }
  }

  async function exportPhysicalMBRMetadataBackup() {
    const selected = physicalDiskPartitionReport;
    const stableID = selected?.device.stable_id;
    if (!selected || !stableID || !selected.identity_verified ||
      !selected.physical_bus_supported || selected.collection_status !== "ok" ||
      selected.partition_table.scheme !== "mbr" ||
      selected.partition_table.status !== "valid" ||
      selected.partition_table.integrity !== "mbr_structural_only_no_crc") {
      setMBRMetadataBackupError("El respaldo requiere identidad verificada y una cadena MBR/EBR completa y estructuralmente válida.");
      return;
    }

    setMBRMetadataBackupBusy(true);
    setMBRMetadataBackupError(null);
    setMBRMetadataBackupResult(null);
    try {
      const report = await diskInventoryAPI.ExportPhysicalDiskMBRMetadataBackup(stableID);
      setMBRMetadataBackupResult(report);
      if (report.status === "cancelled") {
        setMBRMetadataBackupError("Se canceló la selección del destino; no se creó ningún archivo.");
      }
    } catch (cause) {
      setMBRMetadataBackupError(cause instanceof Error
        ? cause.message
        : "No se pudo crear y verificar el respaldo MBR/EBR.");
    } finally {
      setMBRMetadataBackupBusy(false);
    }
  }

  async function comparePhysicalDiskPartitionMetadataBackups() {
    setPartitionMetadataComparisonBusy(true);
    setPartitionMetadataComparisonError(null);
    setPartitionMetadataComparisonResult(null);
    try {
      const result = await diskInventoryAPI.ComparePhysicalDiskPartitionMetadataBackups();
      if (result.status === "cancelled") {
        setPartitionMetadataComparisonError("Se canceló la selección de uno de los archivos; no se realizó ninguna comparación.");
        return;
      }
      if (result.status !== "compared" || result.comparison?.status !== "compared") {
        throw new Error("Los respaldos no pudieron validarse y compararse.");
      }
      setPartitionMetadataComparisonResult(result);
    } catch (cause) {
      setPartitionMetadataComparisonError(cause instanceof Error
        ? cause.message
        : "No se pudieron validar y comparar los respaldos MBR/EBR y GPT.");
    } finally {
      setPartitionMetadataComparisonBusy(false);
    }
  }

  async function inspectPhysicalNTFSPartition(partition: PhysicalPartitionEntry) {
    clearPhysicalNTFSTimelineEvidence();
    const stableID = physicalDiskPartitionReport?.device.stable_id;
    if (!stableID) {
      setPhysicalNTFSError("El disco no tiene una huella física estable verificada; no se abrirá la partición.");
      return;
    }
    const key = String(partition.number);
    setPhysicalNTFSBusy(key);
    setPhysicalNTFSError(null);
    setPhysicalNTFSPreview(null);
    setPhysicalNTFSDirectoryStack([]);
    setPhysicalNTFSDirectoryPage(null);
    setPhysicalNTFSDirectoryOffsets([0]);
    setPhysicalNTFSDirectoryError(null);
    setPhysicalNTFSDirectorySelectedKeys([]);
    setPhysicalNTFSBatchExportResult(null);
    setPhysicalNTFSBatchExportError(null);
    setPhysicalNTFSExportResult(null);
    setPhysicalNTFSExportError(null);
    try {
      const preview = await diskInventoryAPI.InspectPhysicalDiskPartitionNTFSByIdentity(
        stableID,
        partition.number,
        partition.first_lba,
        partition.last_lba,
      );
      setPhysicalNTFSPreview(preview);
    } catch (cause) {
      setPhysicalNTFSError(cause instanceof Error ? cause.message : "No se pudo inspeccionar la partición NTFS física.");
    } finally {
      setPhysicalNTFSBusy(null);
    }
  }

  async function exportPhysicalNTFSFile(entry: PhysicalNTFSScanEntry) {
    const selection = physicalNTFSJournalSelection;
    const expectedSize = entry.size_bytes;
    if (!selection || entry.deleted || entry.type !== "file" ||
      expectedSize === undefined || !Number.isSafeInteger(expectedSize) || expectedSize < 0 ||
      expectedSize > physicalNTFSExportMaxBytes) {
      setPhysicalNTFSExportError("La exportación requiere coincidencia exacta entre disco, partición y evidencia; solo admite archivos activos de hasta 1 GiB.");
      return;
    }
    const key = selection.partition_number + ":" + entry.identity.record_number + ":" + entry.identity.sequence_number;
    setPhysicalNTFSExportBusy(key);
    setPhysicalNTFSExportError(null);
    setPhysicalNTFSExportResult(null);
    try {
      const result = await diskInventoryAPI.ExportPhysicalDiskPartitionNTFSFileByIdentity(
        selection.stable_id,
        selection.partition_number,
        selection.first_lba,
        selection.last_lba,
        entry.identity.record_number,
        entry.identity.sequence_number,
        expectedSize,
      );
      if (result.destination_path) setPhysicalNTFSExportResult(result);
    } catch (cause) {
      setPhysicalNTFSExportError(cause instanceof Error ? cause.message : "No se pudo exportar el archivo NTFS.");
    } finally {
      setPhysicalNTFSExportBusy(null);
    }
  }


  function togglePhysicalNTFSBatchSelection(entry: PhysicalNTFSScanEntry, checked: boolean) {
    const key = physicalNTFSIdentityKey(entry);
    if (!checked) {
      setPhysicalNTFSDirectorySelectedKeys((current) => current.filter((item) => item !== key));
      setPhysicalNTFSBatchExportError(null);
      return;
    }
    if (entry.deleted || entry.type !== "file" || entry.size_bytes === undefined ||
      !Number.isSafeInteger(entry.size_bytes) || entry.size_bytes < 0 ||
      entry.size_bytes > physicalNTFSExportMaxBytes) {
      setPhysicalNTFSBatchExportError("Solo se pueden seleccionar archivos activos con tamaño conocido de hasta 1 GiB.");
      return;
    }
    if (physicalNTFSDirectorySelectedKeys.includes(key)) return;
    if (physicalNTFSDirectorySelectedKeys.length >= physicalNTFSBatchExportMaxFiles) {
      setPhysicalNTFSBatchExportError("La tanda admite como máximo 50 archivos.");
      return;
    }
    if (physicalNTFSDirectorySelectedBytes + entry.size_bytes > physicalNTFSBatchExportMaxBytes) {
      setPhysicalNTFSBatchExportError("La tanda supera el límite total de 5 GiB.");
      return;
    }
    setPhysicalNTFSDirectorySelectedKeys((current) => [...current, key]);
    setPhysicalNTFSBatchExportError(null);
  }

  async function exportSelectedPhysicalNTFSFiles() {
    const selection = physicalNTFSJournalSelection;
    const files: PhysicalNTFSBatchExportRequest[] = physicalNTFSDirectorySelectedEntries.map((entry) => ({
      record_number: entry.identity.record_number,
      sequence_number: entry.identity.sequence_number,
      expected_size: entry.size_bytes ?? -1,
    }));
    if (!selection || files.length === 0 || files.length > physicalNTFSBatchExportMaxFiles ||
      files.some((file) => !Number.isSafeInteger(file.expected_size) || file.expected_size < 0 ||
        file.expected_size > physicalNTFSExportMaxBytes) || physicalNTFSDirectorySelectedBytes > physicalNTFSBatchExportMaxBytes) {
      setPhysicalNTFSBatchExportError("La selección no cumple los límites de exportación por lotes o el disco dejó de estar verificado.");
      return;
    }
    setPhysicalNTFSBatchExportBusy(true);
    setPhysicalNTFSBatchExportError(null);
    setPhysicalNTFSBatchExportResult(null);
    try {
      const response = await diskInventoryAPI.ExportPhysicalDiskPartitionNTFSBatchByIdentity(
        selection.stable_id,
        selection.partition_number,
        selection.first_lba,
        selection.last_lba,
        files,
      );
      setPhysicalNTFSBatchExportResult(response);
      const completedKeys = new Set(response.files.map((file) =>
        file.identity.record_number + ":" + file.identity.sequence_number
      ));
      setPhysicalNTFSDirectorySelectedKeys((current) => current.filter((key) => !completedKeys.has(key)));
      if (response.status === "partial" || response.status === "rejected") {
        setPhysicalNTFSBatchExportError(response.error || "La tanda terminó parcialmente. Los archivos ya verificados se conservaron.");
      }
    } catch (cause) {
      setPhysicalNTFSBatchExportError(cause instanceof Error ? cause.message : "No se pudo completar la exportación por lotes.");
    } finally {
      setPhysicalNTFSBatchExportBusy(false);
    }
  }

  async function cancelPhysicalNTFSBatchExport() {
    try {
      await diskInventoryAPI.CancelPhysicalDiskPartitionNTFSBatchExport();
    } catch (cause) {
      setPhysicalNTFSBatchExportError(cause instanceof Error ? cause.message : "No se pudo cancelar la exportación por lotes.");
    }
  }

  async function inspectUEFIBoot() {
    setUEFIBootBusy(true);
    setUEFIBootError(null);
    setUEFIBootReport(null);
    setUEFIBootMapReport(null);
    setEFIFileSystemReports({});
    setBCDBootPartitionMapReports({});
    setBCDBootPartitionMapErrors({});
    setEFIFileSystemBusyKey(null);
    setEFIFileSystemError(null);
    try {
      const map = await uefiBootAPI.GetUEFIBootMap();
      setUEFIBootMapReport(map);
      setUEFIBootReport(map.firmware_report);
    } catch (cause) {
      setUEFIBootError(cause instanceof Error ? cause.message : "No se pudo consultar el inventario de arranque UEFI.");
    } finally {
      setUEFIBootBusy(false);
    }
  }


  async function inspectEFIFileSystem(
    reference: UEFIBootPartitionReference,
    match: UEFIBootPartitionMatch,
  ) {
    if (
      reference.status !== "matched_unique" ||
      reference.matches.length !== 1 ||
      !reference.efi_path ||
      !reference.signature_sha256
    ) {
      return;
    }
    const key = efiFileSystemInspectionKey(reference, match);
    setEFIFileSystemBusyKey(key);
    setEFIFileSystemError(null);
    setEFIFileSystemReports((current) => {
      const next = { ...current };
      delete next[key];
      return next;
    });
    setBCDBootPartitionMapReports((current) => {
      const next = { ...current };
      delete next[key];
      return next;
    });
    setBCDBootPartitionMapErrors((current) => {
      const next = { ...current };
      delete next[key];
      return next;
    });
    try {
      const report = await uefiBootAPI.InspectEFIFileSystem(
        match.disk_fingerprint,
        match.partition_scheme,
        match.partition_number,
        match.partition_first_lba,
        match.partition_last_lba,
        reference.signature_sha256,
        [reference.efi_path],
      );
      setEFIFileSystemReports((current) => ({ ...current, [key]: report }));
      const bcdConfiguration = report.bcd_store_report?.configuration;
      if (bcdConfiguration) {
        try {
          const partitionMap = await uefiBootAPI.CorrelateBCDBootPartitions(bcdConfiguration);
          setBCDBootPartitionMapReports((current) => ({ ...current, [key]: partitionMap }));
        } catch (mapCause) {
          setBCDBootPartitionMapErrors((current) => ({
            ...current,
            [key]: mapCause instanceof Error ? mapCause.message : "No se pudieron correlacionar las referencias BCD con el inventario físico.",
          }));
        }
      }
    } catch (cause) {
      setEFIFileSystemError(
        cause instanceof Error ? cause.message : "No se pudo inspeccionar la partición EFI seleccionada.",
      );
    } finally {
      setEFIFileSystemBusyKey((current) => current === key ? null : current);
    }
  }

  async function discoverOfflineWindows() {
    setWindowsOfflineBusy(true);
    setWindowsOfflineError(null);
    setWindowsOfflineReport(null);
    setWindowsOfflineSelection(null);
    setWindowsOfflineMetadata(null);
    setWindowsOfflineMetadataError(null);
    setWindowsOfflineEVTXReport(null);
    setWindowsOfflineEVTXError(null);
    try {
      const report = await windowsOfflineDiscoveryAPI.GetWindowsOfflineDiscoveryReport();
      setWindowsOfflineSelection(null);
      setWindowsOfflineMetadata(null);
      setWindowsOfflineMetadataError(null);
      setWindowsOfflineReport(report);
    } catch (cause) {
      setWindowsOfflineError(cause instanceof Error ? cause.message : "No se pudo enumerar los volúmenes visibles.");
    } finally {
      setWindowsOfflineBusy(false);
    }
  }

  async function selectOfflineWindows(selectionID: string) {
    setWindowsOfflineSelectionBusy(selectionID);
    setWindowsOfflineSelection(null);
    setWindowsOfflineMetadata(null);
    setWindowsOfflineMetadataError(null);
    setWindowsOfflineEVTXReport(null);
    setWindowsOfflineEVTXError(null);
    try {
      const selection = await windowsOfflineDiscoveryAPI.SelectWindowsOfflineInstallation(selectionID);
      setWindowsOfflineMetadata(null);
      setWindowsOfflineMetadataError(null);
      setWindowsOfflineSelection(selection);
    } catch (cause) {
      setWindowsOfflineError(cause instanceof Error ? cause.message : "No se pudo revalidar la instalación elegida.");
    } finally {
      setWindowsOfflineSelectionBusy(null);
    }
  }

  async function readOfflineWindowsMetadata() {
    if (!windowsOfflineSelection?.selected) return;
    setWindowsOfflineMetadataBusy(true);
    setWindowsOfflineMetadataError(null);
    setWindowsOfflineMetadata(null);
    setWindowsOfflineEVTXReport(null);
    setWindowsOfflineEVTXError(null);
    try {
      const report = await windowsOfflineDiscoveryAPI.ReadWindowsOfflineRegistryMetadata(windowsOfflineSelection.selection_id);
      setWindowsOfflineMetadata(report);
      setWindowsOfflineSelection(report.selection);
      if (!report.selection.selected) {
        setWindowsOfflineMetadataError("La instalación cambió o dejó de estar disponible. Volvé a descubrir volúmenes y seleccionar el candidato.");
      }
    } catch (cause) {
      setWindowsOfflineMetadataError(cause instanceof Error ? cause.message : "No se pudieron leer los metadatos allowlisted del Registro.");
    } finally {
      setWindowsOfflineMetadataBusy(false);
    }
  }

  async function buildMigrationRestorePlan() {
    const directory = migrationBundlePath.trim();
    if (!directory) {
      setMigrationPlanError("Indicá la ruta absoluta de la carpeta del bundle.");
      return;
    }
    setMigrationPlanBusy(true);
    setMigrationPlanError(null);
    setMigrationPlanReport(null);
    try {
      const report = await windowsMigrationPlanAPI.BuildWindowsMigrationRestorePlan(directory);
      setMigrationPlanReport(report);
    } catch (cause) {
      setMigrationPlanError(cause instanceof Error ? cause.message : "No se pudo verificar el bundle de migración.");
    } finally {
      setMigrationPlanBusy(false);
    }
  }

  async function probeOfflineWindowsEVTX() {
    if (!windowsOfflineSelection?.selected) return;
    setWindowsOfflineEVTXBusy(true);
    setWindowsOfflineEVTXError(null);
    setWindowsOfflineEVTXReport(null);
    try {
      const report = await windowsOfflineDiscoveryAPI.ProbeWindowsOfflineEVTX(
        windowsOfflineSelection.selection_id,
        windowsOfflineEVTXChannel,
      );
      setWindowsOfflineEVTXReport(report);
      setWindowsOfflineSelection(report.selection);
      if (!report.selection.selected) {
        setWindowsOfflineEVTXError("La instalación cambió o dejó de estar disponible. Volvé a descubrir volúmenes y seleccionar el candidato.");
      }
    } catch (cause) {
      setWindowsOfflineEVTXError(cause instanceof Error ? cause.message : "No se pudo consultar la copia privada del registro de eventos.");
    } finally {
      setWindowsOfflineEVTXBusy(false);
    }
  }

  function registryFieldLabel(name: string): string {
    const labels: Record<string, string> = {
      ProductName: "Nombre del producto",
      EditionID: "Edición",
      DisplayVersion: "Versión de visualización",
      CurrentBuild: "Compilación",
      UBR: "Revisión acumulativa (UBR)",
      InstallationType: "Tipo de instalación",
      Current: "ControlSet actual",
      Default: "ControlSet predeterminado",
      LastKnownGood: "Última configuración válida",
    };
    return labels[name] ?? name;
  }

  function registryFieldValue(field: RegistryMetadataField): string {
    if (field.state !== "present") {
      const states: Record<string, string> = {
        missing: "No encontrado",
        invalid_type: "Tipo inesperado",
        invalid_data: "Dato inválido",
        not_read: "No leído",
      };
      return states[field.state] ?? "No disponible";
    }
    if (field.string_value !== undefined && field.string_value !== "") return field.string_value;
    if (field.dword_value !== undefined) return String(field.dword_value);
    return "Presente";
  }

  function bytesLabel(value: number): string {
    if (!Number.isFinite(value) || value < 0) return "Desconocido";
    if (value < 1024) return value + " B";
    const units = ["KB", "MB", "GB", "TB"];
    let amount = value / 1024;
    let index = 0;
    while (amount >= 1024 && index < units.length - 1) {
      amount /= 1024;
      index += 1;
    }
    return amount.toFixed(1) + " " + units[index];
  }

  function ageLabel(seconds: number): string {
    if (!Number.isFinite(seconds) || seconds < 0) return "Desconocida";
    return Math.floor(seconds / 86400) + " días";
  }

  function openDestination(destination?: Destination) {
    if (destination === "maintenance") onOpenMaintenance();
    if (destination === "diagnosis") onOpenDiagnosis();
  }

  return <div className="page-content tb-page" hidden={hidden}>
    <section className="page-heading">
      <div>
        <div className="eyebrow">TOOLBOX · MANTENIMIENTO · PAQUETES OFFLINE</div>
        <h1>Herramientas del técnico</h1>
        <p>Un catálogo por tarea: qué está disponible, qué requiere integración y qué controles faltan antes de intervenir.</p>
      </div>
      <div className="tb-local-state"><span/>Catálogo local · Sin descargas de runtime</div>
    </section>

    <section className="tb-summary-grid" aria-label="Resumen de estado">
      <article><span>Prioridad funcional</span><strong>P2</strong><small>Mantenimiento y Toolbox</small></article>
      <article><span>Herramientas upstream fijadas</span><strong>2</strong><small>osquery 5.24.1 · smartmontools 7.5</small></article>
      <article><span>Tool Packs instalables</span><strong>0</strong><small>Los bytes y builds todavía no están empaquetados</small></article>
      <article><span>Ejecución externa</span><strong>Deshabilitada</strong><small>Hasta cerrar TUF offline y supervisor</small></article>
    </section>

    <div className="tb-tabs" role="tablist" aria-label="Secciones de Toolbox">
      <button type="button" role="tab" aria-selected={tab === "catalog"} className={tab === "catalog" ? "active" : ""} onClick={() => setTab("catalog")}>Catálogo de tareas <span>P2</span></button>
      <button type="button" role="tab" aria-selected={tab === "packs"} className={tab === "packs" ? "active" : ""} onClick={() => setTab("packs")}>Tool Packs offline <span>P3</span></button>
    </div>

    {tab === "catalog" ? <>
      <section className="tb-section-heading">
        <div><span className="tb-kicker">P2 · MANTENIMIENTO</span><h2>Resolver el problema desde una sola estación</h2><p>Primero observación y medición; las acciones de limpieza, cambio de servicios y drivers necesitan un plan verificable.</p></div>
      </section>
      <div className="tb-filterbar">
        <label><span>Buscar herramienta o tarea</span><input value={query} onChange={(event) => setQuery(event.target.value)} placeholder="Ej.: drivers, limpieza, discos, impresora"/></label>
        <label><span>Categoría</span><select value={category} onChange={(event) => setCategory(event.target.value)}>{categories.map((item) => <option key={item} value={item}>{item}</option>)}</select></label>
        <small>{filteredItems.length} de {catalogItems.length} tareas</small>
      </div>
      <section className="tb-rescue-panel">
        <div className="tb-rescue-heading">
          <div>
            <span className="tb-kicker">FIELD RESCUE · R1 · ORIENTACIÓN LOCAL</span>
            <h3>Asistente de recuperación preboot</h3>
            <p>Describí el síntoma y los datos conocidos del equipo objetivo. SOPTRAZ genera un plan inicial con el mismo motor del CLI; no detecta físicamente la falla ni ejecuta herramientas.</p>
          </div>
          <span className="tb-rescue-guardrail">Solo orientación · sin escrituras</span>
        </div>
        <div className="tb-rescue-form">
          <label><span>¿Qué está ocurriendo?</span>
            <select value={rescueRequest.scenario} onChange={(event) => updateRescueField("scenario", event.target.value as RescueReadinessRequest["scenario"])}>
              <option value="no-power">No enciende / no hay alimentación</option>
              <option value="no-post">Enciende, pero no completa POST</option>
              <option value="no-display">Enciende, pero no hay imagen</option>
              <option value="boot-loop">El sistema empieza a cargar, pero reinicia o entra en reparación repetidamente</option>
              <option value="no-boot">El sistema operativo no llega a iniciar</option>
              <option value="storage-failure">Posible falla de disco o almacenamiento</option>
            </select>
          </label>
          <label><span>Sistema del equipo afectado</span>
            <select value={rescueRequest.target_os} onChange={(event) => changeRescueOS(event.target.value as RescueReadinessRequest["target_os"])}>
              <option value="unknown">Desconocido</option><option value="windows">Windows</option><option value="macos">macOS</option><option value="linux">Linux</option>
            </select>
          </label>
          <label><span>Arquitectura</span>
            <select value={rescueRequest.architecture} onChange={(event) => updateRescueField("architecture", event.target.value as RescueReadinessRequest["architecture"])}>
              <option value="unknown">Desconocida</option><option value="x64">x64 / Intel o AMD</option><option value="arm64">ARM64</option>
            </select>
          </label>
          <label><span>Prioridad de los datos</span>
            <select value={rescueRequest.data_priority} onChange={(event) => updateRescueField("data_priority", event.target.value as RescueReadinessRequest["data_priority"])}>
              <option value="preserve">Preservar datos</option><option value="reinstall">Se evalúa reinstalar (no autoriza borrar)</option><option value="unknown">Todavía no definido</option>
            </select>
          </label>
          <label><span>Cifrado del volumen</span>
            <select value={rescueRequest.encryption} onChange={(event) => updateRescueField("encryption", event.target.value as RescueReadinessRequest["encryption"])}>
              {encryptionOptions.map((item) => <option key={item.value} value={item.value}>{item.label}</option>)}
            </select>
          </label>
          <label><span>Modo de arranque</span>
            <select value={rescueRequest.boot_mode} onChange={(event) => updateRescueField("boot_mode", event.target.value as RescueReadinessRequest["boot_mode"])}>
              <option value="unknown">Desconocido</option><option value="uefi">UEFI</option><option value="legacy">Legacy / BIOS</option>
            </select>
          </label>
          <label><span>Secure Boot</span>
            <select value={rescueRequest.secure_boot} onChange={(event) => updateRescueField("secure_boot", event.target.value as RescueReadinessRequest["secure_boot"])}>
              <option value="unknown">Desconocido</option><option value="enabled">Habilitado</option><option value="disabled">Deshabilitado</option>
            </select>
          </label>
        </div>
        <div className="tb-rescue-hazards">
          <strong>Comprobación de seguridad física</strong>
          <p>Marcá cualquier condición presente. Ante un riesgo físico, el asistente detendrá las recomendaciones de software.</p>
          <div className="tb-rescue-hazard-grid">
            <label><input type="checkbox" checked={rescueRequest.battery_swollen} onChange={(event) => updateRescueField("battery_swollen", event.target.checked)}/><span>Batería hinchada</span></label>
            <label><input type="checkbox" checked={rescueRequest.liquid_damage} onChange={(event) => updateRescueField("liquid_damage", event.target.checked)}/><span>Ingreso de líquido</span></label>
            <label><input type="checkbox" checked={rescueRequest.smoke_or_smell} onChange={(event) => updateRescueField("smoke_or_smell", event.target.checked)}/><span>Humo u olor eléctrico</span></label>
            <label><input type="checkbox" checked={rescueRequest.unusual_heat} onChange={(event) => updateRescueField("unusual_heat", event.target.checked)}/><span>Calor anormal</span></label>
            <label><input type="checkbox" checked={rescueRequest.electrical_damage} onChange={(event) => updateRescueField("electrical_damage", event.target.checked)}/><span>Daño eléctrico visible</span></label>
          </div>
        </div>
        <div className="tb-rescue-actions">
          <button type="button" className="tb-cleanup-button" onClick={generateRescueReadiness} disabled={rescueBusy}>{rescueBusy ? "Preparando orientación…" : "Generar plan de recuperación"}</button>
          <span>El informe se basa en lo declarado por el técnico; no inspecciona el dispositivo afectado.</span>
        </div>
        {rescueError && <div className="tb-cleanup-warning" role="alert">{rescueError}</div>}
        {rescueReport && <div className="tb-rescue-report" aria-live="polite">
          <div className={"tb-rescue-outcome " + rescueReport.status}>
            <span>Resultado de la orientación</span><strong>{rescueOutcomeLabel(rescueReport.status)}</strong><p>{rescueReport.summary}</p>
          </div>
          {rescueReport.stop_reasons.length > 0 && <div className="tb-rescue-stop"><strong>Detener antes de continuar</strong>
            {rescueReport.stop_reasons.map((reason, index) => <p key={index}>{reason}</p>)}
          </div>}
          {rescueReport.media_options.length > 0 && <div className="tb-rescue-results-section">
            <h4>Medios y herramientas a considerar</h4>
            <div className="tb-rescue-media-grid">
              {rescueReport.media_options.map((option) => <article className="tb-rescue-media" key={option.id}>
                <div><strong>{option.name}</strong><span className={"tb-rescue-option " + option.state}>{rescueMediaStateLabel(option.state)}</span></div>
                <p>{option.reason}</p>
                {option.source_url && <a href={option.source_url} target="_blank" rel="noreferrer">Consultar fuente oficial ↗</a>}
                {option.warnings?.map((warning, index) => <small key={index}>{warning}</small>)}
              </article>)}
            </div>
          </div>}
          {rescueReport.checklist.length > 0 && <div className="tb-rescue-results-section">
            <h4>Orden recomendado de comprobaciones</h4>
            <ol className="tb-rescue-checklist">
              {rescueReport.checklist.map((item) => <li key={item.id}><div><strong>{item.title}</strong><p>{item.detail}</p></div><span>{item.risk}</span></li>)}
            </ol>
          </div>}
          {rescueReport.warnings.length > 0 && <div className="tb-rescue-warnings"><strong>Alcance y advertencias</strong>
            {rescueReport.warnings.map((warning, index) => <p key={index}>{warning}</p>)}
          </div>}
          <div className="tb-rescue-locked">
            Escritura USB: {rescueReport.usb_write_enabled ? "habilitada" : "deshabilitada"} · Ejecución externa: {rescueReport.external_tools_invoked ? "realizada" : "no realizada"} · Escrituras en disco: {rescueReport.disk_writes_enabled ? "habilitadas" : "deshabilitadas"} · Cambios: {rescueReport.mutations_applied ? "aplicados" : "ninguno"}
          </div>
        </div>}
      </section>

      <section className="tb-windows-offline-panel">
        <div className="tb-cleanup-heading">
          <div>
            <span className="tb-kicker">FIELD RESCUE · ALMACENAMIENTO · SOLO LECTURA</span>
            <h3>Discos físicos y mapa de particiones</h3>
            <p>Enumera los discos físicos en Windows/WinPE y permite consultar su tabla GPT o MBR desde Field. Antes de abrir la tabla, SOPTRAZ vuelve a enumerar y verifica la misma huella; los discos ambiguos o con inventario parcial quedan bloqueados.</p>
          </div>
          <button type="button" className="tb-cleanup-button" onClick={discoverPhysicalDisks} disabled={physicalDiskBusy || physicalDiskPartitionBusy !== null || partitionPlanBusy || gptMetadataBackupBusy || mbrMetadataBackupBusy}>
            {physicalDiskBusy ? "Enumerando discos…" : "Examinar discos"}
          </button>
        </div>
        <div className="tb-offline-guardrail">Sin montaje de volúmenes · sin lectura de contenidos · sin exclusividad · sin escrituras · sin cambios de particiones ni del arranque</div>
        {physicalDiskError && <div className="tb-cleanup-warning" role="alert">{physicalDiskError}</div>}
        {physicalDiskEnumeration && <>
          <div className="tb-cleanup-metrics">
            <div><span>Estado de captura</span><strong>{physicalDiskEnumeration.collection_status}</strong></div>
            <div><span>Discos detectados</span><strong>{physicalDiskEnumeration.disks.length}</strong></div>
            <div><span>Hallazgos</span><strong>{physicalDiskEnumeration.findings.length}</strong></div>
            <div><span>Operaciones de escritura</span><strong>No disponibles</strong></div>
          </div>
          {physicalDiskEnumeration.disks.length > 0 ? <div className="tb-offline-list">
            <div className="tb-cleanup-list-head"><strong>Discos físicos encontrados</strong><span>La huella es pseudónima; no se muestra el serial</span></div>
            {physicalDiskEnumeration.disks.map((disk) => <article className="tb-offline-volume" key={disk.device.stable_id || disk.disk_number}>
              <div className="tb-offline-volume-head">
                <strong>{disk.vendor || disk.model || "Disco físico"} · PhysicalDrive{disk.disk_number}</strong>
                <span className={"tb-offline-state " + (disk.identity_verified && disk.physical_bus_supported ? "available" : "partial")}>
                  {disk.identity_verified && disk.physical_bus_supported ? "Identidad y bus verificados" : "Selección bloqueada"}
                </span>
              </div>
              <div className="tb-offline-volume-meta">{disk.model || "Modelo no disponible"} · {bytesLabel(disk.device.capacity_bytes || 0)} · Bus {disk.bus_type}</div>
              <code>{disk.device.stable_id || "Huella estable no disponible"}</code>
              <button
                type="button"
                className="tb-offline-select-button"
                onClick={() => disk.device.stable_id && inspectPhysicalDiskPartitions(disk.device.stable_id)}
                disabled={!disk.device.stable_id || !disk.identity_verified || !disk.physical_bus_supported || physicalDiskPartitionBusy !== null || partitionPlanBusy || gptMetadataBackupBusy || mbrMetadataBackupBusy}
              >
                {physicalDiskPartitionBusy === disk.device.stable_id ? "Revalidando e inspeccionando…" : "Ver tabla de particiones"}
              </button>
              {(!disk.identity_verified || !disk.physical_bus_supported || !disk.device.stable_id) &&
                <p className="tb-cleanup-note">Este dispositivo no tiene una identidad física y un transporte suficientemente verificados para seleccionarlo por huella.</p>}
            </article>)}
          </div> : <p className="tb-cleanup-note">La captura no devolvió discos seleccionables. Revisá el estado y los hallazgos; una lista vacía no demuestra que el equipo carezca de almacenamiento.</p>}
          {physicalDiskEnumeration.findings.map((finding, index) =>
            <p className="tb-cleanup-note" key={finding.code + index}>[{finding.severity}] {finding.code}: {finding.message}</p>)}
        </>}
        {physicalDiskPartitionError && <div className="tb-cleanup-warning" role="alert">{physicalDiskPartitionError}</div>}
        <div className="tb-partition-plan-backup">
          <div className="tb-cleanup-list-head">
            <strong>Comparar respaldos MBR/EBR y GPT</strong>
            <span>Capturas históricas · archivos locales</span>
          </div>
          <p className="tb-cleanup-note">
            Seleccioná primero el ZIP MBR/EBR y después el ZIP GPT. SOPTRAZ valida ambos manifiestos, sectores y SHA-256, y exige la misma huella física, capacidad y geometría. No necesita que el disco original esté conectado.
          </p>
          <button
            type="button"
            className="tb-offline-select-button"
            onClick={comparePhysicalDiskPartitionMetadataBackups}
            disabled={partitionMetadataComparisonBusy || gptMetadataBackupBusy || mbrMetadataBackupBusy}
          >
            {partitionMetadataComparisonBusy ? "Validando y comparando…" : "Seleccionar dos respaldos para comparar"}
          </button>
          <p className="tb-partition-plan-guardrail">
            Es una comparación de rangos LBA, no del contenido de los volúmenes ni del estado de arranque. No restaura, extrae ni modifica archivos o discos.
          </p>
          {partitionMetadataComparisonError && <div className="tb-cleanup-warning" role="alert">{partitionMetadataComparisonError}</div>}
          {partitionMetadataComparisonResult?.status === "compared" && <div className="tb-partition-plan-proposal">
            <strong>Comparación validada · {partitionMetadataComparisonResult.comparison.layout_ranges_identical ? "límites idénticos" : "diferencias de layout"}</strong>
            <span>{partitionMetadataComparisonResult.mbr_backup_name} → {partitionMetadataComparisonResult.gpt_backup_name}</span>
            <small>Capturas: MBR {new Date(String(partitionMetadataComparisonResult.comparison.mbr_captured_at)).toLocaleString()} · GPT {new Date(String(partitionMetadataComparisonResult.comparison.gpt_captured_at)).toLocaleString()} · cronología: {partitionMetadataComparisonResult.comparison.capture_chronology}</small>
            <div className="tb-partition-plan-layout">
              <strong>Rangos coincidentes ({partitionMetadataComparisonResult.comparison.matched_range_count})</strong>
              {partitionMetadataComparisonResult.comparison.range_matches.map((match, index) => <div key={"match-" + index}>
                <span>LBA {match.mbr.first_lba}–{match.mbr.last_lba}</span>
                <span>MBR #{match.mbr.number} ↔ GPT #{match.gpt.number}</span>
                <span>{bytesLabel(match.mbr.size_bytes)}</span>
              </div>)}
              {partitionMetadataComparisonResult.comparison.range_matches.length === 0 && <small>No hay rangos coincidentes.</small>}
            </div>
            <div className="tb-partition-plan-layout">
              <strong>Solo MBR ({partitionMetadataComparisonResult.comparison.mbr_only.length})</strong>
              {partitionMetadataComparisonResult.comparison.mbr_only.map((partition) => <div key={"mbr-" + partition.number + "-" + partition.first_lba}>
                <span>LBA {partition.first_lba}–{partition.last_lba}</span>
                <span>MBR #{partition.number} · tipo 0x{(partition.mbr_type ?? 0).toString(16).padStart(2, "0")}</span>
                <span>{bytesLabel(partition.size_bytes)}</span>
              </div>)}
            </div>
            <div className="tb-partition-plan-layout">
              <strong>Solo GPT ({partitionMetadataComparisonResult.comparison.gpt_only.length})</strong>
              {partitionMetadataComparisonResult.comparison.gpt_only.map((partition) => <div key={"gpt-" + partition.number + "-" + partition.first_lba}>
                <span>LBA {partition.first_lba}–{partition.last_lba}</span>
                <span>GPT #{partition.number}</span>
                <span>{bytesLabel(partition.size_bytes)}</span>
              </div>)}
            </div>
            <small>{partitionMetadataComparisonResult.comparison.scope_note}</small>
            <p className="tb-partition-plan-guardrail">
              La fecha y el orden de las capturas no prueban por sí solos que la conversión se haya realizado correctamente. Restauración: deshabilitada · escrituras físicas: deshabilitadas.
            </p>
          </div>}
        </div>
        {physicalDiskPartitionReport && <>
          <section className="tb-offline-metadata" aria-label="Mapa de particiones del disco seleccionado">
            <div className="tb-cleanup-list-head">
              <strong>Tabla {physicalDiskPartitionReport.partition_table.scheme || "desconocida"} · {physicalDiskPartitionReport.device.name || "Disco seleccionado"}</strong>
              <span className={"tb-offline-state " + (physicalDiskPartitionReport.partition_table.status === "valid" && physicalDiskPartitionReport.collection_status === "ok" ? "available" : "partial")}>
                {physicalDiskPartitionReport.partition_table.status} · {physicalDiskPartitionReport.collection_status}
              </span>
            </div>
            <div className="tb-offline-evidence">
              <span>Capacidad leída: {bytesLabel(physicalDiskPartitionReport.disk_size_bytes)}</span>
              <span>Sector lógico: {physicalDiskPartitionReport.logical_sector_size_bytes} B</span>
              <span>Sector físico: {physicalDiskPartitionReport.physical_sector_size_bytes} B</span>
              <span>Integridad: {physicalDiskPartitionReport.partition_table.integrity}</span>
              <span>Identidad revalidada: {physicalDiskPartitionReport.identity_verified ? "Sí" : "No"}</span>
            </div>
            <section className="tb-partition-plan" aria-label="Vista previa de particionado GPT">
              <div className="tb-cleanup-list-head">
                <strong>Plan de nueva partición GPT</strong>
                <span>Vista previa · sin escrituras</span>
              </div>
              <p className="tb-cleanup-note">
                Calcula una propuesta usando una nueva enumeración por huella física y una nueva lectura GPT. Solo admite espacio libre interior entre dos particiones existentes, GPT con ambas copias verificadas y geometría alineada a 1 MiB.
              </p>
              <div className="tb-partition-plan-controls">
                <label>
                  <span>LBA inicial</span>
                  <input
                    type="number"
                    min="1"
                    step="1"
                    inputMode="numeric"
                    value={partitionPlanStartLBA}
                    onChange={(event) => { setPartitionPlanStartLBA(event.target.value); setPartitionPlanReport(null); setPartitionPlanError(null); }}
                    disabled={partitionPlanBusy}
                    placeholder="Ej.: 536576"
                  />
                </label>
                <label>
                  <span>Tamaño (MiB)</span>
                  <input
                    type="number"
                    min="1"
                    step="1"
                    inputMode="numeric"
                    value={partitionPlanSizeMiB}
                    onChange={(event) => { setPartitionPlanSizeMiB(event.target.value); setPartitionPlanReport(null); setPartitionPlanError(null); }}
                    disabled={partitionPlanBusy}
                  />
                </label>
                <label>
                  <span>Tipo de partición</span>
                  <select
                    value={partitionPlanType}
                    onChange={(event) => { setPartitionPlanType(event.target.value as "windows-data" | "linux-filesystem"); setPartitionPlanReport(null); setPartitionPlanError(null); }}
                    disabled={partitionPlanBusy}
                  >
                    <option value="windows-data">Datos Windows (Basic Data)</option>
                    <option value="linux-filesystem">Datos Linux (Linux Filesystem)</option>
                  </select>
                </label>
                <button
                  type="button"
                  className="tb-offline-select-button"
                  onClick={previewPhysicalDiskPartitionPlan}
                  disabled={partitionPlanBusy || physicalDiskPartitionBusy !== null || !physicalDiskPartitionReport.identity_verified}
                >
                  {partitionPlanBusy ? "Revalidando y calculando…" : "Calcular vista previa"}
                </button>
              </div>
              <p className="tb-partition-plan-guardrail">
                Esta acción no crea, elimina, formatea ni modifica particiones. No asigna slot GPT ni crea filesystem. El acceso exclusivo no está demostrado.
              </p>
              {partitionPlanError && <div className="tb-cleanup-warning" role="alert">{partitionPlanError}</div>}

              <div className="tb-partition-plan-backup">
                <div className="tb-cleanup-list-head">
                  <strong>Resguardo de metadatos GPT</strong>
                  <span>Captura original · solo lectura</span>
                </div>
                <p className="tb-cleanup-note">
                  Preserva el MBR protector, ambos encabezados GPT y los dos arrays originales. SOPTRAZ verifica que el destino corresponda a otro disco físico, no sobrescribe archivos y comprueba el SHA-256 del archivo guardado.
                </p>
                <button
                  type="button"
                  className="tb-offline-select-button"
                  onClick={exportPhysicalGPTMetadataBackup}
                  disabled={gptMetadataBackupBusy || mbrMetadataBackupBusy || partitionPlanBusy || physicalDiskPartitionBusy !== null ||
                    !physicalDiskPartitionReport.identity_verified ||
                    physicalDiskPartitionReport.collection_status !== "ok" ||
                    physicalDiskPartitionReport.partition_table.scheme !== "gpt" ||
                    physicalDiskPartitionReport.partition_table.status !== "valid" ||
                    physicalDiskPartitionReport.partition_table.integrity !== "gpt_primary_and_backup_crc_verified"}
                >
                  {gptMetadataBackupBusy ? "Capturando y verificando…" : "Crear respaldo en otro disco"}
                </button>
                <p className="tb-partition-plan-guardrail">
                  La captura no modifica el origen. No es una restauración: las escrituras y la restauración siguen deshabilitadas. El handle compartido no demuestra exclusividad frente a otros procesos.
                </p>
                {gptMetadataBackupError && <div className="tb-cleanup-warning" role="alert">{gptMetadataBackupError}</div>}
                {gptMetadataBackupResult?.status === "completed" && <div className="tb-partition-plan-proposal">
                  <strong>Respaldo GPT verificado</strong>
                  <span>{bytesLabel(gptMetadataBackupResult.archive_bytes)} · SHA-256 {gptMetadataBackupResult.archive_sha256}</span>
                  <code>{gptMetadataBackupResult.destination_path}</code>
                  <small>Destino en otro disco: {gptMetadataBackupResult.destination_verified_different_disk ? "verificado" : "no verificado"} · restauración: deshabilitada · escrituras de origen: deshabilitadas</small>
                  <div className="tb-partition-plan-layout">
                    <strong>Bloques conservados</strong>
                    {gptMetadataBackupResult.manifest.regions.map((region) => <div key={region.name}>
                      <span>{region.name}</span>
                      <span>LBA {region.start_lba} · {region.sector_count} sectores</span>
                      <span>{bytesLabel(region.captured_bytes)}</span>
                    </div>)}
                  </div>
                </div>}
              </div>
              {physicalDiskPartitionReport.partition_table.scheme === "mbr" && <div className="tb-partition-plan-backup">
                <div className="tb-cleanup-list-head">
                  <strong>Resguardo de metadatos MBR/EBR</strong>
                  <span>Sector MBR + cadena EBR · solo lectura</span>
                </div>
                <p className="tb-cleanup-note">
                  Preserva el sector LBA 0 completo y únicamente los sectores EBR alcanzables por una cadena validada. Incluye hashes por región y del archivo; no conserva datos de volúmenes ni garantiza el arranque.
                </p>
                <button
                  type="button"
                  className="tb-offline-select-button"
                  onClick={exportPhysicalMBRMetadataBackup}
                  disabled={mbrMetadataBackupBusy || gptMetadataBackupBusy || partitionPlanBusy || physicalDiskPartitionBusy !== null ||
                    !physicalDiskPartitionReport.identity_verified ||
                    !physicalDiskPartitionReport.physical_bus_supported ||
                    physicalDiskPartitionReport.collection_status !== "ok" ||
                    physicalDiskPartitionReport.partition_table.status !== "valid" ||
                    physicalDiskPartitionReport.partition_table.integrity !== "mbr_structural_only_no_crc"}
                >
                  {mbrMetadataBackupBusy ? "Capturando y verificando…" : "Crear respaldo MBR/EBR en otro disco"}
                </button>
                <p className="tb-partition-plan-guardrail">
                  La captura no modifica el origen. Es una preservación estructural, no una restauración: las escrituras físicas y la restauración siguen deshabilitadas. El handle compartido no demuestra exclusividad frente a otros procesos.
                </p>
                {mbrMetadataBackupError && <div className="tb-cleanup-warning" role="alert">{mbrMetadataBackupError}</div>}
                {mbrMetadataBackupResult?.status === "completed" && <div className="tb-partition-plan-proposal">
                  <strong>Respaldo MBR/EBR verificado</strong>
                  <span>{bytesLabel(mbrMetadataBackupResult.archive_bytes)} · SHA-256 {mbrMetadataBackupResult.archive_sha256}</span>
                  <code>{mbrMetadataBackupResult.destination_path}</code>
                  <small>Destino en otro disco: {mbrMetadataBackupResult.destination_verified_different_disk ? "verificado" : "no verificado"} · EBR: {mbrMetadataBackupResult.manifest.ebr_count} · particiones lógicas: {mbrMetadataBackupResult.manifest.logical_partition_count} · restauración: deshabilitada</small>
                  <div className="tb-partition-plan-layout">
                    <strong>Regiones conservadas</strong>
                    {mbrMetadataBackupResult.manifest.regions.map((region) => <div key={region.name}>
                      <span>{region.name}</span>
                      <span>LBA {region.start_lba} · {region.sector_count} sector</span>
                      <span>{bytesLabel(region.captured_bytes)} · SHA-256 {region.sha256}</span>
                    </div>)}
                  </div>
                </div>}
              </div>}
              {partitionPlanReport && <>
                <div className="tb-offline-evidence">
                  <span>Estado: <strong>{partitionPlanReport.status === "review_required" ? "Requiere revisión" : "Bloqueado"}</strong></span>
                  <span>Inventario fresco: {partitionPlanReport.inventory_fresh ? "Sí" : "No"}</span>
                  <span>Huella revalidada: {partitionPlanReport.identity_verified ? "Sí" : "No"}</span>
                  <span>Ejecución: {partitionPlanReport.execution_enabled ? "Habilitada" : "Deshabilitada"}</span>
                  <span>Escrituras: {partitionPlanReport.disk_writes_enabled ? "Habilitadas" : "Deshabilitadas"}</span>
                </div>
                {partitionPlanReport.free_gap && <div className="tb-cleanup-note">
                  Hueco comprobado: LBA {partitionPlanReport.free_gap.first_lba}–{partitionPlanReport.free_gap.last_lba} · {bytesLabel(partitionPlanReport.free_gap.size_bytes)}.
                </div>}
                {partitionPlanReport.planned_partition && <div className="tb-partition-plan-proposal">
                  <strong>Partición hipotética: LBA {partitionPlanReport.planned_partition.first_lba}–{partitionPlanReport.planned_partition.last_lba}</strong>
                  <span>{bytesLabel(partitionPlanReport.planned_partition.size_bytes)} · {partitionPlanReport.planned_partition.partition_type}</span>
                  <code>{partitionPlanReport.planned_partition.type_guid}</code>
                  <small>Slot asignado: no · filesystem: no creado</small>
                </div>}
                <p className="tb-cleanup-note">{partitionPlanReport.scope_note}</p>
                {partitionPlanReport.after.length > 0 && <div className="tb-partition-plan-layout">
                  <strong>Layout propuesto después del cambio</strong>
                  {partitionPlanReport.after.map((entry, index) => <div key={String(entry.number ?? "new") + ":" + entry.first_lba + ":" + index} className={entry.is_new ? "tb-partition-plan-new" : ""}>
                    <span>{entry.is_new ? "Nueva propuesta" : "Existente " + (entry.number ?? "?")}</span>
                    <span>LBA {entry.first_lba}–{entry.last_lba}</span>
                    <span>{bytesLabel(entry.size_bytes)}</span>
                  </div>)}
                </div>}
                <div className="tb-partition-plan-findings">
                  {partitionPlanReport.findings.map((finding, index) => <p key={finding.code + index}>
                    <strong>[{finding.severity}] {finding.code}</strong> · {finding.message}
                  </p>)}
                </div>
              </>}
            </section>
            {physicalDiskPartitionReport.partition_table.partitions.length > 0 ? <div className="tb-offline-list">
              <div className="tb-cleanup-list-head"><strong>Particiones detectadas</strong><span>{physicalDiskPartitionReport.partition_table.partitions.length} entradas</span></div>
              {physicalDiskPartitionReport.partition_table.partitions.map((partition) => <article className="tb-offline-volume" key={partition.number}>
                <div className="tb-offline-volume-head">
                  <strong>{partition.name || partition.type_label || "Partición " + partition.number}</strong>
                  <span>{bytesLabel(partition.size_bytes)}</span>
                </div>
                <div className="tb-offline-volume-meta">
                  {partition.role_hint || "Rol sin clasificar"} · LBA {partition.first_lba}–{partition.last_lba}
                  {partition.mbr_type ? " · MBR 0x" + partition.mbr_type.toString(16).toUpperCase() : ""}
                </div>
                {partition.type_guid && <code>{partition.type_guid}</code>}
                <button
                  type="button"
                  className="tb-offline-select-button"
                  onClick={() => inspectPhysicalNTFSPartition(partition)}
                  disabled={!physicalDiskPartitionReport.identity_verified || !physicalDiskPartitionReport.physical_bus_supported || !physicalDiskPartitionReport.device.stable_id || physicalNTFSBusy !== null || physicalDiskPartitionBusy !== null || partitionPlanBusy || gptMetadataBackupBusy || mbrMetadataBackupBusy}
                >
                  {physicalNTFSBusy === String(partition.number) ? "Analizando NTFS…" : "Analizar NTFS y directorios"}
                </button>
              </article>)}
            </div> : <p className="tb-cleanup-note">La tabla no contiene particiones que el parser pueda enumerar.</p>}
            {physicalNTFSError && <div className="tb-cleanup-warning" role="alert">{physicalNTFSError}</div>}
            {physicalNTFSPreview && <section className="tb-offline-ntfs-preview" aria-label="Vista previa NTFS y evidencia de directorios">
              <div className="tb-cleanup-list-head">
                <strong>Inspección física NTFS · Partición {physicalNTFSPreview.inspection.partition_number ?? "?"}</strong>
                <span className={"tb-offline-state " + physicalNTFSPreview.inspection.status}>{physicalNTFSPreview.inspection.status}</span>
              </div>
              <div className="tb-offline-evidence">
                <span>Volumen NTFS: {bytesLabel(physicalNTFSPreview.inspection.scan_report.volume_bytes)}</span>
                <span>MFT revisada: {physicalNTFSPreview.inspection.scan_report.entries_visited.toLocaleString()} / {physicalNTFSPreview.inspection.scan_report.mft_records_advertised.toLocaleString()}</span>
                <span>Archivos/directorios: {physicalNTFSPreview.inspection.scan_report.files_observed.toLocaleString()} / {physicalNTFSPreview.inspection.scan_report.directories_observed.toLocaleString()}</span>
                <span>Candidatos borrados (metadatos): {physicalNTFSPreview.inspection.scan_report.deleted_entries_observed.toLocaleString()}</span>
                <span>ADS: {physicalNTFSPreview.inspection.scan_report.alternate_streams_observed.toLocaleString()} · no legibles: {physicalNTFSPreview.inspection.scan_report.unreadable_streams_observed.toLocaleString()}</span>
                <span>$UsnJrnl: {physicalNTFSPreview.inspection.scan_report.change_journal_status}</span>
                <span>Metadata WSL: {physicalNTFSPreview.inspection.scan_report.wsl_linux_metadata_entries_observed.toLocaleString()}</span>
              </div>
              {physicalNTFSPreview.inspection.index_scan_report && <div className="tb-offline-evidence">
                <span>$I30: {physicalNTFSPreview.inspection.index_scan_report.status}</span>
                <span>Directorios analizados: {physicalNTFSPreview.inspection.index_scan_report.directories_visited.toLocaleString()} / {physicalNTFSPreview.inspection.index_scan_report.directories_discovered.toLocaleString()}</span>
                <span>Índices: {physicalNTFSPreview.inspection.index_scan_report.index_entries_emitted.toLocaleString()} / {physicalNTFSPreview.inspection.index_scan_report.index_entries_visited.toLocaleString()}</span>
                <span>Nombres residuales: {physicalNTFSPreview.inspection.index_scan_report.index_entries_from_residual.toLocaleString()}</span>
                <span>Directorios residuales omitidos por tamaño: {physicalNTFSPreview.inspection.index_scan_report.residual_directories_skipped.toLocaleString()}</span>
              </div>}
              {physicalNTFSPreview.scan_warning && <p className="tb-cleanup-note">{physicalNTFSPreview.scan_warning}</p>}
              <p className="tb-cleanup-note">La exportación admite archivos activos de hasta 1 GiB, usa otro disco físico y no sobrescribe archivos existentes. El tamaño copiado debe coincidir con el de la vista previa; esto no constituye un snapshot del origen ni permite exportar registros eliminados.</p>
              {physicalNTFSExportError && <div className="tb-cleanup-warning" role="alert">{physicalNTFSExportError}</div>}
              {physicalNTFSExportResult && <div className="tb-cleanup-locked">
                Exportación verificada · {bytesLabel(physicalNTFSExportResult.copy_report.bytes_copied)} · SHA-256 {physicalNTFSExportResult.copy_report.sha256}
                <div>{physicalNTFSExportResult.destination_path}</div>
                <div>El origen se abrió en solo lectura; no se demostró exclusividad del handle.</div>
              </div>}
              {physicalNTFSPreview.entries.length > 0 && <div className="tb-offline-list">
                <div className="tb-cleanup-list-head">
                  <strong>Elementos MFT de la muestra inspeccionada</strong>
                  <span>{physicalNTFSFilteredEntries.length} resultados / {physicalNTFSPreview.entries.length} cargados{physicalNTFSPreview.entries_truncated ? " · muestra truncada" : ""}</span>
                </div>
                <div className="tb-filterbar">
                  <label>
                    <span>Buscar ruta o número MFT</span>
                    <input type="search" value={physicalNTFSSearch} onChange={(event) => setPhysicalNTFSSearch(event.target.value)} placeholder="Ej.: /Windows/System32 o 12345" />
                  </label>
                  <label>
                    <span>Tipo de elemento</span>
                    <select value={physicalNTFSTypeFilter} onChange={(event) => setPhysicalNTFSTypeFilter(event.target.value as "all" | "files" | "directories")}>
                      <option value="all">Archivos y directorios</option>
                      <option value="files">Solo archivos</option>
                      <option value="directories">Solo directorios</option>
                    </select>
                  </label>
                  <label>
                    <span>Estado MFT</span>
                    <select value={physicalNTFSStateFilter} onChange={(event) => setPhysicalNTFSStateFilter(event.target.value as "all" | "active" | "deleted")}>
                      <option value="all">Todos</option>
                      <option value="active">Activos</option>
                      <option value="deleted">Eliminados · metadatos</option>
                    </select>
                  </label>
                  <button type="button" className="tb-cleanup-button" onClick={() => { setPhysicalNTFSSearch(""); setPhysicalNTFSTypeFilter("all"); setPhysicalNTFSStateFilter("all"); }}>Limpiar filtros</button>
                </div>
                <p className="tb-cleanup-note">La búsqueda se limita a los elementos cargados en esta muestra (máximo 200). No recorre todo el volumen ni navega a demanda; la cobertura real del MFT figura en el informe superior.</p>
                {physicalNTFSFilteredEntries.map((entry, index) => <article className="tb-offline-volume" key={entry.identity.record_number + ":" + entry.identity.sequence_number + ":" + index}>
                  <div className="tb-offline-volume-head">
                    <strong>{entry.path}</strong>
                    <span>{entry.deleted ? "Eliminado · solo metadatos" : entry.type === "directory" ? "Directorio" : "Archivo"}</span>
                  </div>
                  <div className="tb-offline-volume-meta">{bytesLabel(entry.size_bytes ?? 0)} · MFT {entry.identity.record_number}/{entry.identity.sequence_number}</div>
                  {entry.wsl_linux_metadata && <div className="tb-offline-volume-meta">WSL {entry.wsl_linux_metadata.mode_string} · UID {entry.wsl_linux_metadata.uid} · GID {entry.wsl_linux_metadata.gid}</div>}
                  {!entry.deleted && entry.type === "file" && entry.size_bytes !== undefined && Number.isSafeInteger(entry.size_bytes) && entry.size_bytes >= 0 && entry.size_bytes <= physicalNTFSExportMaxBytes && <button
                    type="button"
                    className="tb-offline-select-button"
                    disabled={physicalNTFSExportBusy !== null || physicalNTFSBatchExportBusy || !physicalNTFSJournalSelection}
                    onClick={() => exportPhysicalNTFSFile(entry)}
                  >
                    {physicalNTFSExportBusy === (String(physicalNTFSPreview.inspection.partition_number) + ":" + entry.identity.record_number + ":" + entry.identity.sequence_number) ? "Exportando…" : "Exportar $DATA"}
                  </button>}
                  {!entry.deleted && entry.type === "file" && entry.size_bytes !== undefined && entry.size_bytes > physicalNTFSExportMaxBytes && <p className="tb-cleanup-note">Supera el límite inicial de exportación de 1 GiB.</p>}
                  {!entry.deleted && entry.type === "file" && entry.size_bytes === undefined && <p className="tb-cleanup-note">No se pudo determinar el tamaño; la exportación queda bloqueada.</p>}
                </article>)}
                {physicalNTFSFilteredEntries.length === 0 && <p className="tb-cleanup-note">No hay coincidencias dentro de la muestra cargada. Ampliar la búsqueda no consulta entradas adicionales del volumen.</p>}
                {physicalNTFSPreview.entries_truncated && <p className="tb-cleanup-note">La vista se limita a 200 registros MFT. Los contadores completos están en el informe de inspección.</p>}
              </div>}

              <div className="tb-offline-list">
                <div className="tb-cleanup-list-head">
                  <strong>Explorador NTFS · navegación física por carpeta</strong>
                  <span>$I30 activo · lectura de solo lectura</span>
                </div>
                <p className="tb-cleanup-note">Abre cada carpeta consultando su índice real $I30. Cada página revalida el disco, la partición y la identidad MFT del directorio y sus hijos. No sigue enlaces simbólicos ni lee contenido hasta solicitar una exportación.</p>
                <p className="tb-cleanup-note">Exportación por lotes: hasta 50 archivos, 1 GiB por archivo y 5 GiB por tanda. Se elige una sola carpeta de destino; cada archivo se crea sin sobrescribir y se verifica individualmente. Solo se exporta el stream predeterminado $DATA.</p>
                {physicalNTFSDirectoryError && <div className="tb-cleanup-warning" role="alert">{physicalNTFSDirectoryError}</div>}
                {physicalNTFSDirectoryStack.length === 0 ? <button
                  type="button"
                  className="tb-offline-select-button"
                  onClick={openPhysicalNTFSExplorer}
                  disabled={physicalNTFSDirectoryBusy || !physicalNTFSJournalSelection}
                >
                  {physicalNTFSDirectoryBusy ? "Abriendo raíz NTFS…" : "Abrir explorador desde la raíz"}
                </button> : <>
                  <div className="tb-offline-evidence" aria-label="Ruta actual del explorador">
                    {physicalNTFSDirectoryStack.map((location, index) => <button
                      type="button"
                      className="tb-offline-select-button"
                      key={location.identity.record_number + ":" + location.identity.sequence_number + ":" + index}
                      onClick={() => navigatePhysicalNTFSBreadcrumb(index)}
                      disabled={physicalNTFSDirectoryBusy || index === physicalNTFSDirectoryStack.length - 1}
                    >
                      {location.name}
                    </button>)}
                    <button type="button" className="tb-cleanup-button" onClick={closePhysicalNTFSExplorer} disabled={physicalNTFSDirectoryBusy}>Cerrar explorador</button>
                  </div>
                  {physicalNTFSDirectoryPage && <div className="tb-offline-evidence">
                    <span>Carpeta: {physicalNTFSDirectoryPage.report.directory_path}</span>
                    <span>Elementos visibles: {physicalNTFSDirectoryPage.report.entries_emitted}</span>
                    <span>Índice recorrido: {physicalNTFSDirectoryPage.report.index_entries_visited.toLocaleString()}</span>
                    <span>Coincidencias de padre inválidas omitidas: {physicalNTFSDirectoryPage.report.parent_mismatches}</span>
                    <span>Secuencias MFT no coincidentes: {physicalNTFSDirectoryPage.report.sequence_mismatches}</span>
                    <span>Estado: {physicalNTFSDirectoryPage.report.status}</span>
                  </div>}
                  <div className="tb-filterbar">
                    <label>
                      <span>Buscar en esta página</span>
                      <input type="search" value={physicalNTFSDirectorySearch} onChange={(event) => setPhysicalNTFSDirectorySearch(event.target.value)} placeholder="Nombre, ruta o MFT…" />
                    </label>
                    <button type="button" className="tb-cleanup-button" onClick={() => setPhysicalNTFSDirectorySearch("")}>Limpiar</button>
                    {physicalNTFSDirectoryBusy
                      ? <button type="button" className="tb-cleanup-button" onClick={cancelPhysicalNTFSDirectoryQuery}>Cancelar consulta</button>
                      : <button type="button" className="tb-cleanup-button" onClick={() => {
                        const current = physicalNTFSDirectoryStack[physicalNTFSDirectoryStack.length - 1];
                        if (current) void loadPhysicalNTFSDirectory(current, physicalNTFSDirectoryStack, 0, [0]);
                      }}>Actualizar carpeta</button>}
                  </div>
                  <div className="tb-offline-evidence">
                    <span>Seleccionados: {physicalNTFSDirectorySelectedEntries.length}/{physicalNTFSBatchExportMaxFiles}</span>
                    <span>Total: {bytesLabel(physicalNTFSDirectorySelectedBytes)} / 5 GiB</span>
                    <button
                      type="button"
                      className="tb-offline-select-button"
                      onClick={exportSelectedPhysicalNTFSFiles}
                      disabled={physicalNTFSBatchExportBusy || physicalNTFSDirectoryBusy || physicalNTFSDirectorySelectedEntries.length === 0 || !physicalNTFSJournalSelection}
                    >
                      {physicalNTFSBatchExportBusy ? "Exportando tanda…" : "Exportar seleccionados"}
                    </button>
                    {physicalNTFSBatchExportBusy && <button type="button" className="tb-cleanup-button" onClick={cancelPhysicalNTFSBatchExport}>Cancelar tanda</button>}
                    <button type="button" className="tb-cleanup-button" onClick={() => setPhysicalNTFSDirectorySelectedKeys([])} disabled={physicalNTFSBatchExportBusy || physicalNTFSDirectorySelectedKeys.length === 0}>Quitar selección</button>
                  </div>
                  {physicalNTFSBatchExportError && <div className="tb-cleanup-warning" role="alert">{physicalNTFSBatchExportError}</div>}
                  {physicalNTFSBatchExportResult && <div className="tb-cleanup-locked">
                    Tanda {physicalNTFSBatchExportResult.status} · {physicalNTFSBatchExportResult.files_exported}/{physicalNTFSBatchExportResult.files_requested} archivos · {bytesLabel(physicalNTFSBatchExportResult.bytes_exported)}
                    <div>Destino: {physicalNTFSBatchExportResult.destination_directory || "No seleccionado"}</div>
                    {physicalNTFSBatchExportResult.files.map((file) => <div key={file.identity.record_number + ":" + file.identity.sequence_number}>
                      MFT {file.identity.record_number}/{file.identity.sequence_number} · {bytesLabel(file.bytes_copied)} · SHA-256 {file.sha256} · {file.destination_path}
                    </div>)}
                    {physicalNTFSBatchExportResult.error && <div>La tanda se detuvo: {physicalNTFSBatchExportResult.error}</div>}
                  </div>}
                  {physicalNTFSDirectoryBusy && <p className="tb-cleanup-note">Leyendo el índice de la carpeta y revalidando el disco…</p>}
                  {physicalNTFSDirectoryPage && <div className="tb-offline-list">
                    {physicalNTFSDirectoryFilteredEntries.map((entry, index) => <article className="tb-offline-volume" key={entry.identity.record_number + ":" + entry.identity.sequence_number + ":" + index}>
                      <div className="tb-offline-volume-head">
                        <strong>{entry.name || entry.path.split("/").filter(Boolean).pop() || entry.path}</strong>
                        <span>{entry.type === "directory" ? "Carpeta" : "Archivo"}</span>
                      </div>
                      <div className="tb-offline-volume-meta">{entry.path} · {bytesLabel(entry.size_bytes ?? 0)} · MFT {entry.identity.record_number}/{entry.identity.sequence_number}</div>
                      <div className="tb-offline-evidence">
                        {entry.type === "directory" && <button type="button" className="tb-offline-select-button" onClick={() => openPhysicalNTFSChildDirectory(entry)} disabled={physicalNTFSDirectoryBusy || physicalNTFSBatchExportBusy}>Abrir carpeta</button>}
                        {!entry.deleted && entry.type === "file" && entry.size_bytes !== undefined && Number.isSafeInteger(entry.size_bytes) && entry.size_bytes >= 0 && entry.size_bytes <= physicalNTFSExportMaxBytes && <>
                          <label className="tb-ntfs-batch-select">
                            <input
                              type="checkbox"
                              checked={physicalNTFSDirectorySelectedKeys.includes(physicalNTFSIdentityKey(entry))}
                              onChange={(event) => togglePhysicalNTFSBatchSelection(entry, event.target.checked)}
                              disabled={physicalNTFSBatchExportBusy || physicalNTFSDirectoryBusy}
                            />
                            Seleccionar para la tanda
                          </label>
                          <button type="button" className="tb-offline-select-button" onClick={() => exportPhysicalNTFSFile(entry)} disabled={physicalNTFSExportBusy !== null || physicalNTFSDirectoryBusy || physicalNTFSBatchExportBusy || !physicalNTFSJournalSelection}>Exportar $DATA</button>
                        </>}
                      </div>
                    </article>)}
                    {physicalNTFSDirectoryFilteredEntries.length === 0 && <p className="tb-cleanup-note">No hay coincidencias en esta página.</p>}
                    <div className="tb-cleanup-heading">
                      <button type="button" className="tb-cleanup-button" onClick={previousPhysicalNTFSDirectoryPage} disabled={physicalNTFSDirectoryBusy || physicalNTFSDirectoryOffsets.length < 2}>Página anterior</button>
                      <span className="tb-cleanup-note">Desde elemento {physicalNTFSDirectoryPage.report.offset.toLocaleString()} · siguiente {physicalNTFSDirectoryPage.report.next_offset.toLocaleString()}</span>
                      <button type="button" className="tb-cleanup-button" onClick={nextPhysicalNTFSDirectoryPage} disabled={physicalNTFSDirectoryBusy || !physicalNTFSDirectoryPage.report.has_more || physicalNTFSDirectoryPage.report.visit_limit_reached}>Página siguiente</button>
                    </div>
                    {physicalNTFSDirectoryPage.report.visit_limit_reached && <p className="tb-cleanup-note">Se alcanzó el presupuesto de recorrido del índice; esta página puede estar incompleta y no se ofrece avanzar automáticamente.</p>}
                    {physicalNTFSDirectoryPage.report.warnings.map((warning) => <p className="tb-cleanup-note" key={warning.code}>{warning.code}: {warning.message}</p>)}
                    <p className="tb-cleanup-privacy">{physicalNTFSDirectoryPage.report.scope_note}</p>
                  </div>}
                </>}
              </div>
              {physicalNTFSPreview.index_entries.length > 0 && <div className="tb-offline-list">
                <div className="tb-cleanup-list-head"><strong>Evidencia de directorios $I30</strong><span>{physicalNTFSPreview.index_entries.length}{physicalNTFSPreview.index_entries_truncated ? "+" : ""}</span></div>
                {physicalNTFSPreview.index_entries.map((entry, index) => <article className="tb-offline-volume" key={entry.directory.record_number + ":" + entry.target.record_number + ":" + index}>
                  <div className="tb-offline-volume-head">
                    <strong>{entry.directory_path === "/" ? "/" + entry.name : entry.directory_path + "/" + entry.name}</strong>
                    <span>{entry.residual ? "Residual · histórico" : "Índice activo"}</span>
                  </div>
                  <div className="tb-offline-volume-meta">MFT {entry.target.record_number}/{entry.target.sequence_number} · {entry.mft_state} · padre {entry.parent_matches_directory ? "coincidente" : "no coincidente"}</div>
                </article>)}
                {physicalNTFSPreview.index_entries_truncated && <p className="tb-cleanup-note">La vista se limita a 200 evidencias $I30. El resumen conserva el total observado.</p>}
              </div>}
              {[...physicalNTFSPreview.inspection.findings, ...physicalNTFSPreview.inspection.scan_report.warnings, ...(physicalNTFSPreview.inspection.index_scan_report?.warnings ?? [])].map((finding, index) =>
                <p className="tb-cleanup-note" key={finding.code + index}>[{finding.code}] {finding.message}</p>)}
              <p className="tb-cleanup-privacy">{physicalNTFSPreview.inspection.scan_report.scope_note}</p>
              <div className="tb-cleanup-locked">Handle read-only: {physicalNTFSPreview.inspection.read_only_handle ? "sí" : "no"} · Exclusividad probada: {physicalNTFSPreview.inspection.exclusive_access_proven ? "sí" : "no"} · Cambios aplicados: {physicalNTFSPreview.inspection.mutations_applied ? "sí" : "no"}</div>
            </section>}
            {[...physicalDiskPartitionReport.findings, ...physicalDiskPartitionReport.partition_table.findings].map((finding, index) =>
              <p className="tb-cleanup-note" key={finding.code + index}>[{finding.severity}] {finding.code}: {finding.message}</p>)}
            <div className="tb-cleanup-locked">Handle de solo lectura: {physicalDiskPartitionReport.read_only_handle ? "sí" : "no"} · Exclusividad probada: {physicalDiskPartitionReport.exclusive_access_proven ? "sí" : "no"} · Cambios aplicados: {physicalDiskPartitionReport.mutations_applied ? "sí" : "no"}</div>
          </section>
          <section className="tb-offline-metadata" aria-label="Expediente consolidado de rescate">
            <div className="tb-cleanup-list-head">
              <div>
                <strong>Expediente consolidado de Field Rescue</strong>
                <p className="tb-cleanup-note">Reúne inventario, referencias UEFI, EFI/BCD, NTFS y capturas Windows offline disponibles en esta sesión.</p>
              </div>
              <button
                type="button"
                className="tb-offline-select-button"
                onClick={exportPhysicalRescueCase}
                disabled={physicalDiskPartitionBusy !== null || physicalNTFSBusy !== null || physicalNTFSEvidenceBusy || uefiBootBusy || efiFileSystemBusyKey !== null || windowsOfflineBusy || windowsOfflineSelectionBusy !== null || windowsOfflineMetadataBusy || windowsOfflineEVTXBusy}
              >
                Exportar expediente JSON
              </button>
            </div>
            {fieldRescueCaseExportSummary && <p className="tb-cleanup-note">Último expediente generado: {fieldRescueCaseExportSummary.captured_sections} secciones con datos · {fieldRescueCaseExportSummary.exact_disk_links} vínculos físicos exactos · {fieldRescueCaseExportSummary.unlinked_sections} secciones sin correlación física.</p>}
            {fieldRescueCaseExportError && <div className="tb-cleanup-warning" role="alert">{fieldRescueCaseExportError}</div>}
            <div className="tb-offline-guardrail">La exportación no vuelve a leer discos ni realiza cambios. Windows offline se conserva separado mientras no haya extents físicos exactos; no se relaciona por letra o ruta. El expediente no demuestra solo-lectura física ni exclusividad.</div>
          </section>
        </>}
      </section>

      {physicalNTFSPreview && !physicalNTFSJournalSelection && <div className="tb-cleanup-warning" role="alert">
        La inspección NTFS no coincide exactamente con la huella, el esquema o el rango LBA del disco y la partición seleccionados, o no confirmó el handle de solo lectura. Se bloquean USN, $LogFile y exportación basados en esa muestra. Una lectura manual de imagen/rango es un análisis separado.
      </div>}
      <USNJournalPanel
        physicalSelection={physicalNTFSJournalSelection}
        onTimelineData={setPhysicalNTFSUSNTimeline}
      />
      <LogFilePanel
        physicalSelection={physicalNTFSJournalSelection}
        onTimelineData={setPhysicalNTFSLogTimeline}
      />
      <NTFSCorrelatedTimelinePanel
        physicalSelection={physicalNTFSJournalSelection}
        report={physicalNTFSEvidenceReport}
        loading={physicalNTFSEvidenceBusy}
        error={physicalNTFSEvidenceError}
      />

      <section className="tb-windows-offline-panel">
        <div className="tb-cleanup-heading">
          <div>
            <span className="tb-kicker">FIELD RESCUE · ARRANQUE UEFI · SOLO LECTURA</span>
            <h3>Entradas de arranque del firmware</h3>
            <p>Consulta BootCurrent, BootNext, BootOrder y los cargadores declarados por UEFI. Las rutas Windows/Linux son indicios del Device Path, no una prueba de que el sistema o el archivo puedan arrancar.</p>
          </div>
          <button type="button" className="tb-cleanup-button" onClick={inspectUEFIBoot} disabled={uefiBootBusy}>
            {uefiBootBusy ? "Consultando firmware…" : "Examinar arranque UEFI"}
          </button>
        </div>
        <div className="tb-offline-guardrail">Solo lectura de NVRAM · no cambia BootOrder/BootNext · no modifica Secure Boot · no monta volúmenes · no repara BCD/GRUB</div>
        {uefiBootError && <div className="tb-cleanup-warning" role="alert">{uefiBootError}</div>}
        {uefiBootReport && <>
          <div className="tb-cleanup-metrics">
            <div><span>Estado de captura</span><strong>{uefiBootReport.status}</strong></div>
            <div><span>Firmware detectado</span><strong>{uefiBootReport.firmware_type}</strong></div>
            <div><span>Arranque actual</span><strong>{uefiBootReport.boot_current || "No informado"}</strong></div>
            <div><span>Siguiente arranque</span><strong>{uefiBootReport.boot_next || "No configurado"}</strong></div>
          </div>
          {uefiBootReport.boot_order.length > 0 && <div className="tb-offline-evidence">
            <span>Orden del firmware: {uefiBootReport.boot_order.join(" → ")}</span>
          </div>}
          {uefiBootReport.options.length > 0 ? <div className="tb-offline-list">
            <div className="tb-cleanup-list-head"><strong>Opciones UEFI</strong><span>{uefiBootReport.options.length} entradas interpretadas</span></div>
            {uefiBootReport.options.map((option) => <article className="tb-offline-volume" key={option.number}>
              <div className="tb-offline-volume-head">
                <strong>{option.number} · {option.description || "Entrada sin etiqueta"}</strong>
                <span className={"tb-offline-state " + (option.active ? "available" : "partial")}>{option.active ? "Activa" : "Inactiva"}</span>
              </div>
              <div className="tb-offline-volume-meta">Cargador: {option.loader_family} · posición {option.order_index + 1}</div>
              {option.device_path.map((node, index) => <div className="tb-offline-evidence" key={option.number + "-" + index}>
                {node.kind === "hard_drive" && <span>Partición declarada #{node.partition_number} · LBA {node.partition_start_lba} + {node.partition_size_lba} · firma {node.partition_signature_type || "no disponible"} {node.partition_signature_sha256 ? node.partition_signature_sha256.slice(0, 20) + "…" : ""}</span>}
                {node.kind === "file_path" && <span>Archivo EFI: {node.path}</span>}
              </div>)}
              {option.optional_data_present && <p className="tb-cleanup-note">La entrada contiene datos opcionales que SOPTRAZ no lee ni exporta.</p>}
            </article>)}
          </div> : <p className="tb-cleanup-note">No hay entradas interpretables. Revisá el estado y las advertencias; esto no demuestra que no existan sistemas instalados.</p>}
          {uefiBootReport.findings.map((finding, index) => <p className="tb-cleanup-note" key={finding.code + index}>{finding.code}: {finding.message}</p>)}
          <div className="tb-cleanup-locked">Cambios NVRAM: {uefiBootReport.mutations_applied ? "sí" : "no"} · Escrituras de firmware habilitadas: {uefiBootReport.firmware_writes_enabled ? "sí" : "no"}</div>
          <p className="tb-cleanup-note">{uefiBootReport.scope_note}</p>
          {uefiBootMapReport && <>
            <div className="tb-cleanup-list-head"><strong>Mapa de referencias UEFI a particiones reales</strong><span>{uefiBootMapReport.disks_inspected} discos inspeccionados · enumeración {uefiBootMapReport.disk_enumeration_status}</span></div>
            <div className="tb-offline-guardrail">Estado del mapa: {uefiBootMapReport.status} · correlación por firma SHA-256 + número de partición + LBA inicial y tamaño</div>
            {efiFileSystemError && <div className="tb-cleanup-warning" role="alert">{efiFileSystemError}</div>}
            {uefiBootMapReport.references.length > 0 ? <div className="tb-offline-list">
              {uefiBootMapReport.references.map((reference, index) => <article className="tb-offline-volume" key={reference.boot_option + "-" + reference.device_path_instance + "-" + index}>
                <div className="tb-offline-volume-head">
                  <strong>{reference.boot_option} · {reference.description || "Entrada sin etiqueta"}</strong>
                  <span className={"tb-offline-state " + (reference.status === "matched_unique" ? "available" : "partial")}>{reference.status}</span>
                </div>
                <div className="tb-offline-volume-meta">Cargador: {reference.loader_family} · partición declarada #{reference.partition_number} · LBA {reference.partition_start_lba} + {reference.partition_size_lba} · {reference.signature_type}</div>
                {reference.efi_path && <code>{reference.efi_path}</code>}
                {reference.matches.length > 0 ? reference.matches.map((match, matchIndex) => {
                  const inspectionKey = efiFileSystemInspectionKey(reference, match);
                  const inspection = efiFileSystemReports[inspectionKey];
                  const canInspect = reference.status === "matched_unique" &&
                    reference.matches.length === 1 && Boolean(reference.efi_path && reference.signature_sha256);
                  return <div className="tb-offline-evidence" key={match.disk_fingerprint + "-" + match.partition_number + "-" + matchIndex}>
                    <strong>{match.disk_model || "Disco físico"} · PhysicalDrive{match.disk_number}</strong>
                    <span>{match.partition_scheme.toUpperCase()} · partición {match.partition_number} · LBA {match.partition_first_lba}–{match.partition_last_lba}</span>
                    {match.partition_name && <span>Etiqueta: {match.partition_name}</span>}
                    {match.partition_type_label && <span>{match.partition_type_label}</span>}
                    <code>{match.disk_fingerprint}</code>
                    {canInspect && <button type="button" className="tb-cleanup-button" onClick={() => inspectEFIFileSystem(reference, match)} disabled={efiFileSystemBusyKey !== null}>
                      {efiFileSystemBusyKey === inspectionKey ? "Leyendo EFI y contrastando BCD…" : inspection ? "Volver a comprobar archivos EFI" : "Comprobar archivos EFI"}
                    </button>}
                    {inspection && <div className="tb-offline-evidence">
                      <strong>Partición EFI · FAT {inspection.filesystem_report.fat_type || "no identificado"} · {inspection.status}</strong>
                      <span>Handle de solo lectura: {inspection.read_only_handle ? "sí" : "no"} · Acceso exclusivo probado: no</span>
                      {inspection.filesystem_report.artifacts.map((artifact, artifactIndex) =>
                        <span key={artifact.path + artifactIndex}>{artifact.path} · {artifact.status} · {artifact.size_bytes ?? 0} bytes</span>
                      )}
                      {inspection.bcd_store_report && <div className="tb-offline-evidence">
                        <strong>BCD de Windows · {inspection.bcd_store_report.status} · hive REGF {inspection.bcd_store_report.registry_hive_status}</strong>
                        {inspection.bcd_store_report.file_size_bytes != null && <span>Captura: {inspection.bcd_store_report.file_size_bytes} bytes</span>}
                        {inspection.bcd_store_report.snapshot_sha256 && <code>SHA-256 de la captura · {inspection.bcd_store_report.snapshot_sha256}</code>}
                        {inspection.bcd_store_report.configuration && <div className="tb-offline-evidence">
                          <strong>Configuración BCD interpretada · {inspection.bcd_store_report.configuration.status}</strong>
                          <span>Boot Manager: {inspection.bcd_store_report.configuration.boot_manager.description || "sin descripción"}</span>
                          {inspection.bcd_store_report.configuration.boot_manager.application_path && <code>Ruta del gestor: {inspection.bcd_store_report.configuration.boot_manager.application_path}</code>}
                          <span>Entrada predeterminada: {inspection.bcd_store_report.configuration.default_object_guid || "no legible"}</span>
                          <span>Orden BCD: {inspection.bcd_store_report.configuration.display_order.join(" → ") || "vacío / no legible"}</span>
                          {inspection.bcd_store_report.configuration.entries.map((entry) => <div className="tb-offline-evidence" key={entry.id}>
                            <strong>{entry.description || "Entrada sin descripción"} · {entry.state}</strong>
                            <code>{entry.id}</code>
                            {entry.application_path && <code>{entry.application_path}</code>}
                            {entry.object_type != null && <span>Tipo de objeto BCD: 0x{entry.object_type.toString(16).padStart(8, "0")}</span>}
                            {entry.device && <span>Device · partición del cargador: {entry.device.state}{entry.device.partition_scheme === "gpt" && ` · disco ${entry.device.disk_guid} · partición ${entry.device.partition_guid}`}</span>}
                            {entry.os_device && <span>OSDevice · raíz de Windows: {entry.os_device.state}{entry.os_device.partition_scheme === "gpt" && ` · disco ${entry.os_device.disk_guid} · partición ${entry.os_device.partition_guid}`}</span>}
                          </div>)}
                          {inspection.bcd_store_report.configuration.warnings.map((warning, warningIndex) =>
                            <span key={warning.code + warningIndex}>{warning.code}: {warning.message}</span>
                          )}
                          <p className="tb-cleanup-note">{inspection.bcd_store_report.configuration.scope_note}</p>
                          {bcdBootPartitionMapReports[inspectionKey] && <div className="tb-offline-evidence">
                            <strong>Device / OSDevice contra discos físicos · {bcdBootPartitionMapReports[inspectionKey].status}</strong>
                            <span>Discos inspeccionados: {bcdBootPartitionMapReports[inspectionKey].disks_inspected} · Enumeración: {bcdBootPartitionMapReports[inspectionKey].disk_enumeration_status}</span>
                            {bcdBootPartitionMapReports[inspectionKey].references.map((reference, referenceIndex) => <div className="tb-offline-evidence" key={reference.object_guid + reference.element_id + referenceIndex}>
                              <strong>{reference.role === "boot_application_partition" ? "Device · partición del cargador" : "OSDevice · raíz de Windows"} · {reference.status}</strong>
                              {reference.object_description && <span>{reference.object_description}</span>}
                              {reference.application_path && <code>{reference.application_path}</code>}
                              {reference.disk_guid && <code>GUID del disco BCD · {reference.disk_guid}</code>}
                              {reference.partition_guid && <code>GUID de partición BCD · {reference.partition_guid}</code>}
                              {reference.matches.map((mapped, mappedIndex) => <div key={mapped.disk_fingerprint + mapped.partition_number + mappedIndex}>
                                <span>{mapped.disk_model || "Disco físico"} · PhysicalDrive{mapped.disk_number} · {mapped.partition_scheme.toUpperCase()} · partición {mapped.partition_number}</span>
                                <span>LBA {mapped.partition_first_lba}–{mapped.partition_last_lba}</span>
                                <code>{mapped.disk_fingerprint}</code>
                              </div>)}
                            </div>)}
                            {bcdBootPartitionMapReports[inspectionKey].findings.map((finding, findingIndex) =>
                              <span key={finding.code + findingIndex}>{finding.code}: {finding.message}</span>
                            )}
                            <p className="tb-cleanup-note">{bcdBootPartitionMapReports[inspectionKey].scope_note}</p>
                          </div>}
                          {bcdBootPartitionMapErrors[inspectionKey] && <span>Error de correlación BCD: {bcdBootPartitionMapErrors[inspectionKey]}</span>}
                        </div>}
                        {inspection.bcd_store_report.findings.map((finding, findingIndex) =>
                          <span key={finding.code + findingIndex}>{finding.code}: {finding.message}</span>
                        )}
                        <p className="tb-cleanup-note">{inspection.bcd_store_report.scope_note}</p>
                      </div>}
                      {inspection.filesystem_report.findings.map((finding, findingIndex) =>
                        <span key={finding.code + findingIndex}>{finding.code}: {finding.message}</span>
                      )}
                      {inspection.findings.map((finding, findingIndex) =>
                        <span key={finding.code + findingIndex}>{finding.code}: {finding.message}</span>
                      )}
                      <p className="tb-cleanup-note">La presencia y la cadena FAT no prueban que el ejecutable sea auténtico o que el sistema pueda iniciar. Una hive REGF limpia tampoco valida los objetos y referencias del BCD. No se montó el volumen, no se ejecutaron archivos y no se modificó el medio.</p>
                    </div>}
                  </div>;
                }) : <p className="tb-cleanup-note">No hay una partición coincidente concluyente en la captura disponible.</p>}
              </article>)}
            </div> : <p className="tb-cleanup-note">Las entradas actuales no contienen una referencia directa a una partición física que pueda correlacionarse.</p>}
            {uefiBootMapReport.findings.map((finding, index) => <p className="tb-cleanup-note" key={finding.code + index}>{finding.code}: {finding.message}</p>)}
            <p className="tb-cleanup-note">Una coincidencia única confirma la correspondencia de identificadores y rangos, no la autenticidad del cargador ni una configuración BCD/GRUB arrancable. La inspección BCD solo valida la estructura REGF capturada. Las coincidencias múltiples, tablas parciales o discos no revalidados nunca se seleccionan automáticamente.</p>
          </>}
        </>}
      </section>

      <section className="tb-windows-offline-panel">
        <div className="tb-cleanup-heading">
          <div>
            <span className="tb-kicker">FIELD RESCUE · R4a-1 · DESCUBRIMIENTO LOCAL</span>
            <h3>Buscar instalaciones Windows</h3>
            <p>Úsalo desde WinRE/WinPE para localizar sistemas Windows visibles en el equipo reparado. En Windows normal, el entorno actual puede mostrar también su propia instalación. No asume C:. El descubrimiento no abre archivos; la consulta del Registro es una acción separada, limitada a nueve campos permitidos.</p>
          </div>
          <button type="button" className="tb-cleanup-button" onClick={discoverOfflineWindows} disabled={windowsOfflineBusy || windowsOfflineSelectionBusy !== null || windowsOfflineMetadataBusy || windowsOfflineEVTXBusy}>
            {windowsOfflineBusy ? "Inspeccionando volúmenes…" : "Examinar volúmenes"}
          </button>
        </div>
        <div className="tb-offline-guardrail">Descubrimiento sin leer contenidos · lectura separada de nueve campos permitidos · sin montaje, desbloqueo ni escritura de discos</div>
        {windowsOfflineError && <div className="tb-cleanup-warning" role="alert">{windowsOfflineError}</div>}
        {windowsOfflineReport && <>
          <div className="tb-cleanup-metrics">
            <div><span>Cobertura</span><strong>{windowsOfflineReport.status === "available" ? "Completa" : windowsOfflineReport.status === "partial" ? "Parcial" : windowsOfflineReport.status === "unsupported" ? "No compatible" : "No disponible"}</strong></div>
            <div><span>Volúmenes visibles</span><strong>{windowsOfflineReport.volume_count}</strong></div>
            <div><span>Instalaciones candidatas</span><strong>{windowsOfflineReport.installation_count}</strong></div>
            <div><span>Inventario limitado</span><strong>{windowsOfflineReport.truncated ? "Sí" : "No"}</strong></div>
          </div>
          {windowsOfflineReport.status === "unsupported" && <p className="tb-cleanup-note">Esta función necesita Windows o WinPE. En macOS/Linux el estado no compatible es esperado y no significa que el equipo no tenga una instalación Windows.</p>}
          {windowsOfflineReport.status === "unavailable" && <p className="tb-cleanup-note">No se pudo completar el descubrimiento. Puede haber volúmenes no expuestos, inaccesibles o protegidos por cifrado.</p>}
          {windowsOfflineReport.volumes.length > 0 && <div className="tb-offline-list">
            <div className="tb-cleanup-list-head"><strong>Volúmenes visibles</strong><span>{windowsOfflineReport.volumes.length} detectados</span></div>
            {windowsOfflineReport.volumes.map((volume) => <article className="tb-offline-volume" key={volume.volume_ref}>
              <div className="tb-offline-volume-head">
                <strong>{volume.drive_letters.length > 0 ? volume.drive_letters.join(", ") : "Sin letra asignada"}</strong>
                <span className={"tb-offline-state " + volume.inspection_status}>{volume.inspection_status === "available" ? "Inspeccionable" : volume.inspection_status === "partial" ? "Parcial" : "No accesible"}</span>
              </div>
              <div className="tb-offline-volume-meta">{volume.file_system} · {volume.root_entries_inspected} entradas raíz inspeccionadas{volume.root_entries_truncated ? " · Límite alcanzado" : ""}</div>
              <code>{volume.volume_ref}</code>
              {volume.physical_backing && <div className="tb-offline-evidence">
                <span>Relación física: {volume.physical_backing.status}</span>
                <span>Extents exactos: {volume.physical_backing.extents.filter((extent) => extent.status === "matched_unique").length} / {volume.physical_backing.extents.length}</span>
                {volume.physical_backing.extents.map((extent) => <span key={extent.index}>
                  {extent.status === "matched_unique"
                    ? "PhysicalDrive" + extent.disk_number + " · " + extent.disk_fingerprint?.slice(-12) + " · " + extent.partition_scheme?.toUpperCase() + " P" + extent.partition_number + " · LBA " + extent.partition_first_lba + "–" + extent.partition_last_lba
                    : "Extent " + (extent.index + 1) + " · sin correlación física"}
                </span>)}
                {volume.physical_backing.findings.map((finding, index) =>
                  <small key={finding.code + index}>[{finding.severity}] {finding.message}</small>)}
              </div>}
            </article>)}
          </div>}
          {windowsOfflineReport.installations.length > 0 ? <div className="tb-offline-list">
            <div className="tb-cleanup-list-head"><strong>Instalaciones Windows candidatas</strong><span>Presencia de archivos, no validación de arranque</span></div>
            {windowsOfflineReport.installations.map((item) => <article className="tb-offline-installation" key={item.id}>
              <div className="tb-offline-volume-head">
                <strong>{item.id} · {item.windows_directory}</strong>
                <span className={"tb-offline-state " + item.status}>{item.status === "probable" ? "Probable" : item.status === "candidate" ? "Candidata" : "Evidencia parcial"}</span>
              </div>
              <code>{item.volume_ref}</code>
              <div className="tb-offline-evidence">
                <span>SYSTEM: {item.system_hive_present ? "presente" : "no detectado"}</span>
                <span>SOFTWARE: {item.software_hive_present ? "presente" : "no detectado"}</span>
                <span>ntoskrnl.exe: {item.kernel_image_present ? "presente" : "no detectado"}</span>
                <span>kernel32.dll: {item.core_library_present ? "presente" : "no detectado"}</span>
              </div>
              <button type="button" className="tb-offline-select-button" onClick={() => selectOfflineWindows(item.id)} disabled={windowsOfflineSelectionBusy !== null || windowsOfflineMetadataBusy || windowsOfflineBusy || windowsOfflineEVTXBusy}>
                {windowsOfflineSelectionBusy === item.id ? "Revalidando…" : "Seleccionar esta instalación"}
              </button>
            </article>)}
          </div> : windowsOfflineReport.status !== "unsupported" && <p className="tb-cleanup-note">No se encontraron candidatos con los indicadores revisados. Esto no demuestra que no exista Windows: el volumen puede estar bloqueado, no expuesto o usar una estructura no estándar.</p>}
          {windowsOfflineSelection && <div className="tb-offline-selection" role="status">
            <div className="tb-offline-selection-head">
              <strong>{windowsOfflineSelection.selected ? "Instalación seleccionada y revalidada" : "No se pudo confirmar la selección"}</strong>
              <span className={"tb-offline-state " + windowsOfflineSelection.status}>{windowsOfflineSelection.selected ? "Presente en el inventario actual" : "Requiere nuevo descubrimiento"}</span>
            </div>
            {windowsOfflineSelection.selected && <>
              <p>{windowsOfflineSelection.installation.windows_directory} · {windowsOfflineSelection.volume.file_system} · {windowsOfflineSelection.volume.drive_letters.length ? windowsOfflineSelection.volume.drive_letters.join(", ") : "Sin letra asignada"}</p>
              <code>{windowsOfflineSelection.selection_id}</code>
              <p className="tb-cleanup-note">Antes de capturar ambas hives, SOPTRAZ vuelve a enumerar los volúmenes y revalida el mismo ID seleccionado. Si el candidato cambió o dejó de estar disponible, no abre los archivos.</p>
              <button type="button" className="tb-offline-select-button" onClick={readOfflineWindowsMetadata} disabled={windowsOfflineMetadataBusy || windowsOfflineSelectionBusy !== null || windowsOfflineBusy || windowsOfflineEVTXBusy}>
                {windowsOfflineMetadataBusy ? "Leyendo metadatos autorizados…" : "Leer versión y metadatos permitidos"}
              </button>
            </>}
            {windowsOfflineSelection.warnings.map((warning) => <p className="tb-cleanup-note" key={warning.code}>{warning.message}</p>)}
            <p className="tb-cleanup-privacy">{windowsOfflineSelection.scope_note}</p>
            <div className="tb-cleanup-locked">Cambios aplicados: no · Escrituras de disco: no · Herramientas ejecutadas: no</div>
            {windowsOfflineMetadataError && <div className="tb-cleanup-warning" role="alert">{windowsOfflineMetadataError}</div>}
            {windowsOfflineMetadata && <section className="tb-offline-metadata" aria-label="Metadatos permitidos del Registro offline">
              <div className="tb-cleanup-list-head"><strong>Metadatos de la instalación</strong><span>Estado global: {windowsOfflineMetadata.status}</span></div>
              {[windowsOfflineMetadata.software, windowsOfflineMetadata.system].map((hive) => <article className="tb-offline-installation" key={hive.hive}>
                <div className="tb-offline-volume-head">
                  <strong>{hive.hive}</strong>
                  <span className={"tb-offline-state " + hive.status}>{hive.status}</span>
                </div>
                <div className="tb-offline-evidence">
                  <span>Validación estructural: {hive.structural_status}</span>
                  <span>Tamaño capturado: {bytesLabel(hive.snapshot_size_bytes)}</span>
                  {hive.snapshot_sha256 && <span>SHA-256: {hive.snapshot_sha256}</span>}
                </div>
                <div className="tb-offline-metadata-fields">
                  {hive.fields.map((field) => <div className="tb-offline-metadata-field" key={field.name}>
                    <span>{registryFieldLabel(field.name)}</span><strong>{registryFieldValue(field)}</strong><small>{field.name} · {field.state} · {field.expected_type}</small>
                  </div>)}
                </div>
              </article>)}
              {windowsOfflineMetadata.warnings.map((warning, index) => <p className="tb-cleanup-note" key={warning.code + index}>{warning.message}</p>)}
              <p className="tb-cleanup-privacy">{windowsOfflineMetadata.scope_note}</p>
              <div className="tb-cleanup-locked">Cambios aplicados: no · Escrituras de disco: no · Herramientas ejecutadas: no</div>
            </section>}
            <section className="tb-offline-evtx" aria-label="Comprobación de registros de eventos offline">
              <div className="tb-offline-evtx-heading">
                <div>
                  <strong>Analizar registros de eventos offline</strong>
                  <p>Revalida la instalación, crea una copia temporal privada y analiza una muestra acotada de eventos recientes. Presenta cronología normalizada de arranque, apagados, BugCheck, servicios, almacenamiento, NTFS/PnP y fallos de aplicaciones.</p>
                </div>
                <span>R4b · análisis inicial</span>
              </div>
              <div className="tb-offline-evtx-controls">
                <label>
                  <span>Registro permitido</span>
                  <select
                    value={windowsOfflineEVTXChannel}
                    onChange={(event) => {
                      setWindowsOfflineEVTXChannel(event.target.value as "System" | "Application");
                      setWindowsOfflineEVTXReport(null);
                      setWindowsOfflineEVTXError(null);
                    }}
                    disabled={windowsOfflineEVTXBusy || windowsOfflineMetadataBusy}
                  >
                    <option value="System">System.evtx · sistema y arranque</option>
                    <option value="Application">Application.evtx · aplicaciones</option>
                  </select>
                </label>
                <button
                  type="button"
                  className="tb-offline-select-button"
                  onClick={probeOfflineWindowsEVTX}
                  disabled={windowsOfflineEVTXBusy || windowsOfflineMetadataBusy || windowsOfflineSelectionBusy !== null || windowsOfflineBusy}
                >
                  {windowsOfflineEVTXBusy ? "Copiando y analizando…" : "Analizar registro offline"}
                </button>
              </div>
              <p className="tb-offline-evtx-privacy">Solo admite System.evtx y Application.evtx. No conserva XML bruto, mensajes localizados, usuarios, rutas ni líneas de comandos. La muestra se limita a 128 eventos recientes / 8 MiB; una muestra sin coincidencias no demuestra que Windows esté sano. El volumen Windows seleccionado permanece sin escrituras; el staging temporal puede escribir en otro volumen lógico, no necesariamente en otro disco físico.</p>
              {windowsOfflineEVTXError && <div className="tb-cleanup-warning" role="alert">{windowsOfflineEVTXError}</div>}
              {windowsOfflineEVTXReport && <div className="tb-offline-evtx-result" aria-live="polite">
                <div className="tb-offline-volume-head">
                  <strong>{windowsOfflineEVTXReport.status === "available" ? "Muestra de eventos analizada" : windowsOfflineEVTXReport.status === "partial" ? "Resultado parcial" : windowsOfflineEVTXReport.status === "unsupported" ? "Función no compatible" : "No se pudo comprobar el registro"}</strong>
                  <span className={"tb-offline-state " + windowsOfflineEVTXReport.status}>{windowsOfflineEVTXReport.status}</span>
                </div>
                {windowsOfflineEVTXReport.staged_file.file_size_bytes > 0 && <div className="tb-offline-evtx-evidence">
                  <span>Archivo: {windowsOfflineEVTXReport.staged_file.source_file_name}</span>
                  <span>Tamaño de copia: {bytesLabel(windowsOfflineEVTXReport.staged_file.file_size_bytes)}</span>
                  <span>SHA-256: {windowsOfflineEVTXReport.staged_file.snapshot_sha256}</span>
                </div>}
                <div className="tb-offline-evtx-stages">
                  <span>API Event Log: {windowsOfflineEVTXReport.probe.api_available ? "disponible" : "no confirmada"}</span>
                  <span>EvtQueryFilePath: {windowsOfflineEVTXReport.probe.query_succeeded ? "correcto" : "no completado"}</span>
                  <span>Muestra: {windowsOfflineEVTXReport.probe.query_completed ? "finalizada" : "incompleta"}</span>
                  <span>Eventos revisados: {windowsOfflineEVTXReport.probe.events_inspected}</span>
                  <span>Eventos relevantes: {windowsOfflineEVTXReport.probe.events_matched}</span>
                  <span>Eventos omitidos por formato: {windowsOfflineEVTXReport.probe.parse_failures}</span>
                  <span>Límite alcanzado: {windowsOfflineEVTXReport.probe.truncated ? "sí" : "no"}</span>
                  <span>Cierre de handles: {windowsOfflineEVTXReport.probe.event_closed && windowsOfflineEVTXReport.probe.query_closed ? "correcto" : "revisar"}</span>
                </div>
                <div className="tb-offline-evtx-analysis-state">
                  {windowsOfflineEVTXReport.probe.analysis_status === "no_events"
                    ? "El registro no devolvió eventos en la consulta."
                    : windowsOfflineEVTXReport.probe.analysis_status === "no_matching_events"
                      ? "La muestra se leyó, pero no contiene eventos de la lista de diagnóstico."
                      : windowsOfflineEVTXReport.probe.analysis_status === "partial"
                        ? "Análisis parcial: se alcanzó un límite o hubo eventos no interpretables."
                        : windowsOfflineEVTXReport.probe.analysis_status === "available"
                          ? "Se encontraron eventos de diagnóstico dentro de la muestra."
                          : "El análisis no se completó."}
                  <small>La ausencia de coincidencias no equivale a ausencia de fallos.</small>
                </div>
                {windowsOfflineEVTXReport.probe.events.length > 0 && <div className="tb-offline-evtx-events">
                  <div className="tb-offline-evtx-events-heading"><strong>Eventos normalizados</strong><span>Más recientes primero</span></div>
                  {windowsOfflineEVTXReport.probe.events.map((event, index) => <article className="tb-offline-evtx-event" key={event.record_id + ":" + event.event_id + ":" + index}>
                    <div className="tb-offline-evtx-event-meta">
                      <time>{event.timestamp ? new Date(event.timestamp).toLocaleString("es-AR") : "Fecha no disponible"}</time>
                      <span>{event.level}</span>
                    </div>
                    <strong>{event.category.replace(/_/g, " ")}</strong>
                    <small>{event.provider} · ID {event.event_id}{event.record_id ? " · registro " + event.record_id : ""}{event.bugcheck_code ? " · BugCheck " + event.bugcheck_code : ""}</small>
                  </article>)}
                </div>}
                {windowsOfflineEVTXReport.warnings.map((warning, index) => <p className="tb-cleanup-note" key={warning.code + index}>{warning.message}</p>)}
                <p className="tb-cleanup-privacy">{windowsOfflineEVTXReport.scope_note}</p>
                <div className="tb-cleanup-locked">
                  Escrituras temporales habilitadas: {windowsOfflineEVTXReport.disk_writes_enabled ? "sí" : "no"} · Copia temporal creada: {windowsOfflineEVTXReport.staging_copy_created ? "sí" : "no"} · Escrituras en volumen Windows: {windowsOfflineEVTXReport.source_volume_writes_enabled ? "habilitadas" : "deshabilitadas"} · Cambios aplicados: no
                </div>
              </div>}
            </section>
          </div>}
          {windowsOfflineReport.warnings.map((warning) => <p className="tb-cleanup-note" key={warning.code}>{warning.message}</p>)}
          <p className="tb-cleanup-privacy">{windowsOfflineReport.scope_note} {windowsOfflineReport.privacy_notice}</p>
          <div className="tb-cleanup-locked">Cambios aplicados: no · Escrituras de disco: no · Herramientas ejecutadas: no</div>
        </>}
      </section>
      <section className="tb-migration-plan-panel">
        <div className="tb-cleanup-heading">
          <div>
            <span className="tb-kicker">FIELD RESCUE · RESTAURACIÓN</span>
            <h3>Verificar bundle y preparar la migración</h3>
            <p>Seleccioná la carpeta del bundle guardado en otro disco. SOPTRAZ vuelve a verificar el manifiesto, el árbol completo y el SHA-256 de cada archivo, y genera un plan por artefacto. Disponible en Windows; el mismo motor se utiliza desde la consola WinPE.</p>
          </div>
        </div>
        <div className="tb-migration-plan-controls">
          <label htmlFor="tb-migration-bundle-path">Ruta absoluta del bundle</label>
          <input
            id="tb-migration-bundle-path"
            type="text"
            value={migrationBundlePath}
            onChange={(event) => {
              setMigrationBundlePath(event.target.value);
              setMigrationPlanReport(null);
              setMigrationPlanError(null);
            }}
            placeholder="E:\\SOPTRAZ\\MigrationBundle"
            spellCheck={false}
            autoComplete="off"
          />
          <button type="button" className="tb-cleanup-button" onClick={buildMigrationRestorePlan} disabled={migrationPlanBusy || !migrationBundlePath.trim()}>
            {migrationPlanBusy ? "Verificando todos los archivos…" : "Verificar bundle y crear plan"}
          </button>
        </div>
        <p className="tb-cleanup-note">Esta operación es de solo lectura. No instala drivers, no ejecuta EXE/MSI y no copia datos al Windows nuevo. La compatibilidad con el hardware y el sistema destino debe validarse por separado.</p>
        {migrationPlanError && <div className="tb-cleanup-warning" role="alert">{migrationPlanError}</div>}
        {migrationPlanReport && <>
          <div className="tb-cleanup-metrics">
            <div><span>Estado</span><strong>{migrationPlanReport.status === "verified_review_required" ? "Integridad verificada" : "Bloqueado"}</strong></div>
            <div><span>Artefactos</span><strong>{migrationPlanReport.artifacts_verified}</strong></div>
            <div><span>Bytes verificados</span><strong>{bytesLabel(migrationPlanReport.bytes_verified)}</strong></div>
            <div><span>Compatibilidad</span><strong>{migrationPlanReport.target_compatibility === "not_assessed" ? "Pendiente" : migrationPlanReport.target_compatibility}</strong></div>
          </div>
          <div className="tb-migration-plan-counts">
            <span>Drivers: <strong>{migrationPlanReport.driver_files}</strong></span>
            <span>Instaladores: <strong>{migrationPlanReport.installer_files}</strong></span>
            <span>Datos: <strong>{migrationPlanReport.user_data_files}</strong></span>
            <span>Inventarios: <strong>{migrationPlanReport.inventory_reports}</strong></span>
          </div>
          <div className="tb-migration-plan-items">
            {migrationPlanReport.items.map((item) => <article className="tb-migration-plan-item" key={item.artifact_id}>
              <div className="tb-offline-volume-head">
                <strong>{item.relative_path}</strong>
                <span className="tb-offline-state">{item.disposition.replace(/_/g, " ")}</span>
              </div>
              <div className="tb-offline-evidence">
                <span>{item.category} · {bytesLabel(item.size_bytes)}</span>
                <span>Firma: {item.signature_status} · Licencia: {item.license_status}</span>
                <code>SHA-256 · {item.sha256}</code>
              </div>
              {item.blockers.map((blocker, index) => <p className="tb-cleanup-note" key={item.artifact_id + ":blocker:" + index}>Bloqueo: {blocker}</p>)}
              {item.technician_next_step && <p className="tb-cleanup-note">Siguiente paso: {item.technician_next_step}</p>}
            </article>)}
          </div>
          {migrationPlanReport.warnings.map((warning, index) => <p className="tb-cleanup-note" key={warning.code + index}>{warning.message}</p>)}
          <div className="tb-cleanup-locked">Ejecución: no · Restauración automática: no · Cambios aplicados: no</div>
        </>}
      </section>
      <section className="tb-cleanup-panel">
        <div className="tb-cleanup-heading">
          <div><span className="tb-kicker">ANÁLISIS LOCAL · SOLO LECTURA</span><h3>Inspección de archivos temporales</h3><p>Busca candidatos con más de siete días en la carpeta temporal privada admitida por el sistema. No abre su contenido ni realiza cambios.</p></div>
          <button type="button" className="tb-cleanup-button" onClick={inspectTemporaryFiles} disabled={cleanupBusy}>{cleanupBusy ? "Inspeccionando…" : "Analizar temporales"}</button>
        </div>
        {cleanupError && <div className="tb-cleanup-warning" role="alert">{cleanupError}</div>}
        {cleanupReport && <>
          <div className="tb-cleanup-metrics">
            <div><span>Estado de cobertura</span><strong>{cleanupReport.status === "available" ? "Disponible" : cleanupReport.status === "partial" ? "Parcial" : cleanupReport.status === "unsupported" ? "No soportado" : "No disponible"}</strong></div>
            <div><span>Candidatos</span><strong>{cleanupReport.candidate_count}</strong></div>
            <div><span>Tamaño medido</span><strong>{bytesLabel(cleanupReport.potential_bytes)}</strong></div>
            <div><span>Entradas inspeccionadas</span><strong>{cleanupReport.inspected_entries}</strong></div>
          </div>
          {cleanupReport.status === "unavailable" && <p className="tb-cleanup-note">Este equipo no presentó una carpeta temporal privada y local que SOPTRAZ pueda justificar. No se escanearon rutas alternativas.</p>}
          {cleanupReport.status === "partial" && <p className="tb-cleanup-note">La inspección tuvo límites, permisos insuficientes o cambios concurrentes. La lista no representa todos los archivos que podrían existir.</p>}
          <div className="tb-cleanup-roots" aria-label="Cobertura por carpeta">
            <div className="tb-cleanup-list-head"><strong>Cobertura por carpeta</strong><span>{cleanupReport.roots_inspected} inspeccionadas</span></div>
            {cleanupReport.roots.length > 0 ? cleanupReport.roots.map((root) => (
              <div className="tb-cleanup-root-row" key={root.id}>
                <div className="tb-cleanup-root-main">
                  <strong>{cleanupRootLabel(root)}</strong>
                  <small>{root.entries} entradas · {root.candidates} candidatos</small>
                </div>
                <span className={"tb-cleanup-root-status " + root.status}>{cleanupRootStatusLabel(root.status)}</span>
              </div>
            )) : <p className="tb-cleanup-root-empty">No hubo carpetas que pudieran verificarse e inspeccionarse en esta ejecución.</p>}
          </div>
          {cleanupReport.candidates.length > 0 && <div className="tb-cleanup-list">
            <div className="tb-cleanup-list-head"><strong>Archivos candidatos (ruta relativa)</strong><span>Se muestran hasta 50 de {cleanupReport.candidate_count}</span></div>
            {cleanupReport.candidates.slice(0, 50).map((item) => <div className="tb-cleanup-row" key={item.id}>
              <code>{item.relative_path}</code><span>{bytesLabel(item.size_bytes)}</span><small>{ageLabel(item.age_seconds)}</small>
            </div>)}
          </div>}
          {cleanupReport.warnings.map((warning) => <p className="tb-cleanup-note" key={warning.code}>{warning.message}</p>)}
          <p className="tb-cleanup-privacy">{cleanupReport.scope_note} {cleanupReport.privacy_note}</p>
          <div className="tb-cleanup-locked">Borrado disponible: no · Contenido de archivos leído: no · Cambios aplicados: no</div>
        </>}
      </section>
      <div className="tb-tool-grid">
        {filteredItems.map((item) => <article className="tb-tool-card" key={item.id}>
          <div className="tb-tool-card-top"><span className="tb-category">{item.category}</span><StatusPill status={item.status}/></div>
          <h3>{item.title}</h3>
          <p className="tb-tool-summary">{item.summary}</p>
          <div className="tb-tool-detail"><strong>Estado actual</strong><p>{item.current}</p></div>
          <div className="tb-tool-detail"><strong>Siguiente entregable</strong><p>{item.next}</p></div>
          {item.destination && <button type="button" className="tb-open-link" onClick={() => openDestination(item.destination)}>Abrir módulo relacionado <span aria-hidden="true">→</span></button>}
        </article>)}
        {filteredItems.length === 0 && <div className="tb-empty"><strong>No hay coincidencias</strong><p>Probá con otra palabra o seleccioná “Todas” las categorías.</p></div>}
      </div>
      <section className="tb-safety-note">
        <strong>Regla de intervención</strong>
        <p>El catálogo no ejecuta acciones. La futura limpieza mostrará elementos exactos y espacio medido antes de borrar; los drivers solo podrán venir del fabricante y con firma verificada. Cada cambio deberá registrar autorización, estado anterior, resultado y reversión viable.</p>
      </section>
    </> : <>
      <section className="tb-section-heading">
        <div><span className="tb-kicker">P3 · HERRAMIENTAS OFFLINE VERIFICADAS</span><h2>Tool Packs Field v0.1</h2><p>Las versiones y orígenes están fijados. Todavía no existe un paquete binario completo importable y usable tras reiniciar sin Internet.</p></div>
      </section>
      <div className="tb-pack-grid">
        <article className="tb-pack-card">
          <div className="tb-tool-card-top"><span className="tb-category">Inventario · consultas read-only</span><span className="tb-status partial">Versión y assets fijados</span></div>
          <h3>osquery <small>5.24.1</small></h3>
          <p>Se selecciona expresamente Apache-2.0 de la licencia dual. El primer perfil será standalone: sin daemon residente, extensiones, SQL libre ni red originada por el perfil.</p>
          <div className="tb-pack-facts"><div><span>Bytes descargados y verificados</span><strong>No acreditado</strong></div><div><span>Importado en Field</span><strong>No</strong></div><div><span>Paquete ejecutable</span><strong>No</strong></div></div>
          <div className="tb-targets"><strong>Cobertura de assets fijados</strong>{osqueryTargets.map((item) => <div key={item[0]}><span>{item[0]}</span><small>{item[1]}</small></div>)}</div>
          <p className="tb-pack-next">Falta adquirir los cinco assets oficiales, comprobar sus hashes, revisar dependencias/licencias, producir NOTICE y SBOM y crear targets TUF por plataforma.</p>
          <a href="https://github.com/osquery/osquery/releases/tag/5.24.1" target="_blank" rel="noreferrer">Release upstream fijada ↗</a>
        </article>
        <article className="tb-pack-card">
          <div className="tb-tool-card-top"><span className="tb-category">Almacenamiento · smartctl</span><span className="tb-status partial">Fuente fijada · build pendiente</span></div>
          <h3>smartmontools <small>7.5</small></h3>
          <p>Se distribuirá únicamente smartctl. La licencia es GPL-2.0-or-later; el paquete deberá contener la fuente correspondiente, avisos y las modificaciones/recetas de build aplicables.</p>
          <div className="tb-pack-facts"><div><span>Fuente, firma y clave fijadas</span><strong>Sí</strong></div><div><span>Firma sobre bytes oficiales</span><strong>Pendiente de ejecutar</strong></div><div><span>Builds Windows/macOS/Linux</span><strong>0 de 6</strong></div></div>
          <div className="tb-fingerprint"><span>Fingerprint OpenPGP fijado</span><code>0C95 77FD 2C4C FCB4 B9A5 9964 0A30 812E FF3A EFF5</code></div>
          <p className="tb-pack-next">Falta descargar y verificar fuente/firma/clave reales, construir smartctl para x64/ARM64 en los tres sistemas, auditar dependencias y emitir SBOM y paquete TUF. smartd queda excluido.</p>
          <a href="https://github.com/smartmontools/smartmontools/releases/tag/RELEASE_7_5" target="_blank" rel="noreferrer">Release upstream fijada ↗</a>
        </article>
      </div>

      <section className="tb-section">
        <div className="tb-section-heading"><div><span className="tb-kicker">PIPELINE DE DISTRIBUCIÓN</span><h2>Qué falta para que un Tool Pack sea realmente offline</h2></div></div>
        <ol className="tb-stage-list">
          <PackStage state="done" title="Fijar upstream, versión, licencia, URL y hash esperado" detail="osquery 5.24.1 y smartmontools 7.5 están declarados en upstream-lock.json; eso fija identidad esperada, no bytes adquiridos."/>
          <PackStage state="pending" title="Adquirir bytes oficiales y comparar hashes" detail="Descarga controlada en estación de build, HTTPS allowlisted, tamaño acotado y publicación no-replace."/>
          <PackStage state="pending" title="Verificar firma OpenPGP de smartmontools con fingerprint completo" detail="El verificador aislado está implementado; falta ejecutarlo contra la fuente, firma y clave oficiales realmente adquiridas."/>
          <PackStage state="pending" title="Resolver licencias, dependencias, fuente, NOTICE y SBOM" detail="Auditar el árbol real de dependencias de osquery y conservar la fuente GPL-2.0-or-later de smartmontools."/>
          <PackStage state="pending" title="Construir y probar los seis targets smartctl" detail="Windows, macOS y Linux; x64 y ARM64. Recetas, toolchains y SOURCE_DATE_EPOCH deben quedar fijados."/>
          <PackStage state="blocked" title="Importación autenticada y uso offline después de reiniciar" detail="Issue #121: definir last-known-good por clase de riesgo, recibo persistente, revalidación de bytes y aviso de frescura sin sustituir TUF por el reloj local."/>
          <PackStage state="blocked" title="Conectar perfiles al supervisor seguro" detail="M1.5 sigue sin runner habilitado; no se ejecutan herramientas externas hasta cerrar preflight, aislamiento, permisos, límites y revisión independiente."/>
        </ol>
        <div className="tb-pack-blocker"><strong>Bloqueo de seguridad vigente</strong><p>Un archivo con hash correcto no basta para ejecutarlo: el catálogo TUF debe autenticar el target, la instalación debe quedar privada y vinculada al descriptor y el supervisor debe volver a verificar identidad e integridad antes de cada lanzamiento. Hasta entonces, los packs no se presentan como instalables.</p><a href="https://github.com/JavierGrecco/SOPTRAZ/issues/121" target="_blank" rel="noreferrer">Seguimiento de importación offline segura · Issue #121 ↗</a></div>
      </section>
    </>}
    <footer className="page-footer"><span>SOPTRAZ Field · Toolbox y Tool Packs</span><span>Catálogo informativo · Sin descarga ni ejecución externa</span></footer>
  </div>;
}
