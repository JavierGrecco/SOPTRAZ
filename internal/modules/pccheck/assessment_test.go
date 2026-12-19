package pccheck

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/batteryreport"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/deviceerrors"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/eventlogreport"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/fieldinventory"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/processinventory"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/servicereport"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/smartreport"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/thermalreport"
)

func baselineReports() (fieldinventory.Report, processinventory.Report, servicereport.Report) {
	system := fieldinventory.Report{
		CollectionStatus: fieldinventory.CollectionOK,
		Host:             fieldinventory.HostInfo{OS: "darwin", Architecture: "arm64"},
		CPU:              fieldinventory.CPUInfo{ModelNames: []string{"Apple M-series"}},
		Memory: fieldinventory.MemoryInfo{
			Available:      true, TotalBytes: 16 * 1024 * 1024 * 1024,
			AvailableBytes: 4 * 1024 * 1024 * 1024, UsedBytes: 12 * 1024 * 1024 * 1024,
			UsedPercent:    75,
		},
		Volumes: []fieldinventory.VolumeInfo{{MountPoint: "/", TotalBytes: 500, FreeBytes: 200, UsedPercent: 60}},
	}
	processes := processinventory.Report{CollectionStatus: processinventory.CollectionOK, Processes: []processinventory.ProcessInfo{}}
	services := servicereport.Report{CollectionStatus: servicereport.CollectionOK, Services: []servicereport.ServiceInfo{}}
	return system, processes, services
}

func TestAssessReportsNoMajorSignalsWithoutClaimingHealthy(t *testing.T) {
	system, processes, services := baselineReports()
	report := Assess(system, processes, services)
	if report.Status != StatusNoMajorFindings {
		t.Fatalf("status = %q, want %q", report.Status, StatusNoMajorFindings)
	}
	if strings.Contains(strings.ToLower(report.Summary), "sano") || !strings.Contains(strings.ToLower(report.Summary), "no se detectaron señales") {
		t.Fatalf("summary overstates health or is unexpected: %q", report.Summary)
	}
	if report.Memory.TotalBytes != system.Memory.TotalBytes || len(report.Volumes) != len(system.Volumes) {
		t.Fatalf("resource baseline not preserved: memory=%d volumes=%d", report.Memory.TotalBytes, len(report.Volumes))
	}
	if report.Processes.Total != processes.TotalProcesses || report.Services.Inspected != services.InspectedCount {
		t.Fatalf("inventory counts not preserved: processes=%#v services=%#v", report.Processes, report.Services)
	}
	if report.MutationsApplied || report.ActiveNetworkTests {
		t.Fatalf("mutations=%v active_network_tests=%v, both must be false", report.MutationsApplied, report.ActiveNetworkTests)
	}
	if len(report.Findings) != 0 {
		t.Fatalf("findings = %#v, want empty", report.Findings)
	}
}

func TestAssessFlagsExhaustedVolumeAndCriticalMemory(t *testing.T) {
	system, processes, services := baselineReports()
	system.Memory.UsedPercent = 99
	system.Memory.AvailableBytes = 0
	system.Volumes = append(system.Volumes, fieldinventory.VolumeInfo{MountPoint: "/data", TotalBytes: 100, FreeBytes: 0, UsedPercent: 100})
	report := Assess(system, processes, services)
	if report.Status != StatusAttention {
		t.Fatalf("status = %q, want attention", report.Status)
	}
	codes := map[string]bool{}
	for _, finding := range report.Findings {
		codes[finding.Code] = true
		if finding.Severity == SeverityCritical && finding.Recommendation == "" {
			t.Errorf("critical finding %q has no safe recommendation", finding.Code)
		}
	}
	for _, code := range []string{"memory_availability_critical", "storage_volume_full"} {
		if !codes[code] {
			t.Errorf("missing finding %q: %#v", code, report.Findings)
		}
	}
}

func TestAssessKeepsMissingSourcesUnknown(t *testing.T) {
	system, processes, services := baselineReports()
	services.CollectionStatus = servicereport.CollectionUnsupported
	processes.CollectionStatus = processinventory.CollectionPartial
	system.CollectionStatus = fieldinventory.CollectionPartial
	report := Assess(system, processes, services)
	if report.Status != StatusIncomplete {
		t.Fatalf("status = %q, want incomplete", report.Status)
	}
	unknown := 0
	for _, finding := range report.Findings {
		if finding.Severity == SeverityUnknown {
			unknown++
		}
	}
	if unknown != 3 {
		t.Fatalf("unknown findings = %d, want 3: %#v", unknown, report.Findings)
	}
}

func TestAssessReportsFailedServicesAndLargestProcesses(t *testing.T) {
	system, processes, services := baselineReports()
	rssLarge, rssSmall := uint64(1024), uint64(512)
	processes.Processes = []processinventory.ProcessInfo{
		{PID: 9, Name: "small", RSSBytes: &rssSmall},
		{PID: 7, Name: "large", RSSBytes: &rssLarge},
	}
	services.Services = []servicereport.ServiceInfo{
		{Name: "failed-unit", State: "failed"},
		{Name: "stopped-unit", State: "stopped"},
	}
	report := Assess(system, processes, services)
	foundService, foundProcess := false, false
	for _, finding := range report.Findings {
		switch finding.Code {
		case "service_reported_failed":
			foundService = strings.Contains(finding.Evidence, "failed-unit")
		case "largest_processes_observed":
			foundProcess = strings.Index(finding.Evidence, "large") < strings.Index(finding.Evidence, "small")
		}
	}
	if !foundService || !foundProcess {
		t.Fatalf("service=%v process=%v findings=%#v", foundService, foundProcess, report.Findings)
	}
}

func TestAssessAddsMemoryProcessContextWithoutAttributingCause(t *testing.T) {
	system, processes, services := baselineReports()
	system.Memory.UsedPercent = 91
	system.Memory.UsedBytes = 91 * system.Memory.TotalBytes / 100
	system.Memory.AvailableBytes = system.Memory.TotalBytes - system.Memory.UsedBytes
	rssFirst, rssSecond := uint64(700*1024*1024), uint64(300*1024*1024)
	processes.Processes = []processinventory.ProcessInfo{
		{PID: 44, Name: "browser", RSSBytes: &rssSecond},
		{PID: 22, Name: "editor", RSSBytes: &rssFirst},
	}

	report := Assess(system, processes, services)
	var contextFinding *Finding
	for index := range report.Findings {
		if report.Findings[index].Code == "cross_source_memory_process_context" {
			contextFinding = &report.Findings[index]
			break
		}
	}
	if contextFinding == nil {
		t.Fatalf("missing memory/process context finding: %#v", report.Findings)
	}
	if contextFinding.Severity != SeverityInfo || contextFinding.Category != "correlation" {
		t.Fatalf("finding severity/category = %q/%q, want info/correlation", contextFinding.Severity, contextFinding.Category)
	}
	if !strings.Contains(contextFinding.Evidence, "91.0%") ||
		strings.Index(contextFinding.Evidence, "editor") > strings.Index(contextFinding.Evidence, "browser") {
		t.Fatalf("evidence does not preserve system RAM and ordered process context: %q", contextFinding.Evidence)
	}
	if !strings.Contains(contextFinding.Recommendation, "no demuestra") ||
		!strings.Contains(contextFinding.Recommendation, "páginas compartidas") ||
		!strings.Contains(contextFinding.Recommendation, "No finalizar procesos") {
		t.Fatalf("recommendation overstates process causality or misses safety limits: %q", contextFinding.Recommendation)
	}
	if report.MutationsApplied {
		t.Fatal("memory/process context unexpectedly applied mutations")
	}

	var triage *TriageStep
	for index := range report.Triage {
		if report.Triage[index].Category == "memory_process" {
			triage = &report.Triage[index]
			break
		}
	}
	if triage == nil || triage.ExecutionEnabled || len(triage.Checks) < 3 {
		t.Fatalf("missing dedicated safe memory/process triage: %#v", report.Triage)
	}
}

