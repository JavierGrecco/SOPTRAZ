package pccheck

import (
	"fmt"
	"sort"
	"strings"
)

// TriageStep is a deterministic, read-only review sequence derived from
// findings. It groups related signals without asserting a shared root cause
// or authorizing changes to the host.
type TriageStep struct {
	Order            int      `json:"order"`
	Priority         string   `json:"priority"`
	Severity         string   `json:"severity"`
	Category         string   `json:"category"`
	Title            string   `json:"title"`
	Reason           string   `json:"reason"`
	FindingCount     int      `json:"finding_count"`
	FindingCodes     []string `json:"finding_codes"`
	Checks           []string `json:"checks"`
	ExecutionEnabled bool     `json:"execution_enabled"`
}

type triageGroup struct {
	category string
	severity string
	findings []Finding
	codes    map[string]struct{}
}

func buildTriage(findings []Finding) []TriageStep {
	groups := make(map[string]*triageGroup)
	for _, finding := range findings {
		category := triageCategory(finding)
		group := groups[category]
		if group == nil {
			group = &triageGroup{
				category: category,
				severity: finding.Severity,
				findings: []Finding{},
				codes:    make(map[string]struct{}),
			}
			groups[category] = group
		}
		if severityRank(finding.Severity) < severityRank(group.severity) {
			group.severity = finding.Severity
		}
		group.findings = append(group.findings, finding)
		if code := strings.TrimSpace(finding.Code); code != "" {
			group.codes[code] = struct{}{}
		}
	}

	steps := make([]TriageStep, 0, len(groups))
	for _, group := range groups {
		codes := make([]string, 0, len(group.codes))
		for code := range group.codes {
			codes = append(codes, code)
		}
		sort.Strings(codes)

		title, rationale, checks := triageGuidance(group.category, group.severity)
		steps = append(steps, TriageStep{
			Priority:         triagePriority(group.severity),
			Severity:         group.severity,
			Category:         group.category,
			Title:            title,
			Reason:           fmt.Sprintf("%s Se agrupan %d hallazgo(s); es una guía de revisión, no una causa raíz confirmada.", rationale, len(group.findings)),
			FindingCount:     len(group.findings),
			FindingCodes:     codes,
			Checks:           checks,
			ExecutionEnabled: false,
		})
	}

	sort.Slice(steps, func(i, j int) bool {
		left, right := steps[i], steps[j]
		if severityRank(left.Severity) != severityRank(right.Severity) {
			return severityRank(left.Severity) < severityRank(right.Severity)
		}
		leftRank, rightRank := triageCategoryRank(left.Category), triageCategoryRank(right.Category)
		if leftRank != rightRank {
			return leftRank < rightRank
		}
		return left.Category < right.Category
	})
	for index := range steps {
		steps[index].Order = index + 1
	}
	return steps
}

func triageCategory(finding Finding) string {
	if finding.Code == "cross_source_memory_process_context" {
		return "memory_process"
	}
	switch finding.Category {
	case "storage":
		switch {
		case strings.HasPrefix(finding.Code, "storage_volume"),
			strings.HasPrefix(finding.Code, "storage_free_space"),
			strings.HasPrefix(finding.Code, "storage_usage"):
			return "volumes"
		default:
			return "storage"
		}
	case "memory", "processes", "services", "devices", "graphics", "thermal", "battery", "events", "correlation", "coverage":
		return finding.Category
	default:
		return "general"
	}
}

func triagePriority(severity string) string {
	switch severity {
	case SeverityCritical:
		return "immediate"
	case SeverityWarning:
		return "high"
	case SeverityInfo:
		return "review"
	default:
		return "verify"
	}
}

func triageCategoryRank(category string) int {
	switch category {
	case "storage":
		return 0
	case "thermal":
		return 1
	case "battery":
		return 2
	case "devices":
		return 3
	case "graphics":
		return 4
	case "events":
		return 5
	case "services":
		return 6
	case "volumes":
		return 7
	case "memory":
		return 8
	case "memory_process":
		return 9
	case "processes":
		return 10
	case "correlation":
		return 11
	case "coverage":
		return 12
	default:
		return 12
	}
}

