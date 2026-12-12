package systemactivity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
)

type sequenceSource struct {
	snapshots []Snapshot
	errors    []error
	calls     int
}

func (source *sequenceSource) Capture(context.Context) (Snapshot, error) {
	index := source.calls
	source.calls++
	if index >= len(source.snapshots) {
		return Snapshot{}, errors.New("unexpected capture")
	}
	var err error
	if index < len(source.errors) {
		err = source.errors[index]
	}
	return source.snapshots[index], err
}

func testSnapshot(at time.Time, cpu *CPUCounters) Snapshot {
	return Snapshot{
		CapturedAt:           at,
		CPU:                  cpu,
		Memory:               &MemoryCounters{TotalBytes: 1000, AvailableBytes: 400, UsedBytes: 600, UsedPercent: 60},
		Swap:                 &SwapCounters{TotalBytes: 200, FreeBytes: 150, UsedBytes: 50, UsedPercent: 25},
		MemoryPressureStatus: MemoryPressureUnsupported,
		Disks:                []DiskCounters{{Name: "disk0", ReadBytes: 1000, WriteBytes: 2000, ReadOperations: 10, WriteOperations: 20, ReadTimeMilliseconds: 10, WriteTimeMilliseconds: 20}},
		NetworkInterfaces:    []NetworkCounters{{Name: "eth0", BytesReceived: 10000, BytesSent: 5000, PacketsReceived: 100, PacketsSent: 50}},
		Warnings:             []Warning{},
	}
}

func noWait(context.Context, time.Duration) error { return nil }

func TestCollectComputesHostRatesFromActualElapsedTime(t *testing.T) {
	start := time.Unix(100, 0)
	first := testSnapshot(start, &CPUCounters{User: 100, System: 100, Idle: 800})
	second := testSnapshot(start.Add(2*time.Second), &CPUCounters{User: 110, System: 110, Idle: 880})
	second.Memory.AvailableBytes = 350
	second.Memory.UsedBytes = 650
	second.Memory.UsedPercent = 65
	second.Swap.FreeBytes = 140
	second.Swap.UsedBytes = 60
	second.Swap.UsedPercent = 30
	second.Disks[0].ReadBytes = 5000
	second.Disks[0].WriteBytes = 6000
	second.Disks[0].ReadOperations = 14
	second.Disks[0].WriteOperations = 26
	second.Disks[0].ReadTimeMilliseconds = 24
	second.Disks[0].WriteTimeMilliseconds = 44
	second.NetworkInterfaces[0].BytesReceived = 14000
	second.NetworkInterfaces[0].BytesSent = 6000
	second.NetworkInterfaces[0].PacketsReceived = 110
	second.NetworkInterfaces[0].PacketsSent = 52

	source := &sequenceSource{snapshots: []Snapshot{first, second}}
	report := collectWithWait(context.Background(), source, 2*time.Second, noWait)

	if report.CollectionStatus != CollectionOK {
		t.Fatalf("status = %q, warnings=%#v", report.CollectionStatus, report.Warnings)
	}
	if math.Abs(report.ElapsedSeconds-2) > 0.0001 {
		t.Fatalf("elapsed = %f, want 2", report.ElapsedSeconds)
	}
	if report.CPU.UtilizationPercent == nil || math.Abs(*report.CPU.UtilizationPercent-20) > 0.0001 {
		t.Fatalf("CPU utilization = %#v, want 20", report.CPU.UtilizationPercent)
	}
	if report.CPU.UserPercent == nil || math.Abs(*report.CPU.UserPercent-10) > 0.0001 {
		t.Fatalf("CPU user = %#v, want 10", report.CPU.UserPercent)
	}
	if report.CPU.SystemPercent == nil || math.Abs(*report.CPU.SystemPercent-10) > 0.0001 {
		t.Fatalf("CPU system = %#v, want 10", report.CPU.SystemPercent)
	}
	if report.Memory.AvailableDeltaBytes == nil || *report.Memory.AvailableDeltaBytes != -50 {
		t.Fatalf("available memory delta = %#v, want -50", report.Memory.AvailableDeltaBytes)
	}
	if report.Memory.UsedDeltaBytes == nil || *report.Memory.UsedDeltaBytes != 50 {
		t.Fatalf("used memory delta = %#v, want 50", report.Memory.UsedDeltaBytes)
	}
	if report.Swap.UsedDeltaBytes == nil || *report.Swap.UsedDeltaBytes != 10 {
		t.Fatalf("swap used delta = %#v, want 10", report.Swap.UsedDeltaBytes)
	}
	if len(report.Disks) != 1 || report.Disks[0].ReadBytesPerSecond == nil || *report.Disks[0].ReadBytesPerSecond != 2000 {
		t.Fatalf("disk read rate = %#v", report.Disks)
	}
	if report.Disks[0].WriteBytesPerSecond == nil || *report.Disks[0].WriteBytesPerSecond != 2000 {
		t.Fatalf("disk write rate = %#v", report.Disks[0])
	}
	if len(report.NetworkInterfaces) != 1 || report.NetworkInterfaces[0].ReceiveBytesPerSecond == nil || *report.NetworkInterfaces[0].ReceiveBytesPerSecond != 2000 {
		t.Fatalf("network receive rate = %#v", report.NetworkInterfaces)
	}
	if report.NetworkInterfaces[0].SendBytesPerSecond == nil || *report.NetworkInterfaces[0].SendBytesPerSecond != 500 {
		t.Fatalf("network send rate = %#v", report.NetworkInterfaces[0].SendBytesPerSecond)
	}
	if report.MutationsApplied {
		t.Fatal("read-only activity report must not apply mutations")
	}
}

