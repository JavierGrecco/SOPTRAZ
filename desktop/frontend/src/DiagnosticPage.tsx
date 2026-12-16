import { useEffect, useRef, useState } from "react";
import { pcCheckAPI } from "./bridge";
import type { PCCheckJob, PCCheckReport, PCCheckFinding, PCCheckTriageStep } from "./types";
import "./diagnostics.css";

const MAX_SMART_CAPTURE_BYTES = 1_048_576;

function dateLabel(value?: Date | string | null): string {
  if (!value) return "—";
  const date = value instanceof Date ? value : new Date(value);
  if (Number.isNaN(date.getTime())) return "Fecha no disponible";
  return new Intl.DateTimeFormat("es-AR", { dateStyle: "medium", timeStyle: "short" }).format(date);
}
function statusLabel(value?: string): string {
  const labels: Record<string, string> = {
    running: "En ejecución", completed: "Finalizado", cancelled: "Cancelado",
    healthy: "Sin alertas en datos evaluados", not_requested: "No solicitado",
    attention: "Requiere atención", incomplete: "Cobertura incompleta",
    no_major_findings: "Sin hallazgos importantes", ok: "Completo",
    partial: "Parcial", available: "Disponible", unavailable: "No disponible",
    unsupported: "No soportado", permission_denied: "Permiso denegado",
    timed_out: "Tiempo agotado", insufficient_evidence: "Evidencia insuficiente",
    unknown: "Desconocido", critical: "Crítico",
    warning: "Advertencia", info: "Informativo", nominal: "Normal informado",
    fair: "Intermedio", serious: "Elevado", charging: "Cargando",
    discharging: "Usando batería", full: "Completa", not_charging: "No cargando",
    ac: "Alimentación externa", battery: "Batería", ups: "UPS",
  };
  return labels[value ?? ""] ?? (value || "Sin datos");
}
function bootMarkerLabel(value: string): string {
  const labels: Record<string, string> = {
    unexpected_shutdown: "Reinicio inesperado",
    bugcheck: "BugCheck",
  };
  return labels[value] ?? "Marcador de reinicio";
}
function statusTone(value?: string): string {
  if (["completed", "no_major_findings", "ok", "available", "nominal", "full", "healthy"].includes(value ?? "")) return "success";
  if (["attention", "incomplete", "partial", "warning", "serious", "fair", "timed_out", "running"].includes(value ?? "")) return "warning";
  if (["critical", "permission_denied"].includes(value ?? "")) return "danger";
  return "neutral";
}
function Pill({ value }: { value?: string }) {
  return <span className={"diag-pill " + statusTone(value)}>{statusLabel(value)}</span>;
}
function formatBytes(value?: number | null): string {
  if (value === undefined || value === null || !Number.isFinite(value) || value < 0) return "—";
  if (value === 0) return "0 B";
  const units = ["B", "KB", "MB", "GB", "TB", "PB"];
  const exponent = Math.min(Math.floor(Math.log(value) / Math.log(1024)), units.length - 1);
  const amount = value / Math.pow(1024, exponent);
  return new Intl.NumberFormat("es-AR", { maximumFractionDigits: exponent >= 3 ? 1 : 0 }).format(amount) + " " + units[exponent];
}
function percent(value?: number | null): string {
  if (value === undefined || value === null || !Number.isFinite(value)) return "—";
  return new Intl.NumberFormat("es-AR", { maximumFractionDigits: 1 }).format(value) + "%";
}
function formatCounter(value?: number | null, unit?: string): string {
  if (value === undefined || value === null) return "—";
  // JavaScript numbers cannot represent every uint64 exactly. Never display a
  // rounded controller counter as though it were the original value.
  if (!Number.isSafeInteger(value) || value < 0) return "No disponible con precisión exacta";
  const formatted = new Intl.NumberFormat("es-AR", { maximumFractionDigits: 0 }).format(value);
  return unit ? formatted + " " + unit : formatted;
}
function nvmeWarningMask(value?: number | null): string {
  if (value === undefined || value === null) return "—";
  if (!Number.isInteger(value) || value < 0 || value > 255) return "Dato inválido";
  return "0x" + value.toString(16).padStart(2, "0").toUpperCase();
}
function safeWidth(value?: number | null): string {
  if (value === undefined || value === null || !Number.isFinite(value)) return "0%";
  return Math.min(100, Math.max(0, value)) + "%";
}
function FindingCard({ item, onOpenActivityReview }: { item: PCCheckFinding; onOpenActivityReview: () => void }) {
  const hasMemoryProcessContext = item.code === "cross_source_memory_process_context";
  return <article className="diag-finding">
    <span className={"diag-finding-mark " + item.severity}/>
    <div className="diag-finding-content">
      <div className="diag-finding-title"><strong>{item.title}</strong><Pill value={item.severity}/></div>
      <p>{item.evidence}</p>
      <div className="diag-recommendation"><b>Qué revisar</b><span>{item.recommendation}</span></div>
      {hasMemoryProcessContext && <div className="diag-finding-followup">
        <p>Esta captura es puntual. Para comprobar si la carga se mantiene y qué actividad coincide en el tiempo, realizá una medición conjunta mientras se reproduce la lentitud.</p>
        <button type="button" onClick={onOpenActivityReview}>Abrir orientación de actividad <span aria-hidden="true">→</span></button>
      </div>}
    </div>
  </article>;
}

