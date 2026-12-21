import { useMemo, useState } from "react";
import type {
  LogFileResponse,
  PhysicalNTFSIndexEvidence,
  PhysicalNTFSJournalSelection,
  PhysicalNTFSScanEntry,
  USNJournalResponse,
} from "./types";

type TimelineSource = "USN" | "$LogFile" | "$I30" | "MFT";
type TimelineFilter = "all" | TimelineSource;

interface TimelineRow {
  key: string;
  source: TimelineSource;
  title: string;
  timestamp?: string;
  identity?: string;
  path?: string;
  orderLabel?: string;
  detail: string;
  correlation: string[];
  temporalLabel: string;
  sourceOrder: number;
}

interface Props {
  physicalSelection: PhysicalNTFSJournalSelection | null;
  usnData: USNJournalResponse | null;
  logData: LogFileResponse | null;
  mftEntries: PhysicalNTFSScanEntry[];
  indexEntries: PhysicalNTFSIndexEvidence[];
  mftStatus: string;
  mftTruncated: boolean;
  indexTruncated: boolean;
}

function identityKey(recordNumber: number, sequenceNumber: number): string {
  return recordNumber + "/" + sequenceNumber;
}

function formatDate(value?: string): string {
  if (!value) return "Sin timestamp disponible";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return "Timestamp no interpretable";
  return new Intl.DateTimeFormat("es-AR", {
    dateStyle: "medium",
    timeStyle: "medium",
  }).format(date);
}

function formatBytes(value?: number): string {
  if (value === undefined || !Number.isFinite(value) || value < 0) return "Tamaño no disponible";
  const units = ["B", "KiB", "MiB", "GiB", "TiB"];
  let amount = value;
  let unit = 0;
  while (amount >= 1024 && unit < units.length - 1) {
    amount /= 1024;
    unit++;
  }
  return amount.toFixed(unit === 0 ? 0 : 1) + " " + units[unit];
}

function correlateLabel(source: TimelineSource, key?: string, relations?: Map<string, Set<string>>): string[] {
  if (!key || !relations) return [];
  const found = relations.get(key);
  if (!found) return [];
  return Array.from(found).filter(value => value !== source).sort();
}