func TestCollectComputesAverageDiskTimePerOperationInMilliseconds(t *testing.T) {
	start := time.Unix(250, 0)
	first := testSnapshot(start, &CPUCounters{User: 100, System: 100, Idle: 800})
	second := testSnapshot(start.Add(2*time.Second), &CPUCounters{User: 110, System: 110, Idle: 880})
	second.Disks[0].ReadOperations = 14
	second.Disks[0].WriteOperations = 26
	second.Disks[0].ReadTimeMilliseconds = 24
	second.Disks[0].WriteTimeMilliseconds = 44
	report := collectWithWait(context.Background(), &sequenceSource{snapshots: []Snapshot{first, second}}, 2*time.Second, noWait)

	if len(report.Disks) != 1 {
		t.Fatalf("disk rows = %d, want 1", len(report.Disks))
	}
	if got := report.Disks[0].ReadTimeMSPerOperation; got == nil || math.Abs(*got-3.5) > 0.0001 {
		t.Fatalf("read time per operation = %#v, want 3.5 ms", got)
	}
	if got := report.Disks[0].WriteTimeMSPerOperation; got == nil || math.Abs(*got-4) > 0.0001 {
		t.Fatalf("write time per operation = %#v, want 4 ms", got)
	}
}

func TestCollectKeepsWriteTimingWhenReadTimeCounterResets(t *testing.T) {
	start := time.Unix(275, 0)
	first := testSnapshot(start, &CPUCounters{User: 100, System: 100, Idle: 800})
	second := testSnapshot(start.Add(2*time.Second), &CPUCounters{User: 110, System: 110, Idle: 880})
	second.Disks[0].ReadOperations = 14
	second.Disks[0].WriteOperations = 24
	second.Disks[0].ReadTimeMilliseconds = 2
	second.Disks[0].WriteTimeMilliseconds = 32
	report := collectWithWait(context.Background(), &sequenceSource{snapshots: []Snapshot{first, second}}, 2*time.Second, noWait)

	if report.Disks[0].ReadTimeMSPerOperation != nil {
		t.Fatalf("reset read-time counter produced a mean: %#v", report.Disks[0].ReadTimeMSPerOperation)
	}
	if got := report.Disks[0].WriteTimeMSPerOperation; got == nil || math.Abs(*got-3) > 0.0001 {
		t.Fatalf("valid write timing was discarded: %#v, want 3 ms", got)
	}
	if !hasWarning(report.Warnings, "disk_read_time_counter_reset") {
		t.Fatalf("missing read-time reset warning: %#v", report.Warnings)
	}
}

