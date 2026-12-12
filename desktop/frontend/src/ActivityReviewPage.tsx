import { useEffect, useState } from "react";
import { activityReviewAPI } from "./bridge";
import type { ActivityReviewJob, ActivityReviewMetricTrend, ActivityReviewObservation, ActivityReviewReport } from "./types";
import "./activity-review.css";

function percent(value: number): string {
  return new Intl.NumberFormat("es-AR", { maximumFractionDigits: 1 }).format(value) + "%";
}
function bytes(value?: number): string {
  if (value === undefined || !Number.isFinite(value) || value < 0) return "—";
  if (value === 0) return "0 B";
  const units = ["B", "KB", "MB", "GB", "TB", "PB"];
  const unit = Math.min(Math.floor(Math.log(value) / Math.log(1024)), units.length - 1);
  return new Intl.NumberFormat("es-AR", { maximumFractionDigits: unit >= 3 ? 1 : 0 }).format(value / Math.pow(1024, unit)) + " " + units[unit];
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
    comparable: "Ventanas comparables", insufficient_overlap: "Solapamiento insuficiente",
  };
  return labels[value ?? ""] ?? "Sin datos";
}
function priorityLabel(value: string): string {
  const labels: Record<string, string> = { high: "Prioridad alta", medium: "Prioridad media", low: "Seguimiento" };
  return labels[value] ?? "Revisión";
}
function ObservationCard({ item }: { item: ActivityReviewObservation }) {
  const processes = item.processes ?? [];
  return <article className={"review-observation " + item.severity}>
    <div className="review-observation-heading"><span className="review-category">{item.category}</span><span className={"review-severity " + item.severity}>{item.severity === "warning" ? "Señal a revisar" : item.severity === "review" ? "Seguimiento" : "Informativo"}</span></div>
    <h3>{item.title}</h3>
    <p className="review-evidence">{item.evidence}</p>
    <p>{item.interpretation}</p>
    {processes.length > 0 && <div className="review-processes"><strong>Procesos observados en la ventana</strong>{processes.map((process) => <div key={process.pid + "-" + process.name}>
      <span>{process.name || "Nombre no disponible"} · PID {process.pid}</span>
      <span>{process.cpu_percent !== undefined ? percent(process.cpu_percent) + " CPU" : bytes(process.rss_bytes) + " RAM"}</span>
    </div>)}</div>}
  </article>;
}

function TrendMetricCard({ label, item }: { label: string; item: ActivityReviewMetricTrend }) {
  const change = new Intl.NumberFormat("es-AR", { maximumFractionDigits: 1, signDisplay: "always" }).format(item.change_percentage_points);
  return <article className="review-trend-metric">
    <span>{label}</span>
    <strong>{percent(item.first_percent)} <i aria-hidden="true">→</i> {percent(item.latest_percent)}</strong>
    <p>Rango observado: {percent(item.minimum_percent)} a {percent(item.maximum_percent)}</p>
    <small>Variación neta: {change} puntos · {item.sample_count} capturas</small>
  </article>;
}

