package processactivity

import (
	"math"
	"testing"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/processinventory"
)

func sample(pid int32, name string, started time.Time, rss uint64, user, system float64) processSample {
	return processSample{pid: pid, name: name, startedAt: started, rss: rss, hasRSS: true, user: user, system: system, hasCPU: true}
}

func snapshotAt(at time.Time, values ...processSample) snapshot {
	result := snapshot{capturedAt: at, total: len(values), inspected: len(values), processes: map[int32]processSample{}, warnings: map[string]int{}}
	for _, value := range values {
		result.processes[value.pid] = value
	}
	return result
}

func lookup(report Report, pid int32, state string) *ProcessActivity {
	for index := range report.Processes {
		if report.Processes[index].PID == pid && report.Processes[index].IntervalState == state {
			return &report.Processes[index]
		}
	}
	return nil
}

func sampleWithIO(pid int32, start time.Time, processRead, processWrite, diskRead, diskWrite uint64, processAvailable, diskAvailable bool) processSample {
	item := sample(pid, "worker", start, 1024, 1, 0.5)
	item.ioCounters = processinventory.IOCounters{
		ProcessReadBytes:   processRead,
		ProcessWriteBytes:  processWrite,
		DiskReadBytes:      diskRead,
		DiskWriteBytes:     diskWrite,
		ProcessIOAvailable: processAvailable,
		DiskIOAvailable:    diskAvailable,
	}
	item.hasIO = processAvailable || diskAvailable
	return item
}

func TestCompareComputesProcessAndDiskIODeltasAndRates(t *testing.T) {
	start := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	first := snapshotAt(start.Add(time.Minute), sampleWithIO(10, start, 1000, 2000, 300, 400, true, true))
	second := snapshotAt(start.Add(time.Minute+2*time.Second), sampleWithIO(10, start, 1500, 2600, 500, 600, true, true))
	report := compare(first, second, 2*time.Second, 4, 25)
	item := lookup(report, 10, StateObserved)
	if item == nil || item.IOCounterScope != "process_and_disk" {
		t.Fatalf("scope/activity: %#v", item)
	}
	if item.ProcessIOReadBytesDelta == nil || *item.ProcessIOReadBytesDelta != 500 ||
		item.ProcessIOWriteBytesDelta == nil || *item.ProcessIOWriteBytesDelta != 600 {
		t.Fatalf("process deltas: %#v", item)
	}
	if item.DiskIOReadBytesDelta == nil || *item.DiskIOReadBytesDelta != 200 ||
		item.DiskIOWriteBytesDelta == nil || *item.DiskIOWriteBytesDelta != 200 {
		t.Fatalf("disk deltas: %#v", item)
	}
	if item.ProcessIOReadBytesPerSecond == nil || *item.ProcessIOReadBytesPerSecond != 250 ||
		item.DiskIOWriteBytesPerSecond == nil || *item.DiskIOWriteBytesPerSecond != 100 {
		t.Fatalf("rates: %#v", item)
	}
}
func TestCompareRejectsDecreasingIOCounters(t *testing.T) {
	start := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	previous := sampleWithIO(5, start, 10, 20, 30, 40, true, true)
	current := sampleWithIO(5, start, 9, 21, 31, 39, true, true)
	counts := map[string]int{}
	item := ProcessActivity{}
	applyIOCounterActivity(&item, previous, current, 1, counts)
	if item.ProcessIOReadBytesDelta != nil ||
		item.ProcessIOWriteBytesDelta == nil || *item.ProcessIOWriteBytesDelta != 1 ||
		item.DiskIOReadBytesDelta == nil || *item.DiskIOReadBytesDelta != 1 ||
		item.DiskIOWriteBytesDelta != nil {
		t.Fatalf("valid directions must survive an independent counter reset: %#v", item)
	}
	if item.ProcessIOWriteBytesPerSecond == nil || *item.ProcessIOWriteBytesPerSecond != 1 ||
		item.DiskIOReadBytesPerSecond == nil || *item.DiskIOReadBytesPerSecond != 1 {
		t.Fatalf("valid direction rates were not retained: %#v", item)
	}
	if counts["process_io_counter_reset"] != 1 || counts["disk_io_counter_reset"] != 1 {
		t.Fatalf("reset warnings: %#v", counts)
	}
}
func TestCompareKeepsDiskOnlyCountersSeparateFromProcessIO(t *testing.T) {
	start := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	previous := sampleWithIO(5, start, 0, 0, 10, 20, false, true)
	current := sampleWithIO(5, start, 0, 0, 110, 220, false, true)
	item := ProcessActivity{}
	applyIOCounterActivity(&item, previous, current, 2, map[string]int{})
	if item.IOCounterScope != "disk_io" || item.ProcessIOReadBytesPerSecond != nil ||
		item.DiskIOReadBytesPerSecond == nil || *item.DiskIOReadBytesPerSecond != 50 {
		t.Fatalf("disk-only scope changed: %#v", item)
	}
}
func TestCompareComputesCPUAndRSSDeltas(t *testing.T) {
	start := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	firstAt := start.Add(time.Minute)
	before := snapshotAt(firstAt, sample(10, "worker", start, 1024, 1, 0.5))
	after := snapshotAt(firstAt.Add(time.Second), sample(10, "worker", start, 2048, 1.5, 0.5))
	report := compare(before, after, time.Second, 4, 25)
	item := lookup(report, 10, StateObserved)
	if item == nil || item.CPUPercentTotalCapacity == nil ||
		math.Abs(*item.CPUPercentTotalCapacity-12.5) > 0.0001 {
		t.Fatalf("unexpected CPU activity: %#v", item)
	}
	if item.RSSDeltaBytes == nil || *item.RSSDeltaBytes != 1024 {
		t.Fatalf("RSS delta = %v, want 1024", item.RSSDeltaBytes)
	}
	if report.CollectionStatus != CollectionOK {
		t.Fatalf("status = %q, warnings = %#v", report.CollectionStatus, report.Warnings)
	}
}

