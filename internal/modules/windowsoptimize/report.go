// Package windowsoptimize builds read-only, version-aware Windows service guidance.
// It never changes service configuration or claims a performance gain without evidence.
package windowsoptimize

import (
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
)

const SchemaVersion = "1.1.0"

type WindowsVersion struct {
	Family       string `json:"family"`
	Release      string `json:"release"`
	Edition      string `json:"edition,omitempty"`
	Architecture string `json:"architecture,omitempty"`
	Build        uint32 `json:"build"`
	Revision     uint32 `json:"revision,omitempty"`
	Recognized   bool   `json:"recognized"`
	SupportNote  string `json:"support_note"`
}

type ServiceConfig struct {
	Observed               bool     `json:"observed"`
	QueryStatus            string   `json:"query_status"`
	StartMode              string   `json:"start_mode,omitempty"`
	DelayedAutoStart       *bool    `json:"delayed_auto_start,omitempty"`
	TriggerStart           *bool    `json:"trigger_start,omitempty"`
	Dependencies           []string `json:"dependencies"`
	DependenciesKnown      bool     `json:"dependencies_known"`
	DependentServiceCount  int      `json:"dependent_service_count"`
	DependentServicesKnown bool     `json:"dependent_services_known"`
}

type Recommendation struct {
	ID                     string   `json:"id"`
	ServiceName            string   `json:"service_name"`
	DisplayName            string   `json:"display_name"`
	Presence               string   `json:"presence"`
	CurrentState           string   `json:"current_state"`
	CurrentStartMode       string   `json:"current_start_mode"`
	ConfigurationStatus    string   `json:"configuration_status"`
	DelayedAutoStart       *bool    `json:"delayed_auto_start,omitempty"`
	TriggerStart           *bool    `json:"trigger_start,omitempty"`
	Dependencies           []string `json:"dependencies"`
	DependenciesKnown      bool     `json:"dependencies_known"`
	DependentServiceCount  int      `json:"dependent_service_count"`
	DependentServicesKnown bool     `json:"dependent_services_known"`
	ReviewStatus           string   `json:"review_status"`
	WhatItDoes             string   `json:"what_it_does"`
	RecommendedDecision    string   `json:"recommended_decision"`
	ExpectedPerformance    string   `json:"expected_performance"`
	Consequences           string   `json:"consequences"`
	WhenToReview           string   `json:"when_to_review"`
	Risk                   string   `json:"risk"`
	Profiles               []string `json:"profiles"`
	ExecutionEnabled       bool     `json:"execution_enabled"`
}

type ProtectedComponent struct {
	ServiceName string `json:"service_name"`
	Reason      string `json:"reason"`
}

type Report struct {
	SchemaVersion         string               `json:"schema_version"`
	GeneratedAt           time.Time            `json:"generated_at"`
	Status                string               `json:"status"`
	Windows               WindowsVersion       `json:"windows"`
	ServiceCollection     string               `json:"service_collection"`
	ServiceConfigWarnings []string             `json:"service_config_warnings"`
	Recommendations       []Recommendation     `json:"recommendations"`
	DoNotDisable          []ProtectedComponent `json:"do_not_disable"`
	ProfileGuidance       []string             `json:"profile_guidance"`
	ExecutionEnabled      bool                 `json:"execution_enabled"`
	MutationsApplied      bool                 `json:"mutations_applied"`
	ScopeNote             string               `json:"scope_note"`
	PerformanceNote       string               `json:"performance_note"`
}

type serviceRule struct {
	id           string
	name         string
	display      string
	what         string
	decision     string
	gain         string
	consequences string
	when         string
	risk         string
	profiles     []string
}

