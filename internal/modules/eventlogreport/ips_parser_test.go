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
