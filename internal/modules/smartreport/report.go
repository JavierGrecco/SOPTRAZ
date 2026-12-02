// Package smartreport normalizes read-only smartctl JSON captures.
// It intentionally does not invoke smartctl or infer health from missing data.
package smartreport

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode"
)

const (
	SchemaVersion          = "1.2.0"
	StatusHealthy          = "healthy"
	StatusAttention        = "attention"
	StatusCritical         = "critical"
	StatusUnknown          = "unknown"
	StatusUnavailable      = "unavailable"
	StatusUnsupported      = "unsupported"
	maximumAttributeAlerts = 32
)

type Finding struct {
	Code        string `json:"code"`
	Severity    string `json:"severity"`
	Title       string `json:"title"`
	Description string `json:"description"`
}

type Device struct {
	Model    string `json:"model,omitempty"`
	Firmware string `json:"firmware,omitempty"`
	Type     string `json:"type,omitempty"`
	Protocol string `json:"protocol,omitempty"`
}

type AttributeAlert struct {
	ID        int    `json:"id"`
	Name      string `json:"name,omitempty"`
	Current   *int   `json:"current,omitempty"`
	Worst     *int   `json:"worst,omitempty"`
	Threshold *int   `json:"threshold,omitempty"`
	Condition string `json:"condition"`
	Severity  string `json:"severity"`
}

type NVMeHealth struct {
	CriticalWarning    *int    `json:"critical_warning,omitempty"`
	TemperatureCelsius *int    `json:"temperature_celsius,omitempty"`
	AvailableSpare     *int    `json:"available_spare_percent,omitempty"`
	SpareThreshold     *int    `json:"available_spare_threshold_percent,omitempty"`
	PercentageUsed     *int    `json:"percentage_used_estimate,omitempty"`
	MediaErrors        *uint64 `json:"media_errors,omitempty"`
	ErrorLogEntries    *uint64 `json:"error_log_entries,omitempty"`
	PowerOnHours       *uint64 `json:"power_on_hours,omitempty"`
	UnsafeShutdowns    *uint64 `json:"unsafe_shutdowns,omitempty"`
}

type Source struct {
	Provider          string   `json:"provider,omitempty"`
	Version           string   `json:"version,omitempty"`
	ExitStatus        *int     `json:"exit_status,omitempty"`
	ExitStatusDecoded []string `json:"exit_status_decoded"`
	JSONFormatMajor   int      `json:"json_format_major"`
	JSONFormatMinor   int      `json:"json_format_minor"`
}

type Report struct {
	SchemaVersion          string                   `json:"schema_version"`
	GeneratedAt            time.Time                `json:"generated_at"`
	CapturedAt             *time.Time               `json:"captured_at,omitempty"`
	Status                 string                   `json:"status"`
	Device                 Device                   `json:"device"`
	Source                 Source                   `json:"source"`
	SMARTAvailable         *bool                    `json:"smart_available,omitempty"`
	SMARTEnabled           *bool                    `json:"smart_enabled,omitempty"`
	SMARTPassed            *bool                    `json:"smart_passed,omitempty"`
	HealthDataAvailable    bool                     `json:"device_health_data_available"`
	ATAAttributeAlerts     []AttributeAlert         `json:"ata_attribute_alerts"`
	ATAThresholdsAvailable bool                     `json:"ata_thresholds_available"`
	AttributesTruncated    bool                     `json:"attributes_truncated"`
	NVMe                   *NVMeHealth              `json:"nvme,omitempty"`
	NVMeController         *NVMeControllerSMARTData `json:"nvme_controller_smart_data,omitempty"`
	Findings               []Finding                `json:"findings"`
	ToolInvoked            bool                     `json:"tool_invoked"`
	MutationsApplied       bool                     `json:"mutations_applied"`
	ScopeNote              string                   `json:"scope_note"`
	PrivacyNote            string                   `json:"privacy_note"`
	PreservationPlan       PreservationPlan         `json:"preservation_plan"`
}