const triagePriorityLabels: Record<string, string> = {
  immediate: "Atender primero",
  high: "Prioridad alta",
  review: "Revisión",
  verify: "Completar evidencia",
};
function TriageCard({ item }: { item: PCCheckTriageStep }) {
  return <article className="diag-triage-step">
    <div className="diag-triage-heading">
      <span className="diag-triage-order">{item.order}</span>
      <div>
        <strong>{item.title}</strong>
        <small>{triagePriorityLabels[item.priority] || "Revisión"} · {item.finding_count} señal(es) vinculada(s)</small>
      </div>
      <Pill value={item.severity}/>
    </div>
    <p>{item.reason}</p>
    <ol>{(item.checks ?? []).map((check, index) => <li key={index}>{check}</li>)}</ol>
    <small className="diag-triage-scope">Ejecución automática: {item.execution_enabled ? "habilitada" : "deshabilitada"} · Revisión guiada, no causa raíz confirmada.</small>
  </article>;
}
function Metric({ label, value, detail }: { label: string; value: string; detail: string }) {
  return <div className="diag-metric"><span>{label}</span><strong>{value}</strong><small>{detail}</small></div>;
}


function exportText(value?: string | number | null): string {
  return String(value ?? "Sin datos")
    .replace(/[\u0000-\u001F\u007F]/g, " ")
    .replace(/\s+/g, " ")
    .replace(/([\\`*_{}\[\]()#+.!|>])/g, "\\$1")
    .trim() || "Sin datos";
}
function exportBlock(value?: string | null): string {
  const cleaned = (value ?? "").replace(/[\u0000-\u0008\u000B\u000C\u000E-\u001F\u007F]/g, "").trim();
  if (!cleaned) return "> Sin datos.";
  return cleaned.split(/\r?\n/).slice(0, 30).map(line =>
    "> " + line.replace(/([\\`*_{}\[\]()#+.!|>])/g, "\\$1")
  ).join("\n");
}
function buildPCCheckMarkdown(report: PCCheckReport, jobStatus?: string): string {
  const generated = new Date(report.generated_at);
  const generatedLabel = Number.isNaN(generated.getTime()) ? "Fecha no disponible" : generated.toISOString();
  const host = report.host ?? {};
  const collections = [
    ["Sistema", report.collections.system],
    ["Procesos", report.collections.processes],
    ["Servicios", report.collections.services],
    ["Dispositivos PnP", report.collections.device_errors],
    ["Batería", report.collections.battery],
    ["Térmica", report.collections.thermal],
    ["Registros del sistema", report.collections.event_logs],
    ["Almacenamiento SMART", report.collections.storage],
    ["Gráficos / GPU", report.collections.graphics],
  ] as const;
  const findings = (report.findings ?? []).slice(0, 50);
  const triage = (report.triage ?? []).slice(0, 30);
  const lines: string[] = [
    "# SOPTRAZ Field — Informe técnico de diagnóstico",
    "",
    `- Generado (UTC): ${generatedLabel}`,
    `- Versión del informe: ${exportText(report.schema_version)}`,
    `- Estado: ${exportText(statusLabel(report.status))}`,
    `- Resultado de la captura: ${exportText(jobStatus === "cancelled" ? "Cancelada; revisar cobertura parcial" : jobStatus === "completed" ? "Finalizada" : "No informado")}`,
    "",
    "## Resumen",
    "",
    exportBlock(report.summary),
    "",
    "## Equipo",
    "",
    `- Sistema: ${exportText(host.os || host.platform)}`,
    `- Versión/build: ${exportText(host.platform_version)}`,
    `- Arquitectura: ${exportText(host.architecture)}`,
    `- Procesador: ${exportText(host.cpu_model)}`,
    `- Núcleos físicos/lógicos: ${exportText(host.physical_cores)} / ${exportText(host.logical_cores)}`,
    "",
    "## Mediciones agregadas",
    "",
    `- Memoria RAM: ${report.memory?.available ? percent(report.memory.used_percent) + " en uso (" + formatBytes(report.memory.available_bytes) + " disponibles de " + formatBytes(report.memory.total_bytes) + ")" : "No disponible"}`,
    `- Procesos: ${report.processes?.total ?? "Sin datos"} detectados; ${report.processes?.inspected ?? 0} inspeccionados${report.processes?.truncated ? " (muestra truncada)" : ""}`,
    `- Servicios: ${report.services?.returned ?? 0} devueltos; ${report.services?.inspected ?? 0} inspeccionados${report.services?.truncated ? " (muestra truncada)" : ""}`,
    `- Dispositivos con código de problema: ${report.device_errors?.returned ?? "Fuente no disponible"}`,
    `- Eventos: ${report.event_logs ? report.event_logs.returned_count + " devueltos en " + report.event_logs.window_hours + " h" + (report.event_logs.truncated ? " (muestra truncada)" : "") : "Fuente no disponible"}`,
    `- Captura SMART adjunta: ${report.storage ? exportText(statusLabel(report.storage.status)) : "No adjuntada"}`,
    `- Inventario gráfico: ${report.graphics ? report.graphics.adapter_count + " adaptador(es) · aceleración " + statusLabel(report.graphics.acceleration_status) : "No disponible"}`,
    "",
    "## Cobertura de las fuentes",
    "",
    ...collections.map(([name, value]) => `- ${name}: ${exportText(statusLabel(value))}`),
    "",
    "## Hallazgos",
    "",
  ];
  if (report.graphics) {
    lines.push(
      "## Inventario gráfico / GPU",
      "",
      "- Cobertura: " + exportText(statusLabel(report.graphics.collection_status)),
      "- Aceleración activa: " + exportText(statusLabel(report.graphics.acceleration_status)),
      "- Adaptadores observados: " + report.graphics.adapter_count,
      ""
    );
    for (const adapter of (report.graphics.adapters ?? []).slice(0, 16)) {
      lines.push("- " + exportText(adapter.name) + " · " + exportText(adapter.vendor) + " · proveedor " + exportText(adapter.driver_name) + " · versión " + exportText(adapter.driver_version));
    }
    lines.push(exportBlock(report.graphics.interpretation_note), "");
  }
  if (findings.length === 0) lines.push("No se generaron hallazgos estructurados en esta captura.");
  for (const finding of findings) {
    lines.push(
      `### ${exportText(statusLabel(finding.severity))} — ${exportText(finding.title)}`,
      "",
      `- Código: \`${exportText(finding.code)}\``,
      `- Área: ${exportText(finding.category)}`,
      "",
      "**Evidencia**",
      "",
      exportBlock(finding.evidence),
      "",
      "**Qué revisar**",
      "",
      exportBlock(finding.recommendation),
      ""
    );
  }
  if ((report.findings ?? []).length > findings.length) {
    lines.push(`Se omitieron ${(report.findings ?? []).length - findings.length} hallazgos adicionales del resumen exportado.`, "");
  }
  lines.push("## Secuencia sugerida de revisión", "");
  if (triage.length === 0) lines.push("No hay pasos de revisión estructurados para esta captura.", "");
  for (const step of triage) {
    lines.push(
      `### ${step.order}. ${exportText(step.title)}`,
      "",
      `- Prioridad: ${exportText(statusLabel(step.priority))}`,
      `- Señales agrupadas: ${step.finding_count}`,
      exportBlock(step.reason),
      "",
      ...(step.checks ?? []).slice(0, 12).map(check => `- ${exportText(check)}`),
      `- Ejecución automática: ${step.execution_enabled ? "habilitada" : "deshabilitada"}`,
      ""
    );
  }
  lines.push(
    "## Alcance y límites",
    "",
    exportBlock(report.scope_note),
    "",
    exportBlock(report.interpretation_note),
    "",
    "## Privacidad y uso del documento",
    "",
    "Este resumen no incluye el archivo SMART original, números de serie, WWN, hostname, argumentos de procesos ni registros nativos en bruto. Incluye información técnica del equipo, mediciones agregadas, códigos/nombres de dispositivos reportados y texto resumido de hallazgos. Revisá el documento antes de compartirlo con el cliente o terceros.",
    "",
    "Este archivo es un resumen exportado de una captura de diagnóstico. No crea una intervención persistente, no registra por sí mismo cliente/técnico responsable ni aprobación, y no constituye una certificación de causa raíz.",
    "",
    "SOPTRAZ Field · Solo lectura · No aplica reparaciones ni modificaciones.",
    ""
  );
  return lines.join("\n");
}
function downloadPCCheckReport(report: PCCheckReport, jobStatus?: string): void {
  const content = buildPCCheckMarkdown(report, jobStatus);
  const date = new Date(report.generated_at);
  const stamp = Number.isNaN(date.getTime()) ? "sin-fecha" : date.toISOString().replace(/[:.]/g, "-").replace(/Z$/, "Z");
  const blob = new Blob(["\uFEFF", content], { type: "text/markdown;charset=utf-8" });
  const url = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = url;
  link.download = `soptraz-diagnostico-${stamp}.md`;
  link.style.display = "none";
  document.body.appendChild(link);
  link.click();
  link.remove();
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export default function DiagnosticPage({ hidden, onOpenActivityReview }: { hidden: boolean; onOpenActivityReview: () => void }) {
  const [job, setJob] = useState<PCCheckJob | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [starting, setStarting] = useState(false);
  const [storageFile, setStorageFile] = useState<File | null>(null);
  const storageFileInput = useRef<HTMLInputElement | null>(null);
  const running = job?.status === "running";

  useEffect(() => {
    if (!job || job.status !== "running") return;
    let active = true;
    const timer = window.setTimeout(async () => {
      try {
        const next = await pcCheckAPI.GetPCCheckJob(job.id);
        if (active) setJob(next);
      } catch (cause) {
        if (active) setError(cause instanceof Error ? cause.message : "No se pudo consultar el estado del diagnóstico.");
      }
    }, 700);
    return () => { active = false; window.clearTimeout(timer); };
  }, [job]);

  async function start() {
    setError(null);
    setStarting(true);
    try {
      if (storageFile && storageFile.size > MAX_SMART_CAPTURE_BYTES) {
        throw new Error("La captura SMART supera el límite de 1 MiB.");
      }
      const selectedStorageFile = storageFile;
      const next = selectedStorageFile
        ? await pcCheckAPI.StartPCCheckWithStorageCapture(await selectedStorageFile.text())
        : await pcCheckAPI.StartPCCheck();
      setJob(next);
      // Drop the browser File reference after the backend accepts the capture.
      // Keep it selected on failure so the technician can retry without reselecting.
      if (selectedStorageFile) clearStorageFile();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "No se pudo iniciar el diagnóstico local.");
    } finally {
      setStarting(false);
    }
  }
  function clearStorageFile() {
    setStorageFile(null);
    if (storageFileInput.current) storageFileInput.current.value = "";
  }
  async function cancel() {
    if (!job) return;
    try {
      await pcCheckAPI.CancelPCCheck(job.id);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "No se pudo cancelar el diagnóstico.");
    }
  }

  const report: PCCheckReport | undefined = job?.report;
  const host = report?.host;
  const memory = report?.memory;
  const volumes = report?.volumes ?? [];
  const findings = report?.findings ?? [];
  const triage = report?.triage ?? [];
  const issues = report?.device_errors?.issues ?? [];
  const events = report?.event_logs?.recent ?? [];
  const battery = report?.battery;
  const thermal = report?.thermal;
  const collections = report?.collections;
  const eventCounts = report?.event_logs?.category_counts ?? {};
  const eventCategoryList = Object.entries(eventCounts).sort((a, b) => b[1] - a[1]);
  const storage = report?.storage;
  const graphicsReport = report?.graphics;

  const collectionItems = collections ? [
    ["Sistema", collections.system],
    ["Procesos", collections.processes],
    ["Servicios", collections.services],
    ["Dispositivos", collections.device_errors],
    ["Batería", collections.battery],
    ["Temperatura", collections.thermal],
    ["Registros", collections.event_logs],
    ["Almacenamiento SMART", collections.storage || "not_requested"],
    ["Gráficos / GPU", collections.graphics],
  ] as const : [];

  return <div className="page-content diag-page" hidden={hidden}>
    <section className="page-heading">
      <div>
        <div className="eyebrow">DIAGNÓSTICO DEL EQUIPO</div>
        <h1>Diagnóstico integral</h1>
        <p>Un primer panorama del estado local: hardware reportado, recursos, dispositivos, sensores y registros disponibles.</p>
      </div>
      <div className="heading-status">
        <Pill value={running ? "running" : report?.status}/>
        <span>{report ? "Última captura: " + dateLabel(report.generated_at) : "Todavía no se ejecutó una captura"}</span>
      </div>
    </section>

    <section className="diag-run-panel">
      <div className="diag-run-copy">
        <div className="diag-run-symbol">PC</div>
        <div>
          <strong>Revisión local de solo lectura</strong>
          <p>Consulta fuentes nativas y construye una evaluación. No repara ni modifica el equipo. SMART solo se incorpora cuando adjuntás una captura JSON existente.</p>
        </div>
      </div>
      <div className="diag-run-actions">
        <span className="diag-mode-note">Sin elevación automática · Sin cambios</span>
        <input ref={storageFileInput} className="diag-file-input" type="file" accept=".json,application/json"
          aria-label="Seleccionar captura SMART JSON"
          onChange={(event) => {
            const file = event.currentTarget.files?.[0] ?? null;
            if (!file) return;
            if (file.size > MAX_SMART_CAPTURE_BYTES) {
              setError("La captura SMART supera el límite de 1 MiB.");
              event.currentTarget.value = "";
              return;
            }
            setError(null);
            setStorageFile(file);
          }}
        />
        <div className="diag-storage-attach">
          <button className="diag-attach-button" type="button" disabled={running || starting}
            onClick={() => storageFileInput.current?.click()}>Adjuntar captura SMART</button>
          {storageFile && <span className="diag-selected-capture">
            <span>{storageFile.name} · {formatBytes(storageFile.size)}</span>
            <button type="button" disabled={running || starting} onClick={clearStorageFile}>Quitar</button>
          </span>}
        </div>
        {running
          ? <button className="primary-button cancel-button" type="button" onClick={cancel}>Cancelar diagnóstico</button>
          : <button className="primary-button" type="button" disabled={starting} onClick={start}>
              <span aria-hidden="true">▶</span> {starting ? "Preparando captura..." : "Diagnosticar equipo"}
            </button>}
      </div>
    </section>

    {error && <div className="error-banner" role="alert"><span>{error}</span><button type="button" onClick={() => setError(null)}>Cerrar</button></div>}
    {running && <div className="progress-line"><i/><p>Revisando las fuentes locales. Cada módulo tiene un límite de tiempo propio; los datos no disponibles se informan como tales.</p></div>}
    {job?.status === "cancelled" && <div className="info-banner">La captura se canceló. Los datos parciales que alcanzaron a recolectarse se conservan identificados como incompletos.</div>}

    {!report ? <section className="diag-empty">
      <div className="diag-empty-mark">S</div>
      <strong>Listo para revisar este equipo</strong>
      <p>Iniciá el diagnóstico para obtener información del sistema, memoria, volúmenes, procesos, servicios, dispositivos, gráficos/GPU, batería, temperatura y registros soportados. También podés adjuntar una captura SMART JSON existente.</p>
    </section> : <>
      <section className="diag-summary">
        <div className="diag-summary-copy">
          <div className="diag-summary-head"><Pill value={report.status}/><span>Informe {report.schema_version}</span><span>{dateLabel(report.generated_at)}</span></div>
          <h2>{report.summary}</h2>
          <p>{host?.os || host?.platform || "Sistema operativo no identificado"} {host?.platform_version ? "· " + host.platform_version : ""} {host?.architecture ? "· " + host.architecture : ""}</p>
        </div>
        <div className="diag-summary-actions">
          <div className="diag-summary-flags">
            <span><i className={report.mutations_applied ? "is-warning" : ""}/>{report.mutations_applied ? "Se registraron cambios" : "Sin modificaciones"}</span>
            <span><i className={report.active_network_tests ? "is-warning" : ""}/>{report.active_network_tests ? "Hubo pruebas de red activas" : "Sin pruebas de red activas"}</span>
          </div>
          <button className="diag-export-button" type="button" onClick={() => downloadPCCheckReport(report, job?.status)}>
            Descargar informe (.md)
          </button>
          <small className="diag-export-note">Resumen técnico revisable; no incluye la captura SMART original ni registros nativos en bruto.</small>
        </div>
      </section>

      <section className="diag-metrics">
        <Metric label="Memoria en uso" value={memory?.available ? percent(memory.used_percent) : "—"} detail={memory?.available ? formatBytes(memory.used_bytes) + " de " + formatBytes(memory.total_bytes) : "Dato no disponible"}/>
        <Metric label="Procesos" value={String(report.processes.total)} detail={report.processes.truncated ? "Inventario limitado / truncado" : report.processes.inspected + " inspeccionados"}/>
        <Metric label="Servicios" value={String(report.services.returned)} detail={report.services.truncated ? "Inventario limitado / truncado" : report.services.inspected + " inspeccionados"}/>
        <Metric label="Errores PnP" value={String(report.device_errors?.returned ?? "—")} detail={report.device_errors ? (report.device_errors.truncated ? "Consulta truncada" : "Dispositivos con código de problema") : "Fuente no disponible"}/>
        <Metric label="Adaptadores GPU" value={String(graphicsReport?.adapter_count ?? "—")} detail={graphicsReport ? "Aceleración: " + statusLabel(graphicsReport.acceleration_status) : "Fuente no disponible"}/>
      </section>

      <section className="diag-grid">
        <article className="diag-panel">
          <div className="diag-panel-heading"><div><div className="panel-kicker">HARDWARE Y SISTEMA</div><h2>Equipo detectado</h2></div><Pill value={report.collections.system}/></div>
          <dl className="diag-host-list">
            <div><dt>Sistema</dt><dd>{host?.os || host?.platform || "No informado"}</dd></div>
            <div><dt>Versión</dt><dd>{host?.platform_version || "No informada"}</dd></div>
            <div><dt>Arquitectura</dt><dd>{host?.architecture || "No informada"}</dd></div>
            <div><dt>Procesador</dt><dd>{host?.cpu_model || "No informado"}</dd></div>
            <div><dt>Núcleos físicos</dt><dd>{host?.physical_cores ?? "—"}</dd></div>
            <div><dt>Procesadores lógicos</dt><dd>{host?.logical_cores ?? "—"}</dd></div>
          </dl>
          <div className="diag-memory-detail">
            <div className="diag-meter-label"><span>Memoria RAM</span><strong>{memory?.available ? percent(memory.used_percent) : "Desconocida"}</strong></div>
            <div className="diag-meter"><i style={{ width: safeWidth(memory?.available ? memory.used_percent : null) }}/></div>
            <small>{memory?.available ? formatBytes(memory.available_bytes) + " disponibles de " + formatBytes(memory.total_bytes) : "La API no entregó una medición válida."}</small>
            <div className="diag-meter-label"><span>Memoria virtual / swap</span><strong>{memory?.swap_available ? percent(memory.swap_used_percent) : "No disponible"}</strong></div>
            {memory?.swap_available && <div className="diag-meter"><i style={{ width: safeWidth(memory.swap_used_percent) }}/></div>}
            <small>{memory?.swap_available ? formatBytes(memory.swap_used_bytes) + " usados de " + formatBytes(memory.swap_total_bytes) : "No se infiere el estado de swap cuando el sistema no lo expone."}</small>
          </div>
        </article>

        <article className="diag-panel">
          <div className="diag-panel-heading"><div><div className="panel-kicker">ALMACENAMIENTO MONTADO</div><h2>Volúmenes</h2></div><span className="diag-count">{volumes.length}</span></div>
          {volumes.length === 0 ? <div className="diag-empty-inline">No se obtuvieron volúmenes para esta captura.</div> : <div className="diag-volume-list">
            {volumes.map((volume, index) => <div className="diag-volume" key={volume.mount_point + "-" + index}>
              <div className="diag-volume-title"><strong>{volume.mount_point}</strong><span>{percent(volume.used_percent)}</span></div>
              <div className="diag-meter"><i style={{ width: safeWidth(volume.used_percent) }}/></div>
              <small>{formatBytes(volume.used_bytes)} usados · {formatBytes(volume.free_bytes)} libres · {volume.file_system || "FS desconocido"}</small>
            </div>)}
          </div>}
          <p className="diag-subnote">Esto muestra sistemas de archivos montados. No es un inventario físico certificado ni una lectura SMART.</p>
        </article>


        <article className="diag-panel">
          <div className="diag-panel-heading">
            <div><div className="panel-kicker">GRÁFICOS</div><h2>Adaptadores y controladores GPU</h2></div>
            <Pill value={graphicsReport?.collection_status || report.collections.graphics || "unavailable"}/>
          </div>
          {!graphicsReport ? <div className="diag-empty-inline">Esta captura no incluyó inventario gráfico.</div> : <>
            <div className="diag-event-summary">{graphicsReport.adapter_count} adaptador(es) · Aceleración: {statusLabel(graphicsReport.acceleration_status)}</div>
            {(graphicsReport.adapters ?? []).length === 0 ? <div className="diag-empty-inline">No se enumeraron adaptadores. Revisá la cobertura; no equivale a confirmar que no exista una GPU.</div> :
              <div className="diag-graphics-list">
                {(graphicsReport.adapters ?? []).map((adapter, index) => <div className="diag-graphics-item" key={adapter.name + "-" + (adapter.vendor_id || index) + "-" + index}>
                  <div className="diag-volume-title"><strong>{adapter.name}</strong><span>{adapter.vendor || "Fabricante no identificado"}</span></div>
                  <dl className="diag-host-list">
                    <div><dt>PCI</dt><dd>{adapter.vendor_id || "—"} / {adapter.device_id || "—"}</dd></div>
                    <div><dt>Proveedor/controlador</dt><dd>{adapter.driver_name || "No informado"}</dd></div>
                    <div><dt>Versión</dt><dd>{adapter.driver_version || "No informada"}</dd></div>
                    <div><dt>API informada</dt><dd>{adapter.apis?.length ? adapter.apis.join(", ") : "No consultada por esta fuente"}</dd></div>
                    <div><dt>Memoria unificada</dt><dd>{adapter.unified_memory == null ? "Desconocida" : adapter.unified_memory ? "Sí" : "No"}</dd></div>
                    {adapter.pnp_problem_code != null && <div><dt>Código PnP</dt><dd>{adapter.pnp_problem_code}</dd></div>}
                  </dl>
                </div>)}
              </div>}
            {(graphicsReport.warnings ?? []).length > 0 && <div className="diag-graphics-warnings">
              <strong>Limitaciones de la fuente</strong>
              {(graphicsReport.warnings ?? []).map((warning, index) => <p key={warning.code + "-" + index}>{warning.message}</p>)}
            </div>}
            <p className="diag-subnote">{graphicsReport.interpretation_note}</p>
          </>}
        </article>

        <article className="diag-panel">
          <div className="diag-panel-heading">
            <div><div className="panel-kicker">SALUD DE ALMACENAMIENTO</div><h2>SMART / NVMe / ATA</h2></div>
            <Pill value={storage?.status || "not_requested"}/>
          </div>
          {!storage ? <div className="diag-empty-inline">
            No se adjuntó una captura SMART. SOPTRAZ no abre ni explora discos automáticamente.
            Para Windows y Linux, adjuntá un JSON generado previamente por smartctl. La lectura nativa de un disco elegido en macOS sigue disponible por CLI.
          </div> : <>
            <dl className="diag-host-list">
              <div><dt>Protocolo</dt><dd>{storage.device?.protocol || "No identificado"}</dd></div>
              <div><dt>Tipo informado</dt><dd>{storage.device?.type || "No informado"}</dd></div>
              <div><dt>Modelo</dt><dd>{storage.device?.model || "No informado"}</dd></div>
              <div><dt>Fuente</dt><dd>{storage.source?.provider || "No informada"}</dd></div>
              <div><dt>Datos de salud</dt><dd>{storage.device_health_data_available ? "Disponibles" : "Insuficientes"}</dd></div>
              <div><dt>SMART habilitado</dt><dd>{storage.smart_enabled == null ? "Desconocido" : storage.smart_enabled ? "Sí" : "No"}</dd></div>
              <div><dt>Resultado informado</dt><dd>{storage.smart_passed == null ? "No informado" : storage.smart_passed ? "SMART indica que pasó" : "SMART indica que no pasó"}</dd></div>
            </dl>
            {storage.device?.type === "controller" && storage.device?.protocol === "NVMe" &&
              <div className="diag-inline-warning">Telemetría del controlador NVMe. No identifica namespaces ni certifica por separado cada medio físico.</div>}
            {storage.nvme && <div className="diag-storage-metrics">
              {storage.nvme.temperature_celsius != null && <div><span>Temperatura</span><strong>{storage.nvme.temperature_celsius} °C</strong></div>}
              {storage.nvme.available_spare_percent != null && <div>
                <span>Reserva disponible</span>
                <strong>{percent(storage.nvme.available_spare_percent)}</strong>
                {storage.nvme.available_spare_threshold_percent != null && <small>Umbral informado: {percent(storage.nvme.available_spare_threshold_percent)}</small>}
              </div>}
              {storage.nvme.percentage_used_estimate != null && <div><span>Resistencia estimada usada</span><strong>{percent(storage.nvme.percentage_used_estimate)}</strong></div>}
              {storage.nvme.critical_warning != null && <div>
                <span>Máscara de advertencia crítica</span>
                <strong>{nvmeWarningMask(storage.nvme.critical_warning)}</strong>
                <small>Los flags interpretados se explican en los hallazgos SMART.</small>
              </div>}
              {storage.nvme.power_on_hours != null && <div><span>Horas de encendido (controlador)</span><strong>{formatCounter(storage.nvme.power_on_hours, "h")}</strong></div>}
              {storage.nvme.media_errors != null && <div><span>Errores de medio informados</span><strong>{formatCounter(storage.nvme.media_errors)}</strong></div>}
              {storage.nvme.error_log_entries != null && <div><span>Entradas en registro de errores</span><strong>{formatCounter(storage.nvme.error_log_entries)}</strong></div>}
              {storage.nvme.unsafe_shutdowns != null && <div><span>Apagados inseguros informados</span><strong>{formatCounter(storage.nvme.unsafe_shutdowns)}</strong></div>}
            </div>}
            {(storage.ata_attribute_alerts ?? []).length > 0 && <div className="diag-storage-attributes">
              <strong>Atributos ATA con advertencias</strong>
              {(storage.ata_attribute_alerts ?? []).map((item) => <div key={item.id}>
                <span>ID {item.id} · {item.name || "Atributo sin nombre"}</span>
                <Pill value={item.severity}/>
                <small>{item.condition} · valor actual {item.current ?? "no disponible"} · umbral {item.threshold ?? "no disponible"}</small>
              </div>)}
              {storage.attributes_truncated && <small>La lista de atributos fue limitada.</small>}
            </div>}
            {(storage.findings ?? []).length > 0 ? <div className="diag-storage-attributes">
              <strong>Hallazgos SMART interpretados</strong>
              {(storage.findings ?? []).map((item, index) => <div key={item.code || "smart-finding-" + index}>
                <span>{item.title}</span>
                <Pill value={item.severity}/>
                <small>{item.description}</small>
              </div>)}
            </div> : <p className="diag-subnote">La captura no contiene hallazgos individuales para mostrar. La ausencia de hallazgos no garantiza que el dispositivo no vaya a fallar.</p>}
            <div className="diag-storage-plan">
              <strong>{storage.preservation_plan?.title || "Preservación"}</strong>
              <span>{storage.preservation_plan?.reason || "La captura debe interpretarse con sus límites."}</span>
              <small>Prioridad: {storage.preservation_plan?.priority || "no determinada"} · Ejecución automática: {storage.preservation_plan?.execution_enabled ? "habilitada" : "deshabilitada"}</small>
            </div>
            <p className="diag-subnote">{storage.scope_note}</p>
          </>}
        </article>

        <article className="diag-panel">
          <div className="diag-panel-heading"><div><div className="panel-kicker">DISPOSITIVOS</div><h2>Problemas Plug and Play</h2></div><Pill value={report.collections.device_errors || "unavailable"}/></div>
          {!report.device_errors ? <div className="diag-empty-inline">Esta plataforma no entregó un inventario de códigos PnP.</div> : issues.length === 0 ? <div className="diag-empty-inline">No se informaron dispositivos con códigos de problema en esta captura. Esto no certifica que todo hardware esté sano.</div> : <div className="diag-issue-list">
            {issues.map((issue, index) => <div className="diag-issue" key={issue.name + "-" + issue.problem_code + "-" + index}>
              <strong>{issue.name}</strong><span>{issue.class || "Clase no informada"}</span>
              <small>{issue.problem_name} · Código {issue.problem_code}</small>
            </div>)}
          </div>}
          {report.device_errors?.truncated && <p className="diag-subnote">El resultado está truncado; puede haber más dispositivos para revisar.</p>}
        </article>

        <article className="diag-panel">
          <div className="diag-panel-heading"><div><div className="panel-kicker">ENERGÍA Y TEMPERATURA</div><h2>Estado físico reportado</h2></div></div>
          <div className="diag-telemetry-block">
            <div className="diag-telemetry-head"><strong>Batería</strong><Pill value={battery?.collection_status || report.collections.battery || "unavailable"}/></div>
            {!battery ? <p className="diag-subnote">No hay un adaptador de batería disponible para esta captura.</p> : <>
              <div className="diag-telemetry-main">{statusLabel(battery.power_source)} · {battery.battery_present === true ? "Batería presente" : battery.battery_present === false ? "Sin batería detectada" : "Presencia desconocida"}</div>
              {(battery.batteries ?? []).map((item, index) => <div className="diag-telemetry-row" key={item.name + index}><span>{item.name} · {statusLabel(item.state)}</span><strong>{item.charge_percent == null ? "Carga no informada" : percent(item.charge_percent)}</strong></div>)}
              <p className="diag-subnote">La carga disponible no equivale a salud, capacidad original ni degradación de batería.</p>
            </>}
          </div>
          <div className="diag-telemetry-block">
            <div className="diag-telemetry-head"><strong>Térmica</strong><Pill value={thermal?.collection_status || report.collections.thermal || "unavailable"}/></div>
            {!thermal ? <p className="diag-subnote">No hay un adaptador térmico disponible para esta captura.</p> : <>
              <div className="diag-telemetry-main">Estado agregado: {statusLabel(thermal.system_thermal_state)}</div>
              {(thermal.sensors ?? []).map((sensor, index) => <div className="diag-telemetry-row" key={sensor.name + index}><span>{sensor.name}</span><strong>{new Intl.NumberFormat("es-AR", { maximumFractionDigits: 1 }).format(sensor.temperature_celsius) + " °C"}</strong></div>)}
              <p className="diag-subnote">Los sensores representan únicamente lo que la plataforma expone. Un estado o temperatura ausente permanece desconocido.</p>
            </>}
          </div>
        </article>

        <article className="diag-panel">
          <div className="diag-panel-heading"><div><div className="panel-kicker">REGISTROS DEL SISTEMA</div><h2>Eventos recientes</h2></div><Pill value={report.event_logs?.collection_status || report.collections.event_logs || "unavailable"}/></div>
          {!report.event_logs ? <div className="diag-empty-inline">No se obtuvo un resumen de registros del sistema.</div> : <>
            <div className="diag-event-summary">{report.event_logs.returned_count} eventos · últimos {report.event_logs.window_hours} h · {report.event_logs.inspected_count} inspeccionados</div>
            {report.event_logs.truncated && <div className="diag-inline-warning">La muestra está truncada; la cronología puede estar incompleta.</div>}
            {report.event_logs.boot_sequence && <div className="diag-boot-sequence">
              <div className="diag-event-summary">Secuencia de inicio Windows · {statusLabel(report.event_logs.boot_sequence.status)} · últimos {report.event_logs.boot_sequence.window_hours} h</div>
              <div className="diag-category-list">
                <span>Inicios <b>{report.event_logs.boot_sequence.boot_start_markers}</b></span>
                <span>Apagados normales <b>{report.event_logs.boot_sequence.normal_shutdown_markers}</b></span>
                <span>Solicitudes planificadas <b>{report.event_logs.boot_sequence.planned_shutdown_requests}</b></span>
                <span>Reinicios inesperados <b>{report.event_logs.boot_sequence.unexpected_shutdown_markers}</b></span>
                <span>BugCheck <b>{report.event_logs.boot_sequence.bugcheck_markers}</b></span>
              </div>
              <p className="diag-subnote">{report.event_logs.boot_sequence.summary}</p>
              {report.event_logs.boot_sequence.repeated_unexpected_restart_pattern && <div className="diag-inline-warning">Hay señales repetidas de reinicio inesperado en 24 horas. No confirma por sí solo un bucle de inicio ni una causa raíz.</div>}
              {report.event_logs.boot_sequence.restart_markers.length > 0 && <div className="diag-event-list">
                {report.event_logs.boot_sequence.restart_markers.map((marker, index) => <div className="diag-event" key={marker.kind + "-" + marker.time_created + "-" + index}>
                  <div><strong>{bootMarkerLabel(marker.kind)}</strong><Pill value={marker.kind === "bugcheck" ? "warning" : "review"}/></div>
                  <small>{marker.provider} · ID {marker.event_id ?? "no disponible"} · {dateLabel(marker.time_created)}</small>
                  {marker.related_signal_count > 0 && <p>Señales cercanas (±30 min): {marker.related_signals.map(signal => signal.provider + (signal.event_id ? " / ID " + signal.event_id : "") + " · " + signal.category.replace(/_/g, " ")).join("; ")}{marker.related_signals_truncated ? " · lista limitada" : ""}.</p>}
                  {marker.related_signal_count === 0 && <p>No se encontraron señales de las categorías correlacionables dentro de ±30 minutos; la ausencia no descarta otras causas.</p>}
                </div>)}
              </div>}
              <p className="diag-subnote">{report.event_logs.boot_sequence.interpretation_note}</p>
            </div>}
            {eventCategoryList.length > 0 && <div className="diag-category-list">{eventCategoryList.map(([category, count]) => <span key={category}>{category.replace(/_/g, " ")} <b>{count}</b></span>)}</div>}
            {(events).length === 0 ? <div className="diag-empty-inline">No se encontraron eventos coincidentes. La ausencia de eventos no demuestra que no haya incidentes ni que el equipo esté sano.</div> : <div className="diag-event-list">
              {events.map((event, index) => <div className="diag-event" key={event.channel + "-" + (event.record_id ?? index)}>
                <div><strong>{event.summary}</strong><Pill value={event.severity}/></div>
                <small>{event.channel} · {event.provider} · {dateLabel(event.time_created)}</small>
                <p>{event.recommendation}</p>
              </div>)}
            </div>}
          </>}
        </article>
      </section>

      <section className="diag-panel diag-coverage-panel">
        <div className="diag-panel-heading"><div><div className="panel-kicker">CALIDAD DE LA CAPTURA</div><h2>Cobertura por módulo</h2></div><span className="diag-readonly">Consulta local</span></div>
        <div className="diag-coverage-list">
          {collectionItems.map(([name, status]) => <div className="diag-coverage-item" key={name}><span>{name}</span><Pill value={status || "unknown"}/></div>)}
        </div>
        <p className="diag-subnote">{report.scope_note} {report.interpretation_note}</p>
      </section>

      <section className="diag-panel diag-triage-panel">
        <div className="diag-panel-heading"><div><div className="panel-kicker">SECUENCIA SUGERIDA</div><h2>Por dónde empezar</h2></div><span className="diag-count">{triage.length}</span></div>
        {triage.length === 0
          ? <div className="diag-empty-inline">No hay hallazgos que ordenar en esta captura. Revisá igualmente la cobertura y repetí el diagnóstico durante el síntoma si persiste.</div>
          : <div className="diag-triage-list">{triage.map((item) => <TriageCard key={item.category} item={item}/>)}</div>}
        <p className="diag-subnote">El orden prioriza la revisión según la severidad y el tipo de señal. No confirma causa raíz, no reemplaza los informes especializados y no ejecuta cambios.</p>
      </section>

      <section className="diag-panel diag-findings-panel">
        <div className="diag-panel-heading"><div><div className="panel-kicker">EVIDENCIA DETALLADA</div><h2>Hallazgos originales</h2></div><span className="diag-count">{findings.length}</span></div>
        {findings.length === 0 ? <div className="diag-empty-inline">La evaluación no produjo hallazgos estructurados. Revisá igualmente la cobertura de las fuentes.</div> : <div className="diag-finding-list">{findings.map((finding) => <FindingCard key={finding.code} item={finding} onOpenActivityReview={onOpenActivityReview}/>)}</div>}
      </section>
    </>}

    <footer className="page-footer"><span>SOPTRAZ Field · Diagnóstico local</span><span>Solo lectura · No repara ni aplica recomendaciones</span></footer>
  </div>;
}