func TestCollectKeepsStatusOKWhenDiskTimeIsBelowMillisecondResolution(t *testing.T) {
	start := time.Unix(295, 0)
	first := testSnapshot(start, &CPUCounters{User: 100, System: 100, Idle: 800})
	second := testSnapshot(start.Add(2*time.Second), &CPUCounters{User: 110, System: 110, Idle: 880})
	second.Disks[0].ReadOperations = 12
	second.Disks[0].WriteOperations = 23
	// The integer millisecond counters did not advance during these fast ops.
	report := collectWithWait(context.Background(), &sequenceSource{snapshots: []Snapshot{first, second}}, 2*time.Second, noWait)

	if report.Disks[0].ReadTimeMSPerOperation != nil || report.Disks[0].WriteTimeMSPerOperation != nil {
		t.Fatalf("sub-millisecond operation was reported as a zero-duration mean: %#v", report.Disks[0])
	}
	if report.CollectionStatus != CollectionOK {
		t.Fatalf("resolution limit degraded an otherwise valid collection: %q (%#v)", report.CollectionStatus, report.Warnings)
	}
}

func TestCollectOmitsAverageWhenNoDiskOperationsCompleted(t *testing.T) {
	start := time.Unix(290, 0)
	first := testSnapshot(start, &CPUCounters{User: 100, System: 100, Idle: 800})
	second := testSnapshot(start.Add(2*time.Second), &CPUCounters{User: 110, System: 110, Idle: 880})
	second.Disks[0].ReadTimeMilliseconds = 20
	second.Disks[0].WriteTimeMilliseconds = 30
	report := collectWithWait(context.Background(), &sequenceSource{snapshots: []Snapshot{first, second}}, 2*time.Second, noWait)

	if report.Disks[0].ReadTimeMSPerOperation != nil || report.Disks[0].WriteTimeMSPerOperation != nil {
		t.Fatalf("average time was published without completed operations: %#v", report.Disks[0])
	}
}

func TestCollectKeepsValidDirectionWhenDiskCounterResets(t *testing.T) {
	start := time.Unix(200, 0)
	first := testSnapshot(start, &CPUCounters{User: 100, System: 100, Idle: 800})
	second := testSnapshot(start.Add(2*time.Second), &CPUCounters{User: 110, System: 110, Idle: 880})
	second.Disks[0].ReadBytes = 50
	second.Disks[0].WriteBytes = 6000
	source := &sequenceSource{snapshots: []Snapshot{first, second}}

	report := collectWithWait(context.Background(), source, 2*time.Second, noWait)
	if report.CollectionStatus != CollectionPartial {
		t.Fatalf("status = %q, want partial", report.CollectionStatus)
	}
	if len(report.Disks) != 1 {
		t.Fatalf("disk rows = %d, want 1", len(report.Disks))
	}
	if report.Disks[0].ReadBytesPerSecond != nil {
		t.Fatal("decreasing read counter must not produce a rate")
	}
	if report.Disks[0].WriteBytesPerSecond == nil || *report.Disks[0].WriteBytesPerSecond != 2000 {
		t.Fatalf("valid write rate was discarded: %#v", report.Disks[0].WriteBytesPerSecond)
	}
	if !hasWarning(report.Warnings, "disk_read_counter_reset") {
		t.Fatalf("missing reset warning: %#v", report.Warnings)
	}
}

func TestCollectRejectsDecreasingCPUTimeWithoutDiscardingMemory(t *testing.T) {
	start := time.Unix(300, 0)
	first := testSnapshot(start, &CPUCounters{User: 100, System: 100, Idle: 800})
	second := testSnapshot(start.Add(2*time.Second), &CPUCounters{User: 90, System: 110, Idle: 880})
	source := &sequenceSource{snapshots: []Snapshot{first, second}}

	report := collectWithWait(context.Background(), source, 2*time.Second, noWait)
	if report.CPU.Available || report.CPU.UtilizationPercent != nil {
		t.Fatalf("invalid CPU counters produced a metric: %#v", report.CPU)
	}
	if !report.Memory.Available {
		t.Fatal("valid memory snapshot should be preserved")
	}
	if !hasWarning(report.Warnings, "cpu_counter_reset") {
		t.Fatalf("missing CPU reset warning: %#v", report.Warnings)
	}
	if report.CollectionStatus != CollectionPartial {
		t.Fatalf("status = %q, want partial", report.CollectionStatus)
	}
}

