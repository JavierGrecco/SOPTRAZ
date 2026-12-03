package eventlogreport

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func validDarwinIPSFixture() []byte {
	return []byte("{\"bug_type\":\"309\",\"platform\":1,\"name\":\"ExampleApp\",\"timestamp\":\"2026-12-03 16:30:00.000 -0300\",\"incident_id\":\"private-incident\",\"bundleID\":\"com.example.app\"}\n" +
		"{\"procName\":\"ExampleApp\",\"procPath\":\"/Users/alice/Applications/Example.app\",\"pid\":1234,\"captureTime\":\"2026-12-03 16:29:58.125 -0300\",\"exception\":{\"type\":\"EXC_BAD_ACCESS\",\"signal\":\"SIGSEGV\",\"codes\":\"private-code\"},\"threads\":[{\"id\":1,\"frames\":[{\"address\":123456}]}]}")
}

func TestParseDarwinCrashReportIPSRetainsOnlyAllowlistedMetadata(t *testing.T) {
	event, recognized, err := parseDarwinCrashReportIPS(validDarwinIPSFixture())
	if err != nil || !recognized {
		t.Fatalf("recognized=%v err=%v", recognized, err)
	}
	if event.Channel != ChannelDiagnosticReports || event.Provider != "ExampleApp" || event.NativeCategory != "EXC_BAD_ACCESS / SIGSEGV" || event.Severity != "error" {
		t.Fatalf("unexpected event: %#v", event)
	}
	want := time.Date(2026, 12, 3, 19, 29, 58, 125000000, time.UTC)
	if event.TimeCreated == nil || !event.TimeCreated.Equal(want) {
		t.Fatalf("timestamp=%v want=%v", event.TimeCreated, want)
	}
	encoded, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"private-incident", "incident_id", "procPath", "/Users/alice", "pid", "threads", "private-code", "address"} {
		if strings.Contains(string(encoded), forbidden) {
			t.Errorf("private data %q escaped: %s", forbidden, encoded)
		}
	}
	if event.EventID != 0 || event.RecordID != 0 {
		t.Fatalf("invented numeric identifier: %#v", event)
	}
}

func TestParseDarwinCrashReportIPSUsesHeaderTimestampFallback(t *testing.T) {
	fixture := []byte("{\"bug_type\":\"309\",\"platform\":1,\"name\":\"ExampleApp\",\"timestamp\":\"2026-12-03T19:30:00Z\"}\n" +
		"{\"procName\":\"ExampleApp\",\"captureTime\":\"not-a-date\",\"exception\":{\"type\":\"EXC_CRASH\"}}")
	event, recognized, err := parseDarwinCrashReportIPS(fixture)
	if err != nil || !recognized {
		t.Fatalf("recognized=%v err=%v", recognized, err)
	}
	want := time.Date(2026, 12, 3, 19, 30, 0, 0, time.UTC)
	if event.TimeCreated == nil || !event.TimeCreated.Equal(want) {
		t.Fatalf("timestamp fallback=%v want=%v", event.TimeCreated, want)
	}
}

func TestParseDarwinCrashReportIPSRejectsOtherTypesAndPlatforms(t *testing.T) {
	fixtures := [][]byte{
		[]byte("{\"bug_type\":\"288\",\"platform\":1,\"name\":\"stackshot\"}\n{}"),
		[]byte("{\"bug_type\":\"309\",\"platform\":2,\"name\":\"ios-app\"}\n{}"),
		[]byte("{\"bug_type\":\"309\",\"platform\":1,\"name\":\"no-time\"}\n{\"procName\":\"no-time\"}"),
	}
	for index, fixture := range fixtures {
		_, recognized, err := parseDarwinCrashReportIPS(fixture)
		if recognized || (index < 2 && err != nil) {
			t.Errorf("fixture %d recognized=%v err=%v", index, recognized, err)
		}
	}
}

func TestParseDarwinCrashReportIPSRejectsMalformedAndOversizedInput(t *testing.T) {
	fixtures := [][]byte{
		[]byte("not-json\n{}"),
		[]byte("{\"bug_type\":\"309\",\"platform\":1}\nnot-json"),
		[]byte(strings.Repeat("x", maxDiagnosticReportFileBytes+1)),
		[]byte(strings.Repeat("x", maxDiagnosticReportHeaderBytes+1) + "\n{}"),
	}
	for _, fixture := range fixtures {
		if _, recognized, err := parseDarwinCrashReportIPS(fixture); recognized || err == nil {
			t.Errorf("invalid fixture recognized=%v err=%v", recognized, err)
		}
	}
}

