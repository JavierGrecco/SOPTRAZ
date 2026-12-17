package rescuereadiness

import "fmt"

const (
	SchemaVersion = "1.0.0"

	ScenarioNoPower        = "no-power"
	ScenarioNoPOST         = "no-post"
	ScenarioNoDisplay      = "no-display"
	ScenarioBootLoop       = "boot-loop"
	ScenarioNoBoot         = "no-boot"
	ScenarioStorageFailure = "storage-failure"

	OSTargetUnknown = "unknown"
	OSTargetWindows = "windows"
	OSTargetLinux   = "linux"
	OSTargetMacOS   = "macos"

	ArchitectureUnknown = "unknown"
	ArchitectureX64     = "x64"
	ArchitectureARM64   = "arm64"

	DataPriorityUnknown   = "unknown"
	DataPriorityPreserve  = "preserve"
	DataPriorityReinstall = "reinstall"

	EncryptionUnknown   = "unknown"
	EncryptionNone      = "none"
	EncryptionBitLocker = "bitlocker"
	EncryptionFileVault = "filevault"
	EncryptionLUKS      = "luks"

	BootModeUnknown = "unknown"
	BootModeUEFI    = "uefi"
	BootModeLegacy  = "legacy"

	SecureBootUnknown  = "unknown"
	SecureBootEnabled  = "enabled"
	SecureBootDisabled = "disabled"

	StatusGuidanceOnly      = "guidance_only"
	StatusPreservationFirst = "preservation_first"
	StatusStopAndEscalate   = "stop_and_escalate"

	OptionRecommended    = "recommended"
	OptionOptional       = "optional"
	OptionConditional    = "conditional"
	OptionNotApplicable  = "not_applicable"
	OptionNotRecommended = "not_recommended"
)

type Request struct {
	Scenario         string `json:"scenario"`
	TargetOS         string `json:"target_os"`
	Architecture     string `json:"architecture"`
	DataPriority     string `json:"data_priority"`
	Encryption       string `json:"encryption"`
	BootMode         string `json:"boot_mode"`
	SecureBoot       string `json:"secure_boot"`
	BatterySwollen   bool   `json:"battery_swollen"`
	LiquidDamage     bool   `json:"liquid_damage"`
	SmokeOrSmell     bool   `json:"smoke_or_smell"`
	UnusualHeat      bool   `json:"unusual_heat"`
	ElectricalDamage bool   `json:"electrical_damage"`
}

type MediaOption struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	State     string   `json:"state"`
	Reason    string   `json:"reason"`
	SourceURL string   `json:"source_url,omitempty"`
	Warnings  []string `json:"warnings,omitempty"`
}

type ChecklistItem struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
	Risk   string `json:"risk"`
}

type Report struct {
	SchemaVersion        string          `json:"schema_version"`
	Status               string          `json:"status"`
	Scenario             string          `json:"scenario"`
	TargetOS             string          `json:"target_os"`
	Architecture         string          `json:"architecture"`
	DataPriority         string          `json:"data_priority"`
	Encryption           string          `json:"encryption"`
	BootMode             string          `json:"boot_mode"`
	SecureBoot           string          `json:"secure_boot"`
	Summary              string          `json:"summary"`
	MediaOptions         []MediaOption   `json:"media_options"`
	Checklist            []ChecklistItem `json:"checklist"`
	StopReasons          []string        `json:"stop_reasons"`
	Warnings             []string        `json:"warnings"`
	USBWriteEnabled      bool            `json:"usb_write_enabled"`
	ExternalToolsInvoked bool            `json:"external_tools_invoked"`
	DiskWritesEnabled    bool            `json:"disk_writes_enabled"`
	MutationsApplied     bool            `json:"mutations_applied"`
}

