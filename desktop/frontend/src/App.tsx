import { useEffect, useState, type ChangeEvent } from "react";
import { securityCenterAPI } from "./bridge";
import DiagnosticPage from "./DiagnosticPage";
import ProcessActivityPage from "./ProcessActivityPage";
import SystemActivityPage from "./SystemActivityPage";
import ActivityReviewPage from "./ActivityReviewPage";
import WindowsMaintenancePage from "./WindowsMaintenancePage";
import ToolboxPage from "./ToolboxPage";
import type { OrganizationControlIntent, OrganizationProfile, OrganizationProfileRecord, SecurityCenterJob, SecurityControl, SecurityEvidenceEvent } from "./types";

const profiles = [
  { value: "workstation-standard", label: "Estación estándar" },
  { value: "workstation-shared", label: "Estación compartida" },
  { value: "workstation-privileged", label: "Estación privilegiada" },
  { value: "server", label: "Servidor" },
  { value: "high-value", label: "Equipo crítico" },
];

const organizationControls = [
  { id: "logon", label: "Inicio de sesión", help: "Registra autenticaciones correctas y fallidas; incluye sesiones de red y servicios." },
  { id: "logoff", label: "Cierre de sesión", help: "Registra cierres de sesión y ayuda a reconstruir la duración de las sesiones." },
  { id: "account-lockout", label: "Bloqueo de cuentas", help: "Registra bloqueos por intentos fallidos; útil para revisar problemas de credenciales y abuso." },
  { id: "special-logon", label: "Inicio de sesión especial", help: "Registra sesiones con privilegios especiales; requiere distinguir administradores y cuentas de servicio." },
  { id: "other-logon", label: "Otros eventos de inicio/cierre", help: "Amplía la cobertura de autenticación; el volumen depende de Windows y de los servicios." },
  { id: "user-account-management", label: "Administración de cuentas", help: "Registra altas, bajas, habilitaciones, deshabilitaciones y cambios de usuarios." },
  { id: "security-group-management", label: "Grupos de seguridad", help: "Registra cambios de membresía que pueden conceder o retirar permisos." },
  { id: "audit-policy-change", label: "Cambios de auditoría", help: "Permite detectar modificaciones de la propia política o de su cobertura." },
  { id: "process-creation", label: "Creación de procesos", help: "Registra procesos iniciados; puede generar mucho volumen y no incluye aquí la línea de comandos." },
  { id: "file-system", label: "Acceso al sistema de archivos", help: "Solo registra objetos con SACL aplicables; debe limitarse a carpetas críticas." },
  { id: "removable-storage", label: "Acceso a medios extraíbles", help: "Registra accesos a archivos en medios extraíbles; conectar un USB no demuestra una copia." },
  { id: "wfp-connection", label: "Conexiones de red (WFP)", help: "Registra conexiones permitidas/bloqueadas; puede exponer IP, puertos y procesos y generar alto volumen." },
  { id: "detailed-file-share", label: "Acceso detallado a recursos compartidos", help: "Aporta detalle sobre accesos en recursos compartidos; conviene limitarlo a servidores y recursos definidos." },
] as const;
const scopeSensitiveControlIDs = new Set(["file-system", "removable-storage", "wfp-connection", "detailed-file-share"]);
function isValidScopeReference(value?: string): boolean {
  const normalized = value?.trim() ?? "";
  return normalized.length >= 3 && normalized.length <= 80 && /^[a-z0-9]+(?:[-.][a-z0-9]+)*$/.test(normalized);
}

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
    aligned: "Alineado con el perfil base", conflict: "Conflicto con el perfil base",
    required: "Obligatorio", preferred: "Preferido", not_required: "No requerido",
    not_applicable: "No aplica", critical: "Crítico", high: "Alto",
    warning: "Advertencia", review: "Revisar", info: "Informativo",
  };
  return labels[value ?? ""] ?? "Sin datos";
}
function tone(value?: string): string {
  if (["ok", "configured", "meets_recommendation", "completed", "aligned"].includes(value ?? "")) return "success";
  if (["partial", "review_required", "warning", "review", "high", "running"].includes(value ?? "")) return "warning";
  if (["critical", "gap", "permission_denied", "conflict"].includes(value ?? "")) return "danger";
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
  if (name === "laptop") return <svg {...p}><rect x="3" y="4" width="18" height="13" rx="2"/><path d="M2 20h20M8 17l-1 3M16 17l1 3"/></svg>;
  if (name === "hard-drive") return <svg {...p}><rect x="3" y="5" width="18" height="14" rx="2"/><path d="M3 10h18M7 15h.01M11 15h.01M16 15h2"/></svg>;
  if (name === "activity") return <svg {...p}><path d="M3 12h4l3-8 4 16 3-8h4"/></svg>;
  if (name === "settings") return <svg {...p}><circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.7 1.7 0 0 0 .34 1.88l.06.06-1.8 1.8-.06-.06a1.7 1.7 0 0 0-1.88-.34 1.7 1.7 0 0 0-1.03 1.56V20h-2.55v-.1a1.7 1.7 0 0 0-1.03-1.56 1.7 1.7 0 0 0-1.88.34l-.06.06-1.8-1.8.06-.06A1.7 1.7 0 0 0 8.1 15a1.7 1.7 0 0 0-1.56-1.03H6v-2.55h.1A1.7 1.7 0 0 0 7.66 10a1.7 1.7 0 0 0-.34-1.88l-.06-.06 1.8-1.8.06.06A1.7 1.7 0 0 0 11 6.0 1.7 1.7 0 0 0 12.03 4.4V4h2.55v.1A1.7 1.7 0 0 0 15.6 5.66a1.7 1.7 0 0 0 1.88-.34l.06-.06 1.8 1.8-.06.06A1.7 1.7 0 0 0 18.94 9a1.7 1.7 0 0 0 1.56 1.03h.1v2.55h-.1A1.7 1.7 0 0 0 19.4 15Z"/></svg>;
  if (name === "network") return <svg {...p}><circle cx="12" cy="5" r="2.3"/><circle cx="5" cy="18" r="2.3"/><circle cx="19" cy="18" r="2.3"/><path d="m10.9 7-4.8 8.9M13.1 7l4.8 8.9M7.3 18h9.4"/></svg>;
  if (name === "package") return <svg {...p}><path d="m12 3 9 4.5v9L12 21l-9-4.5v-9L12 3Z"/><path d="m3.5 7.7 8.5 4.4 8.5-4.4M12 12.1V21M8 5l9 4.5"/></svg>;
  if (name === "info") return <svg {...p}><circle cx="12" cy="12" r="9"/><path d="M12 11v5M12 8h.01"/></svg>;
  return <svg {...p}><circle cx="12" cy="12" r="9"/></svg>;
}
function Pill({ status }: { status?: string }) {
  return <span className={"status-pill " + tone(status)}><i/>{label(status)}</span>;
}
function auditFlagLabel(value?: boolean): string {
  if (value === undefined) return "Desconocido / no consultable";
  return value ? "Activado" : "Desactivado";
}
function suggestedAuditFlagLabel(value?: boolean): string {
  if (value === undefined) return "No definido por la regla";
  return value ? "Activar" : "No activar";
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
      <section className="control-audit-flags">
        <div className="control-audit-flags-grid">
          <div>
            <b>Configuración observada en este equipo</b>
            <div className="control-audit-flag-row"><span>Auditar operaciones exitosas</span><strong>{auditFlagLabel(item.success_audited)}</strong></div>
            <div className="control-audit-flag-row"><span>Auditar operaciones fallidas</span><strong>{auditFlagLabel(item.failure_audited)}</strong></div>
          </div>
          <div>
            <b>Objetivo sugerido para el perfil</b>
            <div className="control-audit-flag-row"><span>Operaciones exitosas</span><strong>{suggestedAuditFlagLabel(item.suggested_success_audit)}</strong></div>
            <div className="control-audit-flag-row"><span>Operaciones fallidas</span><strong>{suggestedAuditFlagLabel(item.suggested_failure_audit)}</strong></div>
          </div>
        </div>
        <p className="control-audit-flags-note">Un estado desconocido no significa que la auditoría esté desactivada. Cuando la regla no define un objetivo, el responsable debe revisar el alcance y la necesidad; SOPTRAZ no aplica cambios.</p>
      </section>
      {item.organization_intent && <section className="control-organization-declaration">
        <div className="control-organization-declaration-heading">
          <div><b>Decisión empresarial declarada</b><span>{label(item.organization_intent)}</span></div>
          <Pill status={item.organization_alignment}/>
        </div>
        <p><b>Justificación:</b> {item.organization_rationale || "No declarada."}</p>
        {item.organization_scope_reference && <p><b>Alcance lógico:</b> <code>{item.organization_scope_reference}</code></p>}
        <small>Declaración de la empresa; no verifica ni modifica la configuración del equipo.</small>
      </section>}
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


type WorkspaceView = "overview" | "diagnosis" | "processes" | "teamActivity" | "activityReview" | "security" | "maintenance" | "toolbox";

function OverviewPage({ hidden, onNavigate }: { hidden: boolean; onNavigate: (view: WorkspaceView) => void }) {
  return <div className="page-content overview-page" hidden={hidden}>
    <section className="page-heading">
      <div>
        <div className="eyebrow">SOPTRAZ FIELD · ESTACIÓN TÉCNICA</div>
        <h1>Tu estación de trabajo</h1>
        <p>Empezá por observar el equipo. Elegí una herramienta según el trabajo que necesitás realizar.</p>
      </div>
      <div className="overview-local-note"><Icon name="lock" size={16}/><span>Diagnóstico local · Sin cambios automáticos</span></div>
    </section>
    <section className="overview-hero">
      <div className="overview-hero-copy">
        <div className="eyebrow">PRIMER PASO RECOMENDADO</div>
        <h2>Antes de intervenir, conocé el estado del equipo.</h2>
        <p>La revisión integral consulta las fuentes locales disponibles y reúne recursos, dispositivos, batería, temperatura, registros y hallazgos. No repara ni cambia la configuración.</p>
        <button type="button" className="primary-button overview-primary-action" onClick={() => onNavigate("diagnosis")}><Icon name="play" size={16}/>Abrir diagnóstico integral</button>
      </div>
      <div className="overview-hero-aside">
        <span className="overview-step">01</span><strong>Observar</strong><p>Obtener una captura con fuente, cobertura y límites explícitos.</p>
        <span className="overview-step">02</span><strong>Investigar</strong><p>Seguir los hallazgos sin confundir señales con causas raíz.</p>
        <span className="overview-step">03</span><strong>Intervenir con control</strong><p>Preparar un plan; las mutaciones siguen bloqueadas hasta completar las garantías.</p>
      </div>
    </section>
    <section className="overview-section">
      <div className="overview-section-heading">
        <div><div className="panel-kicker">HERRAMIENTAS DEL TÉCNICO</div><h2>Qué podés hacer hoy</h2></div>
        <span>Los estados distinguen Desktop, CLI y desarrollo.</span>
      </div>
      <div className="overview-grid">
        <article className="overview-card overview-card-ready">
          <div className="overview-card-top"><span className="overview-icon"><Icon name="laptop" size={18}/></span><span className="overview-status ready">Desktop disponible</span></div>
          <h3>Diagnóstico integral</h3>
          <p>Consulta sistema, memoria, volúmenes montados, procesos y servicios (conteos), errores PnP donde existe soporte, batería, térmica y registros disponibles.</p>
          <button type="button" className="overview-link" onClick={() => onNavigate("diagnosis")}>Abrir diagnóstico <span aria-hidden="true">→</span></button>
        </article>
        <article className="overview-card">
          <div className="overview-card-top"><span className="overview-icon"><Icon name="shield" size={18}/></span><span className="overview-status review">Desktop · Windows</span></div>
          <h3>Seguridad y auditoría</h3>
          <p>Consulta 13 subcategorías de auditoría y eventos históricos retenidos. Perfiles empresariales, recomendaciones y decisiones declaradas; macOS/Linux aún no tienen proveedor para estos informes.</p>
          <button type="button" className="overview-link" onClick={() => onNavigate("security")}>Abrir centro de seguridad <span aria-hidden="true">→</span></button>
        </article>
        <article className="overview-card">
          <div className="overview-card-top"><span className="overview-icon"><Icon name="hard-drive" size={18}/></span><span className="overview-status review">CLI · cobertura variable</span></div>
          <h3>Discos y almacenamiento</h3>
          <p>Analiza capturas SMART/NVMe/VPD y consulta inventario según plataforma. Linux dispone de inventario read-only; macOS y Windows mantienen bloqueos para identidad física y recuperación. Sin panel Desktop todavía.</p>
        </article>
        <article className="overview-card">
          <div className="overview-card-top"><span className="overview-icon"><Icon name="activity" size={18}/></span><span className="overview-status review">CLI · actividad en PR</span></div>
          <h3>Procesos y rendimiento</h3>
          <p>Compará dos capturas para revisar CPU normalizada, RAM residente y tasas de lectura/escritura. La vista conserva límites, advertencias y diferencias entre plataformas.</p>
          <button type="button" className="overview-link" onClick={() => onNavigate("processes")}>Abrir actividad de procesos <span aria-hidden="true">→</span></button>
        </article>
        <article className="overview-card">
          <div className="overview-card-top"><span className="overview-icon"><Icon name="activity" size={18}/></span><span className="overview-status review">Desktop · solo lectura</span></div>
          <h3>Actividad del equipo</h3>
          <p>Medí CPU, RAM, memoria virtual, tasas de almacenamiento y tráfico por interfaz. Complementa la vista de procesos con contadores generales del sistema.</p>
          <button type="button" className="overview-link" onClick={() => onNavigate("teamActivity")}>Abrir actividad del equipo <span aria-hidden="true">→</span></button>
        </article>
        <article className="overview-card">
          <div className="overview-card-top"><span className="overview-icon"><Icon name="activity" size={18}/></span><span className="overview-status review">Desktop · nueva revisión</span></div>
          <h3>Orientación técnica</h3>
          <p>Relaciona las mediciones del equipo y sus procesos, verifica su coincidencia temporal y propone próximos pasos sin afirmar causas no demostradas.</p>
          <button type="button" className="overview-link" onClick={() => onNavigate("activityReview")}>Abrir orientación técnica <span aria-hidden="true">→</span></button>
        </article>
        <article className="overview-card">
          <div className="overview-card-top"><span className="overview-icon"><Icon name="settings" size={18}/></span><span className="overview-status ready">Desktop · Windows</span></div>
          <h3>Optimización e inicio de Windows</h3>
          <p>Consulta servicios, dependencias, modos de inicio y entradas de inicio automático. Explica utilidad, riesgos y efectos operativos sin aplicar cambios.</p>
          <button type="button" className="overview-link" onClick={() => onNavigate("maintenance")}>Abrir mantenimiento Windows <span aria-hidden="true">→</span></button>
        </article>
        <article className="overview-card">
          <div className="overview-card-top"><span className="overview-icon"><Icon name="network" size={18}/></span><span className="overview-status ready">CLI disponible</span></div>
          <h3>Red y conectividad</h3>
          <p>Pruebas explícitas de DNS y un intento TCP hacia un destino elegido por el técnico. No son un escáner de red ni modifican la configuración.</p>
        </article>
        <article className="overview-card overview-card-ready">
          <div className="overview-card-top"><span className="overview-icon"><Icon name="package" size={18}/></span><span className="overview-status review">Catálogo en desarrollo</span></div>
          <h3>Toolbox y Tool Packs</h3>
          <p>Catálogo por tareas y estado real de paquetes offline. osquery y smartmontools tienen versiones fijadas, pero aún no están importados ni habilitados para ejecución.</p>
          <button type="button" className="overview-link" onClick={() => onNavigate("toolbox")}>Abrir Toolbox <span aria-hidden="true">→</span></button>
        </article>
      </div>
    </section>
    <section className="overview-boundary">
      <Icon name="info" size={18}/>
      <div><strong>Una captura no equivale a una certificación de salud.</strong><p>Los resultados parciales, desconocidos o no soportados se conservan como tales. No se ejecutan reparaciones, no se detienen procesos y no se escriben discos.</p></div>
    </section>
    <footer className="page-footer"><span>SOPTRAZ Field · Trabajo local y portable</span><span>Desktop en desarrollo · PR #142 · No integrado en main</span></footer>
  </div>;
}

export default function App() {
  const [activeView, setActiveView] = useState<WorkspaceView>("overview");
  const [profile, setProfile] = useState("workstation-standard");
  const [includeOrganizationContext, setIncludeOrganizationContext] = useState(false);
  const [dataSensitivity, setDataSensitivity] = useState("unknown");
  const [removableMediaPolicy, setRemovableMediaPolicy] = useState("unknown");
  const [sharedResourceRole, setSharedResourceRole] = useState("unknown");
  const [centralLogStrategy, setCentralLogStrategy] = useState("unknown");
  const [targetCentralRetentionDays, setTargetCentralRetentionDays] = useState(0);
  const [companyProfileID, setCompanyProfileID] = useState("company-workstation");
  const [companyProfileName, setCompanyProfileName] = useState("Estaciones de la empresa");
  const [companyProfileVersion, setCompanyProfileVersion] = useState("1.0.0");
  const [savedProfiles, setSavedProfiles] = useState<OrganizationProfileRecord[]>([]);
  const [selectedProfileKey, setSelectedProfileKey] = useState("");
  const [profileLibraryBusy, setProfileLibraryBusy] = useState(false);
  const [profileLibraryStatus, setProfileLibraryStatus] = useState<string | null>(null);
  const [profileLibraryError, setProfileLibraryError] = useState<string | null>(null);
  const [pendingDeleteProfileKey, setPendingDeleteProfileKey] = useState<string | null>(null);
  const [organizationControlIntents, setOrganizationControlIntents] = useState<OrganizationControlIntent[]>([]);
  const [windowHours, setWindowHours] = useState(24);
  const [limit, setLimit] = useState(200);
  const [includeProcesses, setIncludeProcesses] = useState(false);
  const [processAcknowledged, setProcessAcknowledged] = useState(false);
  const [job, setJob] = useState<SecurityCenterJob | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [expanded, setExpanded] = useState<string | null>(null);
  const [showAllEvents, setShowAllEvents] = useState(false);

  useEffect(() => {
    let active = true;
    securityCenterAPI.ListOrganizationProfiles()
      .then((records) => { if (active) setSavedProfiles(records); })
      .catch((cause) => {
        if (active) setProfileLibraryError(cause instanceof Error ? cause.message : "No se pudo abrir la biblioteca local de perfiles.");
      });
    return () => { active = false; };
  }, []);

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
  const selectedStoredProfile = savedProfiles.find((record) =>
    record.profile.id + "@" + record.profile.version === selectedProfileKey
  );
  const invalidOrganizationIntent = organizationControlIntents.find((item) =>
    Array.from(item.rationale.trim()).length < 10 ||
    (Boolean(item.scope_reference?.trim()) && !isValidScopeReference(item.scope_reference)) ||
    (scopeSensitiveControlIDs.has(item.control_id) &&
      ["required", "preferred"].includes(item.intent) &&
      !isValidScopeReference(item.scope_reference))
  );
  const invalidOrganizationIntentMessage = invalidOrganizationIntent
    ? Array.from(invalidOrganizationIntent.rationale.trim()).length < 10
      ? "Cada intención declarada necesita una justificación de al menos 10 caracteres."
      : invalidOrganizationIntent.scope_reference?.trim() && !isValidScopeReference(invalidOrganizationIntent.scope_reference)
        ? "La referencia de alcance debe usar entre 3 y 80 caracteres ASCII en minúsculas, números, guiones o puntos."
        : "Los controles sensibles requieren un alcance lógico de 3 a 80 caracteres (por ejemplo, critical-business-folders), sin rutas reales."
    : null;

  function applyStoredProfile(record: OrganizationProfileRecord) {
    const stored = record.profile;
    setSelectedProfileKey(stored.id + "@" + stored.version);
    setCompanyProfileID(stored.id);
    setCompanyProfileName(stored.name);
    setCompanyProfileVersion(stored.version);
    setOrganizationControlIntents((stored.controls ?? []).map((item) => ({ ...item })));
    setProfile(stored.base_profile);
    setDataSensitivity(stored.context.data_sensitivity);
    setRemovableMediaPolicy(stored.context.removable_media_policy);
    setSharedResourceRole(stored.context.shared_resource_role);
    setCentralLogStrategy(stored.context.central_log_strategy);
    setTargetCentralRetentionDays(stored.context.target_central_retention_days);
    setIncludeOrganizationContext(true);
    setProfileLibraryStatus("Perfil local seleccionado. Revisá su versión y contexto antes de evaluarlo.");
    setProfileLibraryError(null);
    setPendingDeleteProfileKey(null);
  }

  function changeOrganizationControlIntent(controlID: string, intent: OrganizationControlIntent["intent"] | "") {
    setOrganizationControlIntents((current) => {
      if (!intent) return current.filter((item) => item.control_id !== controlID);
      const existing = current.find((item) => item.control_id === controlID);
      if (existing) return current.map((item) => item.control_id === controlID ? { ...item, intent } : item);
      return [...current, { control_id: controlID, intent, rationale: "" }];
    });
  }

  function updateOrganizationControlField(controlID: string, field: "rationale" | "scope_reference", value: string) {
    setOrganizationControlIntents((current) =>
      current.map((item) => item.control_id === controlID ? { ...item, [field]: value } : item)
    );
  }

  async function refreshProfileLibrary() {
    const records = await securityCenterAPI.ListOrganizationProfiles();
    setSavedProfiles(records);
    return records;
  }

  function buildOrganizationProfile(): OrganizationProfile {
    return {
      schema_version: "1.0.0",
      id: companyProfileID.trim(),
      name: companyProfileName.trim(),
      version: companyProfileVersion.trim(),
      base_profile: profile,
      context: {
        data_sensitivity: dataSensitivity,
        removable_media_policy: removableMediaPolicy,
        shared_resource_role: sharedResourceRole,
        central_log_strategy: centralLogStrategy,
        target_central_retention_days: targetCentralRetentionDays,
      },
      controls: organizationControlIntents.map((item) => ({
        ...item,
        rationale: item.rationale.trim(),
        ...(item.scope_reference?.trim() ? { scope_reference: item.scope_reference.trim() } : {}),
      })),
    };
  }

  async function saveOrganizationProfile() {
    if (invalidOrganizationIntentMessage) {
      setProfileLibraryError(invalidOrganizationIntentMessage);
      return;
    }
    setProfileLibraryBusy(true);
    setProfileLibraryError(null);
    setProfileLibraryStatus(null);
    try {
      const record = await securityCenterAPI.SaveOrganizationProfile(buildOrganizationProfile());
      const records = await refreshProfileLibrary();
      const key = record.profile.id + "@" + record.profile.version;
      setSelectedProfileKey(key);
      setIncludeOrganizationContext(true);
      setProfileLibraryStatus("Perfil guardado localmente como " + record.profile.id + " · v" + record.profile.version + ". Guardar no significa que esté aprobado.");
      setPendingDeleteProfileKey(null);
      if (!records.some((item) => item.profile.id + "@" + item.profile.version === key)) {
        throw new Error("La versión guardada no apareció en la biblioteca local.");
      }
    } catch (cause) {
      setProfileLibraryError(cause instanceof Error ? cause.message : "No se pudo guardar el perfil empresarial.");
    } finally {
      setProfileLibraryBusy(false);
    }
  }

  async function importOrganizationProfile(event: ChangeEvent<HTMLInputElement>) {
    const file = event.target.files?.[0];
    event.target.value = "";
    if (!file) return;
    if (file.size < 1 || file.size > 32 * 1024) {
      setProfileLibraryError("El archivo debe tener entre 1 byte y 32 KiB.");
      return;
    }
    setProfileLibraryBusy(true);
    setProfileLibraryError(null);
    setProfileLibraryStatus(null);
    try {
      const raw = new TextDecoder("utf-8", { fatal: true }).decode(await file.arrayBuffer());
      const record = await securityCenterAPI.ImportOrganizationProfile(raw);
      const records = await refreshProfileLibrary();
      const stored = records.find((item) => item.profile.id === record.profile.id && item.profile.version === record.profile.version) ?? record;
      applyStoredProfile(stored);
      setProfileLibraryStatus("Perfil importado y validado: " + stored.profile.name + " · v" + stored.profile.version + ". La declaración aún requiere revisión del responsable.");
    } catch (cause) {
      setProfileLibraryError(cause instanceof Error ? cause.message : "No se pudo importar el perfil empresarial.");
    } finally {
      setProfileLibraryBusy(false);
    }
  }

  function exportOrganizationProfile() {
    if (!selectedStoredProfile) return;
    const json = JSON.stringify(selectedStoredProfile.profile, null, 2);
    const blob = new Blob([json], { type: "application/json;charset=utf-8" });
    const url = URL.createObjectURL(blob);
    const anchor = document.createElement("a");
    anchor.href = url;
    anchor.download = selectedStoredProfile.profile.id + "-" + selectedStoredProfile.profile.version + ".json";
    document.body.appendChild(anchor);
    anchor.click();
    anchor.remove();
    URL.revokeObjectURL(url);
    setProfileLibraryStatus("Se preparó una copia JSON exportable del perfil seleccionado.");
  }

  async function deleteOrganizationProfile() {
    if (!selectedStoredProfile) return;
    const key = selectedStoredProfile.profile.id + "@" + selectedStoredProfile.profile.version;
    if (pendingDeleteProfileKey !== key) {
      setPendingDeleteProfileKey(key);
      setProfileLibraryStatus("Volvé a pulsar «Confirmar eliminación» para borrar sólo esta versión.");
      return;
    }
    setProfileLibraryBusy(true);
    setProfileLibraryError(null);
    try {
      await securityCenterAPI.DeleteOrganizationProfile(selectedStoredProfile.profile.id, selectedStoredProfile.profile.version);
      await refreshProfileLibrary();
      setSelectedProfileKey("");
      setPendingDeleteProfileKey(null);
      setProfileLibraryStatus("Se eliminó la versión seleccionada. Las demás versiones se conservaron.");
    } catch (cause) {
      setProfileLibraryError(cause instanceof Error ? cause.message : "No se pudo eliminar la versión.");
    } finally {
      setProfileLibraryBusy(false);
    }
  }

  async function start() {
    setError(null);
    if (includeOrganizationContext && invalidOrganizationIntentMessage) {
      setError(invalidOrganizationIntentMessage);
      return;
    }
    setExpanded(null);
    setShowAllEvents(false);
    try {
      const organizationProfile = includeOrganizationContext ? buildOrganizationProfile() : undefined;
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
        {["Resumen", "Diagnóstico", "Procesos", "Actividad", "Orientación", "Seguridad", "Mantenimiento", "Discos", "Red", "Herramientas"].map((name) => {
          const view: WorkspaceView | null = name === "Resumen" ? "overview" : name === "Diagnóstico" ? "diagnosis" : name === "Procesos" ? "processes" : name === "Actividad" ? "teamActivity" : name === "Orientación" ? "activityReview" : name === "Seguridad" ? "security" : name === "Mantenimiento" ? "maintenance" : name === "Herramientas" ? "toolbox" : null;
          const active = view === activeView;
          return <button key={name} type="button" className={"nav-item " + (active ? "active" : "")} disabled={view === null} onClick={() => { if (view) setActiveView(view); }} aria-current={active ? "page" : undefined}>
            <span>{name}</span>{view ? (active ? <i className="nav-active-indicator"/> : <small>Abrir</small>) : <small>Pronto</small>}
          </button>;
        })}
      </nav>
      <div className="sidebar-bottom"><div className="offline-card"><Icon name="lock" size={16}/><div><strong>Procesamiento local</strong><small>Los informes no se envían a terceros.</small></div></div><div className="sidebar-version">Módulo Desktop · Inicial</div></div>
    </aside>
    <main className="main-panel">
      <header className="topbar"><div>Field　›　<strong>{{ overview: "Resumen", diagnosis: "Diagnóstico", processes: "Procesos", teamActivity: "Actividad", activityReview: "Orientación", security: "Seguridad", maintenance: "Mantenimiento", toolbox: "Herramientas" }[activeView]}</strong></div><div className="local-indicator"><i/>Equipo local</div></header>
      <OverviewPage hidden={activeView !== "overview"} onNavigate={setActiveView}/>
      <div className="page-content" hidden={activeView !== "security"}>
        <section className="page-heading"><div><div className="eyebrow">CENTRO DE SEGURIDAD</div><h1>Postura y evidencia</h1><p>Conocé qué controles están configurados y qué eventos existen en el historial retenido.</p></div><div className="heading-status"><Pill status={running ? "running" : posture?.collection_status}/><span>{job ? "Última consulta: " + dateLabel(report?.generated_at) : "Todavía no se ejecutó una consulta"}</span></div></section>
        <section className="run-panel">
          <div className="run-panel-copy"><span className="run-icon"><Icon name="shield" size={19}/></span><div><strong>Evaluación local</strong><p>Lectura de solo consulta. No se activan políticas ni se cambian permisos.</p></div></div>
          <div className="run-controls">
            <label className="select-field"><span>Perfil de uso</span><select value={profile} onChange={(e) => { setProfile(e.target.value); setSelectedProfileKey(""); }} disabled={running}>{profiles.map((item) => <option value={item.value} key={item.value}>{item.label}</option>)}</select></label>
            <label className="select-field compact"><span>Historial</span><select value={windowHours} onChange={(e) => setWindowHours(Number(e.target.value))} disabled={running}><option value={24}>24 horas</option><option value={72}>3 días</option><option value={168}>7 días</option></select></label>
            <label className="select-field compact"><span>Límite</span><select value={limit} onChange={(e) => setLimit(Number(e.target.value))} disabled={running}><option value={100}>100 eventos</option><option value={200}>200 eventos</option><option value={500}>500 eventos</option></select></label>
            {running ? <button className="primary-button cancel-button" onClick={cancel} type="button"><Icon name="stop" size={16}/>Cancelar</button> : <button className="primary-button" onClick={start} type="button" disabled={(includeProcesses && !processAcknowledged) || (includeOrganizationContext && Boolean(invalidOrganizationIntent))}><Icon name="play" size={16}/>Evaluar equipo</button>}
          </div>
          <div className="process-consent">
            <label className="check-row"><input type="checkbox" checked={includeProcesses} disabled={running} onChange={(e) => { setIncludeProcesses(e.target.checked); setProcessAcknowledged(false); }}/><span>Incluir eventos de creación de procesos (4688)</span><small>Opcional</small></label>
            {includeProcesses && <label className="consent-row"><input type="checkbox" checked={processAcknowledged} disabled={running} onChange={(e) => setProcessAcknowledged(e.target.checked)}/><span>Entiendo que el informe puede revelar nombres de cuentas y rutas de ejecutables. No se recopilará la línea de comandos.</span></label>}
          </div>
          <div className="company-context">
            <label className="check-row"><input type="checkbox" checked={includeOrganizationContext} disabled={running} onChange={(e) => setIncludeOrganizationContext(e.target.checked)}/><span>Incluir contexto de la empresa en las recomendaciones</span><small>Opcional</small></label>
            <div className="company-profile-library">
              <label className="select-field company-profile-picker"><span>Perfil empresarial guardado en este equipo</span><select value={selectedProfileKey} disabled={profileLibraryBusy || running} onChange={(e) => {
                const record = savedProfiles.find((item) => item.profile.id + "@" + item.profile.version === e.target.value);
                if (record) applyStoredProfile(record);
                else { setSelectedProfileKey(""); setPendingDeleteProfileKey(null); }
              }}><option value="">Contexto manual / sin perfil guardado</option>{savedProfiles.map((record) => <option value={record.profile.id + "@" + record.profile.version} key={record.profile.id + "@" + record.profile.version}>{record.profile.name} · v{record.profile.version}</option>)}</select></label>
              <label className="profile-file-label">Importar JSON
                <input type="file" accept=".json,application/json" disabled={profileLibraryBusy || running} onChange={importOrganizationProfile}/>
              </label>
              {selectedStoredProfile && <div className="profile-library-actions">
                <button type="button" className="profile-secondary-button" onClick={exportOrganizationProfile} disabled={profileLibraryBusy || running}>Exportar JSON</button>
                <button type="button" className="profile-secondary-button profile-delete-button" onClick={deleteOrganizationProfile} disabled={profileLibraryBusy || running}>{pendingDeleteProfileKey === selectedProfileKey ? "Confirmar eliminación" : "Eliminar versión"}</button>
              </div>}
            </div>
            {profileLibraryBusy && <p className="company-context-note">Procesando biblioteca local…</p>}
            {profileLibraryStatus && <p className="profile-library-status" role="status">{profileLibraryStatus}</p>}
            {profileLibraryError && <p className="profile-library-error" role="alert">{profileLibraryError}</p>}
            {includeOrganizationContext && <>
              <p className="company-context-note">Los perfiles se guardan sólo en este usuario y equipo. Cada versión es inmutable; para cambiarla, incrementá SemVer. Guardar o importar no significa aprobación ni aplica políticas.</p>
              <div className="company-context-fields company-profile-identity">
                <label className="select-field"><span>ID estable</span><input value={companyProfileID} disabled={running} onChange={(e) => setCompanyProfileID(e.target.value)}/></label>
                <label className="select-field"><span>Nombre visible</span><input value={companyProfileName} disabled={running} onChange={(e) => setCompanyProfileName(e.target.value)}/></label>
                <label className="select-field"><span>Versión SemVer</span><input value={companyProfileVersion} disabled={running} onChange={(e) => setCompanyProfileVersion(e.target.value)}/></label>
              </div>
              <div className="company-context-fields">
                <label className="select-field"><span>Sensibilidad de datos</span><select value={dataSensitivity} disabled={running} onChange={(e) => setDataSensitivity(e.target.value)}><option value="unknown">No definida</option><option value="internal">Interna</option><option value="confidential">Confidencial</option><option value="regulated">Regulada</option></select></label>
                <label className="select-field"><span>Política de medios USB</span><select value={removableMediaPolicy} disabled={running} onChange={(e) => setRemovableMediaPolicy(e.target.value)}><option value="unknown">No definida</option><option value="allowed">Permitidos</option><option value="restricted">Restringidos</option><option value="blocked">Bloqueados</option></select></label>
                <label className="select-field"><span>Rol de recursos compartidos</span><select value={sharedResourceRole} disabled={running} onChange={(e) => setSharedResourceRole(e.target.value)}><option value="unknown">No definido</option><option value="none">No aloja recursos</option><option value="client">Cliente</option><option value="host">Anfitrión</option><option value="both">Cliente y anfitrión</option></select></label>
                <label className="select-field"><span>Estrategia de registros</span><select value={centralLogStrategy} disabled={running} onChange={(e) => { setCentralLogStrategy(e.target.value); if (e.target.value !== "centralized") setTargetCentralRetentionDays(0); }}><option value="unknown">No definida</option><option value="local_only">Solo local</option><option value="centralized">Centralizados</option></select></label>
                <label className="select-field"><span>Retención central objetivo</span><select value={targetCentralRetentionDays} disabled={running || centralLogStrategy !== "centralized"} onChange={(e) => setTargetCentralRetentionDays(Number(e.target.value))}><option value={0}>Sin objetivo definido</option><option value={30}>30 días</option><option value={60}>60 días</option><option value={90}>90 días</option><option value={180}>180 días</option><option value={365}>365 días</option></select></label>
              </div>
              <p className="company-context-note">{organizationControlIntents.length} intenciones de control en este borrador.</p>
               <section className="organization-control-editor">
                 <div className="organization-control-editor-heading">
                   <strong>Intenciones de la empresa por control</strong>
                   <p>Documentá qué espera el responsable. «Sin declaración» conserva el criterio del perfil base. Esto no activa ni desactiva auditoría.</p>
                 </div>
                 <div className="organization-control-grid">
                   {organizationControls.map((control) => {
                     const item = organizationControlIntents.find((candidate) => candidate.control_id === control.id);
                     const scopeRelevant = scopeSensitiveControlIDs.has(control.id);
                     const scopeRequired = Boolean(item && scopeRelevant && ["required", "preferred"].includes(item.intent));
                     return <article className="organization-control-card" key={control.id}>
                       <div className="organization-control-copy"><strong>{control.label}</strong><p>{control.help}</p></div>
                       <label className="select-field">
                         <span>Intención declarada</span>
                         <select value={item?.intent ?? ""} disabled={running} onChange={(event) => changeOrganizationControlIntent(control.id, event.target.value as OrganizationControlIntent["intent"] | "")}>
                           <option value="">Sin declaración específica</option>
                           <option value="required">Obligatorio</option>
                           <option value="preferred">Preferido</option>
                           <option value="optional">Opcional</option>
                           <option value="not_required">No requerido</option>
                           <option value="review">Pendiente de revisión</option>
                         </select>
                       </label>
                       {item && <div className="organization-control-fields">
                         <label className="select-field">
                           <span>Justificación del responsable · mínimo 10 caracteres</span>
                           <input maxLength={400} value={item.rationale} disabled={running} placeholder="Explicá la necesidad y el motivo empresarial." onChange={(event) => updateOrganizationControlField(control.id, "rationale", event.target.value)}/>
                         </label>
                         {scopeRelevant && <label className="select-field">
                           <span>Alcance lógico {scopeRequired ? "· obligatorio" : "· opcional"}</span>
                           <input maxLength={80} value={item.scope_reference ?? ""} disabled={running} placeholder="critical-business-folders" onChange={(event) => updateOrganizationControlField(control.id, "scope_reference", event.target.value)}/>
                           <small>Usá un alias, nunca una ruta, unidad, carpeta o nombre de usuario.</small>
                         </label>}
                       </div>}
                     </article>;
                   })}
                 </div>
                 {invalidOrganizationIntentMessage && <p className="profile-library-error control-intent-error" role="alert">{invalidOrganizationIntentMessage}</p>}
               </section>

              <div className="profile-library-save-row"><button type="button" className="profile-save-button" onClick={saveOrganizationProfile} disabled={profileLibraryBusy || running || Boolean(invalidOrganizationIntent)}>Guardar versión local</button><span>La evaluación usa los valores actuales del formulario, guardados o no.</span></div>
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
      <ProcessActivityPage hidden={activeView !== "processes"} />
      <SystemActivityPage hidden={activeView !== "teamActivity"} />
      <ActivityReviewPage hidden={activeView !== "activityReview"} />
      <DiagnosticPage hidden={activeView !== "diagnosis"} onOpenActivityReview={() => setActiveView("activityReview")} />
      <WindowsMaintenancePage hidden={activeView !== "maintenance"} />
      <ToolboxPage hidden={activeView !== "toolbox"} onOpenMaintenance={() => setActiveView("maintenance")} onOpenDiagnosis={() => setActiveView("diagnosis")} />
    </main>
  </div>;
}