type rawDocument struct {
	JSONFormatVersion []int `json:"json_format_version"`
	Smartctl          struct {
		Version    []int `json:"version"`
		ExitStatus *int  `json:"exit_status"`
	} `json:"smartctl"`
	LocalTime *struct {
		UnixTime *int64 `json:"time_t"`
	} `json:"local_time"`
	Device struct {
		Name     string `json:"name"`
		Type     string `json:"type"`
		Protocol string `json:"protocol"`
	} `json:"device"`
	ModelName    string `json:"model_name"`
	Firmware     string `json:"firmware_version"`
	SmartSupport *struct {
		Available *bool `json:"available"`
		Enabled   *bool `json:"enabled"`
	} `json:"smart_support"`
	SmartStatus *struct {
		Passed *bool `json:"passed"`
	} `json:"smart_status"`
	ATAAttributes *struct {
		Table []struct {
			ID         int    `json:"id"`
			Name       string `json:"name"`
			Value      *int   `json:"value"`
			Worst      *int   `json:"worst"`
			Threshold  *int   `json:"thresh"`
			WhenFailed string `json:"when_failed"`
		} `json:"table"`
	} `json:"ata_smart_attributes"`
	NVMeHealth *struct {
		CriticalWarning *int    `json:"critical_warning"`
		Temperature     *int    `json:"temperature"`
		AvailableSpare  *int    `json:"available_spare"`
		SpareThreshold  *int    `json:"available_spare_threshold"`
		PercentageUsed  *int    `json:"percentage_used"`
		MediaErrors     *uint64 `json:"media_errors"`
		ErrorLogEntries *uint64 `json:"num_err_log_entries"`
		PowerOnHours    *uint64 `json:"power_on_hours"`
		UnsafeShutdowns *uint64 `json:"unsafe_shutdowns"`
	} `json:"nvme_smart_health_information_log"`
}