func (r Request) Validate() error {
	if !oneOf(r.Scenario, ScenarioNoPower, ScenarioNoPOST, ScenarioNoDisplay, ScenarioBootLoop, ScenarioNoBoot, ScenarioStorageFailure) {
		return fmt.Errorf("escenario inválido; usar no-power, no-post, no-display, boot-loop, no-boot o storage-failure")
	}
	if !oneOf(r.TargetOS, OSTargetUnknown, OSTargetWindows, OSTargetLinux, OSTargetMacOS) {
		return fmt.Errorf("sistema objetivo inválido")
	}
	if !oneOf(r.Architecture, ArchitectureUnknown, ArchitectureX64, ArchitectureARM64) {
		return fmt.Errorf("arquitectura inválida")
	}
	if !oneOf(r.DataPriority, DataPriorityUnknown, DataPriorityPreserve, DataPriorityReinstall) {
		return fmt.Errorf("prioridad de datos inválida")
	}
	if !oneOf(r.Encryption, EncryptionUnknown, EncryptionNone, EncryptionBitLocker, EncryptionFileVault, EncryptionLUKS) {
		return fmt.Errorf("tipo de cifrado inválido")
	}
	if !oneOf(r.BootMode, BootModeUnknown, BootModeUEFI, BootModeLegacy) {
		return fmt.Errorf("modo de arranque inválido")
	}
	if !oneOf(r.SecureBoot, SecureBootUnknown, SecureBootEnabled, SecureBootDisabled) {
		return fmt.Errorf("estado de Secure Boot inválido")
	}
	switch r.Encryption {
	case EncryptionBitLocker:
		if r.TargetOS != OSTargetWindows {
			return fmt.Errorf("BitLocker solo corresponde a Windows")
		}
	case EncryptionFileVault:
		if r.TargetOS != OSTargetMacOS {
			return fmt.Errorf("FileVault solo corresponde a macOS")
		}
	case EncryptionLUKS:
		if r.TargetOS != OSTargetLinux {
			return fmt.Errorf("LUKS solo corresponde a Linux")
		}
	}
	return nil
}