func TestAssessDoesNotAddMemoryProcessContextWithoutBothSignals(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*fieldinventory.Report, *processinventory.Report)
	}{
		{
			name: "memory below threshold",
			mutate: func(system *fieldinventory.Report, _ *processinventory.Report) {
				system.Memory.UsedPercent = 84.9
			},
		},
		{
			name: "memory unavailable",
			mutate: func(system *fieldinventory.Report, _ *processinventory.Report) {
				system.Memory.Available = false
			},
		},
		{
			name: "process inventory unsupported",
			mutate: func(_ *fieldinventory.Report, processes *processinventory.Report) {
				processes.CollectionStatus = processinventory.CollectionUnavailable
			},
		},
		{
			name: "no resident memory values",
			mutate: func(_ *fieldinventory.Report, processes *processinventory.Report) {
				processes.Processes = []processinventory.ProcessInfo{{PID: 3, Name: "unknown-rss"}}
			},
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			system, processes, services := baselineReports()
			system.Memory.UsedPercent = 90
			testCase.mutate(&system, &processes)
			report := Assess(system, processes, services)
			for _, finding := range report.Findings {
				if finding.Code == "cross_source_memory_process_context" {
					t.Fatalf("unexpected context finding without both reliable signals: %#v", finding)
				}
			}
		})
	}
}

func TestAssessIgnoresInvalidPercentages(t *testing.T) {
	system, processes, services := baselineReports()
	system.Memory.UsedPercent = math.NaN()
	system.Volumes[0].UsedPercent = math.Inf(1)
	report := Assess(system, processes, services)
	for _, finding := range report.Findings {
		if finding.Category == "memory" || finding.Category == "storage" {
			t.Fatalf("invalid percentage produced a resource finding: %#v", finding)
		}
	}
}

func TestAssessWarnsOnlyForLowChargeWhileDrawingFromBattery(t *testing.T) {
	system, processes, services := baselineReports()
	present := true
	charging := false
	percent := 14.0
	battery := batteryreport.Report{
		CollectionStatus: batteryreport.CollectionAvailable,
		PowerSource:      batteryreport.PowerSourceBattery,
		BatteryPresent:   &present,
		BatteryCount:     1,
		Batteries: []batteryreport.Battery{{
			Name:          "batería 1", State: batteryreport.StateDischarging,
			ChargePercent: &percent, IsCharging: &charging,
		}},
	}
	report := Assess(system, processes, services, battery)
	if report.Status != StatusAttention || report.Battery == nil || report.Collections.Battery != batteryreport.CollectionAvailable {
		t.Fatalf("report status/battery/collection = %q/%#v/%q", report.Status, report.Battery, report.Collections.Battery)
	}
	found := false
	for _, finding := range report.Findings {
		if finding.Code == "battery_charge_low" && finding.Severity == SeverityWarning {
			found = strings.Contains(finding.Evidence, "14.0%")
		}
	}
	if !found {
		t.Fatalf("missing low-battery finding: %#v", report.Findings)
	}
}

func TestAssessMarksVeryLowBatteryCritical(t *testing.T) {
	system, processes, services := baselineReports()
	present := true
	percent := 4.0
	battery := batteryreport.Report{
		CollectionStatus: batteryreport.CollectionAvailable,
		PowerSource:      batteryreport.PowerSourceBattery,
		BatteryPresent:   &present,
		BatteryCount:     1,
		Batteries: []batteryreport.Battery{{
			Name: "batería 1", State: batteryreport.StateDischarging, ChargePercent: &percent,
		}},
	}
	report := Assess(system, processes, services, battery)
	for _, finding := range report.Findings {
		if finding.Code == "battery_charge_low" {
			if finding.Severity != SeverityCritical {
				t.Fatalf("severity = %q, want critical", finding.Severity)
			}
			return
		}
	}
	t.Fatalf("missing critical battery finding: %#v", report.Findings)
}

func TestAssessDoesNotWarnForLowChargeWhenConnectedToAC(t *testing.T) {
	system, processes, services := baselineReports()
	present := true
	charging := true
	percent := 4.0
	battery := batteryreport.Report{
		CollectionStatus: batteryreport.CollectionAvailable,
		PowerSource:      batteryreport.PowerSourceAC,
		BatteryPresent:   &present,
		BatteryCount:     1,
		Batteries: []batteryreport.Battery{{
			Name:          "batería 1", State: batteryreport.StateCharging,
			ChargePercent: &percent, IsCharging: &charging,
		}},
	}
	report := Assess(system, processes, services, battery)
	for _, finding := range report.Findings {
		if finding.Code == "battery_charge_low" {
			t.Fatalf("low-charge finding while AC is connected: %#v", finding)
		}
	}
}