var serviceCatalog = []serviceRule{
	{
		id: "windows-search", name: "WSearch", display: "Windows Search",
		what:         "Indexa nombres y contenido de archivos, correo y otros elementos para acelerar las búsquedas del menú Inicio, el Explorador y aplicaciones compatibles.",
		decision:     "Conservar el inicio automático retrasado. Si el indexador provoca carga sostenida, ajustar ubicaciones y tipos de archivo indexados antes de plantear cambios al servicio.",
		gain:         "No hay un porcentaje general. Reducir el alcance del índice puede bajar CPU y actividad de disco solo cuando la indexación sea el cuello de botella observado.",
		consequences: "Deshabilitarlo degrada o elimina la búsqueda indexada del menú Inicio, Explorador y Outlook; la reconstrucción del índice puede tardar horas.",
		when:         "Solo revisar cuando SearchIndexer/SearchProtocolHost muestran uso sostenido de CPU o disco y el técnico confirma que la indexación es la causa.",
		risk:         "medio", profiles: []string{"equilibrado", "gaming", "bateria"},
	},
	{
		id: "sysmain", name: "SysMain", display: "SysMain (Superfetch)",
		what:         "Analiza patrones de uso y prepara datos para mejorar la respuesta y el inicio de aplicaciones; puede ser útil especialmente en determinados equipos con HDD.",
		decision:     "No deshabilitar por tener SSD ni como tweak universal. Solo realizar una prueba A/B controlada si las capturas repetidas atribuyen actividad de disco sostenida a SysMain.",
		gain:         "No existe una mejora universal. En algunos HDD con saturación atribuible al servicio podría reducirse la contención; en otros equipos deshabilitarlo puede empeorar los tiempos de apertura.",
		consequences: "Puede aumentar el tiempo de apertura de aplicaciones y perderse la precarga adaptativa. Una prueba aislada o el porcentaje de disco de un único instante no basta.",
		when:         "HDD confirmado, latencia/cola de disco persistente y comparación repetible antes/después; detener la prueba si empeora la experiencia.",
		risk:         "medio", profiles: []string{"equilibrado", "gaming", "bateria"},
	},
	{
		id: "print-spooler", name: "Spooler", display: "Cola de impresión",
		what:         "Administra trabajos de impresión, impresoras locales o de red y flujos como Microsoft Print to PDF.",
		decision:     "Conservarlo. Considerar inicio manual únicamente en un equipo sin impresoras ni flujos de impresión y después de confirmar dependencias.",
		gain:         "Normalmente insignificante. Solo podría evitar una pequeña carga de fondo cuando el servicio se inicia automáticamente y permanece activo sin necesidad.",
		consequences: "No se podrá imprimir ni usar aplicaciones que dependan del servicio; pueden fallar impresoras USB/red, PDF y flujos de escaneo asociados.",
		when:         "Equipo de uso dedicado sin impresoras, sin Print to PDF y sin aplicaciones que dependan de impresión.",
		risk:         "medio", profiles: []string{"minimo", "equilibrado"},
	},
	{
		id: "fax", name: "Fax", display: "Fax",
		what:         "Permite enviar y recibir faxes mediante un módem o servidor de fax compatible.",
		decision:     "Si existe y está en inicio automático, revisar si el equipo realmente usa fax. Si ya es manual o por activación, dejarlo bajo demanda; no deshabilitarlo por una supuesta mejora.",
		gain:         "Prácticamente nulo en la mayoría de equipos: suele estar detenido o bajo demanda. No se promete una mejora medible.",
		consequences: "Las aplicaciones y dispositivos que dependen de fax dejarán de enviar o recibir documentos.",
		when:         "Solo en equipos administrados que confirmen que no tienen módem, flujo de fax ni software corporativo dependiente.",
		risk:         "bajo", profiles: []string{"minimo", "equilibrado"},
	},
	{
		id: "offline-maps", name: "MapsBroker", display: "Administrador de mapas descargados",
		what:         "Da soporte a aplicaciones que acceden a mapas descargados y funciones de mapas sin conexión.",
		decision:     "Conservarlo bajo demanda. Revisar inicio manual solo si está configurado como automático, no se utilizan mapas offline y el servicio tiene actividad observada.",
		gain:         "Nulo cuando está detenido o bajo demanda; como máximo una reducción marginal de actividad en el caso específico observado.",
		consequences: "Puede dejar de funcionar el acceso y mantenimiento de mapas sin conexión en aplicaciones compatibles.",
		when:         "Solo después de confirmar que el usuario no utiliza mapas offline ni una aplicación empresarial dependiente.",
		risk:         "bajo", profiles: []string{"minimo", "equilibrado"},
	},
	{
		id: "xbox-auth", name: "XblAuthManager", display: "Xbox Live Auth Manager",
		what:         "Administra la autenticación para funciones Xbox y servicios de juego que usan la cuenta Xbox.",
		decision:     "Mantener bajo demanda. Si no se utiliza Xbox, Game Pass o funciones relacionadas, revisar primero el inicio automático de las aplicaciones; no deshabilitar servicios de activación.",
		gain:         "Normalmente nulo: el inicio manual o por activación ya evita mantener el servicio trabajando continuamente.",
		consequences: "Puede fallar el inicio de sesión Xbox, Game Pass, sincronización y funciones asociadas.",
		when:         "Solo en equipos sin Xbox, Game Pass, juegos Microsoft Store ni aplicaciones dependientes, y si no existe activación bajo demanda.",
		risk:         "medio", profiles: []string{"minimo", "equilibrado"},
	},
	{
		id: "xbox-save", name: "XblGameSave", display: "Xbox Live Game Save",
		what:         "Sincroniza y administra datos de guardado de juegos que utilizan servicios Xbox.",
		decision:     "Mantener bajo demanda. No deshabilitar como ajuste gaming: podría romper sincronización y guardados.",
		gain:         "No se espera una mejora si el servicio ya permanece detenido o bajo demanda.",
		consequences: "Los guardados en la nube y la sincronización de juegos compatibles pueden dejar de funcionar.",
		when:         "Solo si se confirma que no se ejecutan juegos ni aplicaciones que utilicen Xbox Game Save.",
		risk:         "alto", profiles: []string{"gaming", "minimo"},
	},
	{
		id: "xbox-network", name: "XboxNetApiSvc", display: "Xbox Live Networking",
		what:         "Da soporte a funciones de red Xbox utilizadas por juegos y aplicaciones compatibles.",
		decision:     "Mantener bajo demanda. No deshabilitar para reducir ping: no hay evidencia de que apagarlo mejore la latencia general.",
		gain:         "No se espera una mejora general de red o FPS.",
		consequences: "Pueden fallar funciones de red, multijugador o integración Xbox en juegos compatibles.",
		when:         "Solo si no se utilizan títulos ni servicios que dependan de Xbox Live Networking.",
		risk:         "medio", profiles: []string{"gaming", "minimo"},
	},
	{
		id: "windows-hello", name: "WbioSrvc", display: "Servicio biométrico de Windows",
		what:         "Administra dispositivos y flujos de autenticación biométrica usados por Windows Hello.",
		decision:     "Conservarlo cuando el equipo ofrece huella o reconocimiento facial. No deshabilitarlo por rendimiento.",
		gain:         "No se espera una mejora medible en un equipo inactivo.",
		consequences: "Puede dejar de funcionar el inicio de sesión por huella o reconocimiento facial y las aplicaciones que usan Windows Biometric Framework.",
		when:         "Solo revisar en equipos sin hardware biométrico ni políticas de autenticación que lo requieran.",
		risk:         "alto", profiles: []string{"equilibrado", "bateria"},
	},
}