// Parse validates the smartctl JSON format marker and normalizes only fields
// whose semantics are documented by smartmontools. The raw serial number,
// WWN, argv, and host identifiers are deliberately never copied to the report.
func Parse(data []byte) (Report, error) {
	var raw rawDocument
	if len(data) == 0 {
		return Report{}, fmt.Errorf("la captura SMART está vacía")
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return Report{}, fmt.Errorf("JSON SMART inválido: %w", err)
	}
	if len(raw.JSONFormatVersion) != 2 || raw.JSONFormatVersion[0] != 1 || raw.JSONFormatVersion[1] < 0 {
		return Report{}, fmt.Errorf("versión JSON de smartctl no compatible")
	}
	if raw.JSONFormatVersion[1] > 0 {
		return Report{}, fmt.Errorf("versión JSON de smartctl más nueva que la soportada")
	}
	for _, value := range raw.Smartctl.Version {
		if value < 0 {
			return Report{}, fmt.Errorf("versión de smartctl inválida")
		}
	}
	if raw.Smartctl.ExitStatus != nil && (*raw.Smartctl.ExitStatus < 0 || *raw.Smartctl.ExitStatus > 255) {
		return Report{}, fmt.Errorf("código de salida smartctl fuera de rango")
	}

	now := time.Now().UTC()
	report := Report{
		SchemaVersion:      SchemaVersion,
		GeneratedAt:        now,
		Status:             StatusUnknown,
		Device:             Device{Model: clean(raw.ModelName), Firmware: clean(raw.Firmware), Type: clean(raw.Device.Type), Protocol: clean(raw.Device.Protocol)},
		Source:             Source{Version: versionString(raw.Smartctl.Version), ExitStatus: raw.Smartctl.ExitStatus, ExitStatusDecoded: []string{}, JSONFormatMajor: 1, JSONFormatMinor: 0},
		ATAAttributeAlerts: []AttributeAlert{},
		Findings:           []Finding{},
		ToolInvoked:        false,
		MutationsApplied:   false,
		ScopeNote:          "Análisis local de una captura JSON ya existente. SOPTRAZ no invocó smartctl, no abrió dispositivos ni realizó pruebas, escrituras o reparaciones.",
		PrivacyNote:        "No se exportan número de serie, WWN, argumentos originales ni la ruta o identificador original del dispositivo. La captura fuente puede contenerlos y debe tratarse como sensible.",
	}
	if raw.LocalTime != nil && raw.LocalTime.UnixTime != nil && *raw.LocalTime.UnixTime > 0 {
		captured := time.Unix(*raw.LocalTime.UnixTime, 0).UTC()
		report.CapturedAt = &captured
	}
	if raw.SmartSupport != nil {
		report.SMARTAvailable = raw.SmartSupport.Available
		report.SMARTEnabled = raw.SmartSupport.Enabled
	}
	if raw.SmartStatus != nil {
		report.SMARTPassed = raw.SmartStatus.Passed
	}

	if raw.ATAAttributes != nil {
		for _, attribute := range raw.ATAAttributes.Table {
			condition := clean(attribute.WhenFailed)
			switch {
			case condition == "" || condition == "-":
				continue
			case strings.Contains(strings.ToLower(condition), "now"):
				report.addAttributeAlert(attribute.ID, attribute.Name, attribute.Value, attribute.Worst, attribute.Threshold, condition, "critical")
			case strings.Contains(strings.ToLower(condition), "past"):
				report.addAttributeAlert(attribute.ID, attribute.Name, attribute.Value, attribute.Worst, attribute.Threshold, condition, "warning")
			default:
				report.addAttributeAlert(attribute.ID, attribute.Name, attribute.Value, attribute.Worst, attribute.Threshold, condition, "unknown")
			}
		}
	}

	switch strings.ToUpper(clean(raw.Device.Protocol)) {
	case "ATA":
		report.HealthDataAvailable = raw.ATAAttributes != nil && len(raw.ATAAttributes.Table) > 0
	case "NVME":
		report.HealthDataAvailable = raw.NVMeHealth != nil && raw.NVMeHealth.CriticalWarning != nil
	case "":
		report.addFinding("device_protocol_unknown", "unknown", "Protocolo del dispositivo desconocido", "La captura no identifica el protocolo del dispositivo; no se puede aplicar una regla de salud específica.")
	default:
		report.Status = StatusUnsupported
		report.addFinding("device_protocol_unsupported", "unknown", "Protocolo fuera del alcance", "Este normalizador solo interpreta estructuras ATA y NVMe; no se extrapola el estado SMART de otros protocolos.")
	}
	if !report.HealthDataAvailable && report.Status != StatusUnsupported && raw.Device.Protocol != "" {
		report.addFinding("device_health_data_missing", "unknown", "Datos de salud específicos ausentes", "Falta la tabla de atributos ATA o el indicador critical_warning de NVMe; el resultado general no basta para certificar el dispositivo.")
	}

	if raw.NVMeHealth != nil {
		report.NVMe = &NVMeHealth{
			CriticalWarning:    raw.NVMeHealth.CriticalWarning,
			TemperatureCelsius: raw.NVMeHealth.Temperature,
			AvailableSpare:     raw.NVMeHealth.AvailableSpare,
			SpareThreshold:     raw.NVMeHealth.SpareThreshold,
			PercentageUsed:     raw.NVMeHealth.PercentageUsed,
			MediaErrors:        raw.NVMeHealth.MediaErrors,
			ErrorLogEntries:    raw.NVMeHealth.ErrorLogEntries,
			PowerOnHours:       raw.NVMeHealth.PowerOnHours,
			UnsafeShutdowns:    raw.NVMeHealth.UnsafeShutdowns,
		}
		report.assessNVMe()
	}

	report.decodeExitStatus()
	report.assessSMARTState()

	if raw.SmartSupport != nil && raw.SmartSupport.Available != nil && !*raw.SmartSupport.Available {
		report.addFinding("smart_unavailable", "unknown", "SMART no disponible", "El dispositivo o la capa de acceso no informa soporte SMART disponible; no puede concluirse su estado físico.")
	}
	if raw.Smartctl.ExitStatus == nil {
		report.addFinding("smartctl_exit_status_missing", "unknown", "Código de salida ausente", "La captura no contiene smartctl.exit_status; la evaluación queda incompleta.")
	}

	// Collection failures outrank historical/warning-only findings. An explicit
	// critical health finding remains visible and is never downgraded.
	if report.Status != StatusCritical {
		switch {
		case raw.Smartctl.ExitStatus != nil && *raw.Smartctl.ExitStatus&0x02 != 0:
			report.Status = StatusUnavailable
		case raw.SmartSupport != nil && raw.SmartSupport.Available != nil && !*raw.SmartSupport.Available:
			report.Status = StatusUnsupported
		case raw.Smartctl.ExitStatus == nil || raw.Smartctl.ExitStatus != nil && *raw.Smartctl.ExitStatus&0x05 != 0:
			report.Status = StatusUnknown
		}
	}
	if report.Status == StatusUnknown && len(report.Findings) == 0 {
		report.addFinding("smart_data_insufficient", "unknown", "Datos SMART insuficientes", "La captura no contiene indicadores suficientes para determinar la salud del dispositivo.")
	}
	report.PreservationPlan = BuildPreservationPlan(report)
	return report, nil
}