func TestAssessKeepsUnsupportedBatterySourceUnknown(t *testing.T) {
	system, processes, services := baselineReports()
	battery := batteryreport.Report{
		CollectionStatus: batteryreport.CollectionUnsupported,
		PowerSource:      batteryreport.PowerSourceUnknown,
	}
	report := Assess(system, processes, services, battery)
	if report.Status != StatusIncomplete || report.Collections.Battery != batteryreport.CollectionUnsupported {
		t.Fatalf("status/collection = %q/%q", report.Status, report.Collections.Battery)
	}
	found := false
	for _, finding := range report.Findings {
		if finding.Code == "battery_collection_incomplete" && finding.Severity == SeverityUnknown {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing battery coverage finding: %#v", report.Findings)
	}
}

func TestAssessDoesNotTreatDesktopWithoutBatteryAsFailure(t *testing.T) {
	system, processes, services := baselineReports()
	present := false
	battery := batteryreport.Report{
		CollectionStatus: batteryreport.CollectionAvailable,
		PowerSource:      batteryreport.PowerSourceAC,
		BatteryPresent:   &present,
	}
	report := Assess(system, processes, services, battery)
	if report.Status != StatusNoMajorFindings {
		t.Fatalf("status = %q, want no major findings", report.Status)
	}
	for _, finding := range report.Findings {
		if finding.Category == "battery" {
			t.Fatalf("unexpected battery finding on a system without battery: %#v", finding)
		}
	}
}

func TestAssessThermalPressureSeriousAndCritical(t *testing.T) {
	for _, tc := range []struct {
		state    string
		severity string
		code     string
	}{
		{state: thermalreport.StateSerious, severity: SeverityWarning, code: "system_thermal_state_serious"},
		{state: thermalreport.StateCritical, severity: SeverityCritical, code: "system_thermal_state_critical"},
	} {
		t.Run(tc.state, func(t *testing.T) {
			system, processes, services := baselineReports()
			battery := batteryreport.Report{CollectionStatus: batteryreport.CollectionAvailable}
			thermal := thermalreport.Report{
				CollectionStatus:   thermalreport.CollectionAvailable,
				SystemThermalState: tc.state,
				Sensors:            []thermalreport.Sensor{},
			}
			report := AssessWithTelemetry(system, processes, services, battery, thermal)
			if report.Thermal == nil || report.Collections.Thermal != thermalreport.CollectionAvailable {
				t.Fatalf("thermal snapshot/coverage not preserved: %#v", report)
			}
			for _, finding := range report.Findings {
				if finding.Code == tc.code && finding.Severity == tc.severity {
					return
				}
			}
			t.Fatalf("missing expected thermal finding %q: %#v", tc.code, report.Findings)
		})
	}
}

func TestAssessThermalNominalDoesNotCreateAlert(t *testing.T) {
	system, processes, services := baselineReports()
	battery := batteryreport.Report{CollectionStatus: batteryreport.CollectionAvailable}
	thermal := thermalreport.Report{
		CollectionStatus:   thermalreport.CollectionAvailable,
		SystemThermalState: thermalreport.StateNominal,
	}
	report := AssessWithTelemetry(system, processes, services, battery, thermal)
	for _, finding := range report.Findings {
		if finding.Category == "thermal" {
			t.Fatalf("nominal thermal state produced a finding: %#v", finding)
		}
	}
}

func TestAssessThermalSensorsDoNotUseUniversalTemperatureThresholds(t *testing.T) {
	system, processes, services := baselineReports()
	battery := batteryreport.Report{CollectionStatus: batteryreport.CollectionAvailable}
	thermal := thermalreport.Report{
		CollectionStatus:   thermalreport.CollectionAvailable,
		SystemThermalState: thermalreport.StateUnknown,
		Sensors:            []thermalreport.Sensor{{Name: "x86_pkg_temp", TemperatureC: 92}},
		SensorCount:        1,
	}
	report := AssessWithTelemetry(system, processes, services, battery, thermal)
	for _, finding := range report.Findings {
		if finding.Category == "thermal" {
			t.Fatalf("a sensor reading without a device-specific threshold created an alert: %#v", finding)
		}
	}
}

func TestAssessUnsupportedThermalCoverageRemainsUnknown(t *testing.T) {
	system, processes, services := baselineReports()
	battery := batteryreport.Report{CollectionStatus: batteryreport.CollectionAvailable}
	thermal := thermalreport.Report{
		CollectionStatus:   thermalreport.CollectionUnsupported,
		SystemThermalState: thermalreport.StateUnknown,
	}
	report := AssessWithTelemetry(system, processes, services, battery, thermal)
	if report.Status != StatusIncomplete || report.Collections.Thermal != thermalreport.CollectionUnsupported {
		t.Fatalf("status/thermal coverage = %q/%q", report.Status, report.Collections.Thermal)
	}
	found := false
	for _, finding := range report.Findings {
		if finding.Code == "thermal_collection_incomplete" && finding.Severity == SeverityUnknown {
			found = true
		}
	}
	if !found {
		t.Fatalf("unsupported thermal coverage was not reported: %#v", report.Findings)
	}
}

func TestAssessIncludesPnPDeviceErrorsAsInformationalContext(t *testing.T) {
	system, processes, services := baselineReports()
	present := false
	battery := batteryreport.Report{
		CollectionStatus: batteryreport.CollectionAvailable,
		PowerSource:      batteryreport.PowerSourceAC,
		BatteryPresent:   &present,
	}
	thermal := thermalreport.Report{
		CollectionStatus:   thermalreport.CollectionAvailable,
		SystemThermalState: thermalreport.StateNominal,
	}
	issues := make([]deviceerrors.DeviceIssue, 7)
	for index := range issues {
		issues[index] = deviceerrors.DeviceIssue{
			Name:        "Dispositivo de prueba",
			Class:       "System",
			ProblemCode: 10,
			ProblemName: "CM_PROB_FAILED_START",
		}
	}
	pnp := deviceerrors.Report{
		SchemaVersion:  "1.0.0", CollectionStatus: deviceerrors.CollectionOK,
		InspectedCount: 240, ReturnedCount: len(issues), Limit: 50, Issues: issues,
	}
	report := AssessWithTelemetry(system, processes, services, battery, thermal, pnp)
	if report.SchemaVersion != SchemaVersion || report.Collections.DeviceErrors != deviceerrors.CollectionOK {
		t.Fatalf("schema/PNP collection = %q/%q", report.SchemaVersion, report.Collections.DeviceErrors)
	}
	if report.DeviceErrors == nil || report.DeviceErrors.Inspected != 240 || report.DeviceErrors.Returned != 7 ||
		len(report.DeviceErrors.Issues) != deviceErrorDisplayLimit || !report.DeviceErrors.Truncated {
		t.Fatalf("unexpected PNP summary: %#v", report.DeviceErrors)
	}
	if report.Status != StatusNoMajorFindings {
		t.Fatalf("informational PnP evidence must not claim a root cause or trigger an automatic high-severity status: %q", report.Status)
	}
	found := false
	for _, finding := range report.Findings {
		if finding.Code == "device_problem_codes_reported" {
			found = finding.Severity == SeverityInfo &&
				strings.Contains(finding.Evidence, "CM_PROB_FAILED_START") &&
				strings.Contains(finding.Recommendation, "no identifica por sí solo la causa raíz")
		}
	}
	if !found || report.MutationsApplied {
		t.Fatalf("PnP context missing or mutation enabled: %#v", report.Findings)
	}
}

func TestAssessUnsupportedPnPSourceRemainsUnknown(t *testing.T) {
	system, processes, services := baselineReports()
	present := false
	battery := batteryreport.Report{
		CollectionStatus: batteryreport.CollectionAvailable,
		PowerSource:      batteryreport.PowerSourceAC,
		BatteryPresent:   &present,
	}
	thermal := thermalreport.Report{
		CollectionStatus:   thermalreport.CollectionAvailable,
		SystemThermalState: thermalreport.StateNominal,
	}
	pnp := deviceerrors.Report{
		CollectionStatus: deviceerrors.CollectionUnsupported,
		Issues:           []deviceerrors.DeviceIssue{},
	}
	report := AssessWithTelemetry(system, processes, services, battery, thermal, pnp)
	if report.Status != StatusIncomplete || report.Collections.DeviceErrors != deviceerrors.CollectionUnsupported {
		t.Fatalf("PnP unsupported status was hidden: status=%q collection=%q", report.Status, report.Collections.DeviceErrors)
	}
	found := false
	for _, finding := range report.Findings {
		if finding.Code == "device_error_inventory_incomplete" && finding.Severity == SeverityUnknown {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing explicit unsupported PnP coverage finding: %#v", report.Findings)
	}
}

func TestAssessWithEventLogsCorrelatesRestartAndServiceIncidents(t *testing.T) {
	system, processes, services := baselineReports()
	battery := batteryreport.Report{CollectionStatus: batteryreport.CollectionUnavailable}
	thermal := thermalreport.Report{CollectionStatus: thermalreport.CollectionUnsupported}
	pnp := deviceerrors.Report{CollectionStatus: deviceerrors.CollectionUnsupported}
	events := eventlogreport.Report{
		CollectionStatus: eventlogreport.CollectionOK,
		WindowHours:      24,
		InspectedCount:   2,
		ReturnedCount:    2,
		Events: []eventlogreport.Event{
			{Channel: "System", Provider: "Microsoft-Windows-Kernel-Power", EventID: 41, Category: eventlogreport.CategoryUnexpectedShutdown, Summary: "Reinicio inesperado", Recommendation: "Correlacionar con eventos próximos."},
			{Channel: "System", Provider: "Service Control Manager", EventID: 7031, Category: eventlogreport.CategoryServiceFailure, Summary: "Fallo de servicio", Recommendation: "Revisar dependencias del servicio."},
		},
	}
	report := AssessWithEventLogs(system, processes, services, battery, thermal, pnp, events)
	if report.Status != StatusAttention || report.EventLogs == nil || report.Collections.EventLogs != eventlogreport.CollectionOK {
		t.Fatalf("event diagnosis not integrated: %#v", report)
	}
	if report.EventLogs.CategoryCounts[eventlogreport.CategoryUnexpectedShutdown] != 1 {
		t.Fatalf("unexpected-shutdown count missing: %#v", report.EventLogs.CategoryCounts)
	}
	foundRestart, foundService := false, false
	for _, finding := range report.Findings {
		foundRestart = foundRestart || finding.Code == "event_log_unexpected_shutdown"
		foundService = foundService || finding.Code == "event_log_service_failure"
	}
	if !foundRestart || !foundService {
		t.Fatalf("event findings missing: %#v", report.Findings)
	}
}

func TestAssessWithUnsupportedEventProviderRemainsUnknown(t *testing.T) {
	system, processes, services := baselineReports()
	report := AssessWithEventLogs(
		system, processes, services,
		batteryreport.Report{CollectionStatus: batteryreport.CollectionUnavailable},
		thermalreport.Report{CollectionStatus: thermalreport.CollectionUnsupported},
		deviceerrors.Report{CollectionStatus: deviceerrors.CollectionUnsupported},
		eventlogreport.Report{CollectionStatus: eventlogreport.CollectionUnsupported},
	)
	if report.Collections.EventLogs != eventlogreport.CollectionUnsupported {
		t.Fatalf("event coverage was hidden: %#v", report.Collections)
	}
	found := false
	for _, finding := range report.Findings {
		if finding.Code == "event_log_inventory_incomplete" && finding.Severity == SeverityUnknown {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing unsupported event-log finding: %#v", report.Findings)
	}
}

func TestAssessWithEventLogsPromotesNativeFaultSeverityWithoutInventingID(t *testing.T) {
	system, processes, services := baselineReports()
	events := eventlogreport.Report{
		CollectionStatus: eventlogreport.CollectionOK,
		WindowHours:      24,
		Events: []eventlogreport.Event{
			{
				Channel:        eventlogreport.ChannelUnifiedLog,
				Provider:       "com.apple.iokit.storage",
				NativeCategory: "disk",
				Severity:       "critical",
				Category:       eventlogreport.CategoryStorageIO,
				Summary:        "macOS registró un evento de error relacionado con almacenamiento.",
				Recommendation: "Preservar los datos antes de reparar el filesystem.",
			},
		},
	}
	report := AssessWithEventLogs(
		system, processes, services,
		batteryreport.Report{CollectionStatus: batteryreport.CollectionUnavailable},
		thermalreport.Report{CollectionStatus: thermalreport.CollectionUnsupported},
		deviceerrors.Report{CollectionStatus: deviceerrors.CollectionUnsupported},
		events,
	)
	found := false
	for _, finding := range report.Findings {
		if finding.Code == "event_log_storage_io" {
			found = true
			if finding.Severity != SeverityCritical {
				t.Fatalf("native fault severity = %q, want critical", finding.Severity)
			}
			if strings.Contains(finding.Evidence, "ID 0") || !strings.Contains(finding.Evidence, "categoría disk") {
				t.Fatalf("event evidence invented a numeric ID: %q", finding.Evidence)
			}
		}
	}
	if !found {
		t.Fatalf("missing macOS storage event finding: %#v", report.Findings)
	}
}

func TestAssessWithEventLogsIncludesGenericUnifiedLogFaults(t *testing.T) {
	system, processes, services := baselineReports()
	events := eventlogreport.Report{
		CollectionStatus: eventlogreport.CollectionOK,
		WindowHours:      24,
		Events: []eventlogreport.Event{
			{
				Channel:        eventlogreport.ChannelUnifiedLog,
				Provider:       "com.example.application",
				NativeCategory: "general",
				Severity:       "critical",
				Category:       eventlogreport.CategorySystem,
				Summary:        "macOS registró un evento Unified Logging de nivel fault.",
				Recommendation: "Revisar el subsistema y la categoría en Console.",
			},
		},
	}
	report := AssessWithEventLogs(
		system, processes, services,
		batteryreport.Report{CollectionStatus: batteryreport.CollectionUnavailable},
		thermalreport.Report{CollectionStatus: thermalreport.CollectionUnsupported},
		deviceerrors.Report{CollectionStatus: deviceerrors.CollectionUnsupported},
		events,
	)
	for _, finding := range report.Findings {
		if finding.Code == "event_log_system" {
			if finding.Severity != SeverityCritical {
				t.Fatalf("generic Unified Logging fault severity = %q, want critical", finding.Severity)
			}
			return
		}
	}
	t.Fatalf("generic Unified Logging fault was not added to pc-check: %#v", report.Findings)
}

func TestAssessWithJournalEventsAreIncludedWithoutInventingCause(t *testing.T) {
	system, processes, services := baselineReports()
	events := eventlogreport.Report{
		CollectionStatus: eventlogreport.CollectionPartial,
		WindowHours:      24,
		Events: []eventlogreport.Event{{
			Channel:        eventlogreport.ChannelJournal,
			Provider:       "kernel",
			NativeCategory: "kernel",
			Severity:       "critical",
			Category:       eventlogreport.CategorySystem,
			Summary:        "Linux registró un evento del kernel con severidad critical.",
			Recommendation: "Correlacionar la hora con otros diagnósticos.",
		}},
	}
	report := AssessWithEventLogs(
		system, processes, services,
		batteryreport.Report{CollectionStatus: batteryreport.CollectionUnavailable},
		thermalreport.Report{CollectionStatus: thermalreport.CollectionUnsupported},
		deviceerrors.Report{CollectionStatus: deviceerrors.CollectionUnsupported},
		events,
	)
	if report.EventLogs == nil || report.Collections.EventLogs != eventlogreport.CollectionPartial {
		t.Fatalf("partial Linux event coverage was hidden: %#v", report.EventLogs)
	}
	found := false
	for _, finding := range report.Findings {
		if finding.Code == "event_log_system" {
			found = finding.Severity == SeverityCritical &&
				strings.Contains(finding.Evidence, "kernel") &&
				!strings.Contains(finding.Evidence, "ID 0")
		}
	}
	if !found || report.MutationsApplied {
		t.Fatalf("journal fault finding was missing or unsafe: %#v", report.Findings)
	}
}

func TestAssessWithDiagnosticReportCreatesApplicationCrashFinding(t *testing.T) {
	system, processes, services := baselineReports()
	eventLogs := eventlogreport.Report{
		CollectionStatus: eventlogreport.CollectionPartial,
		WindowHours:      24,
		Events: []eventlogreport.Event{{
			Channel:        eventlogreport.ChannelDiagnosticReports,
			Provider:       "ExampleApp",
			NativeCategory: "EXC_BAD_ACCESS / SIGSEGV",
			Severity:       "error",
			Category:       eventlogreport.CategoryApplicationCrash,
			Summary:        "macOS registró un cierre anormal del proceso ExampleApp. Excepción: EXC_BAD_ACCESS / SIGSEGV.",
			Recommendation: "Revisar la versión de la aplicación y correlacionar la fecha con Unified Logging.",
		}},
	}
	report := AssessWithEventLogs(
		system, processes, services,
		batteryreport.Report{CollectionStatus: batteryreport.CollectionUnavailable},
		thermalreport.Report{CollectionStatus: thermalreport.CollectionUnsupported},
		deviceerrors.Report{CollectionStatus: deviceerrors.CollectionUnsupported},
		eventLogs,
	)
	if report.EventLogs == nil || report.Collections.EventLogs != eventlogreport.CollectionPartial {
		t.Fatalf("partial Diagnostic Reports coverage was hidden: %#v", report.EventLogs)
	}
	for _, finding := range report.Findings {
		if finding.Code == "event_log_application_crash" {
			if finding.Severity != SeverityWarning ||
				!strings.Contains(finding.Evidence, "ExampleApp") ||
				!strings.Contains(finding.Recommendation, "correlacionar") {
				t.Fatalf("unexpected application crash finding: %#v", finding)
			}
			if report.MutationsApplied {
				t.Fatal("read-only crash report must not apply mutations")
			}
			return
		}
	}
	t.Fatalf("Diagnostic Reports application crash was not included in pc-check: %#v", report.Findings)
}

func TestAssessWithEventLogsFlagsMacOSKernelPanicAsCriticalWithoutCauseInference(t *testing.T) {
	system, processes, services := baselineReports()
	events := eventlogreport.Report{
		CollectionStatus: eventlogreport.CollectionOK,
		WindowHours:      24,
		Events: []eventlogreport.Event{{
			Channel:        eventlogreport.ChannelDiagnosticReports,
			Provider:       "kernel",
			NativeCategory: "kernel_panic",
			Severity:       "critical",
			Category:       eventlogreport.CategoryKernelPanic,
			Summary:        "macOS registró un pánico del kernel.",
			Recommendation: "Preservar los datos y correlacionar la fecha con reinicios y otros diagnósticos.",
		}},
	}
	report := AssessWithEventLogs(
		system, processes, services,
		batteryreport.Report{CollectionStatus: batteryreport.CollectionUnavailable},
		thermalreport.Report{CollectionStatus: thermalreport.CollectionUnsupported},
		deviceerrors.Report{CollectionStatus: deviceerrors.CollectionUnsupported},
		events,
	)
	if report.Status != StatusAttention || report.EventLogs == nil ||
		report.EventLogs.CategoryCounts[eventlogreport.CategoryKernelPanic] != 1 {
		t.Fatalf("kernel panic was not included in the PC assessment: %#v", report)
	}
	for _, finding := range report.Findings {
		if finding.Code == "event_log_kernel_panic" {
			if finding.Severity != SeverityCritical || !strings.Contains(finding.Title, "pánico del kernel") {
				t.Fatalf("kernel panic finding lost critical severity: %#v", finding)
			}
			return
		}
	}
	t.Fatalf("missing kernel panic finding: %#v", report.Findings)
}

func TestAssessWithEventLogsAddsConservativeCrossSourceDeviceDriverSignal(t *testing.T) {
	system, processes, services := baselineReports()
	pnp := deviceerrors.Report{
		CollectionStatus: deviceerrors.CollectionOK,
		Issues: []deviceerrors.DeviceIssue{{
			Name: "Adaptador de red", Class: "Net", ProblemCode: 10, ProblemName: "CM_PROB_FAILED_START",
		}},
	}
	eventAt := time.Date(2026, 12, 11, 18, 25, 0, 0, time.UTC)
	events := eventlogreport.Report{
		CollectionStatus: eventlogreport.CollectionPartial,
		WindowHours:      24,
		Truncated:        true,
		Events: []eventlogreport.Event{{
			Channel:  "System", Provider: "Microsoft-Windows-Kernel-PnP", EventID: 219,
			Severity: "warning", Category: eventlogreport.CategoryDeviceDriver, TimeCreated: &eventAt,
			Summary:  "Windows registró un evento relacionado con un controlador o dispositivo.",
		}},
	}
	report := AssessWithEventLogs(
		system, processes, services,
		batteryreport.Report{CollectionStatus: batteryreport.CollectionAvailable},
		thermalreport.Report{CollectionStatus: thermalreport.CollectionAvailable},
		pnp, events,
	)
	for _, finding := range report.Findings {
		if finding.Code != "cross_source_device_driver_signals" {
			continue
		}
		if finding.Severity != SeverityInfo || finding.Category != "correlation" ||
			!strings.Contains(finding.Evidence, "1 dispositivo") ||
			!strings.Contains(finding.Evidence, "1 evento") ||
			!strings.Contains(finding.Evidence, "24 h") ||
			!strings.Contains(finding.Evidence, "2026-12-11T18:25:00Z") ||
			!strings.Contains(finding.Recommendation, "no prueba causalidad") &&
				!strings.Contains(finding.Recommendation, "no prueba") {
			t.Fatalf("unexpected cross-source finding: %#v", finding)
		}
		if !strings.Contains(finding.Recommendation, "mismo dispositivo") || report.MutationsApplied {
			t.Fatalf("correlation overstated identity or enabled mutations: %#v", finding)
		}
		return
	}
	t.Fatalf("missing conservative cross-source finding: %#v", report.Findings)
}

func TestAssessDoesNotCorrelateDeviceDriverSignalsWhenEvidenceIsMissing(t *testing.T) {
	system, processes, services := baselineReports()
	for _, test := range []struct {
		name   string
		pnp    deviceerrors.Report
		events eventlogreport.Report
	}{
		{
			name: "PnP source unsupported",
			pnp:  deviceerrors.Report{CollectionStatus: deviceerrors.CollectionUnsupported, Issues: []deviceerrors.DeviceIssue{{Name: "Adaptador"}}},
			events: eventlogreport.Report{CollectionStatus: eventlogreport.CollectionOK, WindowHours: 24, Events: []eventlogreport.Event{{
				Category: eventlogreport.CategoryDeviceDriver, Provider: "Kernel-PnP",
			}}},
		},
		{
			name: "event source unavailable",
			pnp:  deviceerrors.Report{CollectionStatus: deviceerrors.CollectionOK, Issues: []deviceerrors.DeviceIssue{{Name: "Adaptador"}}},
			events: eventlogreport.Report{CollectionStatus: eventlogreport.CollectionUnsupported, WindowHours: 24, Events: []eventlogreport.Event{{
				Category: eventlogreport.CategoryDeviceDriver, Provider: "Kernel-PnP",
			}}},
		},
		{
			name: "no driver event",
			pnp:  deviceerrors.Report{CollectionStatus: deviceerrors.CollectionOK, Issues: []deviceerrors.DeviceIssue{{Name: "Adaptador"}}},
			events: eventlogreport.Report{CollectionStatus: eventlogreport.CollectionOK, WindowHours: 24, Events: []eventlogreport.Event{{
				Category: eventlogreport.CategoryServiceFailure, Provider: "Service Control Manager",
			}}},
		},
		{
			name: "no current PnP issue",
			pnp:  deviceerrors.Report{CollectionStatus: deviceerrors.CollectionOK, Issues: []deviceerrors.DeviceIssue{}},
			events: eventlogreport.Report{CollectionStatus: eventlogreport.CollectionOK, WindowHours: 24, Events: []eventlogreport.Event{{
				Category: eventlogreport.CategoryDeviceDriver, Provider: "Kernel-PnP",
			}}},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			report := AssessWithEventLogs(
				system, processes, services,
				batteryreport.Report{CollectionStatus: batteryreport.CollectionAvailable},
				thermalreport.Report{CollectionStatus: thermalreport.CollectionAvailable},
				test.pnp, test.events,
			)
			for _, finding := range report.Findings {
				if finding.Code == "cross_source_device_driver_signals" {
					t.Fatalf("unexpected correlation without two usable sources: %#v", finding)
				}
			}
		})
	}
}

func TestAssessWithEventLogsAddsConservativeCrossSourceServiceFailureSignal(t *testing.T) {
	system, processes, _ := baselineReports()
	services := servicereport.Report{
		CollectionStatus: servicereport.CollectionOK,
		Services: []servicereport.ServiceInfo{
			{Name: "Spooler", State: "failed"},
			{Name: "StoppedButExpected", State: "stopped"},
			{Name: "W32Time", State: "failed"},
		},
	}
	eventAt := time.Date(2026, 12, 11, 18, 25, 0, 0, time.UTC)
	olderEventAt := eventAt.Add(-3 * time.Minute)
	events := eventlogreport.Report{
		CollectionStatus: eventlogreport.CollectionPartial,
		WindowHours:      24,
		Events: []eventlogreport.Event{
			{Channel: "System", Provider: "Service Control Manager", EventID: 7031, Severity: "error", Category: eventlogreport.CategoryServiceFailure, TimeCreated: &eventAt},
			{Channel: "System", Provider: "Service Control Manager", EventID: 7000, Severity: "error", Category: eventlogreport.CategoryServiceFailure, TimeCreated: &olderEventAt},
		},
	}
	report := AssessWithEventLogs(
		system, processes, services,
		batteryreport.Report{CollectionStatus: batteryreport.CollectionAvailable},
		thermalreport.Report{CollectionStatus: thermalreport.CollectionAvailable},
		deviceerrors.Report{CollectionStatus: deviceerrors.CollectionUnsupported},
		events,
	)
	for _, finding := range report.Findings {
		if finding.Code != "cross_source_service_failure_signals" {
			continue
		}
		if finding.Severity != SeverityInfo || finding.Category != "correlation" ||
			!strings.Contains(finding.Evidence, "2 servicio(s)") ||
			!strings.Contains(finding.Evidence, "Spooler, W32Time") ||
			!strings.Contains(finding.Evidence, "2 evento(s)") ||
			!strings.Contains(finding.Evidence, "24 h") ||
			!strings.Contains(finding.Evidence, "2026-12-11T18:25:00Z") ||
			!strings.Contains(finding.Evidence, "2026-12-11T18:22:00Z") {
			t.Fatalf("unexpected service correlation: %#v", finding)
		}
		if !strings.Contains(finding.Recommendation, "no conserva aquí una identidad") ||
			!strings.Contains(finding.Recommendation, "servicio detenido no equivale a uno fallido") ||
			report.MutationsApplied {
			t.Fatalf("service correlation overstated evidence or enabled changes: %#v", finding)
		}
		return
	}
	t.Fatalf("missing conservative service correlation: %#v", report.Findings)
}

func TestAssessDoesNotCorrelateServiceFailuresWhenEvidenceIsMissing(t *testing.T) {
	system, processes, _ := baselineReports()
	for _, test := range []struct {
		name     string
		services servicereport.Report
		events   eventlogreport.Report
	}{
		{
			name:     "service source unsupported",
			services: servicereport.Report{CollectionStatus: servicereport.CollectionUnsupported, Services: []servicereport.ServiceInfo{{Name: "Spooler", State: "failed"}}},
			events:   eventlogreport.Report{CollectionStatus: eventlogreport.CollectionOK, WindowHours: 24, Events: []eventlogreport.Event{{Category: eventlogreport.CategoryServiceFailure}}},
		},
		{
			name:     "event source unsupported",
			services: servicereport.Report{CollectionStatus: servicereport.CollectionOK, Services: []servicereport.ServiceInfo{{Name: "Spooler", State: "failed"}}},
			events:   eventlogreport.Report{CollectionStatus: eventlogreport.CollectionUnsupported, WindowHours: 24, Events: []eventlogreport.Event{{Category: eventlogreport.CategoryServiceFailure}}},
		},
		{
			name:     "only stopped services",
			services: servicereport.Report{CollectionStatus: servicereport.CollectionOK, Services: []servicereport.ServiceInfo{{Name: "Spooler", State: "stopped"}}},
			events:   eventlogreport.Report{CollectionStatus: eventlogreport.CollectionOK, WindowHours: 24, Events: []eventlogreport.Event{{Category: eventlogreport.CategoryServiceFailure}}},
		},
		{
			name:     "no historical service failure",
			services: servicereport.Report{CollectionStatus: servicereport.CollectionOK, Services: []servicereport.ServiceInfo{{Name: "Spooler", State: "failed"}}},
			events:   eventlogreport.Report{CollectionStatus: eventlogreport.CollectionOK, WindowHours: 24, Events: []eventlogreport.Event{{Category: eventlogreport.CategoryDeviceDriver}}},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			report := AssessWithEventLogs(
				system, processes, test.services,
				batteryreport.Report{CollectionStatus: batteryreport.CollectionAvailable},
				thermalreport.Report{CollectionStatus: thermalreport.CollectionAvailable},
				deviceerrors.Report{CollectionStatus: deviceerrors.CollectionUnsupported},
				test.events,
			)
			for _, finding := range report.Findings {
				if finding.Code == "cross_source_service_failure_signals" {
					t.Fatalf("unexpected service correlation without two positive observations: %#v", finding)
				}
			}
		})
	}
}

func TestWithStorageReportAddsConservativeStorageEventCorrelation(t *testing.T) {
	capturedAt := time.Date(2026, 12, 11, 18, 25, 0, 0, time.UTC)
	eventAt := capturedAt.Add(7 * time.Minute)
	base := Report{
		GeneratedAt: capturedAt.Add(10 * time.Minute),
		Status:      StatusNoMajorFindings,
		Findings:    []Finding{},
		EventLogs: &EventLogSummary{
			CollectionStatus: eventlogreport.CollectionPartial,
			WindowHours:      24,
			Truncated:        true,
		},
		storageEventCandidates: []eventlogreport.Event{
			{
				Channel:     "System", Provider: "Microsoft-Windows-Disk", EventID: 7,
				Severity:    "error", Category: eventlogreport.CategoryStorageIO,
				TimeCreated: &eventAt,
			},
			{
				Channel:     "System", Provider: "Microsoft-Windows-Disk", EventID: 7,
				Severity:    "error", Category: eventlogreport.CategoryStorageIO,
				TimeCreated: nil,
			},
			{
				Channel:     "System", Provider: "Service Control Manager", EventID: 7031,
				Severity:    "error", Category: eventlogreport.CategoryServiceFailure,
				TimeCreated: &eventAt,
			},
		},
	}
	report := WithStorageReport(base, smartreport.Report{
		CapturedAt: &capturedAt,
		Status:     smartreport.StatusAttention,
		Device:     smartreport.Device{Type: "disk", Protocol: "ATA", Model: "Modelo de prueba"},
	})
	for _, finding := range report.Findings {
		if finding.Code != "cross_source_storage_event_signals" {
			continue
		}
		if finding.Severity != SeverityInfo || finding.Category != "correlation" ||
			!strings.Contains(finding.Evidence, "2026-12-11T18:25:00Z") ||
			!strings.Contains(finding.Evidence, "2026-12-11T18:32:00Z") ||
			!strings.Contains(finding.Evidence, "1 evento(s)") ||
			!strings.Contains(finding.Evidence, "parcial o limitada") {
			t.Fatalf("unexpected temporal storage correlation: %#v", finding)
		}
		for _, required := range []string{
			"mismo equipo", "otro equipo", "no demuestra", "no autoriza reparaciones",
		} {
			if !strings.Contains(finding.Recommendation, required) {
				t.Fatalf("correlation guidance is missing %q: %#v", required, finding)
			}
		}
		if report.MutationsApplied || report.ActiveNetworkTests {
			t.Fatal("storage correlation must not enable changes or network tests")
		}
		if len(report.Triage) == 0 {
			t.Fatal("correlation finding should be included in the review sequence")
		}
		for _, step := range report.Triage {
			if step.Category == "correlation" && step.ExecutionEnabled {
				t.Fatal("correlation triage must remain read-only")
			}
		}
		return
	}
	t.Fatalf("missing temporal storage correlation: %#v", report.Findings)
}

func TestWithStorageReportDoesNotCorrelateStorageEventsWithoutReliableTimeContext(t *testing.T) {
	capturedAt := time.Date(2026, 12, 11, 18, 25, 0, 0, time.UTC)
	eventAt := capturedAt.Add(5 * time.Minute)
	tests := []struct {
		name    string
		report  Report
		storage smartreport.Report
	}{
		{
			name: "missing SMART source timestamp",
			report: Report{
				GeneratedAt: capturedAt.Add(10 * time.Minute),
				EventLogs:   &EventLogSummary{CollectionStatus: eventlogreport.CollectionOK, WindowHours: 24},
				storageEventCandidates: []eventlogreport.Event{{
					Category: eventlogreport.CategoryStorageIO, TimeCreated: &eventAt,
				}},
			},
			storage: smartreport.Report{Status: smartreport.StatusAttention},
		},
		{
			name: "storage event outside the correlation interval",
			report: Report{
				GeneratedAt: capturedAt.Add(45 * time.Minute),
				EventLogs:   &EventLogSummary{CollectionStatus: eventlogreport.CollectionOK, WindowHours: 24},
				storageEventCandidates: []eventlogreport.Event{{
					Category:    eventlogreport.CategoryStorageIO,
					TimeCreated: func() *time.Time { value := capturedAt.Add(31 * time.Minute); return &value }(),
				}},
			},
			storage: smartreport.Report{CapturedAt: &capturedAt, Status: smartreport.StatusAttention},
		},
		{
			name: "SMART capture outside event-log query window",
			report: Report{
				GeneratedAt:            capturedAt.Add(25 * time.Hour),
				EventLogs:              &EventLogSummary{CollectionStatus: eventlogreport.CollectionOK, WindowHours: 24},
				storageEventCandidates: []eventlogreport.Event{{Category: eventlogreport.CategoryStorageIO, TimeCreated: &eventAt}},
			},
			storage: smartreport.Report{CapturedAt: &capturedAt, Status: smartreport.StatusAttention},
		},
		{
			name: "event source unavailable",
			report: Report{
				GeneratedAt:            capturedAt.Add(10 * time.Minute),
				EventLogs:              &EventLogSummary{CollectionStatus: eventlogreport.CollectionUnsupported, WindowHours: 24},
				storageEventCandidates: []eventlogreport.Event{{Category: eventlogreport.CategoryStorageIO, TimeCreated: &eventAt}},
			},
			storage: smartreport.Report{CapturedAt: &capturedAt, Status: smartreport.StatusAttention},
		},
		{
			name: "missing event timestamp",
			report: Report{
				GeneratedAt:            capturedAt.Add(10 * time.Minute),
				EventLogs:              &EventLogSummary{CollectionStatus: eventlogreport.CollectionOK, WindowHours: 24},
				storageEventCandidates: []eventlogreport.Event{{Category: eventlogreport.CategoryStorageIO}},
			},
			storage: smartreport.Report{CapturedAt: &capturedAt, Status: smartreport.StatusAttention},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			report := WithStorageReport(test.report, test.storage)
			for _, finding := range report.Findings {
				if finding.Code == "cross_source_storage_event_signals" {
					t.Fatalf("unexpected storage correlation with insufficient temporal evidence: %#v", finding)
				}
			}
		})
	}
}

