package windowsoffline

import (
	"context"
	"path/filepath"
	"testing"
)

type fakeEVTXProbeSource struct {
	called bool
	path   string
	report EVTXProbeReport
}

func (source *fakeEVTXProbeSource) Probe(_ context.Context, path string) EVTXProbeReport {
	source.called = true
	source.path = path
	return source.report
}

func TestProbeOfflineEVTXRejectsInvalidFixtureBeforeCallingSource(t *testing.T) {
	source := &fakeEVTXProbeSource{}
	for _, path := range []string{
		"",
		"relative/soptraz-probe.evtx",
		filepath.Join(t.TempDir(), "sample.txt"),
		filepath.Join(t.TempDir(), "bad*name.evtx"),
		filepath.Join(t.TempDir(), "other.evtx"),
		`\\server\share\soptraz-probe.evtx`,
	} {
		report := ProbeOfflineEVTX(context.Background(), source, path)
		if report.Status != EVTXProbeUnavailable || report.ErrorStage != "fixture_validation" {
			t.Errorf("path %q status/stage = %q/%q, want unavailable/fixture_validation", path, report.Status, report.ErrorStage)
		}
	}
	if source.called {
		t.Fatal("provider was called for a rejected fixture path")
	}
}

func TestProbeOfflineEVTXUsesExplicitFixtureAndEnforcesReadOnlyContract(t *testing.T) {
	path := filepath.Join(t.TempDir(), EVTXProbeFixtureName)
	source := &fakeEVTXProbeSource{report: EVTXProbeReport{
		Status:          EVTXProbeAvailable,
		APIAvailable:    true,
		QuerySucceeded:  true,
		EventRetrieved:  true,
		EventRendered:   true,
		EventClosed:     true,
		QueryClosed:     true,
		QueryCompleted:  true,
		EventsInspected: 1,
		Warnings:        []Warning{},
	}}
	report := ProbeOfflineEVTX(context.Background(), source, path)
	if !source.called || source.path != path {
		t.Fatalf("provider call = %t path=%q, want explicit fixture %q", source.called, source.path, path)
	}
	if report.Status != EVTXProbeAvailable {
		t.Fatalf("status = %q, want available: %+v", report.Status, report)
	}
	if report.MutationsApplied || report.DiskWritesEnabled || report.ToolsInvoked {
		t.Fatal("EVTX API probe must remain strictly read-only")
	}
}

func TestProbeOfflineEVTXDowngradesIncompleteProviderSuccess(t *testing.T) {
	path := filepath.Join(t.TempDir(), EVTXProbeFixtureName)
	source := &fakeEVTXProbeSource{report: EVTXProbeReport{
		Status:          EVTXProbeAvailable,
		APIAvailable:    true,
		QuerySucceeded:  true,
		EventRetrieved:  true,
		EventRendered:   false,
		EventClosed:     true,
		QueryClosed:     true,
	}}
	report := ProbeOfflineEVTX(context.Background(), source, path)
	if report.Status != EVTXProbePartial || len(report.Warnings) == 0 {
		t.Fatalf("incomplete success was not downgraded: %+v", report)
	}
}

func TestProbeOfflineEVTXRejectsCancelledContextBeforeProvider(t *testing.T) {
	path := filepath.Join(t.TempDir(), EVTXProbeFixtureName)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	source := &fakeEVTXProbeSource{}
	report := ProbeOfflineEVTX(ctx, source, path)
	if report.Status != EVTXProbePartial || source.called {
		t.Fatalf("cancelled probe proceeded: report=%+v called=%t", report, source.called)
	}
}

func TestProbeOfflineEVTXExplicitlyReportsMissingProvider(t *testing.T) {
	report := ProbeOfflineEVTX(context.Background(), nil, filepath.Join(t.TempDir(), EVTXProbeFixtureName))
	if report.Status != EVTXProbeUnsupported || report.MutationsApplied || report.DiskWritesEnabled {
		t.Fatalf("unsupported provider was not explicit: %+v", report)
	}
}
