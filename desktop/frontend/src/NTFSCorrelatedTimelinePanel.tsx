import { useMemo, useState } from "react";
import type {
  NTFSEvidenceReport,
  NTFSEvidenceTimelineRow,
  PhysicalNTFSJournalSelection,
} from "./types";

type TimelineFilter = "all" | "USN" | "$LogFile" | "$I30" | "MFT";

interface Props {
  physicalSelection: PhysicalNTFSJournalSelection | null;
  report: NTFSEvidenceReport | null;
  loading: boolean;
  error: string | null;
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

function sourceClass(source: string): string {
  return "tb-ntfs-source tb-ntfs-source-" + source.replace("$", "").toLowerCase();
}

function downloadReport(report: NTFSEvidenceReport) {
  const blob = new Blob([JSON.stringify(report, null, 2)], { type: "application/json" });
  const url = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = url;
  link.download = "soptraz-ntfs-evidence-" + new Date().toISOString().replace(/[:.]/g, "-") + ".json";
  document.body.appendChild(link);
  link.click();
  link.remove();
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}

function TimelineRowView({ row }: { row: NTFSEvidenceTimelineRow }) {
  const hasTimestamp = !!row.timestamp && Number.isFinite(new Date(row.timestamp).getTime());
  const relationText = row.related_sources?.length
    ? "Correlaciona por identidad MFT con " + row.related_sources.join(", ")
    : "Sin coincidencia en las otras muestras";
  const parentText = row.parent_identity
    ? " · Padre MFT " + row.parent_identity.record_number + "/" + row.parent_identity.sequence_number +
      (row.parent_related_sources?.length ? " · Padre observado en " + row.parent_related_sources.join(", ") : "")
    : "";

  return <article className="tb-ntfs-timeline-row">
    <div className="tb-ntfs-timeline-row-head">
      <strong>{row.title}</strong>
      <span className={sourceClass(row.source)}>{row.source}</span>
    </div>
    <div className="tb-ntfs-timeline-time">
      {hasTimestamp ? formatDate(row.timestamp) + " · " + (row.timestamp_source || "timestamp") : (row.order_label || "Sin timestamp comparable")}
    </div>
    {row.path && <code>{row.path}</code>}
    {row.name && !row.path && <code>{row.name}</code>}
    <p>{row.detail}</p>
    <small>
      {row.identity ? "MFT " + row.identity.record_number + "/" + row.identity.sequence_number : "Sin identidad MFT"}
      {parentText} · {relationText}
      {row.path_semantics ? " · " + row.path_semantics.replace(/_/g, " ") : ""}
    </small>
  </article>;
}

export default function NTFSCorrelatedTimelinePanel({
  physicalSelection,
  report,
  loading,
  error,
}: Props) {
  const [filter, setFilter] = useState<TimelineFilter>("all");
  const [search, setSearch] = useState("");

  const filtered = useMemo(() => {
    const query = search.trim().toLocaleLowerCase();
    return (report?.rows ?? []).filter(row => {
      if (filter !== "all" && row.source !== filter) return false;
      if (!query) return true;
      return [
        row.title,
        row.name ?? "",
        row.path ?? "",
        row.identity ? row.identity.record_number + "/" + row.identity.sequence_number : "",
        row.detail,
        row.order_label ?? "",
        (row.related_sources ?? []).join(" "),
      ].join(" ").toLocaleLowerCase().includes(query);
    });
  }, [report, filter, search]);

  const dated = filtered.filter(row => !!row.timestamp && Number.isFinite(new Date(row.timestamp).getTime()));
  const undated = filtered.filter(row => !row.timestamp || !Number.isFinite(new Date(row.timestamp).getTime()));
  const hasEvidence = !!report && (report.rows.length > 0 || report.log_transactions.length > 0);

  return <section className="tb-ntfs-timeline">
    <div className="tb-ntfs-timeline-heading">
      <div>
        <span className="tb-kicker">FIELD RESCUE · CORRELACIÓN NTFS · SOLO LECTURA</span>
        <h3>Cronología correlacionada NTFS</h3>
        <p>Vista construida por el mismo módulo Go que genera el informe CLI. Relaciona USN, $LogFile, $I30 y MFT sin inventar fechas.</p>
      </div>
      {physicalSelection && <span className="tb-ntfs-timeline-origin">
        Partición {physicalSelection.partition_number} · LBA {physicalSelection.first_lba}–{physicalSelection.last_lba}
      </span>}
    </div>
    {error && <div className="tb-cleanup-warning" role="alert">{error}</div>}
    {loading && <p className="tb-cleanup-note">Construyendo el informe común de evidencia…</p>}
    {report && <>
      <div className="tb-ntfs-timeline-metrics">
        {(["MFT", "$I30", "USN", "$LogFile"] as const).map(source => {
          const coverage = report.sources[source];
          return <span key={source}>
            {source}: {coverage?.represented_records ?? 0} visibles · {coverage?.status ?? "sin consulta"}
            {coverage?.truncated ? " · muestra limitada" : ""}
          </span>;
        })}
        <span>Filas: {filtered.length.toLocaleString("es-AR")}/{report.rows.length.toLocaleString("es-AR")}</span>
        {report.rows_omitted > 0 && <span>Omitidas por límite: {report.rows_omitted}</span>}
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
        <button type="button" className="tb-cleanup-button" onClick={() => downloadReport(report)}>
          Exportar JSON
        </button>
      </div>
      {hasEvidence ? <>
        <div className="tb-ntfs-timeline-group">
          <div className="tb-ntfs-timeline-group-head">
            <strong>Fechas observadas · USN y metadatos MFT</strong>
            <span>{dated.length}</span>
          </div>
          {dated.length === 0
            ? <p className="tb-cleanup-note">No hay timestamps válidos en las muestras cargadas.</p>
            : dated.map(row => <TimelineRowView key={row.key} row={row}/>)}
        </div>
        <div className="tb-ntfs-timeline-group">
          <div className="tb-ntfs-timeline-group-head">
            <strong>Evidencia sin timestamp comparable</strong>
            <span>{undated.length}</span>
          </div>
          <p className="tb-cleanup-note">Los LSN solo ordenan registros dentro de $LogFile; USN V4 puede carecer de hora; $I30 y observaciones MFT son snapshots o referencias, no fechas de actividad.</p>
          {undated.length === 0
            ? <p className="tb-cleanup-note">No hay evidencia adicional sin timestamp en las muestras cargadas.</p>
            : undated.map(row => <TimelineRowView key={row.key} row={row}/>)}
        </div>
      </> : <p className="tb-cleanup-note">Todavía no hay filas en las muestras recolectadas. Ejecutá las inspecciones disponibles para completar la vista.</p>}
      {report.log_transactions.length > 0 && <div className="tb-ntfs-timeline-group">
        <div className="tb-ntfs-timeline-group-head">
          <strong>Transacciones agrupadas de $LogFile</strong>
          <span>{report.log_transactions.length}</span>
        </div>
        {report.log_transactions.map(transaction => <article className="tb-ntfs-timeline-row" key={"transaction:" + transaction.id}>
          <div className="tb-ntfs-timeline-row-head">
            <strong>TX {transaction.id}</strong>
            <span className="tb-ntfs-source tb-ntfs-source-logfile">{transaction.window_state}</span>
          </div>
          <div className="tb-ntfs-timeline-time">LSN {transaction.first_lsn}–{transaction.last_lsn} · {transaction.record_count} registros</div>
          <p>{transaction.operations.join(", ") || "Sin operaciones agrupadas"}</p>
          <small>Committed: {transaction.committed ? "sí" : "no"} · Forgotten: {transaction.forgotten ? "sí" : "no"}. LSN expresa orden dentro del diario, no hora de calendario.</small>
        </article>)}
      </div>}
      <div className="tb-ntfs-timeline-caveat">
        <p>Estado del informe: <strong>{report.status}</strong> · Modo solo lectura del parser: {report.library_read_only ? "confirmado por las fuentes" : "no confirmado"} · Escrituras: {report.disk_writes_enabled ? "sí" : "no"} · Solo lectura física probada: {report.physical_read_only_proven ? "sí" : "no"} · Mutaciones: {report.mutations_applied ? "sí" : "no"}.</p>
        <p>{report.scope_note}</p>
        {report.warnings.map((warning, index) => <p key={warning.code + index}>[{warning.code}] {warning.message}</p>)}
      </div>
    </>}
    {!report && !loading && !error && <p className="tb-cleanup-note">Ejecutá el inventario NTFS y las lecturas USN/$LogFile para construir el informe correlacionado.</p>}
  </section>;
}