func TestWithStorageReportAddsConservativeStorageEvidence(t *testing.T) {
	base := Report{Status: StatusNoMajorFindings, Summary: "No se detectaron señales prioritarias.", Findings: []Finding{}}
	storage := smartreport.Report{
		Status: smartreport.StatusCritical,
		Device: smartreport.Device{Type: "controller", Protocol: "NVMe"},
		Findings: []smartreport.Finding{{
			Code:        "nvme_read_only", Severity: "critical",
			Title:       "Medio NVMe en modo de solo lectura",
			Description: "El controlador informa que el medio pasó a modo de solo lectura.",
		}},
		PreservationPlan: smartreport.PreservationPlan{Priority: "urgent", ExecutionEnabled: false, KeepSourceReadOnly: true},
	}
	report := WithStorageReport(base, storage)
	if report.Storage == nil || report.Storage.Status != smartreport.StatusCritical ||
		report.Collections.Storage != smartreport.StatusCritical {
		t.Fatalf("storage evidence was not attached: %#v", report)
	}
	if report.Status != StatusAttention || report.MutationsApplied || report.ActiveNetworkTests {
		t.Fatalf("storage status or safety flags changed unexpectedly: %#v", report)
	}
	for _, finding := range report.Findings {
		if finding.Code == "storage_nvme_read_only" {
			if finding.Severity != SeverityCritical || finding.Category != "storage" ||
				!strings.Contains(finding.Recommendation, "no autoriza ejecutar ddrescue") {
				t.Fatalf("critical storage finding lost severity or safe guidance: %#v", finding)
			}
			return
		}
	}
	t.Fatalf("missing normalized storage finding: %#v", report.Findings)
}

