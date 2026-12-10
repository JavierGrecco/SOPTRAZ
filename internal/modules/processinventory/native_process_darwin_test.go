//go:build darwin

package processinventory

import (
	"context"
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
