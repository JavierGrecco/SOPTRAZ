package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/systemactivity"
)

func TestRunSystemActivityReportRejectsInvalidArguments(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{name: "missing interval", args: []string{"system-activity-report", "--interval"}},
		{name: "fractional interval", args: []string{"system-activity-report", "--interval", "1500ms"}},
		{name: "interval below range", args: []string{"system-activity-report", "--interval", "0s"}},
		{name: "interval above range", args: []string{"system-activity-report", "--interval", "31s"}},
		{name: "duplicate interval", args: []string{"system-activity-report", "--interval", "2s", "--interval", "3s"}},
		{name: "duplicate json", args: []string{"system-activity-report", "--json", "--json"}},
		{name: "unknown option", args: []string{"system-activity-report", "--apply"}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := runSystemActivityReport(testCase.args, &stdout, &stderr); code != 2 {
				t.Fatalf("exit code = %d, want 2; stderr=%q", code, stderr.String())
			}
			if stdout.Len() != 0 || stderr.Len() == 0 {
				t.Fatalf("unexpected output: stdout=%q stderr=%q", stdout.String(), stderr.String())
			}
		})
	}
}

func TestSystemActivityReportTextShowsScopeAndMissingRates(t *testing.T) {
	report := systemactivity.Report{
		CollectionStatus:         "partial",
		RequestedIntervalSeconds: 3,
		ElapsedSeconds:           3.1,
		CPU:                      systemactivity.CPUReport{Available: true, UtilizationPercent: cliFloat(25), UserPercent: cliFloat(10), SystemPercent: cliFloat(15)},
		Memory:                   systemactivity.MemoryReport{Available: true, TotalBytes: 4096, UsedBytes: 2048, AvailableBytes: 2048, UsedPercent: cliFloat(50), AvailableDeltaBytes: cliSigned(-128)},
		Swap:                     systemactivity.SwapReport{Available: true, TotalBytes: 1024, UsedBytes: 256, FreeBytes: 768, UsedPercent: cliFloat(25)},
		DiskCounterScope:         "kernel_block_device",
		DiskScopeNote:            "No sumar capas.",
		DiskTimingNote:           "No es latencia de aplicación.",
		Disks:                    []systemactivity.DiskActivity{{Name: "nvme0n1", CounterScope: "kernel_block_device", BaselineAvailable: true, WriteBytesPerSecond: cliFloat(1024), ReadTimeMSPerOperation: cliFloat(2.5), WriteTimeMSPerOperation: cliFloat(4)}},
		NetworkScopeNote:         "Por interfaz.",
		NetworkInterfaces:        []systemactivity.NetworkActivity{{Name: "en0", BaselineAvailable: true, ReceiveBytesPerSecond: cliFloat(2048)}},
		PrivacyNotice:            "sin IP/MAC",
		InterpretationNote:       "tasas observadas",
	}
	var output bytes.Buffer
	writeSystemActivityReportText(&output, report)
	got := output.String()
	for _, expected := range []string{
		"INFORME DE ACTIVIDAD DEL EQUIPO",
		"Uso total: 25.0%",
		"2.0 KiB",
		"-128 B",
		"nvme0n1 (kernel_block_device)",
		"lectura no disponible",
		"escritura 1.0 KiB/s",
		"tiempo medio/op lectura 2.50 ms/op",
		"escritura 4.00 ms/op",
		"No es latencia de aplicación.",
		"en0: recepción 2.0 KiB/s",
		"Por interfaz.",
		"Cambios aplicados: no",
	} {
		if !strings.Contains(got, expected) {
			t.Errorf("report text missing %q: %s", expected, got)
		}
	}
}

func cliFloat(value float64) *float64 { return &value }
func cliSigned(value int64) *int64    { return &value }
