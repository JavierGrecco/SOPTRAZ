package smartreport

import (
	"encoding/binary"
	"fmt"
	"math/big"
)

const NVMeHealthLogSize = 512

// NVMeTemperatureSensor identifies one controller-reported temperature sensor.
// Temperature is kept in Kelvin, the unit used by the NVMe log page.
type NVMeTemperatureSensor struct {
	Index  int    `json:"index"`
	Kelvin uint16 `json:"kelvin"`
}

// NVMeHealthLog is a normalized copy of the NVMe SMART / Health Information
// log page (LID 02h). 128-bit counters are decimal strings to avoid truncation
// and JSON number precision loss. This structure contains no device identity.
type NVMeHealthLog struct {
	CriticalWarning                          uint8                   `json:"critical_warning"`
	CompositeTemperatureKelvin              *uint16                 `json:"composite_temperature_kelvin,omitempty"`
	AvailableSparePercent                    uint8                   `json:"available_spare_percent"`
	AvailableSpareThresholdPercent           uint8                   `json:"available_spare_threshold_percent"`
	PercentageUsed                           uint8                   `json:"percentage_used"`
	EnduranceGroupCriticalWarningSummary     uint8                   `json:"endurance_group_critical_warning_summary"`
	DataUnitsRead                            *string                 `json:"data_units_read_thousands_of_512_byte_units,omitempty"`
	DataUnitsWritten                         *string                 `json:"data_units_written_thousands_of_512_byte_units,omitempty"`
	HostReadCommands                         string                  `json:"host_read_commands"`
	HostWriteCommands                        string                  `json:"host_write_commands"`
	ControllerBusyTimeMinutes                string                  `json:"controller_busy_time_minutes"`
	PowerCycles                              string                  `json:"power_cycles"`
	PowerOnHours                             string                  `json:"power_on_hours"`
	UnexpectedPowerLosses                    string                  `json:"unexpected_power_losses"`
	MediaAndDataIntegrityErrors              string                  `json:"media_and_data_integrity_errors"`
	ErrorInformationLogEntries               string                  `json:"error_information_log_entries"`
	WarningCompositeTemperatureTimeMinutes   uint32                  `json:"warning_composite_temperature_time_minutes"`
	CriticalCompositeTemperatureTimeMinutes  uint32                  `json:"critical_composite_temperature_time_minutes"`
	TemperatureSensors                       []NVMeTemperatureSensor `json:"temperature_sensors"`
	ThermalManagementTemp1TransitionCount    uint32                  `json:"thermal_management_temp1_transition_count"`
	ThermalManagementTemp2TransitionCount    uint32                  `json:"thermal_management_temp2_transition_count"`
	TotalThermalManagementTemp1Seconds       uint32                  `json:"total_thermal_management_temp1_seconds"`
	TotalThermalManagementTemp2Seconds       uint32                  `json:"total_thermal_management_temp2_seconds"`
	OperationalLifetimeEnergyConsumedWh      *string                 `json:"operational_lifetime_energy_consumed_wh,omitempty"`
}

// ParseNVMeHealthLog parses exactly one 512-byte NVMe SMART / Health
// Information log page. It does not access a device, infer a health verdict,
// or interpret identifiers. Data Units Read/Written and lifetime energy use
// nil when the specification defines zero as "not reported".
func ParseNVMeHealthLog(data []byte) (NVMeHealthLog, error) {
	if len(data) != NVMeHealthLogSize {
		return NVMeHealthLog{}, fmt.Errorf("NVMe SMART/Health log must be exactly %d bytes", NVMeHealthLogSize)
	}
	if data[3] > 100 {
		return NVMeHealthLog{}, fmt.Errorf("NVMe available spare percentage is outside the defined range")
	}
	if data[4] > 100 {
		return NVMeHealthLog{}, fmt.Errorf("NVMe available spare threshold is outside the defined range")
	}

	result := NVMeHealthLog{
		CriticalWarning:                         data[0],
		AvailableSparePercent:                   data[3],
		AvailableSpareThresholdPercent:          data[4],
		PercentageUsed:                          data[5],
		EnduranceGroupCriticalWarningSummary:    data[6],
		HostReadCommands:                        littleEndian128Decimal(data[64:80]),
		HostWriteCommands:                       littleEndian128Decimal(data[80:96]),
		ControllerBusyTimeMinutes:                littleEndian128Decimal(data[96:112]),
		PowerCycles:                              littleEndian128Decimal(data[112:128]),
		PowerOnHours:                             littleEndian128Decimal(data[128:144]),
		UnexpectedPowerLosses:                    littleEndian128Decimal(data[144:160]),
		MediaAndDataIntegrityErrors:              littleEndian128Decimal(data[160:176]),
		ErrorInformationLogEntries:               littleEndian128Decimal(data[176:192]),
		WarningCompositeTemperatureTimeMinutes:  binary.LittleEndian.Uint32(data[192:196]),
		CriticalCompositeTemperatureTimeMinutes: binary.LittleEndian.Uint32(data[196:200]),
		TemperatureSensors:                       make([]NVMeTemperatureSensor, 0, 8),
		ThermalManagementTemp1TransitionCount:    binary.LittleEndian.Uint32(data[216:220]),
		ThermalManagementTemp2TransitionCount:    binary.LittleEndian.Uint32(data[220:224]),
		TotalThermalManagementTemp1Seconds:       binary.LittleEndian.Uint32(data[224:228]),
		TotalThermalManagementTemp2Seconds:       binary.LittleEndian.Uint32(data[228:232]),
	}
	if composite := binary.LittleEndian.Uint16(data[1:3]); composite != 0 {
		result.CompositeTemperatureKelvin = &composite
	}
	if value := littleEndian128Decimal(data[32:48]); value != "0" {
		result.DataUnitsRead = &value
	}
	if value := littleEndian128Decimal(data[48:64]); value != "0" {
		result.DataUnitsWritten = &value
	}
	if value := binary.LittleEndian.Uint64(data[232:240]); value != 0 {
		decimal := fmt.Sprintf("%d", value)
		result.OperationalLifetimeEnergyConsumedWh = &decimal
	}
	for index := 0; index < 8; index++ {
		offset := 200 + index*2
		kelvin := binary.LittleEndian.Uint16(data[offset : offset+2])
		if kelvin == 0 {
			continue
		}
		result.TemperatureSensors = append(result.TemperatureSensors, NVMeTemperatureSensor{
			Index:  index + 1,
			Kelvin: kelvin,
		})
	}
	return result, nil
}

// littleEndian128Decimal converts an NVMe 128-bit little-endian counter to an
// exact decimal string. A string is used in JSON because large integers cannot
// be represented exactly by many JSON consumers.
func littleEndian128Decimal(value []byte) string {
	var bigEndian [16]byte
	for index := range bigEndian {
		bigEndian[len(bigEndian)-1-index] = value[index]
	}
	return new(big.Int).SetBytes(bigEndian[:]).String()
}
