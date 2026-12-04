package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/eventlogreport"
)

type fakeEventLogSource struct {
	snapshot eventlogreport.Snapshot
	err      error
	hours    int
	limit    int
}

func (source *fakeEventLogSource) Snapshot(_ context.Context, hours, limit int) (eventlogreport.Snapshot, error) {
	source.hours, source.limit = hours, limit
	return source.snapshot, source.err
}

func TestEventLogReportJSONUsesBoundedReadOnlyContract(t *testing.T) {
	source := &fakeEventLogSource{snapshot: eventlogreport.Snapshot{
		Source: "fixture", CollectionStatus: eventlogreport.CollectionOK,
		Events: []eventlogreport.RawEvent{{Channel: "System", Provider: "Microsoft-Windows-Kernel-Power", EventID: 41, Level: 1}},
	}}
	var stdout, stderr bytes.Buffer
	code := runEventLogReportWithSource([]string{"event-log-report", "--hours", "48", "--limit", "10", "--json"}, &stdout, &stderr, source)
	if code != 0 {
		t.Fatalf("event-log-report code = %d, stderr=%q", code, stderr.String())
	}
	if source.hours != 48 || source.limit != 10 {
		t.Fatalf("provider bounds = %d/%d", source.hours, source.limit)
	}
	var report eventlogreport.Report
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if report.CollectionStatus != eventlogreport.CollectionOK || report.ReturnedCount != 1 || report.MutationsApplied {
		t.Fatalf("unexpected event report: %#v", report)
	}
}

func TestEventLogReportRejectsInvalidArguments(t *testing.T) {
	for _, args := range [][]string{
		{"event-log-report", "--unknown"}, {"event-log-report", "--hours"},
		{"event-log-report", "--hours", "0"}, {"event-log-report", "--hours", "169"},
		{"event-log-report", "--limit", "501"}, {"event-log-report", "--limit", "not-a-number"},
		{"event-log-report", "--hours", "24", "--hours", "48"}, {"event-log-report", "--json", "--json"},
	} {
		var stdout, stderr bytes.Buffer
		if code := runEventLogReportWithSource(args, &stdout, &stderr, &fakeEventLogSource{}); code != 2 {
			t.Errorf("args=%v code=%d, want 2; stderr=%q", args, code, stderr.String())
		}
	}
}
