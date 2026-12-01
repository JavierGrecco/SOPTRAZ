package smartreport

// PreservationPlan is a read-only recommendation. It never authorizes or
// starts a backup, disk image, repair, or other operation.
type PreservationPlan struct {
	Version                 string   `json:"version"`
	Priority                string   `json:"priority"`
	Title                   string   `json:"title"`
	Reason                  string   `json:"reason"`
	StopBeforeRepair        bool     `json:"stop_before_repair"`
	KeepSourceReadOnly      bool     `json:"keep_source_read_only"`
	RecommendDiskImage      bool     `json:"recommend_disk_image"`
	MapfileRequired         bool     `json:"mapfile_required"`
	DestinationRequirements []string `json:"destination_requirements"`
	Actions                 []string `json:"actions"`
	Avoid                   []string `json:"avoid"`
	ExecutionEnabled        bool     `json:"execution_enabled"`
}

const preservationPlanVersion = "1.0.0"

var defaultAvoid = []string{
	"No montar el origen en modo escritura.",
	"No ejecutar CHKDSK con reparación, fsck en modo correctivo ni herramientas de reparación del filesystem sobre el origen.",
	"No ejecutar benchmarks, pruebas de superficie, desfragmentación ni autopruebas SMART largas sobre un medio inestable.",
	"No hacer ciclos repetidos de apagado/encendido para intentar que el dispositivo vuelva a responder.",
	"No limitarse a guardar la imagen o el backup en otra partición del mismo disco físico.",
}

var imageDestinationRequirements = []string{
	"Usar un destino físicamente separado del origen y previamente identificado.",
	"Comprobar que el destino tiene capacidad suficiente para la imagen completa, el mapfile, sus copias y los registros del caso.",
	"Verificar que el destino está sano, tiene espacio libre suficiente y no contiene datos que deban conservarse antes de crear archivos.",
	"Guardar el mapfile en almacenamiento estable e independiente del origen; conservarlo junto al expediente y hacer una copia adicional.",
	"Etiquetar físicamente origen y destino y volver a comprobar modelo, capacidad y conexión inmediatamente antes de iniciar cualquier rescate.",
}