func triageGuidance(category, severity string) (string, string, []string) {
	switch category {
	case "memory_process":
		return "Relacionar RAM ocupada con los procesos de mayor memoria", "La captura muestra una ocupación de RAM elevada y una muestra de procesos ordenada por memoria residente. Esto ayuda a orientar la revisión, pero no demuestra que un proceso sea la causa ni que sus valores RSS sumen la memoria del sistema.", []string{
			"Reproducir el síntoma y repetir el informe de actividad para comparar CPU y RAM del equipo y de los procesos a lo largo de un intervalo.",
			"Contrastar la presión de memoria y el uso de swap cuando el sistema exponga esas métricas; revisar si la carga se mantiene o fue puntual.",
			"Verificar qué aplicaciones son esperadas y guardar el trabajo antes de cerrar alguna. No finalizar procesos ni usar limpiadores de RAM por el ranking de una sola captura.",
		}
	case "storage":
		title := "Preservar los datos y revisar SMART"
		rationale := "La captura contiene señales de salud del almacenamiento o datos SMART insuficientes."
		switch severity {
		case SeverityCritical:
			return title, rationale, []string{
				"No ejecutar reparaciones, optimizaciones ni escrituras sobre el dispositivo de origen.",
				"Confirmar la importancia de los datos y comprobar un respaldo restaurable en un dispositivo físico separado.",
				"Escalar la evaluación de preservación o imagen a personal capacitado; SOPTRAZ no inicia ddrescue ni otra operación.",
			}
		case SeverityWarning:
			return title, rationale, []string{
				"Verificar un respaldo restaurable en un destino físico separado antes del mantenimiento.",
				"Revisar el informe SMART especializado y contrastarlo con síntomas y eventos de almacenamiento.",
				"Evitar pruebas de escritura o reparaciones sobre el origen hasta entender la advertencia.",
			}
		case SeverityInfo:
			return title, rationale, []string{
				"Conservar la captura como línea base y mantener respaldos periódicos verificados.",
				"La ausencia de alertas en los campos disponibles no certifica la salud física del dispositivo.",
			}
		default:
			return title, rationale, []string{
				"Comprobar la cobertura, el protocolo y el acceso de la captura; no inferir que el dispositivo está sano.",
				"Preservar los datos importantes antes de cualquier intervención con escritura.",
			}
		}
	case "volumes":
		return "Revisar el espacio de los volúmenes", "La captura muestra una señal de ocupación o espacio libre en uno o más sistemas de archivos montados.", []string{
			"Identificar qué volumen está afectado y medir nuevamente el espacio disponible.",
			"Inspeccionar de forma segura qué categorías de datos ocupan espacio; no asumir que los archivos grandes sobran.",
			"Proponer una limpieza solo después de confirmar el contenido, el respaldo y la aprobación del usuario o responsable.",
		}
	case "thermal":
		return "Resolver la señal térmica antes de exigir el equipo", "El sistema o sus sensores informan presión térmica o la fuente térmica tiene cobertura incompleta.", []string{
			"Ante severidad crítica, detener cargas intensivas y permitir que el equipo se enfríe.",
			"Revisar ventilación, obstrucciones, ventiladores y alimentación según lo que exponga el modelo.",
			"Repetir la captura después de estabilizar el equipo; no usar pruebas de estrés para confirmar una alerta crítica.",
		}
	case "battery":
		return "Asegurar alimentación y proteger el trabajo", "La captura muestra una condición de carga o una limitación en los datos de batería.", []string{
			"Conectar alimentación externa y guardar el trabajo ante carga baja.",
			"Separar carga actual de salud física: esta captura no certifica capacidad, ciclos ni autonomía.",
			"Repetir la consulta con alimentación estable si la fuente no fue concluyente.",
		}
	case "devices":
		return "Inspeccionar los dispositivos con problemas", "El adaptador informó códigos de problema para uno o más dispositivos.", []string{
			"Registrar el nombre, clase y código exacto del dispositivo afectado.",
			"Contrastar modelo, hardware y versión del sistema con el controlador original del fabricante.",
			"No instalar paquetes genéricos ni actualizar varios controladores a la vez; validar cada cambio con aprobación y rollback.",
		}
	case "graphics":
		return "Inspeccionar los adaptadores gráficos", "La fuente gráfica puede informar un problema PnP o una cobertura parcial. La enumeración no demuestra qué GPU utiliza una aplicación ni confirma una causa raíz.", []string{
			"Registrar el adaptador, el código PnP y el proveedor/versión del controlador cuando estén disponibles.",
			"Contrastar el código con eventos del sistema, el síntoma observado y el modelo exacto del equipo o GPU.",
			"Verificar el controlador original del fabricante antes de proponer cambios; no usar paquetes genéricos ni modificar controladores automáticamente.",
		}
	case "events":
		return "Construir la cronología de eventos", "La fuente histórica conserva eventos que merecen correlación temporal con el síntoma.", []string{
			"Comparar fecha, hora, proveedor e identificador del evento con el momento del problema.",
			"Revisar el informe especializado y los cambios recientes de hardware, software o energía.",
			"La coincidencia temporal orienta la revisión, pero no demuestra por sí sola la causa raíz.",
		}
	case "services":
		return "Revisar los servicios informados como fallidos", "La captura encontró estados de servicio explícitamente fallidos; un servicio detenido no equivale a uno fallido.", []string{
			"Confirmar la función del servicio y si el equipo realmente necesita esa función.",
			"Revisar dependencias, configuración y eventos asociados antes de decidir una intervención.",
			"No detener, iniciar ni deshabilitar servicios desde este diagnóstico.",
		}
	case "memory":
		return "Comprobar la presión de memoria", "El snapshot indica disponibilidad u ocupación de RAM que merece revisión.", []string{
			"Repetir la medición durante el síntoma y contrastarla con presión de memoria y swap cuando la plataforma lo permita.",
			"Revisar los procesos de mayor consumo como contexto, no como culpables automáticos.",
			"No finalizar procesos ni aplicar limpiadores de RAM automáticamente.",
		}
	case "processes":
		return "Validar la carga de procesos", "La lista de procesos es una muestra limitada y no atribuye por sí sola la causa del problema.", []string{
			"Repetir una medición temporal de actividad mientras se reproduce la lentitud.",
			"Comparar CPU y memoria del equipo con las mediciones por proceso y revisar los límites de inventario.",
			"No terminar un proceso solo porque aparece entre los mayores consumidores de RAM.",
		}
	case "correlation":
		return "Contrastar las señales relacionadas", "Hay señales positivas en más de una fuente, pero los datos disponibles no demuestran una identidad compartida ni causalidad.", []string{
			"Comparar manualmente las marcas de tiempo y el contexto del síntoma.",
			"Confirmar en cada informe especializado si las observaciones pertenecen al mismo equipo, dispositivo o servicio.",
			"No inferir que dos registros describan el mismo objeto ni aplicar cambios por la correlación sola.",
		}
	case "coverage":
		return "Completar la evidencia que falta", "Una o más fuentes no pudieron ofrecer una captura completa o soportada.", []string{
			"Revisar el estado, los permisos y los límites de cada adaptador afectado.",
			"Repetir solo la captura necesaria y conservar los estados parcial, desconocido o no soportado si persisten.",
			"No elevar privilegios automáticamente ni interpretar la ausencia de datos como un resultado normal.",
		}
	default:
		return "Revisar el hallazgo", "Existe una señal que no pertenece a una categoría de triage específica.", []string{
			"Consultar el informe especializado que originó el hallazgo.",
			"Verificar sus límites y evidencia antes de tomar una decisión.",
		}
	}
}