func TestNormalizeDiagnosticReportClassifiesProcessCrashWithoutInventingID(t *testing.T) {
	event, ok := normalizeEvent(RawEvent{Channel: ChannelDiagnosticReports, Provider: "ExampleApp", NativeCategory: "EXC_BAD_ACCESS / SIGSEGV", Severity: "error"})
	if !ok || event.Category != CategoryApplicationCrash || event.Severity != "error" || event.EventID != 0 || event.RecordID != 0 {
		t.Fatalf("unexpected diagnostic normalization: %#v ok=%v", event, ok)
	}
}

func TestSafeDiagnosticFieldsRespectUTF8ByteLimits(t *testing.T) {
	process := safeDiagnosticProcessName(strings.Repeat("界", 50))
	if len(process) > 128 || !utf8.ValidString(process) {
		t.Fatalf("process name exceeded its byte bound or broke UTF-8: bytes=%d value=%q", len(process), process)
	}
	token := safeDiagnosticToken(strings.Repeat("界", 30))
	if len(token) > 64 || !utf8.ValidString(token) {
		t.Fatalf("exception token exceeded its byte bound or broke UTF-8: bytes=%d value=%q", len(token), token)
	}
}

func TestParseDarwinKernelPanicIPSRetainsOnlyFixedClassificationAndTimestamp(t *testing.T) {
	fixture := []byte("{\"timestamp\":\"2026-12-03 16:30:00.000 -0300\",\"bug_type\":\"210\",\"os_version\":\"macOS\"}\n" +
		"{\"macOSPanicString\":\"panic(cpu 2 caller 0xffffff8000123456): watchdog timeout\\nBacktrace (CPU 2)\\n0xffffff8000abcdef\\nKernel Extensions in backtrace: com.example.driver\"}")
	event, recognized, err := parseDarwinCrashReportIPS(fixture)
	if err != nil || !recognized {
		t.Fatalf("recognized=%v err=%v", recognized, err)
	}
	if event.Channel != ChannelDiagnosticReports || event.Provider != "kernel" ||
		event.NativeCategory != "kernel_panic" || event.Severity != "critical" {
		t.Fatalf("unexpected kernel panic event: %#v", event)
	}
	want := time.Date(2026, 12, 3, 19, 30, 0, 0, time.UTC)
	if event.TimeCreated == nil || !event.TimeCreated.Equal(want) {
		t.Fatalf("timestamp=%v want=%v", event.TimeCreated, want)
	}
	encoded, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"watchdog timeout", "Backtrace", "ffffff", "Kernel Extensions", "com.example.driver"} {
		if strings.Contains(string(encoded), forbidden) {
			t.Errorf("kernel panic payload %q escaped: %s", forbidden, encoded)
		}
	}
}

func TestParseDarwinKernelPanicIPSRejectsWrongPlatformAndNonMacOSIdentity(t *testing.T) {
	fixtures := [][]byte{
		[]byte("{\"bug_type\":\"210\",\"platform\":2,\"timestamp\":\"2026-12-03T19:30:00Z\"}\n{\"macOSPanicString\":\"panic(cpu 0): test\"}"),
		[]byte("{\"bug_type\":\"210\",\"os_version\":\"iOS 18.0\",\"timestamp\":\"2026-12-03T19:30:00Z\"}\n{\"panicString\":\"SOCD report detected\"}"),
		[]byte("{\"bug_type\":\"210\",\"timestamp\":\"2026-12-03T19:30:00Z\"}\n{\"macOSPanicString\":\"panic(cpu 0): test\"}"),
		[]byte("{\"bug_type\":\"210\",\"os_version\":\"macOS 14.0\",\"timestamp\":\"2026-12-03T19:30:00Z\"}\n{}"),
		[]byte("{\"bug_type\":\"210\",\"os_version\":\"macOS 14.0\",\"timestamp\":\"2026-12-03T19:30:00Z\"}\n{\"macOSPanicString\":\"not a panic report\"}"),
	}
	for index, fixture := range fixtures {
		_, recognized, err := parseDarwinCrashReportIPS(fixture)
		wantParseError := index >= 3
		if recognized || (wantParseError && err == nil) || (!wantParseError && err != nil) {
			t.Errorf("fixture %d recognized=%v err=%v; wantParseError=%v", index, recognized, err, wantParseError)
		}
	}
}