func TestWithStorageReportDoesNotCallHealthyWhenEvidenceIsIncomplete(t *testing.T) {
	base := Report{Status: StatusNoMajorFindings, Findings: []Finding{}}
	for _, status := range []string{smartreport.StatusUnknown, smartreport.StatusUnavailable, smartreport.StatusUnsupported} {
		t.Run(status, func(t *testing.T) {
			report := WithStorageReport(base, smartreport.Report{Status: status})
			found := false
			for _, finding := range report.Findings {
				if finding.Code == "storage_smart_not_conclusive" && finding.Severity == SeverityUnknown {
					found = true
				}
			}
			if !found || report.Status != StatusIncomplete {
				t.Fatalf("incomplete SMART source was treated as healthy: %#v", report)
			}
		})
	}
}

func TestWithStorageReportHealthyMeansNoReportedAlertsOnly(t *testing.T) {
	report := WithStorageReport(Report{Status: StatusNoMajorFindings, Findings: []Finding{}}, smartreport.Report{Status: smartreport.StatusHealthy})
	for _, finding := range report.Findings {
		if finding.Code == "storage_smart_no_reported_alerts" {
			if finding.Severity != SeverityInfo || !strings.Contains(finding.Evidence, "no garantiza") ||
				!strings.Contains(finding.Recommendation, "no certifica") {
				t.Fatalf("healthy SMART evidence was overstated: %#v", finding)
			}
			return
		}
	}
	t.Fatalf("missing bounded healthy SMART finding: %#v", report.Findings)
}