func TestCollectDoesNotRetainStaleMemoryWhenLatestSnapshotIsUnavailable(t *testing.T) {
	start := time.Unix(450, 0)
	first := testSnapshot(start, &CPUCounters{User: 100, System: 100, Idle: 800})
	second := testSnapshot(start.Add(2*time.Second), &CPUCounters{User: 110, System: 110, Idle: 880})
	second.Memory = nil
	second.Swap = nil
	source := &sequenceSource{snapshots: []Snapshot{first, second}}

	report := collectWithWait(context.Background(), source, 2*time.Second, noWait)
	if report.Memory.Available || report.Swap.Available {
		t.Fatalf("stale memory snapshot was exposed as current: memory=%#v swap=%#v", report.Memory, report.Swap)
	}
	if report.Memory.AvailableDeltaBytes != nil || report.Swap.UsedDeltaBytes != nil {
		t.Fatalf("deltas should be unavailable without both samples: memory=%#v swap=%#v", report.Memory, report.Swap)
	}
	if report.CollectionStatus != CollectionPartial {
		t.Fatalf("status = %q, want partial", report.CollectionStatus)
	}
}

func TestCollectDoesNotInferRatesForNewNetworkInterface(t *testing.T) {
	start := time.Unix(400, 0)
	first := testSnapshot(start, &CPUCounters{User: 100, System: 100, Idle: 800})
	second := testSnapshot(start.Add(2*time.Second), &CPUCounters{User: 110, System: 110, Idle: 880})
	second.NetworkInterfaces = append(second.NetworkInterfaces, NetworkCounters{
		Name: "vpn0", BytesReceived: 900, BytesSent: 800,
	})
	source := &sequenceSource{snapshots: []Snapshot{first, second}}

	report := collectWithWait(context.Background(), source, 2*time.Second, noWait)
	var vpn *NetworkActivity
	for index := range report.NetworkInterfaces {
		if report.NetworkInterfaces[index].Name == "vpn0" {
			vpn = &report.NetworkInterfaces[index]
		}
	}
	if vpn == nil || vpn.BaselineAvailable || vpn.ReceiveBytesPerSecond != nil || vpn.SendBytesPerSecond != nil {
		t.Fatalf("new interface received inferred rates: %#v", vpn)
	}
	if !hasWarning(report.Warnings, "network_baseline_unavailable") {
		t.Fatalf("missing new-interface warning: %#v", report.Warnings)
	}
}

func TestCollectPreservesFirstSnapshotWhenIntervalIsCancelled(t *testing.T) {
	first := testSnapshot(time.Unix(500, 0), &CPUCounters{User: 100, System: 100, Idle: 800})
	source := &sequenceSource{snapshots: []Snapshot{first}}
	report := collectWithWait(context.Background(), source, 2*time.Second, func(context.Context, time.Duration) error {
		return context.Canceled
	})
	if report.CollectionStatus != CollectionPartial {
		t.Fatalf("status = %q, want partial", report.CollectionStatus)
	}
	if !report.Memory.Available {
		t.Fatal("first memory snapshot should remain visible after cancellation")
	}
	if report.CPU.Available {
		t.Fatal("a single CPU snapshot must not be presented as utilization")
	}
	if source.calls != 1 {
		t.Fatalf("source captures = %d, want 1", source.calls)
	}
	if !hasWarning(report.Warnings, "collection_interrupted") {
		t.Fatalf("missing interruption warning: %#v", report.Warnings)
	}
}

func TestCollectBoundsOutputAndSortsDeviceNames(t *testing.T) {
	start := time.Unix(600, 0)
	first := testSnapshot(start, &CPUCounters{User: 100, System: 100, Idle: 800})
	second := testSnapshot(start.Add(2*time.Second), &CPUCounters{User: 110, System: 110, Idle: 880})
	second.Disks = make([]DiskCounters, 0, MaxDiskDevices+2)
	for index := MaxDiskDevices + 1; index >= 0; index-- {
		second.Disks = append(second.Disks, DiskCounters{Name: string(rune('a' + index)), ReadBytes: uint64(index + 100), WriteBytes: uint64(index + 200)})
	}
	second.NetworkInterfaces = make([]NetworkCounters, 0, MaxNetworkInterfaces+1)
	for index := MaxNetworkInterfaces; index >= 0; index-- {
		second.NetworkInterfaces = append(second.NetworkInterfaces, NetworkCounters{Name: fmt.Sprintf("if-%02d", index)})
	}
	source := &sequenceSource{snapshots: []Snapshot{first, second}}
	report := collectWithWait(context.Background(), source, 2*time.Second, noWait)

	if len(report.Disks) != MaxDiskDevices || len(report.NetworkInterfaces) != MaxNetworkInterfaces {
		t.Fatalf("unbounded rows: disks=%d interfaces=%d", len(report.Disks), len(report.NetworkInterfaces))
	}
	for index := 1; index < len(report.Disks); index++ {
		if report.Disks[index-1].Name > report.Disks[index].Name {
			t.Fatal("disk rows are not sorted")
		}
	}
	for index := 1; index < len(report.NetworkInterfaces); index++ {
		if report.NetworkInterfaces[index-1].Name > report.NetworkInterfaces[index].Name {
			t.Fatal("network rows are not sorted")
		}
	}
	if !hasWarning(report.Warnings, "disk_device_limit") || !hasWarning(report.Warnings, "network_interface_limit") {
		t.Fatalf("missing output limit warnings: %#v", report.Warnings)
	}
}

