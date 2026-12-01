package processinventory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

type fakeSource struct {
	processes []Process
	err       error
}

func (s fakeSource) Processes(context.Context) ([]Process, error) {
	return s.processes, s.err
}

type fakeProcess struct {
	pid     int32
	name    string
	status  []string
	rss     uint64
	virtual uint64
	threads int32
	user    float64
	kernel  float64
	errs    map[string]error
}

func (p fakeProcess) PID() int32 { return p.pid }
func (p fakeProcess) Name(context.Context) (string, error) {
	return p.name, p.errs["name"]
}
func (p fakeProcess) Status(context.Context) ([]string, error) {
	return p.status, p.errs["status"]
}
func (p fakeProcess) Memory(context.Context) (uint64, uint64, error) {
	return p.rss, p.virtual, p.errs["memory"]
}
func (p fakeProcess) Threads(context.Context) (int32, error) {
	return p.threads, p.errs["threads"]
}
func (p fakeProcess) CPUTimes(context.Context) (float64, float64, error) {
	return p.user, p.kernel, p.errs["cpu"]
}

func validProcess(pid int32, name string, rss uint64) fakeProcess {
	return fakeProcess{
		pid: pid, name: name, status: []string{"R"}, rss: rss,
		virtual: rss * 2, threads: 4, user: 12.5, kernel: 3.25,
	}
}

func TestCollectSortsByResidentMemoryAndAppliesLimit(t *testing.T) {
	report := Collect(context.Background(), fakeSource{processes: []Process{
		validProcess(30, "small", 100),
		validProcess(20, "large", 900),
		validProcess(10, "same-size-lower-pid", 900),
	}}, 2)

	if report.CollectionStatus != CollectionPartial {
		t.Fatalf("status = %q, want partial because results were limited", report.CollectionStatus)
	}
	if report.TotalProcesses != 3 || report.InspectedCount != 3 || report.ReturnedCount != 2 {
		t.Fatalf("unexpected counts: total=%d inspected=%d returned=%d",
			report.TotalProcesses, report.InspectedCount, report.ReturnedCount)
	}
	if !report.Truncated || report.MutationsApplied {
		t.Fatalf("truncated=%v mutations_applied=%v", report.Truncated, report.MutationsApplied)
	}
	if got := []int32{report.Processes[0].PID, report.Processes[1].PID}; got[0] != 10 || got[1] != 20 {
		t.Fatalf("PIDs sorted by RSS/PID = %v, want [10 20]", got)
	}
	if report.Processes[0].CPUUserSeconds == nil || *report.Processes[0].CPUUserSeconds != 12.5 {
		t.Fatalf("cumulative CPU user time not preserved: %#v", report.Processes[0].CPUUserSeconds)
	}
	if report.Processes[0].CPUSystemSeconds == nil || *report.Processes[0].CPUSystemSeconds != 3.25 {
		t.Fatalf("cumulative CPU system time not preserved: %#v", report.Processes[0].CPUSystemSeconds)
	}
	if report.Processes[0].State != "ejecutando" {
		t.Fatalf("state = %q, want ejecutando", report.Processes[0].State)
	}
}

func TestCollectCancellationProducesPartialReport(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	report := Collect(ctx, fakeSource{processes: []Process{
		validProcess(12, "worker", 256),
	}}, 10)
	if report.CollectionStatus != CollectionPartial {
		t.Fatalf("status = %q, want partial", report.CollectionStatus)
	}
	if len(report.Processes) != 1 || report.Processes[0].Name != "desconocido" {
		t.Fatalf("cancelled snapshot exposed process details: %#v", report.Processes)
	}
	if len(report.Warnings) != 1 || report.Warnings[0].Code != "collection_interrupted" {
		t.Fatalf("cancelled snapshot warnings = %#v", report.Warnings)
	}
}

func TestCollectAggregatesFieldFailuresWithoutLeakingRawErrors(t *testing.T) {
	process := validProcess(42, "worker\nname", 512)
	process.errs = map[string]error{
		"status":  errors.New("private raw error with /Users/alice/secret"),
		"memory":  errors.New("private memory path"),
		"threads": errors.New("private thread error"),
	}
	report := Collect(context.Background(), fakeSource{processes: []Process{process}}, 10)

	if report.CollectionStatus != CollectionPartial {
		t.Fatalf("status = %q, want partial", report.CollectionStatus)
	}
	if report.Processes[0].Name != "workername" {
		t.Fatalf("unsafe process name = %q", report.Processes[0].Name)
	}
	output := fmt.Sprintf("%+v", report)
	for _, forbidden := range []string{"private raw error", "/Users/alice", "private memory path", "private thread error"} {
		if strings.Contains(output, forbidden) {
			t.Fatalf("report leaked %q: %s", forbidden, output)
		}
	}
	if len(report.Warnings) != 3 {
		t.Fatalf("warnings = %#v, want three aggregated field warnings", report.Warnings)
	}
	for _, warning := range report.Warnings {
		if warning.Count != 1 || warning.Message == "" {
			t.Fatalf("invalid warning: %#v", warning)
		}
	}
}