func (r *Report) addFinding(code, severity, title, description string) {
	r.Findings = append(r.Findings, Finding{Code: code, Severity: severity, Title: title, Description: description})
	switch severity {
	case "critical":
		r.Status = StatusCritical
	case "warning":
		if r.Status != StatusCritical {
			r.Status = StatusAttention
		}
	}
}

func (r *Report) addAttributeAlert(id int, name string, current, worst, threshold *int, condition, severity string) {
	if len(r.ATAAttributeAlerts) >= maximumAttributeAlerts {
		r.AttributesTruncated = true
		return
	}
	r.ATAAttributeAlerts = append(r.ATAAttributeAlerts, AttributeAlert{
		ID: id, Name: clean(name), Current: current, Worst: worst, Threshold: threshold,
		Condition: condition, Severity: severity,
	})
	code := "ata_attribute_failed"
	description := fmt.Sprintf("Atributo %d (%s): %s.", id, clean(name), condition)
	switch {
	case severity == "critical":
		r.addFinding(code, "critical", "Atributo SMART en condición de pre-fallo", description+" El tipo de atributo indica una condición de pre-fallo.")
	case severity == "warning" && isHistoricalAttributeCondition(condition):
		r.addFinding(code+"_historical", "warning", "Atributo SMART con umbral histórico superado", description+" El valor actual está por encima del umbral, pero el peor valor registrado lo había alcanzado.")
	case severity == "warning":
		r.addFinding("ata_attribute_advisory", "warning", "Atributo SMART en condición de aviso", description+" El umbral actual se alcanzó en un atributo de tipo advisory; no se etiqueta como pre-fallo.")
	default:
		r.addFinding(code+"_unrecognized", "unknown", "Atributo SMART con condición no reconocida", fmt.Sprintf("Atributo %d (%s): condición %s.", id, clean(name), condition))
	}
}

func isHistoricalAttributeCondition(condition string) bool {
	value := strings.ToLower(condition)
	return strings.Contains(value, "past") ||
		strings.Contains(value, "histórico") ||
		strings.Contains(value, "historico")
}

func (r *Report) assessNVMe() {
	if r.NVMe == nil {
		return
	}
	n := r.NVMe
	if n.CriticalWarning != nil {
		value := *n.CriticalWarning
		if value < 0 || value > 255 {
			r.addFinding("nvme_critical_warning_invalid", "unknown", "Indicador NVMe inválido", "El campo critical_warning está fuera del rango de un byte.")
		} else {
			for _, item := range []struct {
				mask                               int
				code, title, description, severity string
			}{
				{0x01, "nvme_spare_below_threshold", "Reserva NVMe por debajo del umbral", "La reserva disponible comunicada por el controlador está por debajo del umbral.", "warning"},
				{0x02, "nvme_temperature_warning", "Temperatura NVMe fuera del umbral", "El controlador informa una condición de temperatura de advertencia.", "warning"},
				{0x04, "nvme_reliability_degraded", "Fiabilidad NVMe degradada", "El controlador informa degradación de la fiabilidad del subsistema NVM.", "critical"},
				{0x08, "nvme_read_only", "Medio NVMe en modo de solo lectura", "El controlador informa que el medio pasó a modo de solo lectura.", "critical"},
				{0x10, "nvme_backup_failed", "Respaldo de memoria volátil NVMe fallido", "El controlador informa un fallo del dispositivo de respaldo de memoria volátil.", "critical"},
			} {
				if value&item.mask != 0 {
					r.addFinding(item.code, item.severity, item.title, item.description)
				}
			}
			if value&^0x1f != 0 {
				r.addFinding("nvme_critical_warning_reserved_bits", "unknown", "Bits NVMe no interpretados", "critical_warning contiene bits reservados o no reconocidos; no se interpretan como estado saludable.")
			}
		}
	}
	if n.AvailableSpare != nil && n.SpareThreshold != nil && *n.AvailableSpare < *n.SpareThreshold {
		r.addFinding("nvme_spare_below_reported_threshold", "warning", "Reserva NVMe insuficiente", fmt.Sprintf("Reserva disponible %d%%; umbral informado %d%%.", *n.AvailableSpare, *n.SpareThreshold))
	}
	if n.PercentageUsed != nil && *n.PercentageUsed >= 100 {
		r.addFinding("nvme_endurance_estimate_reached", "warning", "Estimación de resistencia NVMe alcanzada", fmt.Sprintf("El controlador informa %d%% de uso estimado de resistencia. No implica por sí solo un fallo inmediato.", *n.PercentageUsed))
	}
	if n.MediaErrors != nil && *n.MediaErrors > 0 {
		r.addFinding("nvme_media_errors_present", "warning", "Errores de medio NVMe registrados", fmt.Sprintf("El controlador informa %d errores de medio.", *n.MediaErrors))
	}
	if n.ErrorLogEntries != nil && *n.ErrorLogEntries > 0 {
		r.addFinding("nvme_error_log_entries_present", "warning", "Entradas en el registro de errores NVMe", fmt.Sprintf("El controlador informa %d entradas en el registro; deben inspeccionarse antes de concluir la causa.", *n.ErrorLogEntries))
	}
}

