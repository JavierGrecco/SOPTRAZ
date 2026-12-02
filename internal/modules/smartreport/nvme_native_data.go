package smartreport

import (
	"encoding/binary"
	"fmt"
	"strconv"
	"time"
)

// NVMeControllerSMARTData is the documented subset returned by Apple's
// NVMeSMARTData interface. The Apple structure defines fields through byte
// 191; bytes 192..511 are reserved by that interface and are not decoded.
type NVMeControllerSMARTData struct {
	CriticalWarning                  uint8  `json:"critical_warning"`
	CompositeTemperatureKelvin       *uint16 `json:"composite_temperature_kelvin,omitempty"`
	AvailableSparePercent            uint8  `json:"available_spare_percent"`
	AvailableSpareThresholdPercent   uint8  `json:"available_spare_threshold_percent"`
	PercentageUsed                   uint8  `json:"percentage_used"`
	DataUnitsRead                    *string `json:"data_units_read_thousands_of_512_byte_units,omitempty"`
	DataUnitsWritten                 *string `json:"data_units_written_thousands_of_512_byte_units,omitempty"`
	HostReadCommands                 string `json:"host_read_commands"`
	HostWriteCommands                string `json:"host_write_commands"`
	ControllerBusyTimeMinutes        string `json:"controller_busy_time_minutes"`
	PowerCycles                      string `json:"power_cycles"`
	PowerOnHours                     string `json:"power_on_hours"`
	UnexpectedPowerLosses            string `json:"unexpected_power_losses"`
	MediaAndDataIntegrityErrors      string `json:"media_and_data_integrity_errors"`
	ErrorInformationLogEntries       string `json:"error_information_log_entries"`
}

// ParseNativeNVMeHealthLog normalizes the 512-byte Apple NVMeSMARTData
// structure. It is controller telemetry, not a namespace-specific log.
func ParseNativeNVMeHealthLog(data []byte) (Report, error) {
	controller, err := parseAppleNVMeSMARTData(data)
	if err != nil {
		return Report{}, err
	}

	available := true
	criticalWarning := int(controller.CriticalWarning)
	availableSpare := int(controller.AvailableSparePercent)
	spareThreshold := int(controller.AvailableSpareThresholdPercent)
	percentageUsed := int(controller.PercentageUsed)
	health := &NVMeHealth{
		CriticalWarning: &criticalWarning,
		AvailableSpare:  &availableSpare,
		SpareThreshold:  &spareThreshold,
		PercentageUsed:  &percentageUsed,
		MediaErrors:     parseNVMeUint64(controller.MediaAndDataIntegrityErrors),
		ErrorLogEntries: parseNVMeUint64(controller.ErrorInformationLogEntries),
		PowerOnHours:    parseNVMeUint64(controller.PowerOnHours),
		UnsafeShutdowns: parseNVMeUint64(controller.UnexpectedPowerLosses),
	}
	if controller.CompositeTemperatureKelvin != nil && *controller.CompositeTemperatureKelvin != 0 {
		celsius := int(*controller.CompositeTemperatureKelvin) - 273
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
		NVMeController:     &controller,
		Findings:            []Finding{},
		ToolInvoked:         false,
		MutationsApplied:    false,
		ScopeNote:           "Lectura mediante SMARTReadData de IONVMeSMARTInterface. Es telemetría del controlador, sin NSID ni atribución a un namespace. Solo se interpretan los campos Apple NVMeSMARTData definidos hasta el byte 191; los 320 bytes restantes están reservados y se ignoran. SOPTRAZ no consultó Identify, no ejecutó GetLogPage ni self-tests y no escribió en el dispositivo.",
		PrivacyNote:         "No se consultan ni exportan modelo, serie, EUI, NGUID, nombre BSD ni identificadores de namespaces. No se persisten los bytes reservados ni la captura binaria cruda.",
	}
	report.assessNVMe()
	report.addFinding(
		"nvme_controller_health_not_namespace_attributed",
		"unknown",
		"Telemetría NVMe a nivel de controlador",
		"macOS entregó el bloque SMART del controlador. El resultado no identifica ni certifica por separado ningún namespace o medio físico.",
	)
	report.PreservationPlan = BuildPreservationPlan(report)
	return report, nil
}

// parseAppleNVMeSMARTData follows the packed Apple NVMeSMARTData layout:
// the 128-bit counters begin at byte 32 and end at byte 191. The newer NVMe
// log-page fields at byte 192 and later are reserved in this API structure.
func parseAppleNVMeSMARTData(data []byte) (NVMeControllerSMARTData, error) {
	if len(data) != NVMeHealthLogSize {
		return NVMeControllerSMARTData{}, fmt.Errorf("Apple NVMe SMART structure must be exactly %d bytes", NVMeHealthLogSize)
	}
	if data[3] > 100 {
		return NVMeControllerSMARTData{}, fmt.Errorf("Apple NVMe available spare percentage is outside the defined range")
	}
	if data[4] > 100 {
		return NVMeControllerSMARTData{}, fmt.Errorf("Apple NVMe available spare threshold is outside the defined range")
	}

	result := NVMeControllerSMARTData{
		CriticalWarning:                data[0],
		AvailableSparePercent:          data[3],
		AvailableSpareThresholdPercent: data[4],
		PercentageUsed:                 data[5],
		HostReadCommands:               littleEndian128Decimal(data[64:80]),
		HostWriteCommands:              littleEndian128Decimal(data[80:96]),
		ControllerBusyTimeMinutes:      littleEndian128Decimal(data[96:112]),
		PowerCycles:                    littleEndian128Decimal(data[112:128]),
		PowerOnHours:                   littleEndian128Decimal(data[128:144]),
		UnexpectedPowerLosses:          littleEndian128Decimal(data[144:160]),
		MediaAndDataIntegrityErrors:    littleEndian128Decimal(data[160:176]),
		ErrorInformationLogEntries:     littleEndian128Decimal(data[176:192]),
	}
	temperature := binary.LittleEndian.Uint16(data[1:3])
	if temperature != 0 {
		result.CompositeTemperatureKelvin = &temperature
	}
	if value := littleEndian128Decimal(data[32:48]); value != "0" {
		result.DataUnitsRead = &value
	}
	if value := littleEndian128Decimal(data[48:64]); value != "0" {
		result.DataUnitsWritten = &value
	}
	return result, nil
}

func parseNVMeUint64(value string) *uint64 {
	parsed, err := strconv.ParseUint(value, 10, 64)
	if err != nil {
		return nil
	}
	return &parsed
}
