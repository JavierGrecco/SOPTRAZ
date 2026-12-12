package activityreview

import (
	"math"
	"testing"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/processactivity"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/systemactivity"
)

func alignedInputs() (systemactivity.Report, processactivity.Report) {
	end := time.Date(2026, 12, 12, 12, 0, 3, 0, time.UTC)
	cpu, memory, swap := 92.0, 94.0, 84.0
	rssA, rssB := uint64(900*1024*1024), uint64(500*1024*1024)
	systemReport := systemactivity.Report{
		GeneratedAt: end, CollectionStatus: systemactivity.CollectionOK, ElapsedSeconds: 3,
		CPU:              systemactivity.CPUReport{Available: true, UtilizationPercent: &cpu},
		Memory:           systemactivity.MemoryReport{Available: true, UsedPercent: &memory},
		Swap:             systemactivity.SwapReport{Available: true, UsedPercent: &swap},
		MutationsApplied: false,
	}
	processReport := processactivity.Report{
		GeneratedAt: end.Add(-200 * time.Millisecond), CollectionStatus: processactivity.CollectionOK,
		ElapsedSeconds: 3, LogicalCPUCount: 8, ReturnedCount: 2, Limit: 25,
		Processes: []processactivity.ProcessActivity{
			{PID: 10, Name: "worker.exe", IntervalState: processactivity.StateObserved, CPUPercentTotalCapacity: floatPointer(55), RSSBytes: &rssA},
			{PID: 11, Name: "helper.exe", IntervalState: processactivity.StateObserved, CPUPercentTotalCapacity: floatPointer(20), RSSBytes: &rssB},
		},
		MutationsApplied: false,
	}
	return systemReport, processReport
}

func TestAnalyzeCorrelatesOnlySufficientlyOverlappingWindows(t *testing.T) {
	systemReport, processReport := alignedInputs()
	report := Analyze(systemReport, processReport)
	if report.Alignment.Status != WindowComparable {
		t.Fatalf("alignment = %#v", report.Alignment)
	}
	if report.Alignment.CoveragePercent < 90 {
		t.Fatalf("coverage = %.1f", report.Alignment.CoveragePercent)
	}
	if report.CollectionStatus != CollectionOK {
		t.Fatalf("status = %q warnings=%#v", report.CollectionStatus, report.Warnings)
	}
	if len(report.Observations) != 3 {
		t.Fatalf("observations = %#v", report.Observations)
	}
	if report.Observations[0].Code != "host_cpu_review" {
		t.Fatalf("CPU observation = %#v", report.Observations[0])
	}
	if len(report.Observations[0].Processes) != 2 || report.Observations[0].Processes[0].Name != "worker.exe" {
		t.Fatalf("process evidence = %#v", report.Observations[0].Processes)
	}
	if len(report.Recommendations) != 3 || report.MutationsApplied {
		t.Fatalf("recommendations/mutations = %#v/%v", report.Recommendations, report.MutationsApplied)
	}
}

func TestAnalyzeRejectsNonOverlappingWindows(t *testing.T) {
	systemReport, processReport := alignedInputs()
	processReport.GeneratedAt = systemReport.GeneratedAt.Add(4 * time.Second)
	report := Analyze(systemReport, processReport)
	if report.Alignment.Status != WindowInsufficientOverlap || report.CollectionStatus != CollectionUnavailable {
		t.Fatalf("expected insufficient overlap, got %#v", report)
	}
	if len(report.Observations) != 0 || len(report.Recommendations) != 1 ||
		report.Recommendations[0].ID != "repeat_synchronized_measurement" {
		t.Fatalf("correlation should be withheld: %#v", report)
	}
}

func TestAnalyzeMarksLimitedProcessSamplePartial(t *testing.T) {
	systemReport, processReport := alignedInputs()
	processReport.Truncated = true
	report := Analyze(systemReport, processReport)
	if report.CollectionStatus != CollectionPartial {
		t.Fatalf("status = %q", report.CollectionStatus)
	}
	found := false
	for _, warning := range report.Warnings {
		if warning.Code == "process_sample_truncated" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing truncation warning: %#v", report.Warnings)
	}
	if len(report.Observations) == 0 || report.Observations[0].Processes[0].Name != "worker.exe" {
		t.Fatalf("observations should retain bounded evidence: %#v", report.Observations)
	}
}

func TestAnalyzeDoesNotInventProcessAttribution(t *testing.T) {
	systemReport, processReport := alignedInputs()
	processReport.Processes = []processactivity.ProcessActivity{}
	report := Analyze(systemReport, processReport)
	for _, observation := range report.Observations {
		if observation.Code == "host_cpu_review" && len(observation.Processes) != 0 {
			t.Fatalf("unexpected process attribution: %#v", observation.Processes)
		}
	}
}

func TestAnalyzeHandlesUnavailableSourcesAndInvalidCounters(t *testing.T) {
	systemReport, processReport := alignedInputs()
	systemReport.CollectionStatus = systemactivity.CollectionUnavailable
	report := Analyze(systemReport, processReport)
	if report.CollectionStatus != CollectionUnavailable || len(report.Recommendations) != 1 {
		t.Fatalf("unavailable source should block joint observations: %#v", report)
	}

	systemReport, processReport = alignedInputs()
	invalid := math.NaN()
	systemReport.CPU.UtilizationPercent = &invalid
	systemReport.Memory.UsedPercent = nil
	systemReport.Swap.UsedPercent = nil
	report = Analyze(systemReport, processReport)
	for _, observation := range report.Observations {
		if observation.Code == "host_cpu_review" || observation.Code == "host_memory_occupancy_review" {
			t.Fatalf("invalid counters must not create observations: %#v", observation)
		}
	}
}

func floatPointer(value float64) *float64 {
	return &value
}