func Build(request Request) Report {
	report := Report{
		SchemaVersion: SchemaVersion, Status: StatusGuidanceOnly,
		Scenario: request.Scenario, TargetOS: request.TargetOS, Architecture: request.Architecture,
		DataPriority: request.DataPriority, Encryption: request.Encryption,
		BootMode: request.BootMode, SecureBoot: request.SecureBoot,
		MediaOptions: []MediaOption{}, Checklist: []ChecklistItem{},
		StopReasons: []string{}, Warnings: []string{},
		USBWriteEnabled: false, ExternalToolsInvoked: false,
		DiskWritesEnabled: false, MutationsApplied: false,
	}

	switch request.Scenario {
	case ScenarioNoPower:
		report.Summary = "El equipo no presenta señales de alimentación. Un USB de rescate no puede corregir una falla eléctrica."
		report.MediaOptions = append(report.MediaOptions, MediaOption{
			ID: "no-media", Name: "No corresponde usar un medio arrancable todavía",
			State: OptionNotApplicable, Reason: "Primero debe resolverse la alimentación y completar las comprobaciones físicas.",
		})
		report.Checklist = append(report.Checklist,
			step("power-outlet", "Verificar alimentación externa", "Probar toma y cable conocidos, sin abrir el equipo.", "bajo"),
			step("power-adapter", "Verificar cargador o fuente compatible", "Confirmar especificación y potencia del fabricante; no usar fuentes dudosas.", "medio"),
			step("power-indicators", "Registrar indicadores", "Observar LED, beeps, ventiladores o códigos OEM sin asumir causa.", "bajo"),
			step("power-peripherals", "Aislar periféricos externos", "Desconectar accesorios no esenciales; realizar una única comprobación controlada si no hay riesgos.", "bajo"),
			step("power-oem", "Consultar procedimiento de servicio OEM", "No abrir baterías selladas ni puentear pines.", "medio"),
		)
	case ScenarioNoPOST:
		report.Summary = "El equipo recibe alimentación, pero no completa POST. Investigar códigos de hardware y procedimientos OEM antes del sistema operativo."
		report.MediaOptions = append(report.MediaOptions, MediaOption{
			ID: "oem-diagnostics", Name: "Diagnóstico preboot del fabricante", State: OptionRecommended,
			Reason: "Puede revisar RAM, almacenamiento y otros componentes antes de iniciar el sistema.",
		})
		if request.Architecture == ArchitectureX64 {
			report.MediaOptions = append(report.MediaOptions, MediaOption{
				ID: "memtest86-plus", Name: "Memtest86+", State: OptionOptional,
				Reason:    "Puede ayudar a evaluar RAM si el equipo logra arrancar un medio compatible.",
				SourceURL: "https://www.memtest.org/",
				Warnings:  []string{"No prueba CPU, placa ni alimentación; evitar pruebas largas ante calor o daño eléctrico."},
			})
		} else if request.Architecture == ArchitectureARM64 {
			report.MediaOptions = append(report.MediaOptions, MediaOption{
				ID: "memtest86-plus-arm64", Name: "Memtest86+ para AArch64", State: OptionConditional,
				Reason:    "Requiere UEFI/ACPI y una plataforma validada; no asumir compatibilidad universal con equipos ARM o Apple silicon.",
				SourceURL: "https://www.memtest.org/",
			})
		}
		report.Checklist = append(report.Checklist,
			step("post-codes", "Registrar códigos POST", "Anotar beeps, LED o código numérico y buscarlo en el manual del modelo.", "bajo"),
			step("post-peripherals", "Aislar periféricos no esenciales", "Desconectar dispositivos externos y repetir una comprobación controlada.", "bajo"),
			step("post-oem", "Ejecutar diagnóstico OEM", "Elegir solo la prueba del modelo exacto y registrar sus códigos.", "bajo"),
			step("post-memory", "Evaluar RAM reemplazable", "Manipular módulos solo si el manual de servicio lo permite y el técnico está capacitado.", "medio"),
		)
	case ScenarioNoDisplay:
		report.Summary = "No hay imagen visible. Primero determinar si el equipo completa el arranque sin mostrar video; pantalla negra no equivale automáticamente a fallo POST."
		report.MediaOptions = append(report.MediaOptions, MediaOption{
			ID: "no-display-media", Name: "No elegir un medio todavía", State: OptionConditional,
			Reason: "Confirmar primero si el problema es pantalla, backlight, cable, GPU o realmente un fallo de arranque.",
		})
		report.Checklist = append(report.Checklist,
			step("display-brightness", "Comprobar brillo y pantalla", "Verificar brillo, indicador de encendido y mensajes visibles; no desmontar como prueba inicial.", "bajo"),
			step("display-external", "Probar pantalla externa compatible", "Usar cable y pantalla conocidos si el equipo tiene salida disponible.", "bajo"),
			step("display-signals", "Observar señales de arranque", "Registrar LED, sonidos y códigos sin inferir que el sistema inició solo por el ventilador.", "bajo"),
			step("display-oem", "Consultar diagnóstico de video OEM", "Seguir instrucciones exactas del fabricante.", "bajo"),
		)
	case ScenarioBootLoop:
		report.Summary = "El sistema comienza a cargar, pero reinicia o vuelve repetidamente a recuperación. Distinguir el punto del ciclo y el último cambio antes de elegir una reparación."
		buildBootLoopGuidance(&report, request)
	case ScenarioNoBoot:
		report.Summary = "El equipo enciende, pero el sistema operativo no inicia. Mantener el modo de firmware original y priorizar la preservación de datos."
		buildNoBootMedia(&report, request)
		report.Checklist = append(report.Checklist,
			step("boot-firmware", "Registrar ajustes del firmware", "Anotar UEFI/Legacy, Secure Boot y SATA/RAID/VMD. No cambiar estos valores para forzar el arranque USB.", "bajo"),
			step("boot-storage", "Comprobar detección de la unidad", "Si no aparece, revisar conexión/controladora y drivers OEM; no asumir que el disco está roto.", "bajo"),
			step("boot-backup", "Confirmar backup y prioridad de datos", "Preguntar qué debe preservarse y cuándo se verificó una restauración.", "bajo"),
			step("boot-encryption", "Identificar cifrado sin recopilar claves", "BitLocker, FileVault o LUKS requieren credencial legítima del propietario/administrador.", "medio"),
		)
	case ScenarioStorageFailure:
		report.Status = StatusPreservationFirst
		report.Summary = "Hay sospecha de falla de almacenamiento. Detener mantenimiento y reparaciones sobre el disco original; priorizar preservación y posible laboratorio."
		report.StopReasons = append(report.StopReasons,
			"No ejecutar CHKDSK correctivo, fsck con escritura, benchmarks, desfragmentación ni self-tests largos sobre el origen.",
			"No repetir ciclos de encendido o lectura ante ruidos mecánicos, desconexiones o desapariciones del dispositivo.",
		)
		report.MediaOptions = append(report.MediaOptions,
			MediaOption{ID: "specialist-preservation", Name: "Evaluación de preservación por técnico especializado", State: OptionRecommended,
				Reason: "La elección entre backup lógico, imagen conservadora o laboratorio depende del estado del medio y la prioridad de los datos."},
			MediaOption{ID: "general-imaging", Name: "Rescuezilla / Clonezilla", State: OptionNotRecommended,
				Reason: "No son la solución genérica para discos físicamente inestables ni sustituyen recuperación especializada."},
		)
		report.Checklist = append(report.Checklist,
			step("storage-stop", "Detener escrituras y pruebas intensivas", "No ejecutar reparaciones de filesystem, benchmarks ni self-tests largos.", "crítico"),
			step("storage-record", "Registrar síntomas externos", "Anotar ruidos, errores, desconexiones, temperatura y mensajes sin insistir en reproducirlos.", "bajo"),
			step("storage-backup", "Confirmar prioridad de datos", "Preguntar qué datos son críticos y cuándo se verificó un backup.", "bajo"),
			step("storage-destination", "Planificar destino independiente", "No usar otra partición del mismo disco; identidad y espacio real deben verificarse por adaptadores aprobados.", "alto"),
		)
		if request.DataPriority == DataPriorityReinstall {
			report.Warnings = append(report.Warnings, "La elección de reinstalar no equivale a consentimiento para borrar; confirmar autorización y copia antes de cualquier borrado.")
		}
	}

	addCommonNotes(&report, request)
	if request.BatterySwollen || request.LiquidDamage || request.SmokeOrSmell || request.UnusualHeat || request.ElectricalDamage {
		report.Status = StatusStopAndEscalate
		if request.BatterySwollen {
			report.StopReasons = append(report.StopReasons, "Batería hinchada: no presionar, perforar ni cargar; derivar a personal capacitado.")
		}
		if request.LiquidDamage {
			report.StopReasons = append(report.StopReasons, "Ingreso de líquido: no volver a energizar ni conectar el cargador; derivar a inspección.")
		}
		if request.SmokeOrSmell {
			report.StopReasons = append(report.StopReasons, "Humo u olor eléctrico: detener el procedimiento y aislar alimentación solo si puede hacerse sin riesgo.")
		}
		if request.UnusualHeat {
			report.StopReasons = append(report.StopReasons, "Calentamiento anormal: no insistir con ciclos de encendido ni pruebas de carga.")
		}
		if request.ElectricalDamage {
			report.StopReasons = append(report.StopReasons, "Daño eléctrico visible: no energizar ni puentear componentes.")
		}
		report.MediaOptions = append(report.MediaOptions, MediaOption{
			ID: "stop-media", Name: "No iniciar un medio de rescate", State: OptionNotRecommended,
			Reason: "Primero se debe resolver el riesgo físico o eléctrico.",
		})
		report.Summary = "Detener el procedimiento de software y derivar a evaluación física segura."
	}
	report.Warnings = append(report.Warnings,
		"Este informe usa síntomas y datos declarados por el técnico; no detecta físicamente el problema ni determina una causa raíz.",
		"No consulta el hardware objetivo, no descarga ni ejecuta herramientas, no escribe USB ni discos y no aplica reparaciones.",
	)
	return report
}