func TestCompareSplitsReusedPIDAndMarksNewAndFinished(t *testing.T) {
	startA := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	startB := startA.Add(time.Hour)
	firstAt := startA.Add(2 * time.Hour)
	before := snapshotAt(firstAt,
		sample(1, "stable", startA, 100, 1, 1),
		sample(2, "old", startA, 200, 2, 2),
	)
	after := snapshotAt(firstAt.Add(2*time.Second),
		sample(1, "stable", startA, 110, 1.1, 1.1),
		sample(2, "replacement", startB, 300, 0.1, 0.1),
		sample(3, "new", startB, 400, 0.1, 0.1),
	)
	report := compare(before, after, 2*time.Second, 4, 25)
	if report.PIDReuseCount != 1 || report.StartedProcessCount != 2 || report.FinishedProcessCount != 1 {
		t.Fatalf("identity counts: reused=%d started=%d finished=%d", report.PIDReuseCount, report.StartedProcessCount, report.FinishedProcessCount)
	}
	if lookup(report, 2, StateFinished) == nil || lookup(report, 2, StateStarted) == nil || lookup(report, 3, StateStarted) == nil {
		t.Fatalf("reused/new process states missing: %#v", report.Processes)
	}
}

func TestCompareRejectsResetAndImpossibleCPUCounters(t *testing.T) {
	start := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	firstAt := start.Add(time.Minute)
	before := snapshotAt(firstAt, sample(5, "reset", start, 1024, 2, 1), sample(6, "impossible", start, 1024, 0, 0))
	after := snapshotAt(firstAt.Add(time.Second), sample(5, "reset", start, 1024, 1, 1), sample(6, "impossible", start, 1024, 8, 0))
	report := compare(before, after, time.Second, 4, 25)
	if lookup(report, 5, StateObserved).CPUPercentTotalCapacity != nil || lookup(report, 6, StateObserved).CPUPercentTotalCapacity != nil {
		t.Fatal("invalid CPU counter produced a rate")
	}
	got := map[string]bool{}
	for _, item := range report.Warnings {
		got[item.Code] = true
	}
	if !got["cpu_counter_reset"] || !got["cpu_delta_out_of_range"] {
		t.Fatalf("missing warnings: %#v", report.Warnings)
	}
	if report.CollectionStatus != CollectionPartial {
		t.Fatalf("status = %q, want partial", report.CollectionStatus)
	}
}

func TestCompareDisclosesLimitAndSignedRSS(t *testing.T) {
	start := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	firstAt := start.Add(time.Minute)
	before := snapshotAt(firstAt, sample(1, "one", start, 200, 1, 0), sample(2, "two", start, 100, 1, 0))
	after := snapshotAt(firstAt.Add(time.Second), sample(1, "one", start, 100, 1.1, 0), sample(2, "two", start, 200, 1.2, 0))
	report := compare(before, after, time.Second, 4, 1)
	if len(report.Processes) != 1 || !report.Truncated || report.CollectionStatus != CollectionPartial {
		t.Fatalf("limit was not disclosed: %#v", report)
	}
	delta, ok := rssDelta(100, 200)
	if !ok || delta != -100 {
		t.Fatalf("negative RSS delta = %d, ok=%v", delta, ok)
	}
}

func TestRSSDeltaRejectsOverflow(t *testing.T) {
	if _, ok := rssDelta(uint64(1<<63), 0); ok {
		t.Fatal("positive overflow accepted")
	}
	minimum, ok := rssDelta(0, uint64(1<<63))
	if !ok || minimum != -1<<63 {
		t.Fatalf("minimum delta = %d, ok=%v", minimum, ok)
	}
}
