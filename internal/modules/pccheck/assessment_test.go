package pccheck

import (
	"math"
	"strings"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/fieldinventory"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/processinventory"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/servicereport"
)

func baselineReports() (fieldinventory.Report, processinventory.Report, servicereport.Report) {
	system := fieldinventory.Report{
		CollectionStatus: fieldinventory.CollectionOK,
		Host:             fieldinventory.HostInfo{OS: "darwin", Architecture: "arm64"},
		CPU:              fieldinventory.CPUInfo{ModelNames: []string{"Apple M-series"}},
		Memory: fieldinventory.MemoryInfo{
			Available: true, TotalBytes: 16 * 1024 * 1024 * 1024,
			AvailableBytes: 4 * 1024 * 1024 * 1024, UsedBytes: 12 * 1024 * 1024 * 1024,
			UsedPercent: 75,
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