func buildBootLoopGuidance(report *Report, request Request) {
	report.Checklist = append(report.Checklist,
		step("loop-stage", "Registrar en qué punto se repite el ciclo", "Anotar si reinicia antes del logotipo, durante la carga, al iniciar sesión o al entrar en reparación automática. Fotografiar el código exacto si aparece.", "bajo"),
		step("loop-last-change", "Identificar el último cambio conocido", "Preguntar por actualización, driver, aplicación o cambio de firmware y su fecha. No atribuir la causa sin evidencia.", "bajo"),
		step("loop-peripherals", "Descartar periféricos externos", "Retirar accesorios no esenciales y realizar una sola prueba controlada; no repetir ciclos indefinidamente.", "bajo"),
	)
	switch request.TargetOS {
	case OSTargetWindows:
		report.MediaOptions = append(report.MediaOptions,
			MediaOption{ID: "winre", Name: "Windows Recovery Environment (WinRE)", State: OptionRecommended,
				Reason:    "Empezar por las opciones integradas de inicio y modo seguro; registrar el resultado antes de intentar revertir una actualización.",
				SourceURL: "https://support.microsoft.com/windows-recovery-environment"},
		)
		if request.Architecture == ArchitectureX64 || request.Architecture == ArchitectureARM64 {
			report.MediaOptions = append(report.MediaOptions, MediaOption{
				ID: "winpe", Name: "Windows PE oficial (ADK + WinPE add-on)", State: OptionOptional,
				Reason:    "Alternativa offline cuando WinRE no está disponible; confirmar arquitectura, Secure Boot y drivers OEM del almacenamiento. WinPE estándar no ofrece conectividad Wi-Fi general: planificar Ethernet.",
				SourceURL: "https://learn.microsoft.com/windows-hardware/manufacture/desktop/winpe-intro",
			})
		} else {
			report.Warnings = append(report.Warnings, "Confirmar arquitectura antes de preparar WinPE; no asumir que un medio x64 sirve para ARM64.")
		}
		appendOnlineRescue(report, request.Architecture)
		report.Checklist = append(report.Checklist,
			step("loop-windows-safe-mode", "Intentar Modo seguro desde WinRE", "Usar Solucionar problemas > Opciones avanzadas > Configuración de inicio. Si entra, registrar primero eventos y cambios recientes; no deshabilitar servicios en bloque.", "medio"),
			step("loop-windows-update", "Revisar una actualización reciente solo si coincide con el inicio del fallo", "La reversión de la última actualización de calidad desde WinRE es condicional y puede retirar correcciones recientes. Requiere autorización y registro de la decisión.", "alto"),
		)
	case OSTargetLinux:
		report.MediaOptions = append(report.MediaOptions, MediaOption{
			ID: "linux-previous-kernel", Name: "Kernel anterior o modo recovery de la distribución", State: OptionRecommended,
			Reason: "Seleccionar temporalmente una entrada anterior del menú de arranque o el modo recovery oficial; no instalar ni actualizar paquetes como primera prueba.",
		})
		report.Checklist = append(report.Checklist,
			step("loop-linux-kernel", "Probar una entrada de kernel anterior una sola vez", "Si el problema comenzó tras una actualización del kernel, elegir una entrada anterior desde el menú existente y registrar el resultado; no eliminar kernels.", "medio"),
			step("loop-linux-recovery", "Recopilar evidencia desde recovery", "Anotar errores de initramfs, montaje, servicios y filesystem. No ejecutar fsck correctivo ni reparaciones con escritura sobre el origen.", "alto"),
		)
	case OSTargetMacOS:
		report.MediaOptions = append(report.MediaOptions,
			MediaOption{ID: "macos-safe-mode", Name: "Modo seguro de macOS", State: OptionRecommended,
				Reason: "Primera comprobación para separar problemas de software que se carga al inicio; el procedimiento cambia entre Apple silicon e Intel."},
			MediaOption{ID: "macos-recovery", Name: "macOS Recovery", State: OptionOptional,
				Reason:    "Usar si el modo seguro no está disponible; no elegir borrar, restaurar ni reinstalar como diagnóstico inicial.",
				SourceURL: "https://support.apple.com/en-us/102518"},
		)
		report.Checklist = append(report.Checklist,
			step("loop-macos-safe-mode", "Probar Modo seguro según el modelo", "Seguir la secuencia oficial para Apple silicon o Intel; registrar si el ciclo se detiene. No aplicar cambios de firmware.", "medio"),
			step("loop-macos-recovery", "Entrar a Recovery sin borrar el volumen", "Confirmar que el volumen aparece y registrar alertas. No ejecutar Erase, Restore ni reinstalación como primer paso.", "alto"),
		)
	case OSTargetUnknown:
		report.MediaOptions = append(report.MediaOptions, MediaOption{
			ID: "identify-os", Name: "Identificar el sistema antes de elegir una recuperación", State: OptionConditional,
			Reason: "No seleccionar una ISO al azar. Confirmar sistema, arquitectura y modelo del equipo afectado.",
		})
		report.Checklist = append(report.Checklist,
			step("loop-identify-os", "Confirmar sistema operativo y arquitectura", "Usar la documentación del equipo o la información del firmware sin cambiar su configuración.", "bajo"),
		)
	}
	report.Warnings = append(report.Warnings,
		"Si el volumen desaparece, hay errores de E/S, desconexiones o señales de falla física del disco, cambiar a storage-failure y priorizar preservación.",
		"No restablecer TPM, Secure Boot, UEFI/Legacy, VMD/RAID ni borrar/reinstalar para salir del bucle.",
	)
}