func TestCollectRejectsInvalidIntervalAndNonFiniteMetrics(t *testing.T) {
	if report := Collect(context.Background(), &sequenceSource{}, 500*time.Millisecond); report.CollectionStatus != CollectionUnavailable {
		t.Fatalf("invalid interval status = %q", report.CollectionStatus)
	}
	start := time.Unix(700, 0)
	first := testSnapshot(start, &CPUCounters{User: 100, System: 100, Idle: 800})
	second := testSnapshot(start.Add(2*time.Second), &CPUCounters{User: 110, System: 110, Idle: 880})
	second.Memory.UsedPercent = math.NaN()
	report := collectWithWait(context.Background(), &sequenceSource{snapshots: []Snapshot{first, second}}, 2*time.Second, noWait)
	if report.Memory.UsedPercent != nil {
		t.Fatalf("NaN memory percent was serialized: %#v", report.Memory.UsedPercent)
	}
	if !hasWarning(report.Warnings, "memory_percentage_invalid") {
		t.Fatalf("missing non-finite warning: %#v", report.Warnings)
	}
}

func TestCollectComputesLinuxMemoryPressureFromRealSampleInterval(t *testing.T) {
	start := time.Unix(900, 0)
	first := testSnapshot(start, &CPUCounters{User: 100, System: 100, Idle: 800})
	second := testSnapshot(start.Add(2*time.Second), &CPUCounters{User: 110, System: 110, Idle: 880})
	first.MemoryPressureStatus = MemoryPressureAvailable
	second.MemoryPressureStatus = MemoryPressureAvailable
	first.MemoryPressure = &MemoryPressureCounters{
		Source: "linux-proc-pressure-memory",
		Some:   PressureStallCounters{Avg10Percent: 1.5, Avg60Percent: 0.5, Avg300Percent: 0.25, TotalStallMicroseconds: 1_000_000},
		Full:   &PressureStallCounters{Avg10Percent: 0.25, Avg60Percent: 0.1, Avg300Percent: 0.05, TotalStallMicroseconds: 100_000},
	}
	second.MemoryPressure = &MemoryPressureCounters{
		Source: "linux-proc-pressure-memory",
		Some:   PressureStallCounters{Avg10Percent: 2.5, Avg60Percent: 1.5, Avg300Percent: 0.75, TotalStallMicroseconds: 2_000_000},
		Full:   &PressureStallCounters{Avg10Percent: 0.5, Avg60Percent: 0.2, Avg300Percent: 0.1, TotalStallMicroseconds: 300_000},
	}
	report := collectWithWait(context.Background(), &sequenceSource{snapshots: []Snapshot{first, second}}, 2*time.Second, noWait)
	pressure := report.MemoryPressure
	if pressure.Status != MemoryPressureAvailable || pressure.Some == nil || pressure.Full == nil {
		t.Fatalf("pressure report = %#v", pressure)
	}
	if pressure.Some.Avg10Percent == nil || *pressure.Some.Avg10Percent != 2.5 ||
		pressure.Some.StallDeltaMicroseconds == nil || *pressure.Some.StallDeltaMicroseconds != 1_000_000 ||
		pressure.Some.StallPercentOfInterval == nil || math.Abs(*pressure.Some.StallPercentOfInterval-50) > 0.0001 {
		t.Fatalf("some PSI = %#v", pressure.Some)
	}
	if pressure.Full.StallDeltaMicroseconds == nil || *pressure.Full.StallDeltaMicroseconds != 200_000 ||
		pressure.Full.StallPercentOfInterval == nil || math.Abs(*pressure.Full.StallPercentOfInterval-10) > 0.0001 {
		t.Fatalf("full PSI = %#v", pressure.Full)
	}
	if report.CollectionStatus != CollectionOK {
		t.Fatalf("optional PSI support should not degrade valid system collection: %q %#v", report.CollectionStatus, report.Warnings)
	}
}