// BuildPreservationPlan maps the normalized assessment to a conservative
// workflow. Recommendations are advisory only; no device or external tool is
// opened, and all execution remains disabled.
func BuildPreservationPlan(report Report) PreservationPlan {
	plan := PreservationPlan{
		Version:            preservationPlanVersion,
		Priority:           "cannot_assess",
		Title:              "No se puede determinar la salud del almacenamiento",
		Reason:             "La captura no aporta evidencia suficiente o el acceso SMART no está disponible. La ausencia de alertas no equivale a un disco sano.",
		StopBeforeRepair:   true,
		KeepSourceReadOnly: true,
		DestinationRequirements: []string{
			"Elegir un almacenamiento separado del origen para cualquier backup o imagen.",
			"Verificar espacio libre, salud y permisos del destino antes de copiar datos.",
		},
		Actions: []string{
			"Conservar la captura y registrar los síntomas observados por el sistema operativo y el usuario.",
			"Comprobar cableado, alimentación, adaptador USB/SATA/NVMe, controlador, permisos y passthrough SMART sin desmontar ni reparar el origen.",
			"Si el acceso es estable, repetir solo una lectura diagnóstica acotada después de confirmar el dispositivo correcto.",
			"Si existen errores de lectura, desconexiones, bloqueos o datos irremplazables, priorizar preservación/imagen o derivar a recuperación especializada antes de reparar.",
		},
		Avoid:            append([]string(nil), defaultAvoid...),
		ExecutionEnabled: false,
	}

	switch report.Status {
	case StatusCritical:
		plan.Priority = "urgent"
		plan.Title = "Preservación inmediata antes de cualquier reparación"
		plan.Reason = "El dispositivo comunica un fallo SMART actual o una condición NVMe crítica. El estado no identifica por sí solo qué datos son recuperables; cada lectura adicional puede ser la última oportunidad si el soporte está degradándose."
		plan.StopBeforeRepair = true
		plan.KeepSourceReadOnly = true
		plan.RecommendDiskImage = true
		plan.MapfileRequired = true
		plan.DestinationRequirements = append([]string(nil), imageDestinationRequirements...)
		plan.Actions = []string{
			"Detener instalaciones, actualizaciones, escrituras, montajes en escritura y toda reparación sobre el origen.",
			"Preguntar al responsable qué datos son irremplazables, verificar si existe un backup restaurable y registrar la autorización para preservarlos.",
			"Si hay ruidos mecánicos, olor, temperatura anormal, desconexiones o bloqueos, detener las pruebas de software y derivar a recuperación especializada; no insistir con nuevos encendidos.",
			"Identificar el origen y el destino por separado usando modelo, capacidad, conexión y etiqueta física; no confiar solo en nombres de dispositivo que pueden cambiar.",
			"Preparar un entorno de rescate que evite el automontaje y mantenga el origen sin escrituras; usar bloqueador físico de escritura cuando esté disponible y sea compatible.",
			"Con personal capacitado, crear primero una imagen con GNU ddrescue hacia el destino separado y un mapfile persistente. Empezar por la pasada de recuperación inicial y limitar los reintentos posteriores según estabilidad y valor de los datos.",
			"Conservar la imagen maestra y trabajar sobre una segunda copia; ejecutar reparación del filesystem o recuperación de archivos únicamente sobre una copia.",
			"Registrar sectores pendientes/irrecuperables, mapfile, herramienta/versión, origen/destino identificados y resultado de verificación.",
		}
		plan.Avoid = append([]string(nil), defaultAvoid...)
		plan.Avoid = append(plan.Avoid,
			"No ejecutar self-tests ni ciclos ilimitados de reintento sobre el origen.",
			"No usar el origen como destino, ni invertir origen/destino al preparar la orden.",
			"No reparar particiones, filesystem ni metadatos del origen aunque el sistema operativo lo sugiera.",
		)
	case StatusAttention:
		plan.Priority = "high"
		plan.Title = "Backup prioritario antes de mantenimiento"
		plan.Reason = "La captura contiene advertencias, umbrales históricos o registros de error. No prueba un fallo físico inminente, pero no conviene posponer un backup verificado ni realizar mantenimiento con escritura."
		plan.StopBeforeRepair = true
		plan.KeepSourceReadOnly = true
		plan.Actions = []string{
			"Informar al responsable qué advertencias aparecen y confirmar la importancia de los datos.",
			"Realizar cuanto antes un backup lógico de los archivos accesibles hacia otro dispositivo físico, si la lectura es estable.",
			"Verificar que el backup se puede abrir y restaurar una muestra; una copia no verificada no cuenta como preservación suficiente.",
			"Consultar los errores del sistema operativo y vigilar lecturas lentas, desconexiones o nuevos errores de medio.",
			"Si aparecen errores de lectura, desconexiones o bloqueos, detener el backup lógico repetitivo y pasar a un plan de imagen con GNU ddrescue y mapfile, o derivar a laboratorio.",
			"Después de verificar la preservación, evaluar el reemplazo preventivo del dispositivo y reparar solo una copia.",
		}
		plan.Avoid = append([]string(nil), defaultAvoid...)
	case StatusHealthy:
		plan.Priority = "routine"
		plan.Title = "Mantener backup preventivo"
		plan.Reason = "Los campos SMART disponibles no comunican alertas. Esto no garantiza ausencia de fallos; continuar con backups periódicos y observar síntomas del sistema operativo."
		plan.StopBeforeRepair = false
		plan.KeepSourceReadOnly = false
		plan.Actions = []string{
			"Mantener backups periódicos de los datos importantes en un dispositivo físicamente separado.",
			"Verificar restauraciones de muestra y registrar cuándo se comprobó por última vez el backup.",
			"Conservar la captura SMART como línea base y comparar futuras lecturas con el mismo dispositivo.",
			"Investigar por separado cualquier síntoma de lentitud, error de lectura, temperatura anormal o desconexión; un estado SMART sin alertas no descarta esas fallas.",
		}
		plan.Avoid = []string{
			"No interpretar el estado sin alertas como garantía de que el disco no fallará.",
			"No usar benchmarks destructivos ni pruebas de escritura como sustituto de un backup.",
		}
	default:
		// Unsupported, unavailable, unknown, and future states stay conservative.
		plan.Priority = "cannot_assess"
		plan.StopBeforeRepair = true
		plan.KeepSourceReadOnly = true
	}
	return plan
}