func TestBuildTriagePrioritizesDataPreservationAndSafety(t *testing.T) {
	steps := buildTriage([]Finding{
		{Code: "largest_processes_observed", Severity: SeverityInfo, Category: "processes"},
		{Code: "device_problem_codes_reported", Severity: SeverityWarning, Category: "devices"},
		{Code: "system_thermal_state_critical", Severity: SeverityCritical, Category: "thermal"},
		{Code: "storage_nvme_media_errors_present", Severity: SeverityCritical, Category: "storage"},
		{Code: "event_log_bugcheck", Severity: SeverityWarning, Category: "events"},
	})
	if len(steps) != 5 {
		t.Fatalf("triage steps = %d, want 5: %#v", len(steps), steps)
	}
	want := []string{"storage", "thermal", "devices", "events", "processes"}
	for index, category := range want {
		if steps[index].Order != index+1 || steps[index].Category != category {
			t.Fatalf("step %d = order %d category %q, want category %q", index, steps[index].Order, steps[index].Category, category)
		}
		if steps[index].ExecutionEnabled {
			t.Fatalf("step %q unexpectedly enables execution", category)
		}
	}
	if steps[0].Priority != "immediate" || steps[0].Severity != SeverityCritical {
		t.Fatalf("storage priority/severity = %q/%q, want immediate/critical", steps[0].Priority, steps[0].Severity)
	}
}

