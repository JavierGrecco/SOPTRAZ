//go:build darwin

package processinventory

import (
	"context"
	"errors"
	"math"
	"os"
	"testing"
	"time"
	"unsafe"
)

func TestDarwinProcInfoABIShapesMatchXNUHeaders(t *testing.T) {
	if got := unsafe.Sizeof(darwinProcBSDInfo{}); got != darwinBSDInfoSize {
		t.Fatalf("proc_bsdinfo size = %d, want %d", got, darwinBSDInfoSize)
	}
	if got := unsafe.Sizeof(darwinProcTaskInfo{}); got != darwinTaskInfoSize {
		t.Fatalf("proc_taskinfo size = %d, want %d", got, darwinTaskInfoSize)
	}
	if got := unsafe.Offsetof(darwinProcBSDInfo{}.Name); got != 64 {
		t.Fatalf("proc_bsdinfo name offset = %d, want 64", got)
	}
	if got := unsafe.Offsetof(darwinProcBSDInfo{}.StartSec); got != 120 {
		t.Fatalf("proc_bsdinfo start time offset = %d, want 120", got)
	}
	if got := unsafe.Offsetof(darwinProcTaskInfo{}.ThreadCount); got != 84 {
		t.Fatalf("proc_taskinfo thread count offset = %d, want 84", got)
	}
}

func TestNativeDarwinProcessSourceReadsCurrentProcessWithoutShell(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	processes, truncated, err := nativeProcesses(ctx)
	if err != nil {
		t.Fatalf("nativeProcesses() error = %v", err)
	}
	if truncated {
		t.Fatal("test host unexpectedly reached the native process enumeration cap")
	}

	var current Process
	for _, process := range processes {
		if process.PID() == int32(os.Getpid()) {
			current = process
			break
		}
	}
	if current == nil {
		t.Fatalf("current process PID %d was not enumerated", os.Getpid())
	}
	name, err := current.Name(ctx)
	if err != nil || name == "" {
		t.Fatalf("current process name = %q, error = %v", name, err)
	}
	status, err := current.Status(ctx)
	if err != nil || len(status) == 0 {
		t.Fatalf("current process status = %#v, error = %v", status, err)
	}
	rss, virtual, err := current.Memory(ctx)
	if err != nil {
		t.Fatalf("current process memory: %v", err)
	}
	if rss == 0 || virtual == 0 || virtual < rss {
		t.Fatalf("unexpected current process memory: rss=%d virtual=%d", rss, virtual)
	}
	threads, err := current.Threads(ctx)
	if err != nil || threads < 1 {
		t.Fatalf("current process thread count = %d, error = %v", threads, err)
	}
	user, system, err := current.CPUTimes(ctx)
	if err != nil || user < 0 || system < 0 {
		t.Fatalf("current process CPU times = (%f, %f), error = %v", user, system, err)
	}

	startProvider, ok := current.(interface {
		StartTime(context.Context) (time.Time, error)
	})
	if !ok {
		t.Fatal("native Darwin process does not expose its creation time")
	}
	startedAt, err := startProvider.StartTime(ctx)
	if err != nil || startedAt.IsZero() || startedAt.After(time.Now().Add(time.Second)) {
		t.Fatalf("current process start time = %v, error = %v", startedAt, err)
	}

	ioProvider, ok := current.(interface {
		IOCounters(context.Context) (IOCounters, error)
	})
	if !ok {
		t.Fatal("native Darwin process does not expose I/O counters")
	}
	ioCounters, err := ioProvider.IOCounters(ctx)
	if err != nil {
		t.Fatalf("current process I/O counters: %v", err)
	}
	if !ioCounters.DiskIOAvailable || ioCounters.ProcessIOAvailable {
		t.Fatalf("Darwin I/O scope = %#v, want disk-only counters", ioCounters)
	}

	cancelled, cancelRequest := context.WithCancel(ctx)
	cancelRequest()
	if _, err := ioProvider.IOCounters(cancelled); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled I/O request error = %v, want context.Canceled", err)
	}
}

func TestDarwinTicksToSecondsUsesSystemTimebaseFrequency(t *testing.T) {
	// PROC_PIDTASKINFO keeps system Mach ticks. On Apple Silicon, an x86_64
	// process under Rosetta may see mach_timebase_info() as 1/1 even though
	// the counters still use the native system timebase. hw.tbfrequency is
	// system-wide and is not virtualized by the process translation layer.
	cases := []struct {
		name           string
		ticks          uint64
		ticksPerSecond uint64
		wantSeconds    float64
	}{
		{
			name:           "Apple Silicon native",
			ticks:          47_028_061,
			ticksPerSecond: 24_000_000,
			wantSeconds:    47_028_061.0 / 24_000_000.0,
		},
		{
			name:           "Intel native",
			ticks:          1_500_000_000,
			ticksPerSecond: 1_000_000_000,
			wantSeconds:    1.5,
		},
		{
			name:           "Apple Silicon under Rosetta",
			ticks:          47_028_061,
			ticksPerSecond: 24_000_000,
			wantSeconds:    47_028_061.0 / 24_000_000.0,
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			got, err := darwinTicksToSeconds(testCase.ticks, testCase.ticksPerSecond)
			if err != nil {
				t.Fatalf("darwinTicksToSeconds() error = %v", err)
			}
			if math.Abs(got-testCase.wantSeconds) > 1e-9 {
				t.Fatalf("darwinTicksToSeconds() = %.12f, want %.12f", got, testCase.wantSeconds)
			}
		})
	}
}

func TestDarwinTicksToSecondsRejectsUnavailableSystemFrequency(t *testing.T) {
	if _, err := darwinTicksToSeconds(1, 0); err == nil {
		t.Fatal("zero ticks-per-second frequency must not produce a CPU time")
	}
}

func TestDarwinStatusNormalizationUsesXNUStateValues(t *testing.T) {
	cases := []struct {
		input uint32
		want  string
	}{
		{1, "idle"},    // SIDL
		{2, "running"}, // SRUN
		{3, "sleep"},   // SSLEEP
		{4, "stop"},    // SSTOP
		{5, "zombie"},  // SZOMB
		{99, "unknown"},
	}
	for _, testCase := range cases {
		if got := darwinStatusCode(testCase.input); got != testCase.want {
			t.Errorf("darwinStatusCode(%d) = %q, want %q", testCase.input, got, testCase.want)
		}
	}
}