export default function ActivityReviewPage({ hidden }: { hidden: boolean }) {
  const [job, setJob] = useState<ActivityReviewJob | null>(null);
  const [intervalSeconds, setIntervalSeconds] = useState(3);
  const [limit, setLimit] = useState(25);
  const [error, setError] = useState<string | null>(null);
  const running = job?.status === "running";

  useEffect(() => {
    if (!job || job.status !== "running") return;
    let active = true;
    const timer = window.setTimeout(async () => {
      try {
        const next = await activityReviewAPI.GetActivityReviewJob(job.id);
        if (active) setJob(next);
      } catch (cause) {
        if (active) setError(cause instanceof Error ? cause.message : "No se pudo consultar la orientación.");
      }
    }, 450);
    return () => { active = false; window.clearTimeout(timer); };
  }, [job]);

  async function start() {
    setError(null);
    try { setJob(await activityReviewAPI.StartActivityReview(intervalSeconds, limit)); }
    catch (cause) { setError(cause instanceof Error ? cause.message : "No se pudo iniciar la revisión local."); }
  }
  async function cancel() {
    if (!job) return;
    try { await activityReviewAPI.CancelActivityReview(job.id); }
    catch (cause) { setError(cause instanceof Error ? cause.message : "No se pudo cancelar la revisión."); }
  }

  const report: ActivityReviewReport | undefined = job?.report;
  const observations = report?.observations ?? [];
  const recommendations = report?.recommendations ?? [];
  const warnings = report?.warnings ?? [];

  return <div className="page-content activity-review-page" hidden={hidden}>
    <section className="page-heading">
      <div><div className="eyebrow">ORIENTACIÓN TÉCNICA · EVIDENCIA LOCAL</div><h1>Orientación de actividad</h1><p>Compara CPU y memoria del equipo con los procesos observados durante ventanas temporales coincidentes.</p></div>
      <div className="review-heading-status"><span className={"activity-status " + (running ? "is-running" : report?.collection_status ?? "idle")}>{statusLabel(running ? "running" : report?.collection_status ?? "idle")}</span><small>{report ? "Revisión: " + dateLabel(report.generated_at) : "Todavía no se ejecutó una revisión"}</small></div>
    </section>
    <section className="activity-run-panel">
      <div className="activity-run-copy"><span className="activity-run-icon">REV</span><div><strong>Orientación local y determinista</strong><p>Ejecuta las dos mediciones en paralelo y aplica reglas documentadas. No requiere IA, Internet ni cambios en el equipo.</p></div></div>
      <div className="activity-run-controls">
        <label><span>Intervalo entre muestras</span><select value={intervalSeconds} disabled={running} onChange={(event) => setIntervalSeconds(Number(event.target.value))}><option value={1}>1 segundo</option><option value={3}>3 segundos</option><option value={5}>5 segundos</option><option value={10}>10 segundos</option><option value={30}>30 segundos</option></select></label>
        <label><span>Máximo de procesos</span><select value={limit} disabled={running} onChange={(event) => setLimit(Number(event.target.value))}><option value={25}>25 procesos</option><option value={50}>50 procesos</option><option value={100}>100 procesos</option></select></label>
        {running ? <button className="primary-button cancel-button" type="button" onClick={cancel}>Cancelar revisión</button> : <button className="primary-button" type="button" onClick={start}>Analizar actividad del equipo</button>}
      </div>
      <p className="activity-run-note">La captura puede durar algo más que el intervalo configurado por el trabajo de enumeración. La lista de procesos es acotada.</p>
    </section>
    {error && <div className="error-banner" role="alert"><span>{error}</span><button type="button" onClick={() => setError(null)}>Cerrar</button></div>}
    {running && <div className="progress-line"><i/><p>Midiendo el equipo y los procesos en paralelo. Podés cancelar la revisión.</p></div>}
    {job?.status === "cancelled" && <div className="info-banner">La revisión fue cancelada. El resultado puede ser parcial o no comparable.</div>}
    {!report ? <section className="activity-empty"><strong>Listo para revisar el equipo</strong><p>Ejecutá esta revisión mientras se manifiesta el problema para reunir señales comparables y recibir próximos pasos verificables.</p></section> : <>
      <section className="review-alignment-panel">
        <div><span className={"review-alignment-status " + report.alignment.status}>{statusLabel(report.alignment.status)}</span><h2>Coincidencia de las mediciones</h2><p>{report.alignment.note}</p></div>
        <div className="review-alignment-value"><strong>{percent(report.alignment.coverage_percent)}</strong><span>de la ventana más corta</span><small>{report.alignment.overlap_seconds.toFixed(2)} s coincidentes · se exige {percent(report.alignment.required_coverage_percent)}</small></div>
      </section>
      <section className="review-trend-panel">
        <div className="review-trend-heading"><div><div className="panel-kicker">EVOLUCIÓN LOCAL</div><h2>Comparación entre capturas</h2>
          <p>{report.trend ? report.trend.sample_count + " capturas completas · " + dateLabel(report.trend.started_at) + " a " + dateLabel(report.trend.finished_at) : "La evolución aparece después de tres capturas completas y compatibles, tomadas con el mismo intervalo y límite de procesos."}</p>
        </div></div>
        {report.trend ? <div className="review-trend-grid">
          {report.trend.cpu && <TrendMetricCard label="CPU del equipo" item={report.trend.cpu}/>}
          {report.trend.memory && <TrendMetricCard label="RAM utilizada" item={report.trend.memory}/>}
          {report.trend.swap && <TrendMetricCard label="Memoria virtual utilizada" item={report.trend.swap}/>}
        </div> : <div className="review-trend-empty">Realizá nuevas capturas durante el mismo escenario. No se mezclan mediciones parciales, canceladas, con parámetros distintos o separadas por pausas largas.</div>}
        {report.trend && <p className="review-trend-note">{report.trend.note}</p>}
      </section>
      <section className="review-limits-panel"><strong>Cómo leer esta orientación</strong><p>{report.thresholds_note}</p><p>{report.interpretation_note}</p><p>{report.scope_note}</p></section>
      <section className="review-content-section"><div className="activity-panel-heading"><div><div className="panel-kicker">EVIDENCIA OBSERVADA</div><h2>Señales que merecen revisión</h2><p>{observations.length} observaciones · estado {statusLabel(report.collection_status)}</p></div></div>
        {observations.length === 0 ? <div className="activity-empty-inline">No hay observaciones conjuntas utilizables. Revisá la cobertura y las advertencias.</div> : <div className="review-observation-grid">{observations.map((item) => <ObservationCard key={item.code} item={item}/>)}</div>}
      </section>
      <section className="review-content-section"><div className="activity-panel-heading"><div><div className="panel-kicker">SIGUIENTE PASO</div><h2>Qué recomienda revisar</h2><p>Son tareas de diagnóstico; no son órdenes de cambio.</p></div></div>
        <div className="review-recommendation-list">{recommendations.map((item) => <article key={item.id} className="review-recommendation"><div className="review-recommendation-heading"><h3>{item.title}</h3><span>{priorityLabel(item.priority)}</span></div><p>{item.reason}</p><ol>{(item.steps ?? []).map((step, index) => <li key={index}>{step}</li>)}</ol></article>)}</div>
      </section>
      {warnings.length > 0 && <section className="activity-warning-panel"><h2>Límites y advertencias de las fuentes</h2>{warnings.map((item, index) => <div key={item.source + "-" + item.code + "-" + index}><strong>{item.source} · {item.code} · {item.count}</strong><p>{item.message}</p></div>)}</section>}
    </>}
    <footer className="page-footer"><span>SOPTRAZ Field · Orientación técnica</span><span>Reglas locales · Evidencia primero · Sin modificaciones</span></footer>
  </div>;
}
