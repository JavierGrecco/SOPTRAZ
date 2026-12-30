import { useEffect, useState } from "react";
import { processActivityAPI } from "./bridge";
import type { ProcessActivityItem, ProcessActivityJob, ProcessActivityReport } from "./types";
import "./process-activity.css";

function bytes(value?: number | null): string {
  if (value === undefined || value === null || !Number.isFinite(value) || value < 0) return "—";
  if (value === 0) return "0 B";
  const units = ["B", "KB", "MB", "GB", "TB", "PB"];
  const unit = Math.min(Math.floor(Math.log(value) / Math.log(1024)), units.length - 1);
  return new Intl.NumberFormat("es-AR", { maximumFractionDigits: unit >= 3 ? 1 : 0 }).format(value / Math.pow(1024, unit)) + " " + units[unit];
}
function rate(value?: number): string {
  return value === undefined || !Number.isFinite(value) ? "—" : bytes(value) + "/s";
}
function percentage(value?: number): string {
  return value === undefined || !Number.isFinite(value) ? "—" : new Intl.NumberFormat("es-AR", { maximumFractionDigits: 1 }).format(value) + "%";
}
function signedBytes(value?: number): string {
  if (value === undefined || !Number.isFinite(value)) return "—";
  return (value > 0 ? "+" : value < 0 ? "−" : "") + bytes(Math.abs(value));
}
function dateLabel(value?: Date | string): string {
  if (!value) return "—";
  const date = value instanceof Date ? value : new Date(value);
  return Number.isNaN(date.getTime()) ? "Fecha no disponible" : new Intl.DateTimeFormat("es-AR", { dateStyle: "medium", timeStyle: "short" }).format(date);
}
function statusLabel(value?: string): string {
  const labels: Record<string, string> = {
    idle: "Sin medición", running: "Midiendo", completed: "Finalizado", cancelled: "Cancelado",
    ok: "Completo", partial: "Parcial", unavailable: "No disponible", unsupported: "No compatible en esta plataforma",
    observed_in_both: "Presente en ambas capturas",
    started_during_interval: "Iniciado durante la medición",
    finished_during_interval: "Finalizado durante la medición",
  };
  return labels[value ?? ""] ?? "Desconocido";
}
function ioValues(item: ProcessActivityItem) {
  if (item.disk_io_read_bytes_per_second !== undefined || item.disk_io_write_bytes_per_second !== undefined) {
    return { read: item.disk_io_read_bytes_per_second, write: item.disk_io_write_bytes_per_second, scope: "Disco" };
  }
  if (item.process_io_read_bytes_per_second !== undefined || item.process_io_write_bytes_per_second !== undefined) {
    return { read: item.process_io_read_bytes_per_second, write: item.process_io_write_bytes_per_second, scope: "Proceso" };
  }
  return { read: undefined, write: undefined, scope: "No disponible" };
}
function Metric({ title, value, detail }: { title: string; value: string; detail: string }) {
  return <article className="activity-metric"><span>{title}</span><strong>{value}</strong><small>{detail}</small></article>;
}
export default function ProcessActivityPage({ hidden }: { hidden: boolean }) {
  const [job, setJob] = useState<ProcessActivityJob | null>(null);
  const [intervalSeconds, setIntervalSeconds] = useState(3);
  const [limit, setLimit] = useState(25);
  const [error, setError] = useState<string | null>(null);
  const running = job?.status === "running";

  useEffect(() => {
    if (!job || job.status !== "running") return;
    let active = true;
    const timer = window.setTimeout(async () => {
      try {
        const next = await processActivityAPI.GetProcessActivityJob(job.id);
        if (active) setJob(next);
      } catch (cause) {
        if (active) setError(cause instanceof Error ? cause.message : "No se pudo consultar el estado de la medición.");
      }
    }, 450);
    return () => { active = false; window.clearTimeout(timer); };
  }, [job]);

  async function start() {
    setError(null);
    try { setJob(await processActivityAPI.StartProcessActivity(intervalSeconds, limit)); }
    catch (cause) { setError(cause instanceof Error ? cause.message : "No se pudo iniciar la medición local."); }
  }
  async function cancel() {
    if (!job) return;
    try { await processActivityAPI.CancelProcessActivity(job.id); }
    catch (cause) { setError(cause instanceof Error ? cause.message : "No se pudo cancelar la medición."); }
  }

  const report: ProcessActivityReport | undefined = job?.report;
  const processes = report?.processes ?? [];
  const warnings = report?.warnings ?? [];

  return <div className="page-content activity-page" hidden={hidden}>
    <section className="page-heading">
      <div><div className="eyebrow">RENDIMIENTO LOCAL · PROCESOS</div><h1>Actividad de procesos</h1><p>Compará dos capturas para observar CPU, memoria residente y transferencia de datos por proceso.</p></div>
      <div className="activity-heading-status"><span className={"activity-status " + (running ? "is-running" : report?.collection_status ?? "idle")}>{statusLabel(running ? "running" : report?.collection_status ?? "idle")}</span><small>{report ? "Última medición: " + dateLabel(report.generated_at) : "Todavía no se ejecutó una medición"}</small></div>
    </section>
    <section className="activity-run-panel">
      <div className="activity-run-copy"><span className="activity-run-icon">CPU</span><div><strong>Medición local de solo lectura</strong><p>El núcleo toma dos muestras separadas por el intervalo elegido. No termina procesos ni cambia prioridades.</p></div></div>
      <div className="activity-run-controls">
        <label><span>Intervalo</span><select value={intervalSeconds} disabled={running} onChange={(event) => setIntervalSeconds(Number(event.target.value))}><option value={1}>1 segundo</option><option value={3}>3 segundos</option><option value={5}>5 segundos</option><option value={10}>10 segundos</option></select></label>
        <label><span>Máximo de procesos</span><select value={limit} disabled={running} onChange={(event) => setLimit(Number(event.target.value))}><option value={25}>25 procesos</option><option value={50}>50 procesos</option><option value={100}>100 procesos</option></select></label>
        {running ? <button className="primary-button cancel-button" type="button" onClick={cancel}>Cancelar medición</button> : <button className="primary-button" type="button" onClick={start}>Medir actividad</button>}
      </div>
      <p className="activity-run-note">Se inspeccionan como máximo 1.024 procesos por captura. El tiempo real puede superar el intervalo configurado por el trabajo de enumeración.</p>
    </section>
    {error && <div className="error-banner" role="alert"><span>{error}</span><button type="button" onClick={() => setError(null)}>Cerrar</button></div>}
    {running && <div className="progress-line"><i/><p>Tomando y comparando las muestras. Podés cancelar la tarea; el resultado quedará identificado como parcial.</p></div>}
    {job?.status === "cancelled" && <div className="info-banner">La medición fue cancelada. Los datos parciales se conservan con estado explícito.</div>}
    {!report ? <section className="activity-empty"><strong>Listo para medir este equipo</strong><p>Usá esta vista cuando necesites identificar qué procesos acumulan actividad durante un intervalo, sin leer sus argumentos, rutas ejecutables ni variables de entorno.</p></section> : <>
      <section className="activity-summary">
        <div><span className="activity-status">{statusLabel(report.collection_status)}</span><h2>{report.collection_status === "ok" ? "Muestras comparables" : report.collection_status === "partial" ? "Medición parcial" : "No se pudo completar la medición"}</h2><p>{report.elapsed_seconds.toFixed(2)} s reales · {report.logical_cpu_count} CPU lógicas · intervalo solicitado {report.requested_interval_seconds} s</p></div>
        <div className="activity-summary-flags"><span>{report.mutations_applied ? "Se registraron cambios" : "Sin modificaciones"}</span><span>{report.truncated ? "Muestra limitada" : "Sin truncamiento informado"}</span></div>
      </section>
      <section className="activity-metrics">
        <Metric title="Procesos · primera muestra" value={String(report.first_process_count)} detail={report.first_inspected_count + " inspeccionados"}/>
        <Metric title="Procesos · segunda muestra" value={String(report.second_process_count)} detail={report.second_inspected_count + " inspeccionados"}/>
        <Metric title="Iniciados en intervalo" value={String(report.started_process_count)} detail="No se infiere CPU para procesos nuevos"/>
        <Metric title="Finalizados en intervalo" value={String(report.finished_process_count)} detail="No se infiere CPU para procesos finalizados"/>
      </section>
      <section className="activity-table-panel">
        <div className="activity-panel-heading"><div><div className="panel-kicker">DETALLE POR PROCESO</div><h2>Actividad observada</h2><p>{report.returned_count} filas · límite configurado {report.limit}</p></div><span>{report.pid_reuse_count} PID reutilizados</span></div>
        {processes.length === 0 ? <div className="activity-empty-inline">No hay procesos comparables para mostrar. Revisá el estado de recolección y las advertencias.</div> : <div className="activity-table-scroll">
          <table className="activity-table"><thead><tr><th>PID</th><th>Proceso</th><th>CPU total</th><th>RAM residente</th><th>Δ RAM</th><th>Lectura</th><th>Escritura</th><th>Fuente E/S</th><th>Estado</th></tr></thead>
            <tbody>{processes.map((item, index) => {
              const io = ioValues(item);
              return <tr key={item.pid + "-" + index}><td className="activity-pid">{item.pid}</td><td className="activity-process-name">{item.name || "Nombre no disponible"}</td><td>{percentage(item.cpu_percent_total_capacity)}</td><td>{bytes(item.rss_bytes)}</td><td>{signedBytes(item.rss_delta_bytes)}</td><td>{rate(io.read)}</td><td>{rate(io.write)}</td><td>{io.scope}</td><td>{statusLabel(item.interval_state)}</td></tr>;
            })}</tbody>
          </table>
        </div>}
        {report.truncated && <div className="activity-inline-warning">La fuente o el límite redujeron la muestra. No se muestran necesariamente todos los procesos.</div>}
      </section>
      {report.gpu_activity && <section className="activity-gpu-panel">
        <div className="activity-panel-heading"><div><div className="panel-kicker">GRÁFICOS · ACTIVIDAD POR PROCESO</div><h2>Actividad GPU</h2><p>{statusLabel(report.gpu_activity.collection_status)} · {report.gpu_activity.source === "windows_pdh_gpu_engine" ? "PDH GPU Engine · " + (report.gpu_activity.returned_instances ?? 0) + "/" + (report.gpu_activity.enumerated_instances ?? 0) + " instancias" : (report.gpu_activity.matched_clients ?? 0) + " clientes comparables · fdinfo " + (report.gpu_activity.previous_inspected_fds ?? 0) + "/" + (report.gpu_activity.current_inspected_fds ?? 0)}</p></div><span>{report.gpu_activity.previous_inspected_processes ?? 0}/{report.gpu_activity.current_inspected_processes ?? 0} procesos inspeccionados</span></div>
        {(report.gpu_activity.activities ?? []).length === 0 ? <div className="activity-empty-inline">No hay métricas GPU comparables. La ausencia de datos no significa que la GPU esté inactiva.</div> : <div className="activity-table-scroll">
          <table className="activity-table activity-gpu-table"><thead><tr><th>PID</th><th>Proceso</th><th>Adaptador</th><th>Driver / fuente</th><th>Motor</th><th>Tiempo ocupado</th><th>Actividad</th><th>Clientes</th></tr></thead>
            <tbody>{(report.gpu_activity.activities ?? []).map((item, index) => <tr key={item.pid + "-" + (item.pci_address ?? "client") + "-" + item.engine + "-" + index}><td className="activity-pid">{item.pid}</td><td className="activity-process-name">{item.name || "Nombre no disponible"}</td><td>{item.pci_address || item.adapter_id || "Adaptador no disponible"}</td><td>{item.driver}</td><td>{item.engine}</td><td>{item.busy_time_available ? new Intl.NumberFormat("es-AR", { maximumFractionDigits: 1 }).format(item.busy_nanoseconds_delta / 1e6) + " ms" : "—"}</td><td>{percentage(item.utilization_percent)}</td><td>{item.client_count}</td></tr>)}</tbody>
          </table>
        </div>}
        {(report.gpu_activity.warnings ?? []).length > 0 && <div className="activity-gpu-warnings">{(report.gpu_activity.warnings ?? []).map((item, index) => <p key={item.code + "-" + index}><strong>{item.code} · {item.count}</strong> — {item.message}</p>)}</div>}
        <p className="activity-gpu-scope">{report.gpu_activity.scope_note}</p>
      </section>}
      {warnings.length > 0 && <section className="activity-warning-panel"><h2>Advertencias de la captura</h2>{warnings.map((item, index) => <div key={item.code + "-" + index}><strong>{item.code} · {item.count}</strong><p>{item.message}</p></div>)}</section>}
      <section className="activity-scope-panel"><strong>Cómo interpretar los valores</strong><p>CPU está normalizada contra la capacidad lógica total del equipo: un núcleo ocupado al 100% en una máquina de 8 CPU lógicas equivale aproximadamente al 12,5%. La E/S conserva su alcance: Windows informa transferencias del proceso, Linux puede informar E/S general y de disco, y macOS expone E/S de disco. No son métricas intercambiables ni identifican por sí solas un disco físico.</p><p>{report.privacy_notice} {report.scope_note}</p></section>
    </>}
    <footer className="page-footer"><span>SOPTRAZ Field · Actividad de procesos</span><span>Solo lectura · Sin terminación ni cambios de prioridad</span></footer>
  </div>;
}
