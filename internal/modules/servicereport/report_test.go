package servicereport

import (
	"context"
	"testing"
	"time"
)

type fakeSource struct {
	snapshot Snapshot
	err      error
	called   bool
	maximum  int
}

func (source *fakeSource) Snapshot(_ context.Context, maximum int) (Snapshot, error) {
	source.called = true
	source.maximum = maximum
	return source.snapshot, source.err
}

func TestCollectNormalizesSortsAndSanitizesServices(t *testing.T) {
	pid := uint32(123)
	source := &fakeSource{snapshot: Snapshot{
		Source:           "test-source",
		CollectionStatus: CollectionOK,
		Services: []ServiceInfo{
			{Name: "zeta", DisplayName: "Zeta\u202e service", State: "active", ProcessID: &pid},
			{Name: "alpha", DisplayName: "Alpha\nservice", State: "activating"},
			{Name: "unknown", State: "custom-state"},
		},
	}}
	report := Collect(context.Background(), source, 10)
	if !source.called || source.maximum != MaxServicesToInspect {
		t.Fatal("collector did not call the source with the bounded inspection limit")
	}
	if report.CollectionStatus != CollectionOK || report.ReturnedCount != 3 {
		t.Fatalf("unexpected report status/count: %q/%d", report.CollectionStatus, report.ReturnedCount)
	}
	if report.Services[0].Name != "alpha" || report.Services[0].State != "start_pending" {
		t.Fatalf("first service was not normalized: %#v", report.Services[0])
	}
	if report.Services[1].Name != "unknown" || report.Services[1].State != "unknown" {
		t.Fatalf("unknown state must be preserved as unknown: %#v", report.Services[1])
	}
	if report.Services[2].Name != "zeta" || report.Services[2].State != "running" {
		t.Fatalf("last service was not normalized: %#v", report.Services[2])
	}
	if report.Services[2].DisplayName != "Zeta service" {
		t.Fatalf("bidi control not stripped: %q", report.Services[2].DisplayName)
	}
	if report.MutationsApplied || report.GeneratedAt.IsZero() {
		t.Fatal("report must be timestamped and read-only")
	}
	if report.Services[2].ProcessID == nil || *report.Services[2].ProcessID != pid {
		t.Fatal("service PID was not preserved")
	}
}

func TestCollectMarksLimitAsPartialAndTruncated(t *testing.T) {
	source := &fakeSource{snapshot: Snapshot{
		Source:           "test-source",
		CollectionStatus: CollectionOK,
		InspectedCount:   4,
		Services: []ServiceInfo{
			{Name: "one", State: "running"},
			{Name: "two", State: "stopped"},
			{Name: "three", State: "failed"},
			{Name: "four", State: "paused"},
		},
	}}
	report := Collect(context.Background(), source, 2)
	if !report.Truncated || report.CollectionStatus != CollectionPartial {
		t.Fatalf("expected partial/truncated report, got %#v", report)
	}
	if report.ReturnedCount != 2 || report.InspectedCount != 4 {
		t.Fatalf("unexpected counts: inspected=%d returned=%d", report.InspectedCount, report.ReturnedCount)
	}
}

func TestCollectPreservesUnsupportedPermissionAndTimeoutStates(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{"unsupported", ErrSourceUnsupported, CollectionUnsupported},
		{"permission", ErrSourcePermissionDenied, CollectionPermissionDenied},
		{"timeout", context.DeadlineExceeded, CollectionTimedOut},
		{"unavailable", ErrSourceUnavailable, CollectionUnavailable},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			report := Collect(context.Background(), &fakeSource{err: testCase.err}, DefaultLimit)
			if report.CollectionStatus != testCase.want {
				t.Fatalf("status = %q, want %q", report.CollectionStatus, testCase.want)
			}
			if report.ReturnedCount != 0 || len(report.Services) != 0 {
				t.Fatal("failed source must not invent service records")
			}
		})
	}
}

func TestCollectSanitizesUnknownSourceStatusAndEmptyNames(t *testing.T) {
	source := &fakeSource{snapshot: Snapshot{
		Source:           "host\x00source",
		CollectionStatus: "surprise",
		Services: []ServiceInfo{
			{Name: "", State: "running"},
			{Name: "valid", State: "running"},
		},
	}}
	report := Collect(context.Background(), source, DefaultLimit)
	if report.CollectionStatus != CollectionPartial {
		t.Fatalf("unknown source status should become partial, got %q", report.CollectionStatus)
	}
	if report.Source != "hostsource" || report.ReturnedCount != 1 || len(report.Warnings) == 0 {
		t.Fatalf("source or invalid record was not sanitized: %#v", report)
	}
}

func TestCollectSanitizesProviderWarnings(t *testing.T) {
	source := &fakeSource{snapshot: Snapshot{
		Source:           "test",
		CollectionStatus: CollectionPartial,
		Warnings: []Warning{{
			Code:    "scm\u202e_warning",
			Count:   -1,
			Message: "Warning\nwith controls",
		}},
	}}
	report := Collect(context.Background(), source, DefaultLimit)
	if len(report.Warnings) != 1 {
		t.Fatalf("warning count = %d, want 1", len(report.Warnings))
	}
	warning := report.Warnings[0]
	if warning.Code != "scm_warning" || warning.Message != "Warningwith controls" || warning.Count != 0 {
		t.Fatalf("provider warning was not sanitized: %#v", warning)
	}
}

func TestCollectRejectsInvalidLimitAndNilSource(t *testing.T) {
	invalid := Collect(context.Background(), &fakeSource{}, 0)
	if invalid.CollectionStatus != CollectionUnavailable || len(invalid.Warnings) == 0 {
		t.Fatal("invalid limit must produce an unavailable report with a warning")
	}
	nilSource := Collect(context.Background(), nil, DefaultLimit)
	if nilSource.CollectionStatus != CollectionUnavailable {
		t.Fatal("nil source must be unavailable")
	}
}

func TestCollectInterruptionDoesNotQuerySource(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	source := &fakeSource{snapshot: Snapshot{CollectionStatus: CollectionOK}}
	report := Collect(ctx, source, DefaultLimit)
	if report.CollectionStatus != CollectionUnavailable || source.called {
		t.Fatal("cancelled context must not query the source")
	}
}

func TestCollectHandlesTruncatedNativeSnapshot(t *testing.T) {
	source := &fakeSource{snapshot: Snapshot{
		Source:           "test-source",
		CollectionStatus: CollectionPartial,
		InspectedCount:   MaxServicesToInspect,
		Truncated:        true,
		Services:         []ServiceInfo{{Name: "first", State: "running"}},
	}}
	report := Collect(context.Background(), source, DefaultLimit)
	if !report.Truncated || report.CollectionStatus != CollectionPartial {
		t.Fatalf("native truncation was lost: %#v", report)
	}
}

func TestStateMapping(t *testing.T) {
	tests := map[string]string{
		"running":      "running",
		"active":       "active",
		"stopped":      "stopped",
		"inactive":     "stopped",
		"paused":       "paused",
		"activating":   "start_pending",
		"deactivating": "stop_pending",
		"failed":       "failed",
		"unrecognized": "unknown",
	}
	for input, want := range tests {
		if got := normalizeState(input); got != want {
			t.Fatalf("normalizeState(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestCollectContextTimeoutBeforeSource(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Nanosecond)
	defer cancel()
	<-ctx.Done()
	report := Collect(ctx, &fakeSource{}, DefaultLimit)
	if report.CollectionStatus != CollectionTimedOut {
		t.Fatalf("status = %q, want timed_out", report.CollectionStatus)
	}
}

var _ Source = (*fakeSource)(nil)
