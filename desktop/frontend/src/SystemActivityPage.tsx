import { useEffect, useState } from "react";
import { systemActivityAPI } from "./bridge";
import type { SystemActivityJob, SystemActivityReport } from "./types";
import "./system-activity.css";

function bytes(value?: number): string {
  if (value === undefined || !Number.isFinite(value) || value < 0) return "—";
  if (value === 0) return "0 B";
  const units = ["B", "KB", "MB", "GB", "TB", "PB"];
  const unit = Math.min(Math.floor(Math.log(value) / Math.log(1024)), units.length - 1);
  return new Intl.NumberFormat("es-AR", { maximumFractionDigits: unit >= 3 ? 1 : 0 }).format(value / Math.pow(1024, unit)) + " " + units[unit];
}
function rate(value?: number): string {
  return value === undefined || !Number.isFinite(value) ? "—" : bytes(value) + "/s";
}
function percent(value?: number): string {
  return value === undefined || !Number.isFinite(value) ? "—" : new Intl.NumberFormat("es-AR", { maximumFractionDigits: 1 }).format(value) + "%";
}
function countRate(value?: number): string {
  return value === undefined || !Number.isFinite(value) ? "—" : new Intl.NumberFormat("es-AR", { maximumFractionDigits: 1 }).format(value) + "/s";
}
function signedBytes(value?: number): string {
  if (value === undefined || !Number.isFinite(value)) return "—";
  return (value > 0 ? "+" : value < 0 ? "−" : "") + bytes(Math.abs(value));
}
function numberValue(value?: number, suffix = ""): string {
  return value === undefined || !Number.isFinite(value) ? "—" : new Intl.NumberFormat("es-AR", { maximumFractionDigits: 2 }).format(value) + suffix;
}
function dateLabel(value?: Date | string): string {
  if (!value) return "—";
  const date = value instanceof Date ? value : new Date(value);
  return Number.isNaN(date.getTime()) ? "Fecha no disponible" : new Intl.DateTimeFormat("es-AR", { dateStyle: "medium", timeStyle: "short" }).format(date);
}
function statusLabel(value?: string): string {
  const labels: Record<string, string> = {
    running: "Midiendo", completed: "Finalizado", cancelled: "Cancelado",
    ok: "Completo", partial: "Parcial", unavailable: "No disponible",
    available: "Disponible", unsupported: "No soportado",
  };
  return labels[value ?? ""] ?? "Sin datos";
}
function Metric({ title, value, detail }: { title: string; value: string; detail: string }) {
  return <article className="system-activity-metric"><span>{title}</span><strong>{value}</strong><small>{detail}</small></article>;
}
export default function SystemActivityPage({ hidden }: { hidden: boolean }) {
  const [job, setJob] = useState<SystemActivityJob | null>(null);
  const [intervalSeconds, setIntervalSeconds] = useState(3);
  const [error, setError] = useState<string | null>(null);
  const running = job?.status === "running";

  useEffect(() => {
    if (!job || job.status !== "running") return;
    let active = true;
    const timer = window.setTimeout(async () => {
      try {
        const next = await systemActivityAPI.GetSystemActivityJob(job.id);
        if (active) setJob(next);
      } catch (cause) {
        if (active) setError(cause instanceof Error ? cause.message : "No se pudo consultar el estado de la medición.");
      }
    }, 450);
    return () => { active = false; window.clearTimeout(timer); };
  }, [job]);

  async function start() {
    setError(null);
    try { setJob(await systemActivityAPI.StartSystemActivity(intervalSeconds)); }
    catch (cause) { setError(cause instanceof Error ? cause.message : "No se pudo iniciar la medición local."); }
  }
  async function cancel() {
    if (!job) return;
    try { await systemActivityAPI.CancelSystemActivity(job.id); }
    catch (cause) { setError(cause instanceof Error ? cause.message : "No se pudo cancelar la medición."); }
  }

  const report: SystemActivityReport | undefined = job?.report;
  const disks = report?.disks ?? [];
  const interfaces = report?.network_interfaces ?? [];
  const warnings = report?.warnings ?? [];

  return <div className="page-content system-activity-page" hidden={hidden}>
    <section className="page-heading">
      <div><div className="eyebrow">RENDIMIENTO LOCAL · EQUIPO</div><h1>Actividad del equipo</h1><p>Medí CPU, memoria, almacenamiento y red entre dos capturas del sistema.</p></div>
      <div className="system-activity-heading-status"><span className={"activity-status " + (running ? "is-running" : report?.collection_status ?? "idle")}>{statusLabel(running ? "running" : report?.collection_status ?? "idle")}</span><small>{report ? "Última medición: " + dateLabel(report.generated_at) : "Todavía no se ejecutó una medición"}</small></div>
    </section>

    <section className="activity-run-panel">
      <div className="activity-run-copy"><span className="activity-run-icon">SYS</span><div><strong>Medición local de solo lectura</strong><p>Se comparan dos muestras con contadores nativos del sistema. No se ejecutan comandos ni se cambia la configuración.</p></div></div>
      <div className="activity-run-controls">
        <label><span>Intervalo entre muestras</span><select value={intervalSeconds} disabled={running} onChange={(event) => setIntervalSeconds(Number(event.target.value))}><option value={1}>1 segundo</option><option value={3}>3 segundos</option><option value={5}>5 segundos</option><option value={10}>10 segundos</option><option value={30}>30 segundos</option></select></label>
        {running ? <button className="primary-button cancel-button" type="button" onClick={cancel}>Cancelar medición</button> : <button className="primary-button" type="button" onClick={start}>Medir actividad del equipo</button>}
      </div>
      <p className="activity-run-note">La duración real puede superar el intervalo por el tiempo que requieren las fuentes del sistema. Los valores no disponibles no se convierten en cero.</p>
    </section>

    {error && <div className="error-banner" role="alert"><span>{error}</span><button type="button" onClick={() => setError(null)}>Cerrar</button></div>}
    {running && <div className="progress-line"><i/><p>Tomando dos muestras y comparando sus contadores. Podés cancelar la medición.</p></div>}
    {job?.status === "cancelled" && <div className="info-banner">La medición fue cancelada. Los datos parciales se conservan con su estado explícito.</div>}

    {!report ? <section className="activity-empty"><strong>Listo para medir este equipo</strong><p>Esta vista permite relacionar el uso general de CPU y memoria con las tasas de E/S y tráfico observadas durante el mismo intervalo.</p></section> : <>
      <section className="activity-summary">
        <div><span className="activity-status">{statusLabel(report.collection_status)}</span><h2>{report.collection_status === "ok" ? "Muestras comparables" : report.collection_status === "partial" ? "Medición parcial" : "No se pudo completar la medición"}</h2><p>{numberValue(report.elapsed_seconds, " s")} reales · intervalo solicitado {report.requested_interval_seconds} s · generado {dateLabel(report.generated_at)}</p></div>
        <div className="activity-summary-flags"><span>{report.mutations_applied ? "Se registraron cambios" : "Sin modificaciones"}</span><span>{warnings.length} advertencias</span></div>
      </section>

      <section className="system-activity-metrics">
        <Metric title="CPU total" value={percent(report.cpu?.utilization_percent)} detail={"Usuario " + percent(report.cpu?.user_percent) + " · kernel " + percent(report.cpu?.system_percent) + " · espera E/S " + percent(report.cpu?.io_wait_percent)}/>
        <Metric title="RAM utilizada" value={report.memory?.available ? percent(report.memory.used_percent) : "No disponible"} detail={report.memory?.available ? bytes(report.memory.used_bytes) + " de " + bytes(report.memory.total_bytes) + " · disponible " + bytes(report.memory.available_bytes) : "La fuente no devolvió memoria válida"}/>
        <Metric title="RAM · variación" value={signedBytes(report.memory?.used_delta_bytes)} detail={"Disponible Δ " + signedBytes(report.memory?.available_delta_bytes) + (report.memory?.used_percent_delta === undefined ? "" : " · " + numberValue(report.memory.used_percent_delta, " pp"))}/>
        <Metric title="Memoria virtual" value={report.swap?.available ? percent(report.swap.used_percent) : "No disponible"} detail={report.swap?.available ? bytes(report.swap.used_bytes) + " de " + bytes(report.swap.total_bytes) + " · libre " + bytes(report.swap.free_bytes) : "Sin contadores de swap disponibles"}/>
      </section>


      <section className="system-activity-panel system-memory-pressure-panel">
        <div className="activity-panel-heading">
          <div><div className="panel-kicker">PRESIÓN REAL DE MEMORIA · PSI</div><h2>Tiempo de espera por memoria</h2>
            <p>{report.memory_pressure?.status === "available" || report.memory_pressure?.status === "partial" ? "Fuente: Linux PSI · /proc/pressure/memory" : "Señal opcional del sistema operativo"}</p>
          </div>
          <span className="activity-status">{statusLabel(report.memory_pressure?.status)}</span>
        </div>
        {(report.memory_pressure?.some || report.memory_pressure?.full) ? <div className="system-activity-metrics pressure-metrics">
          {report.memory_pressure.some && <>
            <Metric title="some · 10 s" value={percent(report.memory_pressure.some.avg10_percent)} detail="Al menos una tarea detenida"/>
            <Metric title="some · 60 s" value={percent(report.memory_pressure.some.avg60_percent)} detail="Promedio del kernel"/>
            <Metric title="some · 5 min" value={percent(report.memory_pressure.some.avg300_percent)} detail="Promedio del kernel"/>
            <Metric title="some · captura" value={percent(report.memory_pressure.some.stall_percent_of_interval)} detail={report.memory_pressure.some.stall_delta_microseconds === undefined ? "Sin delta comparable" : numberValue(report.memory_pressure.some.stall_delta_microseconds / 1000, " ms detenidos") + " durante la captura"}/>
          </>}
          {report.memory_pressure.full && <>
            <Metric title="full · 10 s" value={percent(report.memory_pressure.full.avg10_percent)} detail="Todas las tareas no inactivas detenidas"/>
            <Metric title="full · captura" value={percent(report.memory_pressure.full.stall_percent_of_interval)} detail={report.memory_pressure.full.stall_delta_microseconds === undefined ? "Sin delta comparable" : numberValue(report.memory_pressure.full.stall_delta_microseconds / 1000, " ms detenidos") + " durante la captura"}/>
          </>}
        </div> : <div className="activity-empty-inline">{report.memory_pressure?.note ?? "No hay un contador de presión de memoria disponible."}</div>}
        <div className="system-activity-scope-note">{report.memory_pressure?.note ?? "La plataforma no devolvió datos PSI."} La presión PSI mide tiempo de tareas detenidas; no es un contador de page faults, no es porcentaje de RAM ocupada y no identifica por sí sola qué proceso causó la espera.</div>
      </section>

      <section className="system-activity-panel">
        <div className="activity-panel-heading"><div><div className="panel-kicker">E/S DEL SISTEMA</div><h2>Actividad de almacenamiento</h2><p>{disks.length} objetos · alcance de contadores: {report.disk_counter_scope || "no informado"}</p></div></div>
        {disks.length === 0 ? <div className="activity-empty-inline">No hay contadores de almacenamiento disponibles para esta captura.</div> : <div className="activity-table-scroll"><table className="activity-table"><thead><tr><th>Objeto</th><th>Alcance</th><th>Lectura</th><th>Escritura</th><th>Lecturas/s</th><th>Escrituras/s</th><th>ms/op lectura</th><th>ms/op escritura</th></tr></thead><tbody>{disks.map((item, index) => <tr key={item.name + "-" + index}><td className="activity-process-name">{item.name}</td><td>{item.counter_scope}</td><td>{rate(item.read_bytes_per_second)}</td><td>{rate(item.write_bytes_per_second)}</td><td>{countRate(item.read_operations_per_second)}</td><td>{countRate(item.write_operations_per_second)}</td><td>{numberValue(item.read_time_ms_per_operation, " ms")}</td><td>{numberValue(item.write_time_ms_per_operation, " ms")}</td></tr>)}</tbody></table></div>}
        <div className="system-activity-scope-note">{report.disk_scope_note} {report.disk_timing_note}</div>
      </section>

      <section className="system-activity-panel">
        <div className="activity-panel-heading"><div><div className="panel-kicker">TRÁFICO DEL SISTEMA</div><h2>Actividad de red</h2><p>{interfaces.length} interfaces observadas</p></div></div>
        {interfaces.length === 0 ? <div className="activity-empty-inline">No hay contadores de red disponibles para esta captura.</div> : <div className="activity-table-scroll"><table className="activity-table"><thead><tr><th>Interfaz</th><th>Recepción</th><th>Envío</th><th>Paquetes RX/s</th><th>Paquetes TX/s</th><th>Errores RX/TX Δ</th><th>Descartes RX/TX Δ</th></tr></thead><tbody>{interfaces.map((item, index) => <tr key={item.name + "-" + index}><td className="activity-process-name">{item.name}</td><td>{rate(item.receive_bytes_per_second)}</td><td>{rate(item.send_bytes_per_second)}</td><td>{countRate(item.receive_packets_per_second)}</td><td>{countRate(item.send_packets_per_second)}</td><td>{item.receive_errors_delta ?? "—"} / {item.send_errors_delta ?? "—"}</td><td>{item.receive_drops_delta ?? "—"} / {item.send_drops_delta ?? "—"}</td></tr>)}</tbody></table></div>}
        <div className="system-activity-scope-note">{report.network_scope_note}</div>
      </section>

      {warnings.length > 0 && <section className="activity-warning-panel"><h2>Advertencias de la captura</h2>{warnings.map((item, index) => <div key={item.source + "-" + item.code + "-" + index}><strong>{item.source} · {item.code} · {item.count}</strong><p>{item.message}</p></div>)}</section>}
      <section className="activity-scope-panel"><strong>Cómo interpretar los valores</strong><p>{report.interpretation_note}</p><p>{report.privacy_notice}</p><p>Los nombres de dispositivos e interfaces son etiquetas locales. Las tasas por fila no deben sumarse como si fueran medios físicos o tráfico independiente.</p></section>
    </>}
    <footer className="page-footer"><span>SOPTRAZ Field · Actividad del equipo</span><span>Solo lectura · Sin cambios de configuración</span></footer>
  </div>;
}