func buildNoBootMedia(report *Report, request Request) {
	switch request.TargetOS {
	case OSTargetWindows:
		report.MediaOptions = append(report.MediaOptions,
			MediaOption{ID: "winre", Name: "Windows Recovery Environment (WinRE)", State: OptionRecommended,
				Reason:    "Primera ruta para reparación de inicio y recuperación si el entorno está disponible.",
				SourceURL: "https://support.microsoft.com/windows-recovery-environment"},
			MediaOption{ID: "winpe", Name: "Windows PE oficial (ADK + WinPE add-on)", State: OptionOptional,
				Reason:    "Permite arrancar fuera del Windows instalado y trabajar offline con herramientas Microsoft y drivers exactos.",
				SourceURL: "https://learn.microsoft.com/windows-hardware/manufacture/desktop/winpe-intro"},
		)
		if request.Architecture == ArchitectureX64 {
			report.MediaOptions = append(report.MediaOptions, MediaOption{
				ID: "hirens-pe", Name: "Hiren's BootCD PE x64 (medio externo)", State: OptionOptional,
				Reason:    "Entorno Windows PE con utilidades de disco y diagnóstico, incluyendo Autoruns y Process Explorer; no se redistribuye dentro de SOPTRAZ.",
				SourceURL: "https://www.hirensbootcd.org/download/",
				Warnings:  []string{"Verificar requisitos vigentes y licencias de cada componente; no usar para ARM64."},
			})
			report.MediaOptions = append(report.MediaOptions, MediaOption{
				ID: "autoruns-offline", Name: "Microsoft Sysinternals Autoruns offline", State: OptionOptional,
				Reason:    "Puede inspeccionar entradas automáticas de una instalación Windows offline; obtener desde Microsoft, no redistribuir.",
				SourceURL: "https://learn.microsoft.com/sysinternals/downloads/autoruns",
			})
		} else if request.Architecture == ArchitectureARM64 {
			report.Warnings = append(report.Warnings, "Hiren's BootCD PE actual es x64; no usarlo como medio ARM64. Confirmar soporte de WinPE ARM64 y drivers.")
		} else {
			report.Warnings = append(report.Warnings, "Confirmar la arquitectura antes de elegir Hiren's BootCD PE.")
		}
		appendOnlineRescue(report, request.Architecture)
	case OSTargetLinux:
		if request.Architecture == ArchitectureX64 {
			report.MediaOptions = append(report.MediaOptions,
				MediaOption{ID: "systemrescue", Name: "SystemRescue amd64", State: OptionRecommended,
					Reason:    "Live Linux con herramientas de partición/filesystem, navegador y NetworkManager para Ethernet/Wi-Fi en adaptadores compatibles. Iniciar de forma conservadora y evitar automontaje/escritura sobre el origen.",
					SourceURL: "https://www.system-rescue.org/Download/"},
				MediaOption{ID: "rescuezilla", Name: "Rescuezilla (almacenamiento estable)", State: OptionOptional,
					Reason:    "Interfaz gráfica para imágenes compatibles con Clonezilla; no es la primera opción para discos físicamente inestables.",
					SourceURL: "https://rescuezilla.com/download.html"},
			)
		} else if request.Architecture == ArchitectureARM64 {
			report.MediaOptions = append(report.MediaOptions, MediaOption{
				ID: "linux-arm64-live", Name: "Medio oficial Live/Recovery ARM64 de la distribución", State: OptionRecommended,
				Reason: "Elegir release oficial y verificar UEFI, almacenamiento y drivers en el modelo exacto.",
			})
			report.Warnings = append(report.Warnings, "No asumir que la ISO amd64 de SystemRescue arranca en ARM64.")
		} else {
			report.MediaOptions = append(report.MediaOptions, MediaOption{
				ID: "linux-live-unknown", Name: "Medio oficial de rescate de la distribución", State: OptionConditional,
				Reason: "Confirmar arquitectura y distribución antes de descargar una imagen.",
			})
		}
	case OSTargetMacOS:
		report.MediaOptions = append(report.MediaOptions,
			MediaOption{ID: "macos-recovery", Name: "macOS Recovery", State: OptionRecommended,
				Reason:    "Usar el procedimiento oficial del modelo Intel o Apple silicon; no sustituirlo con una ISO Windows/Linux.",
				SourceURL: "https://support.apple.com/en-us/102518"},
			MediaOption{ID: "apple-diagnostics", Name: "Apple Diagnostics", State: OptionOptional,
				Reason:    "Prueba integrada cuyo procedimiento depende del modelo.",
				SourceURL: "https://support.apple.com/en-us/102550"},
			MediaOption{ID: "apple-dfu", Name: "DFU Revive (solo modelos compatibles)", State: OptionConditional,
				Reason:    "Puede requerir otra Mac y cable USB-C de datos. Intentar Revive antes de Restore; Restore borra.",
				SourceURL: "https://support.apple.com/en-us/108900"},
		)
	case OSTargetUnknown:
		report.MediaOptions = append(report.MediaOptions, MediaOption{
			ID: "identify-os", Name: "Identificar el sistema operativo antes de elegir el medio", State: OptionRecommended,
			Reason: "No iniciar una ISO al azar; confirmar OS y arquitectura desde firmware, etiqueta de servicio o documentación.",
		})
	}
}

