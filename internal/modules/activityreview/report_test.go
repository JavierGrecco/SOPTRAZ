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

func TestAnalyzeExposesStructuredMeasurements(t *testing.T) {
	systemReport, processReport := alignedInputs()
	report := Analyze(systemReport, processReport)
	if report.Measurements.CPUUtilizationPercent == nil || *report.Measurements.CPUUtilizationPercent != 92 {
		t.Fatalf("CPU measurement = %#v", report.Measurements.CPUUtilizationPercent)
	}
	if report.Measurements.MemoryUsedPercent == nil || *report.Measurements.MemoryUsedPercent != 94 {
		t.Fatalf("memory measurement = %#v", report.Measurements.MemoryUsedPercent)
	}
	if report.Measurements.SwapUsedPercent == nil || *report.Measurements.SwapUsedPercent != 84 {
		t.Fatalf("swap measurement = %#v", report.Measurements.SwapUsedPercent)
	}
}

func TestSummarizeTrendReportsMeasuredRangeWithoutCausalLabel(t *testing.T) {
	start := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	reports := []Report{
		trendFixture(start, 10, 50, floatPointer(5)),
		trendFixture(start.Add(4*time.Second), 25, 70, floatPointer(10)),
		trendFixture(start.Add(8*time.Second), 20, 65, floatPointer(15)),
	}
	trend := SummarizeTrend(reports, 2*time.Second)
	if trend == nil || trend.SampleCount != 3 {
		t.Fatalf("trend = %#v", trend)
	}
	if trend.CPU == nil || trend.CPU.FirstPercent != 10 || trend.CPU.LatestPercent != 20 ||
		trend.CPU.MinimumPercent != 10 || trend.CPU.MaximumPercent != 25 ||
		trend.CPU.ChangePercentagePoints != 10 {
		t.Fatalf("CPU trend = %#v", trend.CPU)
	}
	if trend.Memory == nil || trend.Memory.MinimumPercent != 50 || trend.Memory.MaximumPercent != 70 {
		t.Fatalf("memory trend = %#v", trend.Memory)
	}
	if trend.Swap == nil || trend.Swap.LatestPercent != 15 {
		t.Fatalf("swap trend = %#v", trend.Swap)
	}
	if trend.StartedAt != reports[0].Alignment.SystemStartedAt || trend.FinishedAt != reports[2].Alignment.SystemFinishedAt {
		t.Fatalf("trend period = %s .. %s", trend.StartedAt, trend.FinishedAt)
	}
	if trend.Note == "" {
		t.Fatal("trend interpretation note is missing")
	}
}

func TestSummarizeTrendRequiresCompleteContinuousCompatibleCaptures(t *testing.T) {
	start := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	reports := []Report{
		trendFixture(start, 10, 50, floatPointer(5)),
		trendFixture(start.Add(4*time.Second), 20, 60, floatPointer(10)),
		trendFixture(start.Add(8*time.Second), 30, 70, floatPointer(15)),
	}
	if SummarizeTrend(reports[:2], 2*time.Second) != nil {
		t.Fatal("two captures must not produce a trend")
	}

	partial := append([]Report(nil), reports...)
	partial[1].CollectionStatus = CollectionPartial
	if SummarizeTrend(partial, 2*time.Second) != nil {
		t.Fatal("partial captures must not be included")
	}

	gap := append([]Report(nil), reports...)
	gap[2] = trendFixture(start.Add(11*time.Second), 30, 70, floatPointer(15))
	if SummarizeTrend(gap, 2*time.Second) != nil {
		t.Fatal("a long gap must break the sequence")
	}

	overlap := append([]Report(nil), reports...)
	overlap[2] = trendFixture(start.Add(6*time.Second), 30, 70, floatPointer(15))
	if SummarizeTrend(overlap, 2*time.Second) != nil {
		t.Fatal("overlapping repeated captures must be rejected")
	}
}

