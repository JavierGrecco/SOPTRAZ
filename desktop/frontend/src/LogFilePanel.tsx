import { useEffect, useRef, useState } from "react";
import { diskInventoryAPI, logFileAPI } from "./bridge";
import type { LogFileResponse, PhysicalNTFSJournalSelection } from "./types";
import "./logfile-panel.css";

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

function formatBytes(value: number): string {
  if (!Number.isFinite(value) || value < 0) return "—";
  const units = ["B", "KiB", "MiB", "GiB"];
  let amount = value, unit = 0;
  while (amount >= 1024 && unit < units.length - 1) {
    amount /= 1024;
    unit++;
  }
  return amount.toFixed(unit === 0 ? 0 : 1) + " " + units[unit];
}

export default function LogFilePanel({
  physicalSelection = null,
  onTimelineData,
}: {
  physicalSelection?: PhysicalNTFSJournalSelection | null;
  onTimelineData?: (data: LogFileResponse | null) => void;
}) {
  const [sourcePath, setSourcePath] = useState("");
  const [offset, setOffset] = useState("0");
  const [size, setSize] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [result, setResult] = useState<LogFileResponse | null>(null);
  const [activePhysicalSelection, setActivePhysicalSelection] = useState<PhysicalNTFSJournalSelection | null>(null);
  const latestPhysicalSelection = useRef<PhysicalNTFSJournalSelection | null>(physicalSelection);
  latestPhysicalSelection.current = physicalSelection;

  useEffect(() => {
    onTimelineData?.(result);
  }, [result, onTimelineData]);

  function parseBytes(value: string): number | null {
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
      void diskInventoryAPI.CancelPhysicalDiskPartitionNTFSLogFileScan().catch(() => undefined);
    }
  }, [
    activePhysicalSelection,
    physicalSelection?.stable_id,
    physicalSelection?.partition_number,
    physicalSelection?.first_lba,
    physicalSelection?.last_lba,
  ]);

  async function scan() {
    const parsedOffset = parseBytes(offset);
    const parsedSize = parseBytes(size);
    if (!physicalSelection && (!sourcePath.trim() || parsedOffset === null || parsedSize === null ||
      parsedSize === 0 || parsedOffset + parsedSize > Number.MAX_SAFE_INTEGER)) {
      setError("Indicá una ruta accesible y un rango explícito válido en bytes.");
      return;
    }
    const scanSelection = physicalSelection;
    setActivePhysicalSelection(scanSelection);
    setBusy(true);
    setError(null);
    setResult(null);
    try {
      const next = scanSelection
        ? await diskInventoryAPI.ScanPhysicalDiskPartitionNTFSLogFileByIdentity(
          scanSelection!.stable_id,
          scanSelection!.partition_number,
          scanSelection!.first_lba,
          scanSelection!.last_lba,
        )
        : await logFileAPI.ScanLogFile({
          source_path: sourcePath.trim(),
          offset: parsedOffset!,
          size: parsedSize!,
        });
      if (samePhysicalSelection(scanSelection, latestPhysicalSelection.current)) {
        setResult(next);
      }
    } catch (cause) {
      if (samePhysicalSelection(scanSelection, latestPhysicalSelection.current)) {
        setError(cause instanceof Error ? cause.message : "No se pudo inspeccionar $LogFile.");
      }
    } finally {
      setBusy(false);
      setActivePhysicalSelection(null);
    }
  }

  async function cancel() {
    try {
      if (activePhysicalSelection) {
        await diskInventoryAPI.CancelPhysicalDiskPartitionNTFSLogFileScan();
      } else {
        await logFileAPI.CancelLogFileScan();
      }
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "No se pudo cancelar el análisis.");
    }
  }

  const report = result?.report;
  const records = result?.records.slice(-100).reverse() ?? [];
  const transactions = result?.transactions.slice(-50).reverse() ?? [];

  return <section className="tb-logfile-panel">
    <div className="tb-logfile-heading">
      <div>
        <span className="tb-kicker">FIELD RESCUE · NTFS · SOLO LECTURA</span>
        <h3>Registro transaccional $LogFile</h3>
        <p>Inspecciona operaciones de metadatos retenidas en el log circular. El LSN ordena el registro, pero no es una fecha.</p>
      </div>
      <div className="tb-logfile-actions">
        <button type="button" className="tb-cleanup-button" onClick={scan} disabled={busy}>
          {busy ? "Leyendo $LogFile…" : "Analizar $LogFile"}
        </button>
        {busy && <button type="button" className="tb-logfile-cancel" onClick={cancel}>Cancelar</button>}
      </div>
    </div>
    {physicalSelection && <div className="tb-logfile-note">
      Origen físico seleccionado · Partición {physicalSelection.partition_number} · LBA {physicalSelection.first_lba}–{physicalSelection.last_lba}.
      SOPTRAZ revalida identidad, geometría y tabla antes y después de la lectura; no monta ni modifica el volumen.
    </div>}
    {!physicalSelection && <div className="tb-logfile-form">
      <label>Imagen o dispositivo accesible
        <input value={sourcePath} onChange={(event) => setSourcePath(event.target.value)} placeholder="/ruta/a/particion.img o dispositivo" disabled={busy}/>
      </label>
      <label>Offset de partición (bytes)
        <input inputMode="numeric" value={offset} onChange={(event) => setOffset(event.target.value)} disabled={busy}/>
      </label>
      <label>Tamaño de partición (bytes)
        <input inputMode="numeric" value={size} onChange={(event) => setSize(event.target.value)} placeholder="Tamaño exacto del volumen NTFS" disabled={busy}/>
      </label>
    </div>}
    <div className="tb-logfile-note">{physicalSelection
      ? "Límites de la consulta física: 64 MiB y 2.500 registros. Requiere un área RSTR válida. LSN ordena el log, pero no es una fecha; los payloads redo/undo no se exponen."
      : "Por defecto Desktop analiza hasta 64 MiB y 2.500 registros. Requiere un área RSTR válida y el cliente NTFS. No expone payloads redo/undo, no reproduce operaciones ni demuestra protección física del dispositivo."}</div>
    {error && <div className="tb-cleanup-warning" role="alert">{error}</div>}
    {report && <>
      <div className="tb-logfile-metrics">
        <div><span>Estado</span><strong>{report.status}</strong></div>
        <div><span>Registros emitidos</span><strong>{report.records_emitted.toLocaleString("es-AR")}</strong></div>
        <div><span>$LogFile</span><strong>{formatBytes(report.log_file_bytes)}</strong></div>
        <div><span>LSN actual</span><strong>{report.current_lsn || "No disponible"}</strong></div>
        <div><span>Transacciones</span><strong>{report.transactions_grouped.toLocaleString("es-AR")}</strong></div>
        <div><span>Atributos sin resolver</span><strong>{report.attributes_unresolved.toLocaleString("es-AR")}</strong></div>
      </div>
      {report.warnings.length > 0 && <div className="tb-logfile-warnings">
        {report.warnings.map((warning) => <p key={warning.code}>[{warning.code}] {warning.message}</p>)}
      </div>}
      <div className="tb-logfile-events-head">
        <strong>Operaciones recientes de la muestra</strong>
        <span>Hasta 100 de {result?.records.length ?? 0}; payloads omitidos.</span>
      </div>
      {records.length > 0 ? <div className="tb-logfile-records">
        {records.map((record, index) => <article key={record.lsn + "-" + index}>
          <div className="tb-logfile-record-top">
            <strong>{record.redo_operation || record.record_type}</strong>
            <span>LSN {record.lsn} · TX {record.transaction_id}</span>
          </div>
          <p>Undo: {record.undo_operation || "—"} · Payload redo/undo: {record.redo_data_bytes}/{record.undo_data_bytes} bytes (no expuesto)</p>
          {record.target && <p>MFT {record.target.identity.record_number}/{record.target.identity.sequence_number} · {record.target.attribute_type}{record.target.attribute_name ? ":" + record.target.attribute_name : ""} · {record.target_mft_state}</p>}
          {record.current_path && <code>Ruta MFT actual: {record.current_path}</code>}
        </article>)}
      </div> : <p className="tb-cleanup-note">No se devolvieron registros dentro de la ventana disponible.</p>}
      <div className="tb-logfile-events-head">
        <strong>Transacciones agrupadas</strong>
        <span>Hasta 50 de {result?.transactions.length ?? 0}</span>
      </div>
      {transactions.length > 0 ? <div className="tb-logfile-transactions">
        {transactions.map((transaction, index) => <article key={transaction.id + "-" + transaction.first_lsn + "-" + index}>
          <div className="tb-logfile-record-top">
            <strong>TX {transaction.id}</strong>
            <span>{transaction.window_state}</span>
          </div>
          <p>LSN {transaction.first_lsn}–{transaction.last_lsn} · {transaction.record_count} registros</p>
          <small>{transaction.operations.join(", ") || "Sin operaciones interpretadas"}</small>
        </article>)}
      </div> : <p className="tb-cleanup-note">No se identificaron grupos de transacciones.</p>}
      <p className="tb-logfile-scope">{report.scope_note}</p>
    </>}
  </section>;
}