func TestBuildTriageSeparatesStorageHealthFromVolumeCapacity(t *testing.T) {
	steps := buildTriage([]Finding{
		{Code: "storage_volume_full", Severity: SeverityCritical, Category: "storage"},
		{Code: "storage_nvme_media_errors_present", Severity: SeverityWarning, Category: "storage"},
	})
	if len(steps) != 2 {
		t.Fatalf("triage steps = %#v, want separate storage and volume steps", steps)
	}
	if steps[0].Category != "volumes" || steps[1].Category != "storage" {
		t.Fatalf("categories = %q, %q; want volumes then storage by severity", steps[0].Category, steps[1].Category)
	}
}

func TestBuildTriageGroupsCodesAndKeepsUnknownEvidenceLast(t *testing.T) {
	steps := buildTriage([]Finding{
		{Code: "process_inventory_incomplete", Severity: SeverityUnknown, Category: "coverage"},
		{Code: "memory_usage_elevated", Severity: SeverityInfo, Category: "memory"},
		{Code: "memory_availability_low", Severity: SeverityWarning, Category: "memory"},
		{Code: "memory_availability_low", Severity: SeverityWarning, Category: "memory"},
	})
	if len(steps) != 2 {
		t.Fatalf("triage steps = %d, want 2: %#v", len(steps), steps)
	}
	if steps[0].Category != "memory" || steps[0].FindingCount != 3 {
		t.Fatalf("memory step = %#v", steps[0])
	}
	if len(steps[0].FindingCodes) != 2 || steps[0].FindingCodes[0] != "memory_availability_low" || steps[0].FindingCodes[1] != "memory_usage_elevated" {
		t.Fatalf("memory finding codes = %#v", steps[0].FindingCodes)
	}
	if steps[1].Category != "coverage" || steps[1].Priority != "verify" {
		t.Fatalf("coverage step = %#v, want last verify step", steps[1])
	}
	for _, step := range steps {
		if step.ExecutionEnabled {
			t.Fatalf("step %q unexpectedly enables execution", step.Category)
		}
		if step.Order < 1 || step.Order > len(steps) {
			t.Fatalf("invalid order %d for %#v", step.Order, step)
		}
	}
}

func TestFinalizeAssessmentBuildsEmptyTriageForNoFindings(t *testing.T) {
	report := Report{Findings: []Finding{}}
	finalizeAssessment(&report)
	if report.Triage == nil || len(report.Triage) != 0 {
		t.Fatalf("triage = %#v, want an empty non-nil list", report.Triage)
	}
}