func TestSummarizeTrendKeepsMetricAvailabilityIndependent(t *testing.T) {
	start := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	reports := []Report{
		trendFixture(start, 10, 50, floatPointer(5)),
		trendFixture(start.Add(4*time.Second), 20, 60, nil),
		trendFixture(start.Add(8*time.Second), 30, 70, floatPointer(15)),
	}
	trend := SummarizeTrend(reports, 2*time.Second)
	if trend == nil || trend.CPU == nil || trend.Memory == nil || trend.Swap != nil {
		t.Fatalf("metric availability was not preserved: %#v", trend)
	}
}

func TestSummarizeTrendTracksMatchingDiskAndNetworkCounters(t *testing.T) {
	start := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	readRates := []float64{100, 150, 200}
	writeRates := []float64{50, 60, 75}
	latencies := []float64{8, 6, 4}
	receiveRates := []float64{1000, 1500, 2000}
	sendRates := []float64{300, 350, 400}
	reports := []Report{
		trendFixture(start, 10, 40, floatPointer(2)),
		trendFixture(start.Add(4*time.Second), 12, 42, floatPointer(3)),
		trendFixture(start.Add(8*time.Second), 15, 45, floatPointer(4)),
	}
	for index := range reports {
		reports[index].Measurements.Disks = []systemactivity.DiskActivity{{
			Name: "disk0", CounterScope: "logical_device", BaselineAvailable: true,
			ReadBytesPerSecond:     floatPointer(readRates[index]),
			WriteBytesPerSecond:    floatPointer(writeRates[index]),
			ReadTimeMSPerOperation: floatPointer(latencies[index]),
		}}
		reports[index].Measurements.NetworkInterfaces = []systemactivity.NetworkActivity{{
			Name: "en0", BaselineAvailable: true,
			ReceiveBytesPerSecond: floatPointer(receiveRates[index]),
			SendBytesPerSecond:    floatPointer(sendRates[index]),
		}}
	}
	trend := SummarizeTrend(reports, 2*time.Second)
	if trend == nil || len(trend.Disks) != 1 || len(trend.NetworkInterfaces) != 1 {
		t.Fatalf("device trends = %#v", trend)
	}
	disk := trend.Disks[0]
	if disk.Name != "disk0" || disk.CounterScope != "logical_device" ||
		disk.ReadBytesPerSecond == nil || disk.ReadBytesPerSecond.FirstValue != 100 ||
		disk.ReadBytesPerSecond.LatestValue != 200 || disk.ReadBytesPerSecond.MaximumValue != 200 ||
		disk.WriteBytesPerSecond == nil || disk.WriteBytesPerSecond.LatestValue != 75 ||
		disk.ReadTimeMSPerOperation == nil || disk.ReadTimeMSPerOperation.LatestValue != 4 {
		t.Fatalf("disk trend = %#v", disk)
	}
	network := trend.NetworkInterfaces[0]
	if network.Name != "en0" || network.ReceiveBytesPerSecond == nil ||
		network.ReceiveBytesPerSecond.FirstValue != 1000 || network.ReceiveBytesPerSecond.LatestValue != 2000 ||
		network.SendBytesPerSecond == nil || network.SendBytesPerSecond.LatestValue != 400 {
		t.Fatalf("network trend = %#v", network)
	}
}

func TestSummarizeTrendDoesNotMatchDisksAcrossScopesOrAmbiguousInterfaces(t *testing.T) {
	start := time.Date(2026, 12, 16, 11, 0, 0, 0, time.UTC)
	reports := []Report{
		trendFixture(start, 10, 40, floatPointer(2)),
		trendFixture(start.Add(4*time.Second), 12, 42, floatPointer(3)),
		trendFixture(start.Add(8*time.Second), 15, 45, floatPointer(4)),
	}
	for index := range reports {
		reports[index].Measurements.Disks = []systemactivity.DiskActivity{{
			Name: "disk0", CounterScope: "logical_device", BaselineAvailable: true,
			ReadBytesPerSecond: floatPointer(float64(100 + index)),
		}}
		reports[index].Measurements.NetworkInterfaces = []systemactivity.NetworkActivity{{
			Name: "en0", BaselineAvailable: true,
			ReceiveBytesPerSecond: floatPointer(float64(1000 + index)),
		}}
	}
	reports[1].Measurements.Disks[0].CounterScope = "volume"
	reports[1].Measurements.NetworkInterfaces = append(reports[1].Measurements.NetworkInterfaces,
		reports[1].Measurements.NetworkInterfaces[0])
	trend := SummarizeTrend(reports, 2*time.Second)
	if trend == nil || len(trend.Disks) != 0 || len(trend.NetworkInterfaces) != 0 {
		t.Fatalf("mismatched/ambiguous devices must not be compared: %#v", trend)
	}
}

