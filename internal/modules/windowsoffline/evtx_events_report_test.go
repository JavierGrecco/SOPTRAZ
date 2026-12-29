package windowsoffline

import "testing"

func TestNormalizeEVTXProbeReportDistinguishesEmptyAndUnmatchedLogs(t *testing.T) {
	empty := normalizeEVTXProbeReport(EVTXProbeReport{
		Status: EVTXProbeAvailable, APIAvailable: true, QuerySucceeded: true,
		QueryCompleted: true, NoEvents: true, EventClosed: true, QueryClosed: true,
	})
	if empty.Status != EVTXProbeAvailable || empty.AnalysisStatus != "no_events" {
		t.Fatalf("empty log was not distinguished from a failed query: %+v", empty)
	}

	unmatched := normalizeEVTXProbeReport(EVTXProbeReport{
		Status: EVTXProbeAvailable, APIAvailable: true, QuerySucceeded: true,
		QueryCompleted: true, EventsInspected: 9, EventRetrieved: true,
		EventRendered: true, EventClosed: true, QueryClosed: true,
	})
	if unmatched.Status != EVTXProbeAvailable || unmatched.AnalysisStatus != "no_matching_events" ||
		unmatched.EventsInspected != 9 || unmatched.EventsMatched != 0 {
		t.Fatalf("unmatched sample was not reported explicitly: %+v", unmatched)
	}
}

func TestNormalizeEVTXProbeReportMarksBoundedSamplePartial(t *testing.T) {
	report := normalizeEVTXProbeReport(EVTXProbeReport{
		Status: EVTXProbeAvailable, APIAvailable: true, QuerySucceeded: true,
		QueryCompleted: true, EventsInspected: 128, EventRetrieved: true,
		EventRendered: true, EventClosed: true, QueryClosed: true, Truncated: true,
	})
	if report.Status != EVTXProbeAvailable || report.AnalysisStatus != "partial" || !report.Truncated {
		t.Fatalf("truncated sample lost its partial-analysis status: %+v", report)
	}
}