func TestCollectDoesNotInferUnsupportedMemoryPressure(t *testing.T) {
	start := time.Unix(950, 0)
	first := testSnapshot(start, &CPUCounters{User: 100, System: 100, Idle: 800})
	second := testSnapshot(start.Add(2*time.Second), &CPUCounters{User: 110, System: 110, Idle: 880})
	first.MemoryPressureStatus = MemoryPressureUnsupported
	second.MemoryPressureStatus = MemoryPressureUnsupported
	report := collectWithWait(context.Background(), &sequenceSource{snapshots: []Snapshot{first, second}}, 2*time.Second, noWait)
	if report.MemoryPressure.Status != MemoryPressureUnsupported || report.MemoryPressure.Some != nil || report.MemoryPressure.Full != nil {
		t.Fatalf("unsupported pressure was inferred: %#v", report.MemoryPressure)
	}
	if report.CollectionStatus != CollectionOK {
		t.Fatalf("unsupported optional signal degraded core collection: %q", report.CollectionStatus)
	}
}

func TestCollectOmitsPressureDeltaWhenCountersReset(t *testing.T) {
	start := time.Unix(975, 0)
	first := testSnapshot(start, &CPUCounters{User: 100, System: 100, Idle: 800})
	second := testSnapshot(start.Add(2*time.Second), &CPUCounters{User: 110, System: 110, Idle: 880})
	first.MemoryPressureStatus = MemoryPressureAvailable
	second.MemoryPressureStatus = MemoryPressureAvailable
	first.MemoryPressure = &MemoryPressureCounters{Some:   PressureStallCounters{TotalStallMicroseconds: 2_000_000}}
	second.MemoryPressure = &MemoryPressureCounters{Some:   PressureStallCounters{TotalStallMicroseconds: 1_000}}
	report := collectWithWait(context.Background(), &sequenceSource{snapshots: []Snapshot{first, second}}, 2*time.Second, noWait)
	if report.MemoryPressure.Some == nil || report.MemoryPressure.Some.StallDeltaMicroseconds != nil {
		t.Fatalf("reset PSI counter produced a delta: %#v", report.MemoryPressure)
	}
	if !hasWarning(report.Warnings, "memory_pressure_counter_reset") {
		t.Fatalf("missing PSI reset warning: %#v", report.Warnings)
	}
}

func TestReportJSONUsesExplicitScopeAndNoNetworkAddresses(t *testing.T) {
	start := time.Unix(800, 0)
	first := testSnapshot(start, &CPUCounters{User: 100, System: 100, Idle: 800})
	second := testSnapshot(start.Add(2*time.Second), &CPUCounters{User: 110, System: 110, Idle: 880})
	second.Disks[0].ReadOperations++
	second.Disks[0].ReadTimeMilliseconds++
	report := collectWithWait(context.Background(), &sequenceSource{snapshots: []Snapshot{first, second}}, 2*time.Second, noWait)
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	if report.SchemaVersion != "1.2.0" {
		t.Fatalf("schema version = %q, want 1.2.0", report.SchemaVersion)
	}
	if report.DiskTimingNote == "" {
		t.Fatal("disk timing scope note is empty")
	}
	value := string(raw)
	for _, expected := range []string{"schema_version", "utilization_percent", "available_delta_bytes", "disk_counter_scope", "disk_timing_note", "read_time_ms_per_operation", "network_interfaces", "memory_pressure", "mutations_applied"} {
		if !strings.Contains(value, expected) {
			t.Errorf("JSON missing %q: %s", expected, value)
		}
	}
	for _, forbidden := range []string{"mac_address", "hardware_address", "ip_address", "serial_number"} {
		if strings.Contains(value, forbidden) {
			t.Errorf("JSON contains forbidden field %q: %s", forbidden, value)
		}
	}
}

func hasWarning(warnings []Warning, code string) bool {
	for _, warning := range warnings {
		if warning.Code == code {
			return true
		}
	}
	return false
}
