import { useEffect, useState } from "react";
import { securityCenterAPI } from "./bridge";
import DiagnosticPage from "./DiagnosticPage";
import type { OrganizationProfile, SecurityCenterJob, SecurityControl, SecurityEvidenceEvent } from "./types";

const profiles = [
  { value: "workstation-standard", label: "Estación estándar" },
  { value: "workstation-shared", label: "Estación compartida" },
  { value: "workstation-privileged", label: "Estación privilegiada" },
  { value: "server", label: "Servidor" },
  { value: "high-value", label: "Equipo crítico" },
];

function dateLabel(value?: Date | string): string {
  if (!value) return "—";
  const date = value instanceof Date ? value : new Date(value);
  if (Number.isNaN(date.getTime())) return "Fecha no disponible";
  return new Intl.DateTimeFormat("es-AR", { dateStyle: "medium", timeStyle: "short" }).format(date);
}

function label(value?: string): string {
  const labels: Record<string, string> = {
    ok: "Completo", partial: "Parcial", unavailable: "No disponible",
    unsupported: "No soportado", permission_denied: "Permiso denegado",
    timed_out: "Tiempo agotado", running: "En ejecución",
    completed: "Finalizado", cancelled: "Cancelado",
    configured: "Configurado", not_configured: "No configurado", unknown: "Desconocido",
    meets_recommendation: "Cubre el objetivo", gap: "Brecha",
    review_required: "Requiere revisión", optional: "Opcional",
    not_applicable: "No aplica", critical: "Crítico", high: "Alto",
    warning: "Advertencia", review: "Revisar", info: "Informativo",
  };
  return labels[value ?? ""] ?? "Sin datos";
}
function tone(value?: string): string {
  if (["ok", "configured", "meets_recommendation", "completed"].includes(value ?? "")) return "success";
  if (["partial", "review_required", "warning", "review", "high", "running"].includes(value ?? "")) return "warning";
  if (["critical", "gap", "permission_denied"].includes(value ?? "")) return "danger";
  return "neutral";
}
function Icon({ name, size = 18 }: { name: string; size?: number }) {
  const p = { width: size, height: size, viewBox: "0 0 24 24", fill: "none", stroke: "currentColor", strokeWidth: 1.8, strokeLinecap: "round" as const, strokeLinejoin: "round" as const, "aria-hidden": true as const };
  if (name === "shield") return <svg {...p}><path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10Z"/><path d="m9 12 2 2 4-4"/></svg>;
  if (name === "clock") return <svg {...p}><circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/></svg>;
  if (name === "play") return <svg {...p}><path d="m8 5 11 7-11 7V5Z"/></svg>;
  if (name === "stop") return <svg {...p}><rect x="6" y="6" width="12" height="12" rx="2"/></svg>;
  if (name === "alert") return <svg {...p}><path d="M12 3 2.8 20h18.4L12 3Z"/><path d="M12 9v4M12 17h.01"/></svg>;
  if (name === "lock") return <svg {...p}><rect x="4" y="10" width="16" height="11" rx="2"/><path d="M8 10V7a4 4 0 0 1 8 0v3"/></svg>;
  if (name === "sliders") return <svg {...p}><path d="M4 7h9M17 7h3M4 17h3M11 17h9"/><circle cx="15" cy="7" r="2"/><circle cx="9" cy="17" r="2"/></svg>;
  return <svg {...p}><circle cx="12" cy="12" r="9"/></svg>;
}
function Pill({ status }: { status?: string }) {
  return <span className={"status-pill " + tone(status)}><i/>{label(status)}</span>;
}
function ControlCard({ item, open, onToggle }: { item: SecurityControl; open: boolean; onToggle: () => void }) {
  return <article className="control-card">
    <button className="control-trigger" type="button" onClick={onToggle} aria-expanded={open}>
      <span className="control-icon"><Icon name="shield" size={16}/></span>
      <span className="control-main"><strong>{item.name}</strong><small>{item.reason}</small></span>
      <span className={"coverage-chip " + item.recommendation_coverage}>{label(item.recommendation_coverage)}</span>
      <span className="control-state">{label(item.current_state)}</span>
    </button>
    {open && <div className="control-detail">
      <div><b>Qué registra</b><p>{item.what_it_records}</p></div>
      <div><b>Recomendación</b><p>{item.recommendation}</p></div>
      <div><b>Impacto operativo</b><p>{item.operational_impact}</p></div>
      <div><b>Privacidad</b><p>{item.privacy_considerations}</p></div>
      <div><b>Antes de cambiarlo</b><p>{item.prerequisites}</p></div>
    </div>}
  </article>;
}
function EventCard({ item }: { item: SecurityEvidenceEvent }) {
  const actor = [item.actor?.domain, item.actor?.name].filter(Boolean).join("\\") || "Actor no identificado";
  return <article className="event-card">
    <i className={"severity-mark " + item.severity}/>
    <div className="event-content">
      <div className="event-head"><strong>{item.summary}</strong><span className={"severity-label " + item.severity}>{label(item.severity)}</span></div>
      <p>{item.recommendation}</p>
      <div className="event-meta"><span>Evento {item.event_id}</span><span>{dateLabel(item.time_created)}</span><span>{actor}</span>{item.source_address && <span>Origen {item.source_address}</span>}</div>
      {(item.previous_time || item.new_time) && <div className="clock-change"><span>Hora anterior: {dateLabel(item.previous_time)}</span><span>Hora nueva: {dateLabel(item.new_time)}</span></div>}
    </div>
  </article>;
}