func TestNormalizeDiagnosticReportClassifiesKernelPanicSeparately(t *testing.T) {
	event, ok := normalizeEvent(RawEvent{
		Channel: ChannelDiagnosticReports, Provider: "kernel",
		NativeCategory: "kernel_panic", Severity: "critical",
	})
	if !ok || event.Category != CategoryKernelPanic || event.Severity != "critical" {
		t.Fatalf("unexpected kernel panic normalization: %#v ok=%v", event, ok)
	}
}

func FuzzParseDarwinKernelPanicIPS(f *testing.F) {
	f.Add([]byte("{\"bug_type\":\"210\",\"os_version\":\"macOS 14.0\",\"timestamp\":\"2026-12-03T19:30:00Z\"}\n{\"macOSPanicString\":\"panic(cpu 0): watchdog timeout\"}"))
	f.Add([]byte("{\"bug_type\":\"210\",\"os_version\":\"macOS 26\"}\n{\"date\":\"2026-12-03 19:30:00 +0000\",\"panicString\":\"SOCD report detected: (iBoot panic)\"}"))
	f.Add([]byte("{\"bug_type\":\"210\",\"timestamp\":\"2026-12-03T19:30:00Z\"}\n{}"))
	f.Fuzz(func(t *testing.T, data []byte) {
		event, recognized, err := parseDarwinCrashReportIPS(data)
		if err != nil || !recognized || event.Provider != "kernel" {
			return
		}
		if event.Channel != ChannelDiagnosticReports || event.NativeCategory != "kernel_panic" ||
			event.Severity != "critical" || event.TimeCreated == nil ||
			event.EventID != 0 || event.RecordID != 0 {
			t.Fatalf("kernel panic parser returned unsafe or incomplete metadata: %#v", event)
		}
		encoded, err := json.Marshal(event)
		if err != nil {
			t.Fatal(err)
		}
		for _, forbidden := range []string{"panic(", "SOCD report", "Backtrace", "ffffff"} {
			if strings.Contains(string(encoded), forbidden) {
				t.Fatalf("kernel panic parser leaked raw payload %q: %s", forbidden, encoded)
			}
		}
	})
}

func TestParseDarwinAppleSiliconKernelPanicIPSUsesBodyDateAndRedactsPanic(t *testing.T) {
	fixture := []byte("{\"bug_type\":\"210\",\"os_version\":\"macOS 15.5 (24F74)\"}\n" +
		"{\"build\":\"macOS 15.5 (24F74)\",\"product\":\"Mac16,1\",\"kernel\":\"Darwin Kernel Version 24.5.0: RELEASE_ARM64_T8132\",\"date\":\"2025-06-17 13:50:49.02 +0530\",\"panicString\":\"SOCD report detected: (iBoot panic)\",\"SOCDContainers\":[{\"SOCDPanicString\":\"private SoC diagnostic payload\"}]}")
	event, recognized, err := parseDarwinCrashReportIPS(fixture)
	if err != nil || !recognized {
		t.Fatalf("recognized=%v err=%v", recognized, err)
	}
	if event.Channel != ChannelDiagnosticReports || event.Provider != "kernel" ||
		event.NativeCategory != "kernel_panic" || event.Severity != "critical" {
		t.Fatalf("unexpected Apple Silicon panic event: %#v", event)
	}
	want := time.Date(2025, 6, 17, 8, 20, 49, 20_000_000, time.UTC)
	if event.TimeCreated == nil || !event.TimeCreated.Equal(want) {
		t.Fatalf("timestamp=%v want=%v", event.TimeCreated, want)
	}
	encoded, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"SOCD report", "private SoC", "Mac16,1", "RELEASE_ARM64", "SOCDContainers"} {
		if strings.Contains(string(encoded), forbidden) {
			t.Errorf("Apple Silicon panic payload %q escaped: %s", forbidden, encoded)
		}
	}
}