func TestCollectRejectsInvalidLimitAndUnavailableSource(t *testing.T) {
	for _, limit := range []int{0, -1, MaxLimit + 1} {
		report := Collect(context.Background(), fakeSource{}, limit)
		if report.CollectionStatus != CollectionUnavailable || len(report.Warnings) != 1 ||
			report.Warnings[0].Code != "invalid_limit" {
			t.Fatalf("limit %d produced unexpected report: %#v", limit, report)
		}
	}
	report := Collect(context.Background(), fakeSource{err: errors.New("secret source path")}, DefaultLimit)
	if report.CollectionStatus != CollectionUnavailable || len(report.Warnings) != 1 ||
		report.Warnings[0].Code != "process_enumeration_failed" {
		t.Fatalf("source error produced unexpected report: %#v", report)
	}
	if strings.Contains(fmt.Sprintf("%+v", report), "secret source path") {
		t.Fatal("source error leaked into the report")
	}
}

func TestCollectCapsProcessInspection(t *testing.T) {
	processes := make([]Process, MaxProcessesToInspect+1)
	for i := range processes {
		processes[i] = validProcess(int32(i+1), "fixture", uint64(i))
	}
	report := Collect(context.Background(), fakeSource{processes: processes}, MaxLimit)
	if report.TotalProcesses != MaxProcessesToInspect+1 {
		t.Fatalf("total processes = %d", report.TotalProcesses)
	}
	if report.InspectedCount != MaxProcessesToInspect {
		t.Fatalf("inspected = %d, want %d", report.InspectedCount, MaxProcessesToInspect)
	}
	if !report.Truncated || report.CollectionStatus != CollectionPartial {
		t.Fatalf("report did not disclose scan cap: truncated=%v status=%q",
			report.Truncated, report.CollectionStatus)
	}
}

func TestProcessStateMapsGopsutilStates(t *testing.T) {
	cases := map[string]string{
		"running":  "ejecutando",
		"blocked":  "bloqueado",
		"idle":     "inactivo",
		"lock":     "esperando bloqueo",
		"sleep":    "en espera",
		"stop":     "detenido",
		"wait":     "en espera",
		"zombie":   "zombie",
		"daemon":   "demonio",
		"detached": "separado",
		"system":   "sistema",
		"orphan":   "huérfano",
		"R":        "ejecutando",
		"D":        "espera no interrumpible",
		"S":        "en espera",
		"T":        "detenido",
		"Z":        "zombie",
	}
	for input, expected := range cases {
		if got := processState([]string{input}); got != expected {
			t.Errorf("processState(%q) = %q, want %q", input, got, expected)
		}
	}
	if got := processState([]string{"new-state"}); got != "desconocido" {
		t.Fatalf("unknown process state = %q", got)
	}
}

func TestProcessStateSanitizesUnknownAndBoundsText(t *testing.T) {
	if got := safeText(strings.Repeat("x", 200), 128); len([]rune(got)) != 128 {
		t.Fatalf("sanitized name rune length = %d", len([]rune(got)))
	}
	if got := safeText("  app\x00\nname  ", 128); got != "appname" {
		t.Fatalf("sanitized process name = %q", got)
	}
	if got := safeText("app\u202Ename", 128); got != "appname" {
		t.Fatalf("bidirectional formatting character was not removed: %q", got)
	}
}

func TestProcessInfoJSONUsesCPUUserAndSystemNames(t *testing.T) {
	user := 12.5
	system := 3.25
	raw, err := json.Marshal(ProcessInfo{
		CPUUserSeconds:   &user,
		CPUSystemSeconds: &system,
	})
	if err != nil {
		t.Fatalf("marshal process info: %v", err)
	}
	output := string(raw)
	if !strings.Contains(output, `"cpu_user_seconds":12.5`) {
		t.Fatalf("JSON is missing CPU user seconds: %s", output)
	}
	if !strings.Contains(output, `"cpu_system_seconds":3.25`) {
		t.Fatalf("JSON is missing CPU system seconds: %s", output)
	}
	if strings.Contains(output, "cpu_kernel_seconds") {
		t.Fatalf("JSON exposes obsolete CPU kernel field: %s", output)
	}
}

type truncatedFakeSource struct {
	fakeSource
}

func (s truncatedFakeSource) ProcessesWithStatus(ctx context.Context) ([]Process, bool, error) {
	processes, err := s.Processes(ctx)
	return processes, true, err
}

func TestCollectDisclosesNativeSourceEnumerationLimit(t *testing.T) {
	source := truncatedFakeSource{fakeSource: fakeSource{
		processes: []Process{validProcess(10, "worker", 512)},
	}}
	report := Collect(context.Background(), source, 10)
	if !report.Truncated || report.CollectionStatus != CollectionPartial {
		t.Fatalf("native enumeration cap was not exposed: truncated=%v status=%q",
			report.Truncated, report.CollectionStatus)
	}
	if len(report.Warnings) != 1 || report.Warnings[0].Code != "process_enumeration_limit_reached" {
		t.Fatalf("native enumeration cap warning = %#v", report.Warnings)
	}
}