// appendOnlineRescue adds a complementary Live Linux environment for cases where
// the damaged Windows installation cannot provide Internet access. It is not a
// Windows servicing environment and is intentionally restricted to x64 here.
func appendOnlineRescue(report *Report, architecture string) {
	if architecture != ArchitectureX64 {
		return
	}
	report.MediaOptions = append(report.MediaOptions, MediaOption{
		ID: "systemrescue-online", Name: "SystemRescue Live — entorno Online Rescue complementario",
		State: OptionOptional,
		Reason: "Permite arrancar Linux desde el mismo equipo, conectarse mediante NetworkManager cuando el adaptador tiene soporte, abrir el navegador y consultar o descargar recursos oficiales. Complementa WinRE/WinPE; no ejecuta DISM ni SFC sobre Windows.",
		SourceURL: "https://www.system-rescue.org/Download/",
		Warnings: []string{
			"Wi-Fi depende del chipset, firmware y driver disponible; no está garantizado para todos los adaptadores. Ethernet, USB-Ethernet o tethering USB son alternativas solo si el hardware los soporta.",
			"No guardar contraseñas Wi-Fi ni claves de cifrado en informes. Descargar drivers desde el fabricante o catálogo oficial y verificar modelo, arquitectura, versión y firma antes de instalarlos.",
		},
	})
	report.Checklist = append(report.Checklist, step("boot-online-rescue", "Conectarse a Internet desde el mismo equipo", "Arrancar el Live Linux complementario y usar NetworkManager para elegir la red disponible. Probar DNS y acceso HTTPS antes de descargar; preferir Ethernet cuando Wi-Fi no tenga driver compatible. No registrar contraseñas.", "medio"))
}