var protectedServices = []ProtectedComponent{
	{ServiceName: "WinDefend", Reason: "Microsoft Defender Antivirus; mantener la protección antimalware."},
	{ServiceName: "mpssvc", Reason: "Firewall de Windows; protege los perfiles de red y las reglas de filtrado."},
	{ServiceName: "wuauserv", Reason: "Windows Update; necesario para recibir y coordinar actualizaciones."},
	{ServiceName: "BITS", Reason: "Transferencia inteligente en segundo plano; la utilizan Windows Update y otros componentes."},
	{ServiceName: "CryptSvc", Reason: "Servicios criptográficos, catálogos y validación de componentes."},
	{ServiceName: "EventLog", Reason: "Registro de eventos; esencial para diagnóstico, auditoría y mantenimiento."},
	{ServiceName: "Schedule", Reason: "Programador de tareas; Windows y aplicaciones lo utilizan para mantenimiento."},
	{ServiceName: "RpcSs", Reason: "Remote Procedure Call; dependencia central de Windows."},
	{ServiceName: "DcomLaunch", Reason: "Iniciador de procesos de servidor DCOM; dependencia central de Windows."},
	{ServiceName: "PlugPlay", Reason: "Detección y configuración de hardware Plug and Play."},
	{ServiceName: "Power", Reason: "Administración de energía, suspensión y estados de alimentación."},
	{ServiceName: "Dhcp", Reason: "Obtención dinámica de configuración IP cuando la red la utiliza."},
	{ServiceName: "Dnscache", Reason: "Resolución y caché DNS del sistema."},
	{ServiceName: "NlaSvc", Reason: "Detección de ubicación y estado de red; influye en perfiles de firewall."},
	{ServiceName: "WlanSvc", Reason: "Configuración y conectividad inalámbrica Wi-Fi."},
	{ServiceName: "Winmgmt", Reason: "Infraestructura de administración Windows (WMI), usada por herramientas y aplicaciones."},
	{ServiceName: "TrustedInstaller", Reason: "Instalación y mantenimiento de componentes de Windows."},
}