export default function NTFSCorrelatedTimelinePanel({
  physicalSelection,
  usnData,
  logData,
  mftEntries,
  indexEntries,
  mftStatus,
  mftTruncated,
  indexTruncated,
}: Props) {
  const [filter, setFilter] = useState<TimelineFilter>("all");
  const [search, setSearch] = useState("");

  const timeline = useMemo(() => {
    const mftByIdentity = new Map<string, PhysicalNTFSScanEntry>();
    const relations = new Map<string, Set<string>>();
    const register = (key: string | undefined, source: string) => {
      if (!key) return;
      const existing = relations.get(key) ?? new Set<string>();
      existing.add(source);
      relations.set(key, existing);
    };

    for (const entry of mftEntries) {
      const key = identityKey(entry.identity.record_number, entry.identity.sequence_number);
      mftByIdentity.set(key, entry);
      register(key, "MFT");
    }
    for (const event of usnData?.events ?? []) {
      register(identityKey(event.file.record_number, event.file.sequence_number), "USN");
      register(identityKey(event.parent.record_number, event.parent.sequence_number), "USN padre");
    }
    for (const record of logData?.records ?? []) {
      if (record.target) {
        register(identityKey(record.target.identity.record_number, record.target.identity.sequence_number), "$LogFile");
      }
    }
    for (const evidence of indexEntries) {
      register(identityKey(evidence.target.record_number, evidence.target.sequence_number), "$I30");
    }

    const rows: TimelineRow[] = [];
    let order = 0;
    for (const event of usnData?.events ?? []) {
      const key = identityKey(event.file.record_number, event.file.sequence_number);
      const mft = mftByIdentity.get(key);
      const hasTimestamp = event.timestamp_available && !!event.timestamp;
      rows.push({
        key: "usn:" + event.usn + ":" + order,
        source: "USN",
        title: event.name || "Registro USN sin nombre (versión V4 o metadatos ausentes)",
        timestamp: hasTimestamp ? event.timestamp : undefined,
        identity: key,
        path: event.current_path || mft?.path,
        orderLabel: "USN " + event.usn,
        detail: (event.reasons.join(", ") || "Motivo no disponible") +
          " · MFT actual: " + event.current_mft_state +
          " · Padre: " + event.parent_mft_state,
        correlation: correlateLabel("USN", key, relations),
        temporalLabel: hasTimestamp ? "Timestamp USN" : "USN sin hora",
        sourceOrder: order++,
      });
    }

    for (const record of logData?.records ?? []) {
      const targetKey = record.target
        ? identityKey(record.target.identity.record_number, record.target.identity.sequence_number)
        : undefined;
      const mft = targetKey ? mftByIdentity.get(targetKey) : undefined;
      rows.push({
        key: "log:" + record.lsn + ":" + order,
        source: "$LogFile",
        title: record.redo_operation || record.record_type || "Registro de log",
        identity: targetKey,
        path: record.current_path || mft?.path,
        orderLabel: "LSN " + record.lsn + " · TX " + record.transaction_id,
        detail: "Undo: " + (record.undo_operation || "no disponible") +
          " · MFT: " + record.target_mft_state +
          " · Payload redo/undo: " + record.redo_data_bytes + "/" + record.undo_data_bytes + " bytes (no expuesto)",
        correlation: correlateLabel("$LogFile", targetKey, relations),
        temporalLabel: "Orden LSN · sin fecha",
        sourceOrder: order++,
      });
    }

    for (const evidence of indexEntries) {
      const key = identityKey(evidence.target.record_number, evidence.target.sequence_number);
      rows.push({
        key: "i30:" + evidence.source + ":" + key + ":" + order,
        source: "$I30",
        title: evidence.name,
        identity: key,
        path: (evidence.directory_path === "/" ? "/" : evidence.directory_path + "/") + evidence.name,
        orderLabel: evidence.source,
        detail: (evidence.residual ? "Entrada residual/slack" : "Entrada observada en índice") +
          " · Estado MFT: " + evidence.mft_state +
          " · Tipo: " + evidence.target_type +
          " · Padre coincidente: " + (evidence.parent_matches_directory ? "sí" : "no"),
        correlation: correlateLabel("$I30", key, relations),
        temporalLabel: evidence.residual ? "Evidencia residual · sin fecha" : "Índice actual · sin fecha",
        sourceOrder: order++,
      });
    }

    for (const entry of mftEntries) {
      const key = identityKey(entry.identity.record_number, entry.identity.sequence_number);
      const title = entry.name || entry.path.split("/").filter(Boolean).pop() || entry.path;
      const state = (entry.deleted ? "Slot inactivo/candidato eliminado: solo metadatos" : "Registro activo") +
        " · Tipo: " + entry.type + " · " + formatBytes(entry.size_bytes);
      const timestamps: Array<[string, string | undefined]> = [
        ["creación", entry.created_at],
        ["modificación", entry.modified_at],
        ["cambio del registro", entry.mft_changed_at],
        ["acceso", entry.accessed_at],
      ];
      let hasMFTTimestamp = false;
      for (const [field, timestamp] of timestamps) {
        if (!timestamp || !Number.isFinite(new Date(timestamp).getTime())) continue;
        hasMFTTimestamp = true;
        rows.push({
          key: "mft:" + key + ":standard-information:" + field,
          source: "MFT",
          title: title + " · $STANDARD_INFORMATION · " + field,
          timestamp,
          identity: key,
          path: entry.path,
          detail: state + " · Timestamp de $STANDARD_INFORMATION (" + field + "); describe metadatos del registro MFT, no acredita por sí solo una acción humana.",
          correlation: correlateLabel("MFT", key, relations),
          temporalLabel: "Timestamp $STANDARD_INFORMATION",
          sourceOrder: order++,
        });
      }

      for (const [nameIndex, name] of (entry.names ?? []).entries()) {
        const nameTimestamps: Array<[string, string | undefined]> = [
          ["creación", name.created_at],
          ["modificación", name.modified_at],
          ["cambio del registro", name.mft_changed_at],
          ["acceso", name.accessed_at],
        ];
        for (const [field, timestamp] of nameTimestamps) {
          if (!timestamp || !Number.isFinite(new Date(timestamp).getTime())) continue;
          hasMFTTimestamp = true;
          rows.push({
            key: "mft:" + key + ":file-name:" + nameIndex + ":" + field,
            source: "MFT",
            title: (name.name || title) + " · $FILE_NAME · " + field,
            timestamp,
            identity: key,
            detail: state + " · Timestamp del enlace $FILE_NAME; namespace " + name.namespace +
              ", padre MFT " + name.parent_reference + "/" + name.parent_sequence +
              ". Puede diferir de $STANDARD_INFORMATION y no prueba por sí solo actividad humana.",
            correlation: correlateLabel("MFT", key, relations),
            temporalLabel: "Timestamp $FILE_NAME",
            sourceOrder: order++,
          });
        }
      }

      if (!hasMFTTimestamp) {
        rows.push({
          key: "mft:" + key + ":" + order,
          source: "MFT",
          title,
          identity: key,
          path: entry.path,
          detail: state,
          correlation: correlateLabel("MFT", key, relations),
          temporalLabel: "Estado MFT observado · sin fecha",
          sourceOrder: order++,
        });
      }
    }

    rows.sort((left, right) => {
      const leftTime = left.timestamp ? new Date(left.timestamp).getTime() : Number.NaN;
      const rightTime = right.timestamp ? new Date(right.timestamp).getTime() : Number.NaN;
      const leftHasTime = Number.isFinite(leftTime);
      const rightHasTime = Number.isFinite(rightTime);
      if (leftHasTime && rightHasTime) return rightTime - leftTime;
      if (leftHasTime !== rightHasTime) return leftHasTime ? -1 : 1;
      const rank = (source: TimelineSource) =>
        source === "USN" ? 0 : source === "$LogFile" ? 1 : source === "$I30" ? 2 : 3;
      return rank(left.source) - rank(right.source) || left.sourceOrder - right.sourceOrder;
    });
    return rows;
  }, [usnData, logData, mftEntries, indexEntries]);

  const filtered = useMemo(() => {
    const query = search.trim().toLocaleLowerCase();
    return timeline.filter(row => {
      if (filter !== "all" && row.source !== filter) return false;
      if (!query) return true;
      return [
        row.title,
        row.path ?? "",
        row.identity ?? "",
        row.detail,
        row.orderLabel ?? "",
        row.correlation.join(" "),
      ].join(" ").toLocaleLowerCase().includes(query);
    });
  }, [timeline, filter, search]);

  const dated = filtered.filter(row => !!row.timestamp && Number.isFinite(new Date(row.timestamp).getTime()));
  const undated = filtered.filter(row => !row.timestamp || !Number.isFinite(new Date(row.timestamp).getTime()));
  const hasEvidence = !!usnData || !!logData || mftEntries.length > 0 || indexEntries.length > 0;

  return <section className="tb-ntfs-timeline">
    <div className="tb-ntfs-timeline-heading">
      <div>
        <span className="tb-kicker">FIELD RESCUE · CORRELACIÓN NTFS · SOLO LECTURA</span>
        <h3>Cronología correlacionada NTFS</h3>
        <p>Relaciona USN, $LogFile, $I30 y MFT por identidad MFT número+secuencia. No convierte LSN ni snapshots en fechas.</p>
      </div>
      {physicalSelection && <span className="tb-ntfs-timeline-origin">
        Partición {physicalSelection.partition_number} · LBA {physicalSelection.first_lba}–{physicalSelection.last_lba}
      </span>}
    </div>
    <div className="tb-ntfs-timeline-metrics">
      <span>USN: {usnData?.events.length.toLocaleString("es-AR") ?? "sin consulta"}</span>
      <span>$LogFile: {logData?.records.length.toLocaleString("es-AR") ?? "sin consulta"}</span>
      <span>$I30: {indexEntries.length.toLocaleString("es-AR")}</span>
      <span>MFT visible: {mftEntries.length.toLocaleString("es-AR")} · {mftStatus}{mftTruncated ? " · muestra truncada" : ""}</span>
      <span>$I30 visible: {indexEntries.length.toLocaleString("es-AR")}{indexTruncated ? " · muestra truncada" : ""}</span>
      <span>Filas: {filtered.length.toLocaleString("es-AR")}/{timeline.length.toLocaleString("es-AR")}</span>
    </div>
    <div className="tb-ntfs-timeline-controls">
      <label>
        Fuente
        <select value={filter} onChange={event => setFilter(event.target.value as TimelineFilter)}>
          <option value="all">Todas las fuentes</option>
          <option value="USN">USN</option>
          <option value="$LogFile">$LogFile</option>
          <option value="$I30">$I30</option>
          <option value="MFT">MFT</option>
        </select>
      </label>
      <label>
        Buscar nombre, ruta o MFT
        <input type="search" value={search} onChange={event => setSearch(event.target.value)} placeholder="Ej.: 12345, System32, archivo.txt"/>
      </label>
      <button type="button" className="tb-cleanup-button" onClick={() => { setFilter("all"); setSearch(""); }}>
        Limpiar filtros
      </button>
    </div>
    {!hasEvidence && <p className="tb-cleanup-note">Ejecutá los análisis USN y $LogFile y la inspección NTFS para construir la vista correlacionada. La vista combina resultados ya obtenidos; no dispara lecturas adicionales.</p>}
    {hasEvidence && <>
      <div className="tb-ntfs-timeline-group">
        <div className="tb-ntfs-timeline-group-head">
          <strong>Fechas observadas · USN y metadatos MFT</strong>
          <span>{dated.length}</span>
        </div>
        {dated.length === 0
          ? <p className="tb-cleanup-note">No hay timestamps válidos en los resultados cargados.</p>
          : dated.map(row => <article className="tb-ntfs-timeline-row" key={row.key}>
            <div className="tb-ntfs-timeline-row-head">
              <strong>{row.title}</strong>
              <span className={"tb-ntfs-source tb-ntfs-source-" + row.source.replace("$", "").toLowerCase()}>{row.source}</span>
            </div>
            <div className="tb-ntfs-timeline-time">{formatDate(row.timestamp)}</div>
            {row.path && <code>{row.path}</code>}
            <p>{row.detail}</p>
            <small>
              {row.identity ? "MFT " + row.identity : "Sin identidad MFT"} · {row.correlation.length
                ? "Correlaciona con " + row.correlation.join(", ")
                : "Sin coincidencia en las otras muestras"}
            </small>
          </article>)}
      </div>
      <div className="tb-ntfs-timeline-group">
        <div className="tb-ntfs-timeline-group-head">
          <strong>Evidencia sin timestamp comparable</strong>
          <span>{undated.length}</span>
        </div>
        <p className="tb-cleanup-note">Los LSN solo ordenan registros dentro de $LogFile. Los eventos USN V4 no incluyen hora; los índices $I30 no aportan timestamp. $STANDARD_INFORMATION describe el registro MFT; cada $FILE_NAME conserva tiempos asociados a un nombre/enlace. Esas dos fuentes pueden diferir normalmente: la diferencia no demuestra manipulación ni actividad del usuario.</p>
        {undated.length === 0
          ? <p className="tb-cleanup-note">No hay evidencia adicional sin timestamp en las muestras cargadas.</p>
          : undated.map(row => <article className="tb-ntfs-timeline-row" key={row.key}>
            <div className="tb-ntfs-timeline-row-head">
              <strong>{row.title}</strong>
              <span className={"tb-ntfs-source tb-ntfs-source-" + row.source.replace("$", "").toLowerCase()}>{row.source}</span>
            </div>
            <div className="tb-ntfs-timeline-time">{row.orderLabel || row.temporalLabel}</div>
            {row.path && <code>{row.path}</code>}
            <p>{row.detail}</p>
            <small>
              {row.identity ? "MFT " + row.identity : "Sin identidad MFT"} · {row.correlation.length
                ? "Correlaciona con " + row.correlation.join(", ")
                : "Sin coincidencia en las otras muestras"}
            </small>
          </article>)}
      </div>
    </>}
    {(mftTruncated || indexTruncated) && <p className="tb-ntfs-timeline-caveat">Cobertura parcial de la vista: {mftTruncated ? "la muestra MFT está limitada a 200 entradas. " : ""}{indexTruncated ? "la muestra $I30 está limitada a 200 evidencias. " : ""}Los resultados de correlación solo representan las entradas visibles, no el volumen completo.</p>}
    <p className="tb-ntfs-timeline-caveat">La correlación es por identidad MFT y secuencia observada; no prueba que dos registros describan la misma acción humana. CurrentPath es la ruta actual, no la ruta histórica. Los tiempos de $STANDARD_INFORMATION pertenecen al registro MFT; los de $FILE_NAME pertenecen a cada nombre/enlace y pueden diferir entre sí. Ambos son metadatos modificables o desactualizados, no pruebas autónomas de actividad. No se combinan valores USN y LSN como si fueran un reloj común.</p>
  </section>;
}
