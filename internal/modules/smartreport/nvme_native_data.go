package smartreport

import (
	"strconv"
	"time"
)

// ParseNativeNVMeHealthLog normalizes the 512-byte NVMe SMART/Health log read
// from the macOS IOKit NVMe user client. That interface returns controller
// telemetry without a namespace identifier; this report must never be
// attributed to a particular namespace or used as physical-media identity.
func ParseNativeNVMeHealthLog(data []byte) (Report, error) {
	log, err := ParseNVMeHealthLog(data)
	if err != nil {
		return Report{}, err
	}

	available := true
	criticalWarning := int(log.CriticalWarning)
	availableSpare := int(log.AvailableSparePercent)
	spareThreshold := int(log.AvailableSpareThresholdPercent)
	percentageUsed := int(log.PercentageUsed)
	health := &NVMeHealth{
		CriticalWarning: &criticalWarning,
		AvailableSpare:  &availableSpare,
		SpareThreshold:  &spareThreshold,
		PercentageUsed:  &percentageUsed,
		MediaErrors:     parseNVMeUint64(log.MediaAndDataIntegrityErrors),
		ErrorLogEntries: parseNVMeUint64(log.ErrorInformationLogEntries),
		PowerOnHours:    parseNVMeUint64(log.PowerOnHours),
		UnsafeShutdowns: parseNVMeUint64(log.UnexpectedPowerLosses),
	}
	if log.CompositeTemperatureKelvin != nil && *log.CompositeTemperatureKelvin != 0 {
		celsius := int(*log.CompositeTemperatureKelvin) - 273
		health.TemperatureCelsius = &celsius
	}

	report := Report{
		SchemaVersion: SchemaVersion,
		GeneratedAt:   time.Now().UTC(),
		Status:        StatusUnknown,
		Device:        Device{Type: "controller", Protocol: "NVMe"},
		Source: Source{
			Provider:          "macOS IOKit NVMe",
			ExitStatusDecoded: []string{},
			JSONFormatMajor:   0,
			JSONFormatMinor:   0,
		},
		SMARTAvailable:      &available,
		HealthDataAvailable: true,
		ATAAttributeAlerts:  []AttributeAlert{},
		NVMe:                health,
		NVMeHealthLog:       &log,
		Findings:            []Finding{},
		ToolInvoked:         false,
		MutationsApplied:    false,
		ScopeNote:           "Lectura local mediante SMARTReadData de IONVMeSMARTInterface de macOS. El bloque SMART/Health es telemetría del controlador NVMe y no lleva NSID: no se atribuye a un namespace específico. SOPTRAZ no consultó Identify, no ejecutó GetLogPage ni self-tests y no escribió en el dispositivo.",
		PrivacyNote:         "No se consultan ni exportan modelo, serie, EUI, NGUID, nombre BSD ni identificadores de namespaces. Solo se conserva el bloque SMART/Health normalizado; la captura binaria cruda no se persiste automáticamente.",
	}
	report.assessNVMe()
	report.addFinding(
		"nvme_controller_health_not_namespace_attributed",
		"unknown",
		"Telemetría NVMe a nivel de controlador",
		"macOS entregó el log SMART/Health del controlador. El resultado no identifica ni certifica por separado ningún namespace o medio físico.",
	)
	report.PreservationPlan = BuildPreservationPlan(report)
	return report, nil
}

func parseNVMeUint64(value string) *uint64 {
	parsed, err := strconv.ParseUint(value, 10, 64)
	if err != nil {
		return nil
	}
	return &parsed
}