func IdentifyRelease(build uint32) (family, release string, recognized bool) {
	// Exact feature-update base builds only. Unknown/incremented preview builds
	// remain unsupported until their servicing identity is reviewed.
	switch build {
	case 28000:
		return "Windows 11", "26H1", true
	case 26300:
		return "Windows 11", "26H2", true
	case 26200:
		return "Windows 11", "25H2", true
	case 26100:
		return "Windows 11", "24H2", true
	case 22631:
		return "Windows 11", "23H2", true
	case 22621:
		return "Windows 11", "22H2", true
	case 22000:
		return "Windows 11", "21H2", true
	case 19044:
		return "Windows 10", "21H2", true
	case 19045:
		return "Windows 10", "22H2", true
	default:
		return "", "", false
	}
}

func BuildReport(version WindowsVersion, states map[string]string, configs map[string]ServiceConfig, serviceCollection string, configWarnings []string) Report {
	version.Family, version.Release, version.Recognized = IdentifyRelease(version.Build)
	version.SupportNote = supportNote(version)
	report := Report{
		SchemaVersion:         SchemaVersion,
		GeneratedAt:           time.Now().UTC().Round(0),
		Status:                "available",
		Windows:               version,
		ServiceCollection:     normalizeCollection(serviceCollection),
		ServiceConfigWarnings: uniqueSorted(configWarnings),
		Recommendations:       []Recommendation{},
		DoNotDisable:          append([]ProtectedComponent{}, protectedServices...),
		ProfileGuidance: []string{
			"Mínimo: conservar servicios y reducir primero aplicaciones de inicio no esenciales, después de medir su impacto.",
			"Equilibrado: mantener servicios automáticos y por activación según Windows; revisar solo candidatos que estén activos sin necesidad confirmada.",
			"Gaming: no desactivar servicios de Xbox, audio, HID, GPU, red, seguridad o actualización para perseguir FPS; medir antes y después por juego.",
			"Batería: priorizar el plan de energía y las aplicaciones de fondo; conservar servicios de energía, sensores, conectividad y gestión OEM.",
			"Privacidad: tratar telemetría y permisos como una categoría separada; no presentarlos como mejoras de rendimiento.",
			"Personalizado: cada cambio debe mostrarse individualmente, con estado previo, efecto, riesgo, verificación y restauración.",
		},
		ExecutionEnabled: false,
		MutationsApplied: false,
		ScopeNote:        "Informe local read-only. Consulta configuración de inicio, dependencias directas declaradas y cantidad de servicios que dependen de los candidatos consultados. No reconstruye el grafo transitivo ni vínculos con aplicaciones/características. No inicia, detiene, pausa, deshabilita ni reconfigura servicios. No termina procesos ni modifica registro, tareas, aplicaciones o funciones de Windows.",
		PerformanceNote:  "No existen porcentajes universales de mejora por deshabilitar servicios. Windows utiliza inicio manual y por activación para ejecutar muchos componentes solo cuando se necesitan. SOPTRAZ solo puede recomendar una prueba cuando existe una hipótesis y una medición repetible; un servicio en ejecución no demuestra que sea innecesario.",
	}
	if !version.Recognized {
		report.Status = "unsupported_build"
		report.ScopeNote += " El build no coincide con una versión reconocida del catálogo; no se generan recomendaciones específicas."
		return report
	}
	for _, rule := range serviceCatalog {
		state, stateObserved := states[rule.name]
		config, configObserved := configs[rule.name]
		if !stateObserved {
			state = "not_observed"
		}
		if !configObserved {
			config = ServiceConfig{Observed: false, QueryStatus: "not_observed", StartMode: "unknown"}
		}
		configStatus := config.QueryStatus
		if configStatus == "" {
			configStatus = "unknown"
		}
		presence := "unknown"
		if configStatus == "not_found" {
			presence = "not_present"
		} else if config.Observed || stateObserved {
			presence = "present"
		}

		reviewStatus := "observe_only"
		decision := rule.decision
		if presence == "not_present" {
			reviewStatus = "not_applicable"
			decision = "El servicio no está instalado en esta edición/build; no hay cambio que recomendar."
		} else if presence == "unknown" || !config.Observed {
			reviewStatus = "insufficient_evidence"
			decision = "No recomendar cambios: la presencia o la configuración real del servicio no pudo verificarse."
		} else if config.TriggerStart == nil {
			reviewStatus = "insufficient_evidence"
			decision = "No recomendar cambios de inicio: Windows no permitió confirmar si el servicio usa activación por eventos."
		} else if *config.TriggerStart {
			decision = "Se detectó inicio por activación; conservar la configuración administrada por Windows. No forzar inicio automático ni deshabilitar el servicio."
		} else if config.StartMode == "automatic" || config.StartMode == "automatic_delayed" {
			switch rule.id {
			case "fax", "offline-maps", "print-spooler", "xbox-auth", "xbox-save", "xbox-network":
				reviewStatus = "conditional_review"
				decision = "Candidato a revisar individualmente para inicio manual solo si se confirma que la función y todas sus dependencias no se utilizan. No deshabilitar en bloque."
			case "sysmain":
				reviewStatus = "measure_before_change"
				decision = "No cambiar todavía. Medir actividad, cola y latencia de disco; solo evaluar una prueba A/B si SysMain es un cuello de botella reproducible."
			case "windows-search":
				reviewStatus = "tune_before_service_change"
				decision = "No cambiar el servicio. Reducir ubicaciones/tipos indexados y medir SearchIndexer antes de considerar cualquier cambio de inicio."
			}
		}

		currentStartMode := normalizeStartMode(config.StartMode)
		if config.DelayedAutoStart != nil && *config.DelayedAutoStart && currentStartMode == "automatic" {
			currentStartMode = "automatic_delayed"
		}

		dependencies, dependenciesValid := normalizeServiceDependencies(config.Dependencies)
		dependenciesKnown := config.DependenciesKnown && dependenciesValid
		dependentServiceCount := config.DependentServiceCount
		if dependentServiceCount < 0 {
			dependentServiceCount = 0
		}
		dependentServicesKnown := config.DependentServicesKnown
		if reviewStatus == "conditional_review" {
			switch {
			case !dependenciesKnown || !dependentServicesKnown:
				reviewStatus = "insufficient_evidence"
				decision = "No recomendar cambios de inicio: la topología directa de dependencias no pudo verificarse por completo."
			case dependentServiceCount > 0:
				reviewStatus = "insufficient_evidence"
				decision = fmt.Sprintf("No recomendar cambios de inicio: %d servicio(s) dependen de este servicio. Revisar el impacto antes de cualquier intervención.", dependentServiceCount)
			}
		}

		report.Recommendations = append(report.Recommendations, Recommendation{
			ID:                     rule.id,
			ServiceName:            rule.name,
			DisplayName:            rule.display,
			Presence:               presence,
			CurrentState:           normalizeServiceState(state),
			CurrentStartMode:       currentStartMode,
			ConfigurationStatus:    configStatus,
			DelayedAutoStart:       config.DelayedAutoStart,
			TriggerStart:           config.TriggerStart,
			Dependencies:           dependencies,
			DependenciesKnown:      dependenciesKnown,
			DependentServiceCount:  dependentServiceCount,
			DependentServicesKnown: dependentServicesKnown,
			ReviewStatus:           reviewStatus,
			WhatItDoes:             rule.what,
			RecommendedDecision:    decision,
			ExpectedPerformance:    rule.gain,
			Consequences:           rule.consequences,
			WhenToReview:           rule.when,
			Risk:                   rule.risk,
			Profiles:               append([]string{}, rule.profiles...),
			ExecutionEnabled:       false,
		})
	}
	sort.Slice(report.Recommendations, func(i, j int) bool {
		return report.Recommendations[i].ID < report.Recommendations[j].ID
	})
	return report
}