func TestSummarizeTrendKeepsPerDeviceMetricAvailabilityIndependent(t *testing.T) {
	start := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	reports := []Report{
		trendFixture(start, 10, 40, floatPointer(2)),
		trendFixture(start.Add(4*time.Second), 12, 42, floatPointer(3)),
		trendFixture(start.Add(8*time.Second), 15, 45, floatPointer(4)),
	}
	for index := range reports {
		reports[index].Measurements.Disks = []systemactivity.DiskActivity{{
			Name: "disk1", CounterScope: "device", BaselineAvailable: true,
			ReadBytesPerSecond:  floatPointer(float64(200 + index*10)),
			WriteBytesPerSecond: floatPointer(float64(80 + index*5)),
		}}
	}
	reports[1].Measurements.Disks[0].ReadBytesPerSecond = nil
	trend := SummarizeTrend(reports, 2*time.Second)
	if trend == nil || len(trend.Disks) != 1 || trend.Disks[0].ReadBytesPerSecond != nil ||
		trend.Disks[0].WriteBytesPerSecond == nil || trend.Disks[0].WriteBytesPerSecond.LatestValue != 90 {
		t.Fatalf("metric availability must remain independent per disk: %#v", trend)
	}
}

func TestSummarizeTrendRejectsDuplicateDeviceLabelsInFirstCapture(t *testing.T) {
	start := time.Date(2026, 12, 16, 13, 0, 0, 0, time.UTC)
	reports := []Report{
		trendFixture(start, 10, 40, floatPointer(2)),
		trendFixture(start.Add(4*time.Second), 12, 42, floatPointer(3)),
		trendFixture(start.Add(8*time.Second), 15, 45, floatPointer(4)),
	}
	for index := range reports {
		item := systemactivity.DiskActivity{
			Name: "disk0", CounterScope: "device", BaselineAvailable: true,
			ReadBytesPerSecond: floatPointer(float64(100 + index)),
		}
		reports[index].Measurements.Disks = []systemactivity.DiskActivity{item}
		reports[index].Measurements.NetworkInterfaces = []systemactivity.NetworkActivity{{
			Name: "en0", BaselineAvailable: true,
			ReceiveBytesPerSecond: floatPointer(float64(1000 + index)),
		}}
	}
	reports[0].Measurements.Disks = append(reports[0].Measurements.Disks, reports[0].Measurements.Disks[0])
	reports[0].Measurements.NetworkInterfaces = append(reports[0].Measurements.NetworkInterfaces, reports[0].Measurements.NetworkInterfaces[0])
	trend := SummarizeTrend(reports, 2*time.Second)
	if trend == nil || len(trend.Disks) != 0 || len(trend.NetworkInterfaces) != 0 {
		t.Fatalf("duplicate first-sample labels must not be matched: %#v", trend)
	}
}

func trendFixture(start time.Time, cpu, memory float64, swap *float64) Report {
	finish := start.Add(3 * time.Second)
	return Report{
		CollectionStatus: CollectionOK,
		Alignment: WindowAlignment{
			Status: WindowComparable, SystemStartedAt: start, SystemFinishedAt: finish,
		},
		Measurements: MeasurementSnapshot{
			CPUUtilizationPercent: floatPointer(cpu),
			MemoryUsedPercent:     floatPointer(memory),
			SwapUsedPercent:       swap,
		},
	}
}

func floatPointer(value float64) *float64 {
	return &value
}
