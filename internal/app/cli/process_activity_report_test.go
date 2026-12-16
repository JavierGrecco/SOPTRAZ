package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/processactivity"
)

func floatPointer(value float64) *float64 { return &value }
func uintPointer(value uint64) *uint64    { return &value }

func TestActivityIORatesKeepsOneSourceScope(t *testing.T) {
	cases := []struct {
		name   string
		item   processactivity.ProcessActivity
		read   string
		write  string
		source string
	}{
		{
			name: "disk counters take precedence",
			item: processactivity.ProcessActivity{
				DiskIOReadBytesPerSecond:     floatPointer(4096),
				DiskIOWriteBytesPerSecond:    floatPointer(1024),
				ProcessIOReadBytesPerSecond:  floatPointer(9000),
				ProcessIOWriteBytesPerSecond: floatPointer(8000),
			},
			read: "4.0 KiB/s", write: "1.0 KiB/s", source: "disco",
		},
		{
			name: "partial disk pair does not mix process counters",
			item: processactivity.ProcessActivity{
				DiskIOWriteBytesPerSecond:   floatPointer(1024),
				ProcessIOReadBytesPerSecond: floatPointer(9000),
			},
			read: "no disponible", write: "1.0 KiB/s", source: "disco",
		},
		{
			name: "process counters are the fallback",
			item: processactivity.ProcessActivity{
				ProcessIOReadBytesPerSecond:  floatPointer(2048),
				ProcessIOWriteBytesPerSecond: floatPointer(512),
			},
			read: "2.0 KiB/s", write: "512 B/s", source: "proceso",
		},
		{
			name: "no counter family available",
			item: processactivity.ProcessActivity{},
			read: "no disponible", write: "no disponible", source: "no disponible",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			read, write, source := activityIORates(testCase.item)
			if read != testCase.read || write != testCase.write || source != testCase.source {
				t.Fatalf("activityIORates() = (%q, %q, %q), want (%q, %q, %q)",
					read, write, source, testCase.read, testCase.write, testCase.source)
			}
		})
	}
}

func TestProcessActivityReportTextShowsScopeAndWarnings(t *testing.T) {
	report := processactivity.Report{
		CollectionStatus:         processactivity.CollectionPartial,
		RequestedIntervalSeconds: 2,
		ElapsedSeconds:           2.1,
		LogicalCPUCount:          8,
		FirstProcessCount:        2,
		SecondProcessCount:       2,
		ReturnedCount:            1,
		Limit:                    25,
		Processes: []processactivity.ProcessActivity{{
			PID:                       42,
			Name:                      "worker",
			IntervalState:             processactivity.StateObserved,
			CPUPercentTotalCapacity:   floatPointer(12.5),
			RSSBytes:                  uintPointer(2048),
			RSSDeltaBytes:             signedInt64Pointer(512),
			DiskIOReadBytesPerSecond:  floatPointer(4096),
			DiskIOWriteBytesPerSecond: floatPointer(512),
		}},
		Warnings: []processactivity.Warning{{
			Code: "disk_io_counter_reset", Count: 1, Message: "contador de disco reiniciado",
		}},
		GPUActivity: &processactivity.GPUActivityReport{
			CollectionStatus: "partial", MatchedClients: 1,
			Activities: []processactivity.GPUProcessActivity{{PID: 42, Name: "worker", Driver: "i915", Engine: "render", UtilizationPercent: 25, ClientCount: 1}},
			Warnings:   []processactivity.GPUActivityWarning{{Code: "engine_counter_missing", Count: 1, Message: "métrica incompleta"}}, ScopeNote: "muestra limitada",
		},
		PrivacyNotice: "privacidad",
		ScopeNote:     "solo lectura",
	}
	var output bytes.Buffer
	writeProcessActivityReportText(&output, report)
	got := output.String()
	for _, expected := range []string{
		"INFORME DE ACTIVIDAD DE PROCESOS",
		"CPU % TOTAL",
		"LECTURA/s",
		"ESCRITURA/s",
		"12.5%",
		"2.0 KiB",
		"+512 B",
		"4.0 KiB/s",
		"512 B/s",
		"disco",
		"observado en ambas",
		"disk_io_counter_reset",
		"Cambios aplicados: no",
		"ACTIVIDAD GPU POR PROCESO",
		"25.0%",
		"métrica incompleta",
	} {
		if !strings.Contains(got, expected) {
			t.Errorf("activity report output is missing %q: %s", expected, got)
		}
	}
}


func TestWindowsGPUActivityTextDoesNotReportMissingBusyTimeAsZero(t *testing.T) {
	report := &processactivity.GPUActivityReport{
		Source:              "windows_pdh_gpu_engine",
		CollectionStatus:    "ok",
		EnumeratedInstances: 1,
		ReturnedInstances:   1,
		Activities: []processactivity.GPUProcessActivity{{
			PID:                123,
			Name:               "renderer",
			AdapterID:          "LUID 00000001:0000002A · GPU 0",
			Driver:             "Windows PDH",
			Engine:             "3D",
			UtilizationPercent: 37.5,
			ClientCount:        1,
			BusyTimeAvailable:  false,
		}},
		Warnings:  []processactivity.GPUActivityWarning{},
		ScopeNote: "PDH no entrega tiempo ocupado absoluto en este contrato.",
	}
	var output bytes.Buffer
	writeGPUActivityReportText(&output, report)
	got := output.String()
	for _, expected := range []string{
		"Windows PDH GPU Engine",
		"instancias: 1/1",
		"LUID 00000001:0000002A",
		"37.5%",
		"ocupado: no disponible",
	} {
		if !strings.Contains(got, expected) {
			t.Errorf("Windows GPU text output is missing %q: %s", expected, got)
		}
	}
	if strings.Contains(got, "fdinfo:") || strings.Contains(got, "ocupado: 0.0 ms") {
		t.Fatalf("Windows output reported Linux coverage or fabricated busy time: %s", got)
	}
}

func signedInt64Pointer(value int64) *int64 { return &value }

func TestRunProcessActivityReportRejectsInvalidArguments(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{name: "missing interval", args: []string{"process-activity-report", "--interval"}},
		{name: "fractional interval", args: []string{"process-activity-report", "--interval", "1500ms"}},
		{name: "interval below range", args: []string{"process-activity-report", "--interval", "0s"}},
		{name: "interval above range", args: []string{"process-activity-report", "--interval", "31s"}},
		{name: "duplicate interval", args: []string{"process-activity-report", "--interval", "2s", "--interval", "3s"}},
		{name: "missing limit", args: []string{"process-activity-report", "--limit"}},
		{name: "invalid limit", args: []string{"process-activity-report", "--limit", "0"}},
		{name: "duplicate json", args: []string{"process-activity-report", "--json", "--json"}},
		{name: "unknown option", args: []string{"process-activity-report", "--apply"}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := runProcessActivityReport(testCase.args, &stdout, &stderr); code != 2 {
				t.Fatalf("exit code = %d, want 2; stderr=%q", code, stderr.String())
			}
			if stdout.Len() != 0 || stderr.Len() == 0 {
				t.Fatalf("unexpected output: stdout=%q stderr=%q", stdout.String(), stderr.String())
			}
		})
	}
}