func addCommonNotes(report *Report, request Request) {
	switch request.DataPriority {
	case DataPriorityUnknown:
		report.Warnings = append(report.Warnings, "La prioridad de los datos es desconocida: no reinstalar, restaurar ni borrar hasta confirmarla.")
	case DataPriorityPreserve:
		report.Warnings = append(report.Warnings, "Prioridad declarada: preservar datos; no aceptar borrado ni reparación del origen como primer paso.")
	case DataPriorityReinstall:
		report.Warnings = append(report.Warnings, "Prioridad declarada: reinstalar. Esto no equivale a consentimiento para borrar; confirmar backup y autorización.")
	}
	switch request.Encryption {
	case EncryptionBitLocker, EncryptionFileVault, EncryptionLUKS:
		report.Warnings = append(report.Warnings, "El volumen se declara cifrado. Obtener credencial legítima fuera de SOPTRAZ; nunca pegar claves en CLI, logs, expediente o IA.")
	case EncryptionUnknown:
		report.Warnings = append(report.Warnings, "El cifrado no está confirmado; tratar el volumen como potencialmente cifrado.")
	}
	switch request.BootMode {
	case BootModeUnknown:
		report.Warnings = append(report.Warnings, "UEFI/Legacy no está confirmado; no cambiar el firmware para forzar el inicio.")
	}
	switch request.SecureBoot {
	case SecureBootEnabled:
		report.Warnings = append(report.Warnings, "Secure Boot se informa activo: mantenerlo y elegir un medio cuya cadena de arranque sea compatible.")
	case SecureBootDisabled:
		report.Warnings = append(report.Warnings, "Secure Boot se informa desactivado: no cambiar su estado sin motivo y aprobación.")
	default:
		report.Warnings = append(report.Warnings, "El estado de Secure Boot es desconocido; no recomendar desactivarlo como solución genérica.")
	}
}

func step(id, title, detail, risk string) ChecklistItem {
	return ChecklistItem{ID: id, Title: title, Detail: detail, Risk: risk}
}

func oneOf(value string, options ...string) bool {
	for _, option := range options {
		if value == option {
			return true
		}
	}
	return false
}
