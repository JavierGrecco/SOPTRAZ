import { useState } from "react";
import { windowsMaintenanceAPI } from "./bridge";
import type {
  WindowsMaintenanceReport,
  WindowsOptimizationServiceRecommendation,
  WindowsScheduledTask,
  WindowsStartupEntry,
} from "./types";
import "./windows-maintenance.css";

function text(value?: string | null): string {
  return value && value.trim() ? value : "Desconocido";
}
function label(value?: string | null): string {
  const labels: Record<string, string> = {
    available: "Disponible", partial: "Parcial", unsupported: "No soportado",
    unsupported_build: "Build fuera del catálogo validado", unavailable: "No disponible",
    ok: "Completo", not_observed: "No observado", not_found: "No instalado",
    permission_denied: "Permiso denegado", access_denied: "Acceso denegado",
    query_failed: "Falló la consulta", timed_out: "Tiempo agotado",
    running: "En ejecución", stopped: "Detenido", paused: "Pausado",
    start_pending: "Iniciando", stop_pending: "Deteniendo", unknown: "Desconocido",
    automatic: "Automático", automatic_delayed: "Automático retrasado",
    manual: "Manual / bajo demanda", disabled: "Deshabilitado", system: "Sistema", boot: "Arranque",
    present: "Presente", not_present: "No instalado",
    conditional_review: "Revisión condicional", measure_before_change: "Medir antes de cambiar",
    tune_before_service_change: "Ajustar indexación primero", not_applicable: "No aplica",
    insufficient_evidence: "Evidencia insuficiente", observe_only: "Solo observación",
    low: "Bajo", medium: "Medio", high: "Alto",
    bajo: "Riesgo bajo", medio: "Riesgo medio", alto: "Riesgo alto",
    registry: "Registro", startup_folder: "Carpeta de inicio",
    run: "Inicio recurrente", run_once: "Inicio una vez",
    startup_shortcut: "Acceso directo", startup_script: "Script",
    startup_executable: "Ejecutable", startup_file: "Archivo",
    current_user: "Usuario actual", machine: "Equipo",
    enabled: "Habilitada", disabled_approval: "Deshabilitada",
    not_recorded: "Sin registro de aprobación", unknown_approval: "Desconocida",
    not_applicable_approval: "No aplica",
  };
  return labels[value ?? ""] ?? text(value);
}
function dateLabel(value: Date | string): string {
  const date = value instanceof Date ? value : new Date(value);
  if (Number.isNaN(date.getTime())) return "Fecha no disponible";
  return new Intl.DateTimeFormat("es-AR", { dateStyle: "medium", timeStyle: "short" }).format(date);
}
function statusTone(value?: string): string {
  if (["available", "running", "present", "low", "bajo"].includes(value ?? "")) return "success";
  if (["partial", "conditional_review", "measure_before_change", "tune_before_service_change", "medium", "medio"].includes(value ?? "")) return "warning";
  if (["high", "alto", "insufficient_evidence", "unsupported_build", "permission_denied", "access_denied"].includes(value ?? "")) return "danger";
  return "neutral";
}
function profileLabel(value: string): string {
  const labels: Record<string, string> = {
    minimo: "Mínimo",
    equilibrado: "Equilibrado",
    gaming: "Gaming",
    bateria: "Batería",
  };
  return labels[value] ?? value;
}
function Pill({ value }: { value?: string }) {
  return <span className={"wm-pill " + statusTone(value)}>{label(value)}</span>;
}
function ServiceCard({ item }: { item: WindowsOptimizationServiceRecommendation }) {
  return <article className="wm-service-card">
    <div className="wm-service-heading">
      <div><strong>{item.display_name}</strong><small>{item.service_name}</small></div>
      <div className="wm-service-pills"><Pill value={item.review_status}/><Pill value={item.risk}/></div>
    </div>
    <div className="wm-facts">
      <div><span>Presencia</span><strong>{label(item.presence)}</strong></div>
      <div><span>Estado observado</span><strong>{label(item.current_state)}</strong></div>
      <div><span>Tipo de inicio</span><strong>{label(item.current_start_mode)}</strong></div>
      <div><span>Consulta de configuración</span><strong>{label(item.configuration_status)}</strong></div>
      <div><span>Servicios dependientes</span><strong>{item.dependent_services_known ? String(item.dependent_service_count) : "Desconocido"}</strong></div>
      <div><span>Activación por eventos</span><strong>{item.trigger_start === undefined || item.trigger_start === null ? "Desconocida" : item.trigger_start ? "Sí" : "No"}</strong></div>
    </div>
    <div className="wm-service-detail">
      <section><h4>Qué hace</h4><p>{item.what_it_does}</p></section>
      <section><h4>Recomendación</h4><p>{item.recommended_decision}</p></section>
      <section><h4>Impacto esperable</h4><p>{item.expected_performance}</p></section>
      <section><h4>Qué implica modificarlo</h4><p>{item.consequences}</p></section>
      <section><h4>Cuándo revisarlo</h4><p>{item.when_to_review}</p></section>
      <section><h4>Dependencias declaradas</h4><p>{item.dependencies_known ? (item.dependencies.length ? item.dependencies.join(", ") : "Ninguna declarada") : "No se pudieron verificar por completo."}</p></section>
    </div>
    {item.profiles.length > 0 && <div className="wm-profile-tags"><span>Perfiles relacionados</span>{item.profiles.map((profile) => <span className="wm-profile-chip" key={profile}>{profileLabel(profile)}</span>)}</div>}
  </article>;
}
function StartupEntryRow({ item }: { item: WindowsStartupEntry }) {
  return <div className="wm-startup-row">
    <div><strong>{item.name}</strong><small>{label(item.kind)} · {label(item.source)} · {label(item.scope)}</small></div>
    <div><Pill value={item.approval_state}/><small>{item.registry_view !== "not_applicable" ? item.registry_view + " · " : ""}{item.value_type !== "not_applicable" ? item.value_type : "Origen carpeta"}</small></div>
  </div>;
}
function TaskRow({ item }: { item: WindowsScheduledTask }) {
  return <div className="wm-startup-row">
    <div><strong>{item.name}</strong><small>Tarea programada · BOOT {item.boot_trigger_count} · LOGON {item.logon_trigger_count}</small></div>
    <div><Pill value={item.task_enabled_known ? (item.task_enabled ? "enabled" : "disabled_approval") : "unknown"}/><small>
      BOOT {item.boot_trigger_enabled_known ? item.enabled_boot_trigger_count + "/" + item.boot_trigger_count : "desconocido"} ·
      LOGON {item.logon_trigger_enabled_known ? item.enabled_logon_trigger_count + "/" + item.logon_trigger_count : "desconocido"}
    </small></div>
  </div>;
}

