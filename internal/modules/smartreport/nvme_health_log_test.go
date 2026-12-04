package smartreport

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestParseNVMeHealthLogPreserves128BitCountersAndUnits(t *testing.T) {
	raw := make([]byte, NVMeHealthLogSize)
	raw[0] = 0x0d
	binary.LittleEndian.PutUint16(raw[1:3], 308)
	raw[3], raw[4], raw[5], raw[6] = 95, 10, 255, 0x05
	binary.LittleEndian.PutUint64(raw[32:40], 1)
	binary.LittleEndian.PutUint64(raw[40:48], 1)
	binary.LittleEndian.PutUint64(raw[64:72], 123)
	binary.LittleEndian.PutUint64(raw[96:104], 45)
	binary.LittleEndian.PutUint64(raw[112:120], 12)
	binary.LittleEndian.PutUint64(raw[136:144], 1)
	binary.LittleEndian.PutUint64(raw[144:152], 2)
	binary.LittleEndian.PutUint64(raw[160:168], 7)
	binary.LittleEndian.PutUint32(raw[192:196], 60)
	binary.LittleEndian.PutUint32(raw[196:200], 4)
	binary.LittleEndian.PutUint16(raw[200:202], 309)
	binary.LittleEndian.PutUint16(raw[214:216], 302)
	binary.LittleEndian.PutUint32(raw[216:220], 3)
	binary.LittleEndian.PutUint32(raw[220:224], 4)
	binary.LittleEndian.PutUint32(raw[224:228], 5)
	binary.LittleEndian.PutUint32(raw[228:232], 6)

	got, err := ParseNVMeHealthLog(raw)
	if err != nil {
		t.Fatalf("ParseNVMeHealthLog() error = %v", err)
	}
	if got.CriticalWarning != 0x0d || got.CompositeTemperatureKelvin == nil || *got.CompositeTemperatureKelvin != 308 ||
		got.CompositeTemperatureCelsius == nil || *got.CompositeTemperatureCelsius != 35 {
		t.Fatalf("critical warning/composite temperature = %#v", got)
	}
	if got.AvailableSparePercent != 95 || got.AvailableSpareThresholdPercent != 10 || got.PercentageUsed != 255 {
		t.Fatalf("spare/endurance fields = %#v", got)
	}
	if got.DataUnitsRead == nil || *got.DataUnitsRead != "18446744073709551617" {
		t.Fatalf("128-bit data units read = %v", got.DataUnitsRead)
	}
	if got.DataUnitsWritten != nil {
		t.Fatalf("zero data units written must mean not reported, got %v", *got.DataUnitsWritten)
	}
	if got.HostReadCommands != "123" || got.HostWriteCommands != "0" ||
		got.ControllerBusyTimeMinutes != "45" || got.PowerCycles != "12" ||
		got.PowerOnHours != "18446744073709551616" || got.UnexpectedPowerLosses != "2" ||
		got.MediaAndDataIntegrityErrors != "7" || got.ErrorInformationLogEntries != "0" {
		t.Fatalf("128-bit counters were decoded incorrectly: %#v", got)
	}
	if got.WarningCompositeTemperatureTimeMinutes != 60 || got.CriticalCompositeTemperatureTimeMinutes != 4 {
		t.Fatalf("temperature time counters = %#v", got)
	}
	if len(got.TemperatureSensors) != 2 ||
		got.TemperatureSensors[0] != (NVMeTemperatureSensor{Index: 1, Kelvin: 309, Celsius: 36}) ||
		got.TemperatureSensors[1] != (NVMeTemperatureSensor{Index: 8, Kelvin: 302, Celsius: 29}) {
		t.Fatalf("temperature sensors = %#v", got.TemperatureSensors)
	}
	if got.ThermalManagementTemp1TransitionCount != 3 || got.ThermalManagementTemp2TransitionCount != 4 ||
		got.TotalThermalManagementTemp1Seconds != 5 || got.TotalThermalManagementTemp2Seconds != 6 {
		t.Fatalf("thermal management counters = %#v", got)
	}
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encoded), "\"data_units_read_thousands_of_512_byte_units\":\"18446744073709551617\"") {
		t.Fatalf("128-bit counter was not encoded as an exact JSON string: %s", encoded)
	}
	if strings.Contains(string(encoded), "serial") || strings.Contains(string(encoded), "device_name") {
		t.Fatalf("device identity unexpectedly appeared in the normalized log: %s", encoded)
	}
}

func TestParseNVMeHealthLogRejectsNon512ByteInput(t *testing.T) {
	for _, size := range []int{0, NVMeHealthLogSize - 1, NVMeHealthLogSize + 1, 4096} {
		t.Run(fmt.Sprintf("size_%d", size), func(t *testing.T) {
			if _, err := ParseNVMeHealthLog(make([]byte, size)); err == nil {
				t.Fatalf("input size %d was accepted", size)
			}
		})
	}
}

func TestParseNVMeHealthLogRejectsReservedAvailableSpareValues(t *testing.T) {
	for _, field := range []struct {
		name   string
		offset int
	}{
		{name: "available spare", offset: 3},
		{name: "available spare threshold", offset: 4},
	} {
		t.Run(field.name, func(t *testing.T) {
			raw := make([]byte, NVMeHealthLogSize)
			raw[field.offset] = 101
			if _, err := ParseNVMeHealthLog(raw); err == nil {
				t.Fatal("reserved percentage value was accepted")
			}
		})
	}
}

func TestParseNVMeHealthLogPreservesUnknownCriticalWarningBits(t *testing.T) {
	raw := make([]byte, NVMeHealthLogSize)
	raw[0], raw[6] = 0x80, 0xff
	got, err := ParseNVMeHealthLog(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got.CriticalWarning != 0x80 || got.EnduranceGroupCriticalWarningSummary != 0xff {
		t.Fatalf("warning bytes were not preserved for caller-side interpretation: %#v", got)
	}
	if len(got.TemperatureSensors) != 0 || got.DataUnitsRead != nil || got.DataUnitsWritten != nil ||
		got.CompositeTemperatureKelvin != nil || got.CompositeTemperatureCelsius != nil {
		t.Fatalf("zero values were not preserved/omitted according to their field semantics: %#v", got)
	}
}

func TestParseNVMeHealthLogIgnoresReservedTail(t *testing.T) {
	zeroed := make([]byte, NVMeHealthLogSize)
	reserved := make([]byte, NVMeHealthLogSize)
	for index := 232; index < len(reserved); index++ {
		reserved[index] = 0xa5
	}

	baseline, err := ParseNVMeHealthLog(zeroed)
	if err != nil {
		t.Fatalf("ParseNVMeHealthLog(zeroed) error = %v", err)
	}
	got, err := ParseNVMeHealthLog(reserved)
	if err != nil {
		t.Fatalf("ParseNVMeHealthLog(reserved tail) error = %v", err)
	}

	baselineJSON, err := json.Marshal(baseline)
	if err != nil {
		t.Fatal(err)
	}
	gotJSON, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if string(gotJSON) != string(baselineJSON) {
		t.Fatalf("reserved bytes changed the normalized result: baseline=%s got=%s", baselineJSON, gotJSON)
	}
	if strings.Contains(string(gotJSON), "operational_lifetime_energy_consumed_wh") {
		t.Fatalf("reserved bytes were exposed as an energy counter: %s", gotJSON)
	}
}