func supportNote(version WindowsVersion) string {
	edition := strings.ToLower(version.Edition)
	isEnterprise := strings.Contains(edition, "enterprise") || strings.Contains(edition, "education") || strings.Contains(edition, "iot")
	switch version.Release {
	case "21H2":
		if version.Family == "Windows 10" {
			switch {
			case strings.Contains(edition, "iot"):
				return "Windows 10 IoT Enterprise LTSC 2021 (21H2) tiene actualizaciones previstas hasta el 13-01-2032. Confirmar SKU exacta y contrato OEM."
			case strings.Contains(edition, "enterprises"):
				return "Windows 10 Enterprise LTSC 2021 (21H2) tiene fin de actualizaciones el 12-01-2027; planificar migración antes de esa fecha."
			default:
				return "Windows 10 21H2 Home/Pro terminó actualizaciones el 13-06-2023 y Enterprise/Education el 11-06-2024. LTSC 2021 e IoT Enterprise tienen ciclos distintos; confirmar SKU antes de concluir."
			}
		}
		return "Windows 11 21H2 está fuera de soporte general; verificar canal/edición LTSC y planificar migración."
	case "22H2":
		if version.Family == "Windows 10" {
			return "Windows 10 22H2 terminó su soporte general el 14-10-2025. Verificar ESU; optimizar no sustituye actualizaciones de seguridad."
		}
		return "Windows 11 22H2 está fuera de soporte general. Verificar una edición LTSC/IoT y planificar actualización; no usar tweaks como sustituto de mantenimiento."
	case "23H2":
		return "Windows 11 23H2 terminó el soporte para Home/Pro en 2025 y para Enterprise/Education el 10-11-2026. Confirmar edición y migración a una versión mantenida."
	case "24H2":
		if isEnterprise {
			return "Windows 11 24H2 Enterprise/Education/IoT Enterprise mantiene soporte hasta el 12-10-2027; confirmar edición y canal."
		}
		return "Windows 11 24H2 Home/Pro terminó el soporte el 13-10-2026; priorizar actualización. La edición Enterprise/Education/IoT tiene otra fecha."
	case "25H2":
		return "Windows 11 25H2 está mantenido: Home/Pro hasta el 12-10-2027 y Enterprise/Education/IoT hasta el 10-10-2028."
	case "26H1":
		return "Windows 11 26H1 está mantenido: Home/Pro hasta el 14-03-2028 y Enterprise/Education/IoT hasta el 13-03-2029."
	case "26H2":
		return "Windows 11 26H2 está mantenido: Home/Pro hasta el 10-10-2028 y Enterprise/Education/IoT hasta el 09-10-2029."
	default:
		return "Verificar el estado de soporte de esta edición y build en Microsoft Lifecycle antes de modificar el equipo."
	}
}