export default function App() {
  const [activeView, setActiveView] = useState<"diagnosis" | "security">("diagnosis");
  const [profile, setProfile] = useState("workstation-standard");
  const [includeOrganizationContext, setIncludeOrganizationContext] = useState(false);
  const [dataSensitivity, setDataSensitivity] = useState("unknown");
  const [removableMediaPolicy, setRemovableMediaPolicy] = useState("unknown");
  const [sharedResourceRole, setSharedResourceRole] = useState("unknown");
  const [centralLogStrategy, setCentralLogStrategy] = useState("unknown");
  const [targetCentralRetentionDays, setTargetCentralRetentionDays] = useState(0);
  const [windowHours, setWindowHours] = useState(24);
  const [limit, setLimit] = useState(200);
  const [includeProcesses, setIncludeProcesses] = useState(false);
  const [processAcknowledged, setProcessAcknowledged] = useState(false);
  const [job, setJob] = useState<SecurityCenterJob | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [expanded, setExpanded] = useState<string | null>(null);
  const [showAllEvents, setShowAllEvents] = useState(false);

  useEffect(() => {
    if (!job || job.status !== "running") return;
    let active = true;
    const timer = window.setTimeout(async () => {
      try {
        const next = await securityCenterAPI.GetSecurityCenterJob(job.id);
        if (active) setJob(next);
      } catch (cause) {
        if (active) setError(cause instanceof Error ? cause.message : "No se pudo consultar el estado.");
      }
    }, 700);
    return () => { active = false; window.clearTimeout(timer); };
  }, [job]);

  const report = job?.report;
  const posture = report?.current_posture;
  const evidence = report?.historical_evidence;
  const controls = posture?.controls ?? [];
  const contextConsiderations = posture?.organization_context_considerations ?? [];
  const events = evidence?.events ?? [];
  const observed = controls.filter((item) => item.current_state !== "unknown").length;
  const configured = controls.filter((item) => item.current_state === "configured").length;
  const gaps = controls.filter((item) => ["gap", "partial"].includes(item.recommendation_coverage)).length;
  const running = job?.status === "running";
  const visibleEvents = showAllEvents ? events : events.slice(0, 30);

  async function start() {
    setError(null);
    setExpanded(null);
    setShowAllEvents(false);
    try {
      const organizationProfile: OrganizationProfile | undefined = includeOrganizationContext ? {
        schema_version: "1.0.0",
        id: "desktop-session-context",
        name: "Contexto empresarial de esta consulta",
        version: "1.0.0",
        base_profile: profile,
        context: {
          data_sensitivity: dataSensitivity,
          removable_media_policy: removableMediaPolicy,
          shared_resource_role: sharedResourceRole,
          central_log_strategy: centralLogStrategy,
          target_central_retention_days: targetCentralRetentionDays,
        },
        controls: [],
      } : undefined;
      const next = await securityCenterAPI.StartSecurityCenter({
        profile,
        ...(organizationProfile ? { organization_profile: organizationProfile } : {}),
        window_hours: windowHours,
        limit,
        include_processes: includeProcesses,
        process_collection_acknowledged: includeProcesses && processAcknowledged,
      });
      setJob(next);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "No se pudo iniciar la evaluación local.");
    }
  }
  async function cancel() {
    if (!job) return;
    try { await securityCenterAPI.CancelSecurityCenter(job.id); }
    catch (cause) { setError(cause instanceof Error ? cause.message : "No se pudo cancelar."); }
  }

  return <div className="app-shell">
    <aside className="sidebar">
      <div className="brand-lockup"><img src="/mark.svg" alt=""/><span><strong>SOPTRAZ</strong><small>FIELD SUPPORT</small></span></div>
      <div className="sidebar-caption">ESPACIO DE TRABAJO</div>
      <nav className="sidebar-nav" aria-label="Navegación principal">
        {["Resumen", "Diagnóstico", "Seguridad", "Mantenimiento", "Discos", "Red", "Herramientas"].map((name) => {
          const view = name === "Diagnóstico" ? "diagnosis" : name === "Seguridad" ? "security" : null;
          const active = view === activeView;
          return <button key={name} type="button" className={"nav-item " + (active ? "active" : "")} disabled={view === null} onClick={() => { if (view) setActiveView(view); }} aria-current={active ? "page" : undefined}>
            <span>{name}</span>{view ? (active ? <i className="nav-active-indicator"/> : <small>Abrir</small>) : <small>Pronto</small>}
          </button>;
        })}
      </nav>
      <div className="sidebar-bottom"><div className="offline-card"><Icon name="lock" size={16}/><div><strong>Procesamiento local</strong><small>Los informes no se envían a terceros.</small></div></div><div className="sidebar-version">Módulo Desktop · Inicial</div></div>
    </aside>
    <main className="main-panel">
      <header className="topbar"><div>Field　›　<strong>{activeView === "diagnosis" ? "Diagnóstico" : "Seguridad"}</strong></div><div className="local-indicator"><i/>Equipo local</div></header>
      <div className="page-content" hidden={activeView !== "security"}>
        <section className="page-heading"><div><div className="eyebrow">CENTRO DE SEGURIDAD</div><h1>Postura y evidencia</h1><p>Conocé qué controles están configurados y qué eventos existen en el historial retenido.</p></div><div className="heading-status"><Pill status={running ? "running" : posture?.collection_status}/><span>{job ? "Última consulta: " + dateLabel(report?.generated_at) : "Todavía no se ejecutó una consulta"}</span></div></section>
        <section className="run-panel">
          <div className="run-panel-copy"><span className="run-icon"><Icon name="shield" size={19}/></span><div><strong>Evaluación local</strong><p>Lectura de solo consulta. No se activan políticas ni se cambian permisos.</p></div></div>
          <div className="run-controls">
            <label className="select-field"><span>Perfil de uso</span><select value={profile} onChange={(e) => setProfile(e.target.value)} disabled={running}>{profiles.map((item) => <option value={item.value} key={item.value}>{item.label}</option>)}</select></label>
            <label className="select-field compact"><span>Historial</span><select value={windowHours} onChange={(e) => setWindowHours(Number(e.target.value))} disabled={running}><option value={24}>24 horas</option><option value={72}>3 días</option><option value={168}>7 días</option></select></label>
            <label className="select-field compact"><span>Límite</span><select value={limit} onChange={(e) => setLimit(Number(e.target.value))} disabled={running}><option value={100}>100 eventos</option><option value={200}>200 eventos</option><option value={500}>500 eventos</option></select></label>
            {running ? <button className="primary-button cancel-button" onClick={cancel} type="button"><Icon name="stop" size={16}/>Cancelar</button> : <button className="primary-button" onClick={start} type="button" disabled={includeProcesses && !processAcknowledged}><Icon name="play" size={16}/>Evaluar equipo</button>}
          </div>
          <div className="process-consent">
            <label className="check-row"><input type="checkbox" checked={includeProcesses} disabled={running} onChange={(e) => { setIncludeProcesses(e.target.checked); setProcessAcknowledged(false); }}/><span>Incluir eventos de creación de procesos (4688)</span><small>Opcional</small></label>
            {includeProcesses && <label className="consent-row"><input type="checkbox" checked={processAcknowledged} disabled={running} onChange={(e) => setProcessAcknowledged(e.target.checked)}/><span>Entiendo que el informe puede revelar nombres de cuentas y rutas de ejecutables. No se recopilará la línea de comandos.</span></label>}
          </div>
          <div className="company-context">
            <label className="check-row"><input type="checkbox" checked={includeOrganizationContext} disabled={running} onChange={(e) => setIncludeOrganizationContext(e.target.checked)}/><span>Incluir contexto de la empresa en las recomendaciones</span><small>Opcional</small></label>
            {includeOrganizationContext && <>
              <p className="company-context-note">Se usa sólo en esta consulta. No se guarda un perfil reutilizable ni se verifica automáticamente lo declarado.</p>
              <div className="company-context-fields">
                <label className="select-field"><span>Sensibilidad de datos</span><select value={dataSensitivity} disabled={running} onChange={(e) => setDataSensitivity(e.target.value)}><option value="unknown">No definida</option><option value="internal">Interna</option><option value="confidential">Confidencial</option><option value="regulated">Regulada</option></select></label>
                <label className="select-field"><span>Política de medios USB</span><select value={removableMediaPolicy} disabled={running} onChange={(e) => setRemovableMediaPolicy(e.target.value)}><option value="unknown">No definida</option><option value="allowed">Permitidos</option><option value="restricted">Restringidos</option><option value="blocked">Bloqueados</option></select></label>
                <label className="select-field"><span>Rol de recursos compartidos</span><select value={sharedResourceRole} disabled={running} onChange={(e) => setSharedResourceRole(e.target.value)}><option value="unknown">No definido</option><option value="none">No aloja recursos</option><option value="client">Cliente</option><option value="host">Anfitrión</option><option value="both">Cliente y anfitrión</option></select></label>
                <label className="select-field"><span>Estrategia de registros</span><select value={centralLogStrategy} disabled={running} onChange={(e) => { setCentralLogStrategy(e.target.value); if (e.target.value !== "centralized") setTargetCentralRetentionDays(0); }}><option value="unknown">No definida</option><option value="local_only">Solo local</option><option value="centralized">Centralizados</option></select></label>
                <label className="select-field"><span>Retención central objetivo</span><select value={targetCentralRetentionDays} disabled={running || centralLogStrategy !== "centralized"} onChange={(e) => setTargetCentralRetentionDays(Number(e.target.value))}><option value={0}>Sin objetivo definido</option><option value={30}>30 días</option><option value={60}>60 días</option><option value={90}>90 días</option><option value={180}>180 días</option><option value={365}>365 días</option></select></label>
              </div>
            </>}
          </div>
        </section>
        {error && <div className="error-banner" role="alert"><Icon name="alert"/><span>{error}</span><button onClick={() => setError(null)} type="button">Cerrar</button></div>}
        {running && <div className="progress-line"><i/><p>Consultando fuentes locales. La postura y el historial se procesan por separado.</p></div>}
        <section className="metrics-grid">
          <div className="metric-card"><span>Controles observados</span><strong>{posture ? observed : "—"}</strong><small>{posture ? (controls.length - observed) + " desconocidos / sin datos" : "Sin una captura todavía"}</small></div>
          <div className="metric-card"><span>Controles configurados</span><strong>{posture ? configured : "—"}</strong><small>Configuración actual observada</small></div>
          <div className="metric-card"><span>Brechas o cobertura parcial</span><strong>{posture ? gaps : "—"}</strong><small>Contra el objetivo del perfil</small></div>
          <div className="metric-card"><span>Eventos retenidos</span><strong>{evidence ? evidence.returned_count : "—"}</strong><small>{evidence ? evidence.inspected_count + " registros inspeccionados" : "No se reconstruye historial pasado"}</small></div>
        </section>
        <section className="reports-grid">
          <div className="report-panel">
            <div className="panel-heading"><div><div className="panel-kicker">CONFIGURACIÓN ACTUAL</div><h2>Postura de auditoría</h2><p>Política de auditoría del sistema consultada en este momento.</p></div>{posture && <Pill status={posture.collection_status}/>}</div>
            {!posture ? <div className="empty-state"><Icon name="shield" size={23}/><strong>Sin evaluación disponible</strong><p>Ejecutá una consulta para ver qué subcategorías están activadas y cuáles necesitan revisión.</p></div> : <>
              {posture.collection_status === "unsupported" && <div className="info-banner"><Icon name="alert"/><span>Este sistema todavía no dispone de un adaptador nativo validado para consultar esta política.</span></div>}
              <div className="control-list">{controls.map((item) => <ControlCard key={item.id} item={item} open={expanded === item.id} onToggle={() => setExpanded(expanded === item.id ? null : item.id)}/>)}</div>
              {contextConsiderations.length > 0 && <section className="organization-advice">
                <div className="organization-advice-heading"><div className="panel-kicker">REVISIÓN EMPRESARIAL</div><h3>Decisiones que debe revisar el responsable</h3><p>Se generan a partir del contexto declarado. No verifican que las políticas, el bloqueo USB ni la retención estén realmente configurados.</p></div>
                <div className="organization-advice-list">{contextConsiderations.map((item) => <article className="organization-advice-item" key={item.id}>
                  <div className="organization-advice-title"><strong>{item.title}</strong><Pill status="review_required"/></div>
                  <p className="organization-advice-context">{item.context}</p>
                  <p><b>Recomendación:</b> {item.recommendation}</p>
                  <p><b>Por qué importa:</b> {item.rationale}</p>
                  <ul>{item.validation_steps.map((step, index) => <li key={index}>{step}</li>)}</ul>
                  {item.related_controls.length > 0 && <small>Controles relacionados: {item.related_controls.join(", ")}</small>}
                </article>)}</div>
              </section>}
              {posture.warnings.map((warning, index) => <div className="warning-line" key={index}><Icon name="alert" size={14}/>{warning}</div>)}
              <div className="scope-note">{posture.scope_note}</div>
            </>}
          </div>
          <div className="report-panel">
            <div className="panel-heading"><div><div className="panel-kicker">HISTORIAL RETENIDO</div><h2>Evidencia histórica</h2><p>Eventos que el sistema conservó durante el período consultado.</p></div>{evidence && <Pill status={evidence.collection_status}/>}</div>
            {!evidence ? <div className="empty-state"><Icon name="clock" size={23}/><strong>Sin historial consultado</strong><p>El historial muestra solo eventos existentes y retenidos. Activar una política ahora no recupera actividad anterior.</p></div> : <>
              <div className="evidence-summary"><div><strong>{evidence.returned_count}</strong><span>eventos devueltos</span></div><div><strong>{evidence.window_hours} h</strong><span>ventana consultada</span></div><div><strong>{evidence.inspected_count}</strong><span>inspeccionados</span></div></div>
              {evidence.truncated && <div className="info-banner"><Icon name="alert"/><span>La consulta alcanzó un límite. La evidencia puede estar incompleta.</span></div>}
              {events.length === 0 ? <div className="no-events"><strong>No se encontraron eventos coincidentes.</strong><p>Esto no demuestra que no haya existido actividad ni que la auditoría haya estado completa.</p></div> : <>
                <div className="event-list">{visibleEvents.map((item, index) => <EventCard key={String(item.event_id) + "-" + String(item.record_id ?? index)} item={item}/>)}</div>
                {events.length > 30 && <button className="show-more" onClick={() => setShowAllEvents(!showAllEvents)} type="button">{showAllEvents ? "Mostrar menos" : "Ver los " + events.length + " eventos"}</button>}
              </>}
              {evidence.warnings.map((warning) => <div className="warning-line" key={warning.code}><Icon name="alert" size={14}/>{warning.count}× {warning.message}</div>)}
              <div className="scope-note">{evidence.privacy_notice} {evidence.scope_note}</div>
            </>}
          </div>
        </section>
        <section className="guidance-panel"><Icon name="alert" size={19}/><div><strong>Una recomendación no es una orden de cambio</strong><p>SOPTRAZ explica la finalidad, el posible volumen, la privacidad y los requisitos. Cualquier modificación futura necesitará autorización del responsable, respaldo de la configuración y un procedimiento de reversión.</p></div></section>
        <footer className="page-footer"><span>SOPTRAZ Field · Diagnóstico · Soporte · Recuperación</span><span>Lectura local · Sin ejecución de cambios</span></footer>
      </div>
      <DiagnosticPage hidden={activeView !== "diagnosis"} />
    </main>
  </div>;
}