func TestAssessWithEventLogsAddsRepeatedUnexpectedRestartFinding(t *testing.T) {
	system, processes, services := baselineReports()
	system.Host.Platform = "windows"
	start := time.Date(2026, 12, 16, 7, 0, 0, 0, time.UTC)
	first := start.Add(2 * time.Hour)
	second := start.Add(8 * time.Hour)
	events := eventlogreport.Report{
		Source:           "windows-event-log-api",
		CollectionStatus: eventlogreport.CollectionOK,
		WindowHours:      24,
		Events: []eventlogreport.Event{
			{Channel: eventlogreport.ChannelSystem, Provider: "Microsoft-Windows-Kernel-Power", EventID: 41,
				Category:       eventlogreport.CategoryUnexpectedShutdown, Summary: "Reinicio inesperado",
				Recommendation: "Revisar señales próximas.", TimeCreated: &first},
			{Channel: eventlogreport.ChannelSystem, Provider: "Microsoft-Windows-Kernel-Power", EventID: 41,
				Category:       eventlogreport.CategoryUnexpectedShutdown, Summary: "Reinicio inesperado",
				Recommendation: "Revisar señales próximas.", TimeCreated: &second},
		},
	}
	report := AssessWithEventLogs(
		system, processes, services,
		batteryreport.Report{CollectionStatus: batteryreport.CollectionUnavailable},
		thermalreport.Report{CollectionStatus: thermalreport.CollectionUnsupported},
		deviceerrors.Report{CollectionStatus: deviceerrors.CollectionUnsupported},
		events,
	)
	if report.EventLogs == nil || report.EventLogs.BootSequence == nil ||
		!report.EventLogs.BootSequence.RepeatedUnexpectedRestartPattern {
		t.Fatalf("boot sequence missing from PC-check: %#v", report.EventLogs)
	}
	found := false
	for _, finding := range report.Findings {
		if finding.Code == "event_log_repeated_unexpected_restarts" {
			found = true
			if finding.Severity != SeverityWarning ||
				!strings.Contains(finding.Recommendation, "ni confirma un bucle") {
				t.Fatalf("restart finding overstates or hides the signal: %#v", finding)
			}
		}
	}
	if !found || report.MutationsApplied {
		t.Fatalf("repeated restart finding missing or mutations enabled: %#v", report)
	}
}

func TestAssessWithOptionsUsesInjectedClockAndConfigurableThresholds(t *testing.T) {
	system, processes, services := baselineReports()
	system.Memory.UsedPercent = 91
	system.Memory.AvailableBytes = 1024
	system.Volumes = []fieldinventory.VolumeInfo{{
		MountPoint:  "/data",
		TotalBytes:  1000,
		FreeBytes:   240,
		UsedPercent: 76,
	}}

	wantTime := time.Date(2026, 12, 19, 10, 30, 0, 0, time.FixedZone("UTC-3", -3*60*60))
	options := DefaultAssessmentOptions()
	options.Now = func() time.Time { return wantTime }
	options.Policy = AssessmentPolicy{
		MemoryCriticalPercent:  96,
		MemoryWarningPercent:   90,
		MemoryElevatedPercent:  80,
		StorageWarningPercent:  75,
		StorageElevatedPercent: 65,
	}

	report := AssessWithOptions(system, processes, services, options)
	if !report.GeneratedAt.Equal(wantTime.UTC()) {
		t.Fatalf("generated_at = %s, want %s", report.GeneratedAt, wantTime.UTC())
	}
	codes := make(map[string]Finding)
	for _, finding := range report.Findings {
		codes[finding.Code] = finding
	}
	if finding, ok := codes["memory_availability_low"]; !ok || finding.Severity != SeverityWarning {
		t.Fatalf("custom memory warning threshold was not applied: %#v", report.Findings)
	}
	if finding, ok := codes["storage_free_space_low"]; !ok || finding.Severity != SeverityWarning {
		t.Fatalf("custom storage warning threshold was not applied: %#v", report.Findings)
	}
	if _, ok := codes["assessment_policy_invalid"]; ok {
		t.Fatalf("valid custom policy was rejected: %#v", report.Findings)
	}
}

func TestAssessWithOptionsRejectsInvalidThresholdOrderAndFallsBack(t *testing.T) {
	system, processes, services := baselineReports()
	system.Memory.UsedPercent = 89
	options := DefaultAssessmentOptions()
	options.Policy.MemoryElevatedPercent = 92
	options.Policy.MemoryWarningPercent = 85
	options.Policy.MemoryCriticalPercent = 80

	report := AssessWithOptions(system, processes, services, options)
	codes := make(map[string]Finding)
	for _, finding := range report.Findings {
		codes[finding.Code] = finding
	}
	if finding, ok := codes["assessment_policy_invalid"]; !ok || finding.Severity != SeverityUnknown {
		t.Fatalf("invalid policy was not exposed as unknown evidence: %#v", report.Findings)
	}
	if _, ok := codes["memory_usage_elevated"]; !ok {
		t.Fatalf("fallback default memory threshold was not used: %#v", report.Findings)
	}
	if report.Status != StatusIncomplete {
		t.Fatalf("status = %q, want incomplete when policy configuration is invalid", report.Status)
	}
}

func TestDefaultAssessmentOptionsKeepCurrentConservativeThresholds(t *testing.T) {
	options := DefaultAssessmentOptions()
	if options.Now == nil {
		t.Fatal("default assessment clock is nil")
	}
	want := AssessmentPolicy{
		MemoryCriticalPercent:  98,
		MemoryWarningPercent:   95,
		MemoryElevatedPercent:  85,
		StorageWarningPercent:  95,
		StorageElevatedPercent: 85,
	}
	if options.Policy != want {
		t.Fatalf("default policy = %+v, want %+v", options.Policy, want)
	}
}

func TestAssessWithTelemetryOptionsPropagatesClockAndThresholds(t *testing.T) {
	system, processes, services := baselineReports()
	system.Memory.UsedPercent = 88
	system.Memory.AvailableBytes = 1024
	wantTime := time.Date(2026, 12, 19, 11, 45, 0, 0, time.FixedZone("UTC-3", -3*60*60))
	options := DefaultAssessmentOptions()
	options.Now = func() time.Time { return wantTime }
	options.Policy.MemoryElevatedPercent = 80

	battery := batteryreport.Report{CollectionStatus: batteryreport.CollectionUnsupported}
	thermal := thermalreport.Report{CollectionStatus: thermalreport.CollectionUnsupported}
	report := AssessWithTelemetryOptions(system, processes, services, battery, thermal, options)
	if !report.GeneratedAt.Equal(wantTime.UTC()) {
		t.Fatalf("generated_at = %s, want %s", report.GeneratedAt, wantTime.UTC())
	}
	found := false
	for _, finding := range report.Findings {
		if finding.Code == "memory_usage_elevated" {
			found = finding.Severity == SeverityInfo
		}
		if finding.Code == "assessment_policy_invalid" {
			t.Fatalf("valid telemetry policy was rejected: %#v", report.Findings)
		}
	}
	if !found {
		t.Fatalf("custom memory threshold was not applied through telemetry assessment: %#v", report.Findings)
	}
}

func TestAssessWithEventLogsOptionsUsesSameInjectedClockAndPolicy(t *testing.T) {
	system, processes, services := baselineReports()
	system.Memory.UsedPercent = 88
	system.Memory.AvailableBytes = 1024
	wantTime := time.Date(2026, 12, 19, 12, 0, 0, 0, time.FixedZone("UTC-3", -3*60*60))
	options := DefaultAssessmentOptions()
	options.Now = func() time.Time { return wantTime }
	options.Policy.MemoryElevatedPercent = 80
	battery := batteryreport.Report{CollectionStatus: batteryreport.CollectionUnsupported}
	thermal := thermalreport.Report{CollectionStatus: thermalreport.CollectionUnsupported}
	devices := deviceerrors.Report{CollectionStatus: deviceerrors.CollectionUnsupported}
	events := eventlogreport.Report{
		CollectionStatus: eventlogreport.CollectionUnsupported,
		WindowHours:      24,
		Events:           []eventlogreport.Event{},
	}

	report := AssessWithEventLogsOptions(system, processes, services, battery, thermal, devices, events, options)
	if !report.GeneratedAt.Equal(wantTime.UTC()) {
		t.Fatalf("generated_at = %s, want %s", report.GeneratedAt, wantTime.UTC())
	}
	if report.EventLogs == nil || report.Collections.EventLogs != eventlogreport.CollectionUnsupported {
		t.Fatalf("event-log coverage was not preserved: %#v", report.EventLogs)
	}
	found := false
	for _, finding := range report.Findings {
		if finding.Code == "memory_usage_elevated" {
			found = true
		}
	}
	if !found {
		t.Fatalf("custom memory policy was not applied through event-log assessment: %#v", report.Findings)
	}
}