func (r *Report) decodeExitStatus() {
	if r.Source.ExitStatus == nil {
		return
	}
	value := *r.Source.ExitStatus
	for _, item := range []struct {
		mask                                      int
		label, code, severity, title, description string
	}{
		{0x01, "command_or_internal_error", "smartctl_command_error", "unknown", "Error de invocación de smartctl", "smartctl informa que la línea de comandos no se pudo interpretar o que ocurrió un error interno."},
		{0x02, "device_open_or_identity_failed", "smartctl_device_unavailable", "unknown", "Dispositivo no accesible", "smartctl no pudo abrir o identificar el dispositivo, o lo omitió por su estado de energía. Esto no determina su salud."},
		{0x04, "smart_command_or_checksum_error", "smartctl_command_failed", "unknown", "Lectura SMART incompleta", "Falló un comando SMART/ATA o se informó un problema de checksum; la evaluación no es concluyente."},
		{0x08, "smart_status_failing", "smart_status_failing", "critical", "El dispositivo informa fallo SMART", "smartctl detectó un estado de salud fallido."},
		{0x10, "prefail_attribute_threshold_now", "smart_attribute_threshold_now", "critical", "Umbral SMART crítico superado", "Uno o más atributos pre-failure alcanzaron o superaron su umbral actual."},
		{0x20, "attribute_threshold_past", "smart_attribute_threshold_past", "warning", "Umbral SMART superado en el pasado", "El estado actual puede aparecer correcto, pero uno o más atributos ya superaron su umbral histórico."},
		{0x40, "error_log_records", "smart_error_log_records", "warning", "Hay registros de errores SMART", "El registro del dispositivo contiene errores que deben revisarse; su presencia no identifica por sí sola la causa."},
		{0x80, "self_test_log_errors", "smart_self_test_log_errors", "warning", "Hay autopruebas SMART fallidas", "El registro contiene resultados de autopruebas con errores."},
	} {
		if value&item.mask == 0 {
			continue
		}
		r.Source.ExitStatusDecoded = append(r.Source.ExitStatusDecoded, item.label)
		r.addFinding(item.code, item.severity, item.title, item.description)
	}
}

func (r *Report) assessSMARTState() {
	if r.SMARTPassed != nil && !*r.SMARTPassed {
		r.addFinding("smart_status_failed", "critical", "Estado SMART fallido", "El dispositivo informa que la comprobación general de salud SMART falló.")
		return
	}
	if r.Status == StatusCritical || r.Status == StatusAttention || r.Status == StatusUnsupported || r.Status == StatusUnavailable {
		return
	}
	for _, finding := range r.Findings {
		if finding.Severity == "unknown" {
			return
		}
	}
	if r.SMARTPassed != nil && *r.SMARTPassed && r.Source.ExitStatus != nil && *r.Source.ExitStatus == 0 &&
		r.SMARTAvailable != nil && *r.SMARTAvailable && r.SMARTEnabled != nil && *r.SMARTEnabled && r.HealthDataAvailable {
		r.Status = StatusHealthy
		return
	}
	if r.SMARTPassed != nil && *r.SMARTPassed {
		r.addFinding("smart_status_passed_with_caveats", "unknown", "SMART aprobado con información incompleta", "La comprobación general pasó, pero faltan datos o existen advertencias de recolección. No equivale a certificar el disco.")
	}
}

func versionString(version []int) string {
	if len(version) == 0 {
		return ""
	}
	parts := make([]string, 0, len(version))
	for _, value := range version {
		parts = append(parts, fmt.Sprintf("%d", value))
	}
	if len(parts) >= 2 {
		return strings.Join(parts[:2], ".")
	}
	return parts[0]
}

func clean(value string) string {
	return strings.TrimSpace(strings.Map(func(character rune) rune {
		if unicode.IsControl(character) {
			return ' '
		}
		return character
	}, value))
}