func normalizeServiceState(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "running", "stopped", "paused", "start_pending", "stop_pending", "continue_pending", "pause_pending":
		return strings.ToLower(strings.TrimSpace(value))
	case "not_observed":
		return "not_observed"
	default:
		return "unknown"
	}
}

func normalizeServiceDependencies(values []string) ([]string, bool) {
	result := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if value == "" || strings.TrimSpace(value) != value {
			return nil, false
		}
		length := 0
		for _, character := range value {
			if unicode.IsControl(character) {
				return nil, false
			}
			length++
			if length > 256 {
				return nil, false
			}
		}
		if value == "+" {
			return nil, false
		}
		key := strings.ToLower(value)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, value)
	}
	sort.Slice(result, func(i, j int) bool {
		return strings.ToLower(result[i]) < strings.ToLower(result[j])
	})
	return result, true
}

func normalizeStartMode(value string) string {
	switch value {
	case "automatic", "automatic_delayed", "manual", "disabled", "system", "boot":
		return value
	default:
		return "unknown"
	}
}

func normalizeCollection(value string) string {
	switch value {
	case "ok", "partial", "unavailable", "unsupported", "permission_denied", "timed_out":
		return value
	default:
		return "unknown"
	}
}

func uniqueSorted(values []string) []string {
	result := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}
