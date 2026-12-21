import { useEffect, useRef, useState } from "react";
import { diskInventoryAPI, usnJournalAPI } from "./bridge";
import type { PhysicalNTFSJournalSelection, USNJournalResponse } from "./types";
import "./usn-journal.css";

function samePhysicalSelection(
  left: PhysicalNTFSJournalSelection | null,
  right: PhysicalNTFSJournalSelection | null,
): boolean {
  return left === right || (!!left && !!right &&
    left.stable_id === right.stable_id &&
    left.partition_number === right.partition_number &&
    left.first_lba === right.first_lba &&
    left.last_lba === right.last_lba);
}

function formatDate(value?: string): string {
  if (!value) return "Sin timestamp disponible";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return "Fecha no válida";
  return new Intl.DateTimeFormat("es-AR", { dateStyle: "short", timeStyle: "medium" }).format(date);
}

function formatBytes(value: number): string {
  if (!Number.isFinite(value) || value < 0) return "—";
  const units = ["B", "KiB", "MiB", "GiB", "TiB"];
  let amount = value, unit = 0;
  while (amount >= 1024 && unit < units.length - 1) {
    amount /= 1024;
    unit++;
  }
  return amount.toFixed(unit === 0 ? 0 : 1) + " " + units[unit];
}

export default function USNJournalPanel({
  physicalSelection = null,
  onTimelineData,
}: {
  physicalSelection?: PhysicalNTFSJournalSelection | null;
  onTimelineData?: (data: USNJournalResponse | null) => void;
}) {
  const [sourcePath, setSourcePath] = useState("");
  const [offset, setOffset] = useState("0");
  const [size, setSize] = useState("");
  const [since, setSince] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [result, setResult] = useState<USNJournalResponse | null>(null);
  const [activePhysicalSelection, setActivePhysicalSelection] = useState<PhysicalNTFSJournalSelection | null>(null);
  const latestPhysicalSelection = useRef<PhysicalNTFSJournalSelection | null>(physicalSelection);
  latestPhysicalSelection.current = physicalSelection;

  useEffect(() => {
    onTimelineData?.(result);
  }, [result, onTimelineData]);

  function parseRange(value: string): number | null {
    const parsed = Number(value);
    return Number.isSafeInteger(parsed) && parsed >= 0 ? parsed : null;
  }

  useEffect(() => {
    setResult(null);
    setError(null);
  }, [
    physicalSelection?.stable_id,
    physicalSelection?.partition_number,
    physicalSelection?.first_lba,
    physicalSelection?.last_lba,
  ]);

  useEffect(() => {
    if (activePhysicalSelection && !samePhysicalSelection(activePhysicalSelection, physicalSelection)) {
      void diskInventoryAPI.CancelPhysicalDiskPartitionNTFSUSNJournalScan().catch(() => undefined);
    }
  }, [
    activePhysicalSelection,
    physicalSelection?.stable_id,
    physicalSelection?.partition_number,
    physicalSelection?.first_lba,
    physicalSelection?.last_lba,
  ]);

  async function scan() {
    const parsedOffset = parseRange(offset);
    const parsedSize = parseRange(size);
    if (!physicalSelection && (!sourcePath.trim() || parsedOffset === null || parsedSize === null || parsedSize === 0 ||
      parsedOffset + parsedSize > Number.MAX_SAFE_INTEGER)) {
      setError("Indicá una ruta accesible y un rango explícito válido (offset y tamaño en bytes).");
      return;
    }
    const scanSelection = physicalSelection;
    setActivePhysicalSelection(scanSelection);
    setBusy(true);
    setError(null);
    setResult(null);
    try {
      const next = scanSelection
        ? await diskInventoryAPI.ScanPhysicalDiskPartitionNTFSUSNJournalByIdentity(
          scanSelection!.stable_id,
          scanSelection!.partition_number,
          scanSelection!.first_lba,
          scanSelection!.last_lba,
          since ? new Date(since).toISOString() : "",
        )
        : await usnJournalAPI.ScanUSNJournal({
          source_path: sourcePath.trim(),
          offset: parsedOffset!,
          size: parsedSize!,
          since: since ? new Date(since).toISOString() : undefined,
        });
      if (samePhysicalSelection(scanSelection, latestPhysicalSelection.current)) {
        setResult(next);
      }
    } catch (cause) {
      if (samePhysicalSelection(scanSelection, latestPhysicalSelection.current)) {
        setError(cause instanceof Error ? cause.message : "No se pudo consultar el diario USN.");
      }
    } finally {
      setBusy(false);
      setActivePhysicalSelection(null);
    }
  }

  async function cancel() {
    try {
      if (activePhysicalSelection) {
        await diskInventoryAPI.CancelPhysicalDiskPartitionNTFSUSNJournalScan();
      } else {
        await usnJournalAPI.CancelUSNJournalScan();
      }
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "No se pudo cancelar la consulta.");
    }
  }

  const report = result?.report;
  const displayedEvents = result?.events.slice(-100).reverse() ?? [];

  return <section className="tb-usn-panel">
    <div className="tb-usn-heading">
      <div>
        <span className="tb-kicker">FIELD RESCUE · NTFS · SOLO LECTURA</span>
        <h3>Cronología del diario USN</h3>
        <p>Consulta cambios que todavía estén retenidos en <code>$UsnJrnl:$J</code>. No reconstruye operaciones anteriores al diario disponible.</p>
      </div>
      <div className="tb-usn-actions">
        <button type="button" className="tb-cleanup-button" onClick={scan} disabled={busy}>
          {busy ? "Leyendo diario…" : "Analizar cronología"}
        </button>
        {busy && <button type="button" className="tb-usn-cancel" onClick={cancel}>Cancelar</button>}
      </div>
    </div>
    {physicalSelection && <div className="tb-usn-note">
      Origen físico seleccionado · Partición {physicalSelection.partition_number} · LBA {physicalSelection.first_lba}–{physicalSelection.last_lba}.
      SOPTRAZ revalida identidad, geometría y tabla antes y después de la lectura; no monta ni modifica el volumen.
    </div>}
    <div className="tb-usn-form">
      {!physicalSelection && <>
        <label>Imagen o dispositivo accesible
          <input value={sourcePath} onChange={(event) => setSourcePath(event.target.value)} placeholder="/ruta/a/particion.img o dispositivo" disabled={busy}/>
        </label>
        <label>Offset de partición (bytes)
          <input inputMode="numeric" value={offset} onChange={(event) => setOffset(event.target.value)} disabled={busy}/>
        </label>
        <label>Tamaño de partición (bytes)
          <input inputMode="numeric" value={size} onChange={(event) => setSize(event.target.value)} placeholder="Tamaño exacto del volumen NTFS" disabled={busy}/>
        </label>
      </>}
      <label>Desde (opcional)
        <input type="datetime-local" value={since} onChange={(event) => setSince(event.target.value)} disabled={busy}/>
      </label>
    </div>
    {!physicalSelection && <div className="tb-usn-note">Por defecto: 16 MiB y 1.000 registros. La ruta debe ser legible por el usuario de la aplicación. El escaneo no monta ni modifica el volumen; la protección física del dispositivo no está demostrada.</div>}
    {physicalSelection && <div className="tb-usn-note">Límites de esta consulta física: 16 MiB y 1.000 registros. V4 puede carecer de timestamp. La ruta histórica no se reconstruye desde la ruta MFT actual.</div>}
    {error && <div className="tb-cleanup-warning" role="alert">{error}</div>}
    {report && <>
      <div className="tb-usn-metrics">
        <div><span>Estado</span><strong>{report.status}</strong></div>
        <div><span>Eventos emitidos</span><strong>{report.records_emitted.toLocaleString("es-AR")}</strong></div>
        <div><span>Bytes leídos</span><strong>{formatBytes(report.bytes_read)} / {formatBytes(report.max_bytes)}</strong></div>
        <div><span>Registros V4 sin hora</span><strong>{report.records_with_unknown_timestamp.toLocaleString("es-AR")}</strong></div>
        <div><span>Huecos sparse</span><strong>{formatBytes(report.sparse_bytes_skipped)}</strong></div>
        <div><span>MFT: secuencia distinta</span><strong>{report.mft_sequence_mismatches.toLocaleString("es-AR")}</strong></div>
      </div>
      {report.warnings.length > 0 && <div className="tb-usn-warnings">
        {report.warnings.map((warning) => <p key={warning.code}>[{warning.code}] {warning.message}</p>)}
      </div>}
      <div className="tb-usn-events-head">
        <strong>Eventos recientes de la muestra</strong>
        <span>Se muestran hasta 100 de {result?.events.length ?? 0}; el resto permanece en el resumen de cobertura.</span>
      </div>
      {displayedEvents.length > 0 ? <div className="tb-usn-events">
        {displayedEvents.map((event, index) => <article key={event.usn + "-" + index}>
          <div className="tb-usn-event-top">
            <strong>{event.name || "Registro sin nombre (USN V4)"}</strong>
            <span>USN {event.usn}</span>
          </div>
          <p>{formatDate(event.timestamp)} · {event.reasons.join(", ") || "Motivo no disponible"} · MFT {event.file.record_number}/{event.file.sequence_number}</p>
          {event.current_path && <code>Ruta MFT actual: {event.current_path}</code>}
          <small>Correlación actual: {event.current_mft_state} · Padre: {event.parent_mft_state}</small>
        </article>)}
      </div> : <p className="tb-cleanup-note">No se devolvieron registros para el rango o la ventana seleccionados.</p>}
      <p className="tb-usn-scope">{report.scope_note}</p>
    </>}
  </section>;
}