export default function WindowsMaintenancePage({ hidden }: { hidden: boolean }) {
  const [report, setReport] = useState<WindowsMaintenanceReport | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function inspect() {
    setBusy(true);
    setError(null);
    try {
      const next = await windowsMaintenanceAPI.GetWindowsMaintenanceReport();
      setReport(next);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "No se pudo consultar el mantenimiento de Windows.");
    } finally {
      setBusy(false);
    }
  }

  const optimization = report?.optimization;
  const startup = report?.startup;
  return <div className="page-content wm-page" hidden={hidden}>
    <section className="page-heading">
      <div>
        <div className="eyebrow">MANTENIMIENTO · WINDOWS</div>
        <h1>Optimización e inicio</h1>
        <p>Revisá servicios, dependencias y elementos de inicio antes de decidir una intervención.</p>
      </div>
      <div className="wm-readonly"><span/>Consulta local · Solo lectura</div>
    </section>

    <section className="wm-run-panel">
      <div><strong>Informe de mantenimiento</strong><p>Identifica el build real, muestra la configuración observada y explica beneficios posibles y consecuencias. No desactiva ni cambia componentes.</p></div>
      <button className="primary-button" type="button" onClick={inspect} disabled={busy}>{busy ? "Consultando Windows…" : "Analizar configuración"}</button>
    </section>

    {error && <div className="wm-alert danger" role="alert">{error}</div>}
    {busy && <div className="wm-progress" role="status">Consultando el Service Control Manager, el registro y Task Scheduler dentro de límites acotados…</div>}
    {!report && !busy && !error && <div className="wm-empty"><strong>Sin consulta todavía</strong><p>Ejecutá el análisis para obtener una fotografía actual de servicios y elementos de inicio. No se inspeccionan comandos ni argumentos de ejecución.</p></div>}

    {report && <>
      <section className="wm-summary">
        <div><span>Plataforma</span><strong>{text(report.platform).toUpperCase()}</strong></div>
        <div><span>Estado de cobertura</span><Pill value={report.status}/></div>
        <div><span>Generado</span><strong>{dateLabel(report.generated_at)}</strong></div>
        <div><span>Ejecución de cambios</span><strong>Deshabilitada</strong></div>
      </section>

      {report.status === "unsupported" && <div className="wm-alert">Esta sección solo consulta servicios e inicio en Windows. En macOS y Linux las fuentes se mantienen como no soportadas; no se extrapolan recomendaciones.</div>}
      {report.warnings.map((warning, index) => <div className="wm-alert" key={index}>{warning}</div>)}

      {optimization && <section className="wm-section">
        <div className="wm-section-heading">
          <div><span className="wm-kicker">SERVICIOS DEL SISTEMA</span><h2>Configuración y recomendaciones</h2><p>Las reglas dependen del build exacto. Un estado desconocido o una dependencia no verificable bloquea una recomendación de cambio.</p></div>
          <Pill value={optimization.status}/>
        </div>
        <div className="wm-version">
          <div><span>Versión</span><strong>{text(optimization.windows.family)} {text(optimization.windows.release)}</strong></div>
          <div><span>Build</span><strong>{optimization.windows.build}.{optimization.windows.revision ?? 0}</strong></div>
          <div><span>Edición</span><strong>{text(optimization.windows.edition)}</strong></div>
          <div><span>Arquitectura</span><strong>{text(optimization.windows.architecture)}</strong></div>
        </div>
        <p className="wm-support-note">{optimization.windows.support_note}</p>
        {!optimization.windows.recognized && <div className="wm-alert danger">Este build no está incluido en el catálogo de SOPTRAZ revisado. No se ofrecen recomendaciones específicas ni se infiere que un servicio sea prescindible. Primero verificá la versión y el ciclo de soporte en la documentación oficial.</div>}
        <div className="wm-collection-note">Inventario de servicios: {label(optimization.service_collection)} · {optimization.recommendations.length} candidatos revisados.</div>
        {optimization.recommendations.map((item) => <ServiceCard key={item.id} item={item}/>)}
        {optimization.windows.recognized && optimization.profile_guidance.length > 0 && <section className="wm-profile-guidance">
          <div><span className="wm-kicker">ORIENTACIÓN POR USO</span><h3>Perfiles de configuración</h3><p>Son criterios de revisión, no presets ni cambios automáticos. La configuración se decide según el uso real y la política de la organización.</p></div>
          <ul>{optimization.profile_guidance.map((guidance, index) => <li key={index}>{guidance}</li>)}</ul>
        </section>}
        {optimization.service_config_warnings.map((warning, index) => <div className="wm-alert" key={index}>{warning}</div>)}
        <details className="wm-protected">
          <summary>Servicios protegidos que no se deben deshabilitar como optimización ({optimization.do_not_disable.length})</summary>
          <ul>{optimization.do_not_disable.map((item) => <li key={item.service_name}><strong>{item.service_name}:</strong> {item.reason}</li>)}</ul>
        </details>
        <div className="wm-note">{optimization.performance_note} {optimization.scope_note}</div>
      </section>}

      {startup && <section className="wm-section">
        <div className="wm-section-heading">
          <div><span className="wm-kicker">INICIO AUTOMÁTICO</span><h2>Entradas y tareas programadas</h2><p>Se muestran nombres y metadatos de registro o Task Scheduler; no se leen rutas ejecutables, argumentos ni contenido de comandos.</p></div>
          <Pill value={startup.status}/>
        </div>
        <div className="wm-version">
          <div><span>Entradas observadas</span><strong>{startup.entry_count}</strong></div>
          <div><span>Tareas BOOT/LOGON</span><strong>{startup.scheduled_task_count}</strong></div>
          <div><span>Carpetas inspeccionadas</span><strong>{startup.inspected_folders}</strong></div>
          <div><span>Tareas no clasificadas</span><strong>{startup.unclassified_tasks}</strong></div>
        </div>
        {startup.truncated && <div className="wm-alert">El inventario alcanzó un límite. La lista está truncada y no representa una inspección completa.</div>}
        <div className="wm-privacy-note">{startup.privacy_notice}</div>
        <details className="wm-startup-list" open>
          <summary>Entradas Run, RunOnce y carpetas Startup ({startup.entries.length})</summary>
          {startup.entries.length ? startup.entries.map((item, index) => <StartupEntryRow item={item} key={item.source + "-" + item.scope + "-" + item.name + "-" + index}/>) : <p className="wm-muted">No se devolvieron entradas. Revisá la cobertura y las advertencias antes de concluir que no hay inicio automático.</p>}
        </details>
        <details className="wm-startup-list">
          <summary>Tareas con triggers BOOT o LOGON ({startup.scheduled_tasks.length})</summary>
          {startup.scheduled_tasks.length ? startup.scheduled_tasks.map((item, index) => <TaskRow item={item} key={item.name + "-" + index}/>) : <p className="wm-muted">No se devolvieron tareas clasificadas. Esto no demuestra que el Programador de tareas esté vacío.</p>}
        </details>
        {startup.warnings.map((warning) => <div className="wm-alert" key={warning.code}>{warning.message}</div>)}
        <div className="wm-note">{startup.scope_note}</div>
      </section>}

      <section className="wm-boundary">
        <strong>Ningún cambio fue aplicado</strong>
        <p>Este panel no deshabilita servicios, aplicaciones ni tareas. Antes de cualquier intervención futura habrá que comprobar el uso real, dependencias, políticas de la empresa, impacto, autorización y reversión. Los ahorros de CPU, RAM o tiempo de arranque no se estiman con porcentajes genéricos.</p>
      </section>
      <footer className="page-footer"><span>SOPTRAZ Field · Mantenimiento Windows</span><span>Informe local · {report.schema_version} · Solo lectura</span></footer>
    </>}
  </div>;
}
