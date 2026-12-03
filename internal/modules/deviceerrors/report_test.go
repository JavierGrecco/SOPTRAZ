package deviceerrors

import (
	"context"
	"testing"
)

type testSource struct {
	snapshot Snapshot
	err      error
}

func (source testSource) Snapshot(context.Context, int) (Snapshot, error) {
	return source.snapshot, source.err
}

func TestCollectSortsLimitsAndSanitizes(t *testing.T) {
	report := Collect(context.Background(), testSource{snapshot: Snapshot{
		Source: "windows-pnp", CollectionStatus: CollectionOK, InspectedCount: 12,
		Issues: []DeviceIssue{
			{Name: "USB\u202eDevice", Class: "USB", ProblemCode: 43},
			{Name: "Audio", Class: "Media", ProblemCode: 10},
			{Name: "Network", Class: "Net", ProblemCode: 10},
		},
	}}, 2)
	if report.CollectionStatus != CollectionPartial || !report.Truncated {
		t.Fatalf("status=%q truncated=%v, want partial/truncated", report.CollectionStatus, report.Truncated)
	}
	if report.InspectedCount != 12 || report.ReturnedCount != 2 || len(report.Issues) != 2 {
		t.Fatalf("counts = inspected %d returned %d items %d", report.InspectedCount, report.ReturnedCount, len(report.Issues))
	}
	if report.Issues[0].Name != "Audio" || report.Issues[1].Name != "Network" {
		t.Fatalf("unexpected stable sort: %+v", report.Issues)
	}
	if report.Issues[0].ProblemName != "CM_PROB_FAILED_START" || report.Issues[0].Explanation == "" || report.MutationsApplied {
		t.Fatalf("problem code normalization or read-only flag invalid: %+v", report.Issues[0])
	}
}

func TestCollectUnsupportedProviderIsExplicit(t *testing.T) {
	report := Collect(context.Background(), testSource{err: ErrSourceUnsupported}, DefaultLimit)
	if report.CollectionStatus != CollectionUnsupported || len(report.Issues) != 0 || len(report.Warnings) == 0 {
		t.Fatalf("unsupported report must be explicit and contain no fabricated devices: %+v", report)
	}
}

func TestCollectMapsPermissionAndTimeout(t *testing.T) {
	for _, testCase := range []struct {
		name string
		err  error
		want string
	}{
		{"permission", ErrSourcePermissionDenied, CollectionPermissionDenied},
		{"timeout", context.DeadlineExceeded, CollectionTimedOut},
		{"unavailable", ErrSourceUnavailable, CollectionUnavailable},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			report := Collect(context.Background(), testSource{err: testCase.err}, DefaultLimit)
			if report.CollectionStatus != testCase.want {
				t.Fatalf("status=%q want %q", report.CollectionStatus, testCase.want)
			}
		})
	}
}

func TestCollectRejectsInvalidAdapterRecordsAndUnknownStatus(t *testing.T) {
	report := Collect(context.Background(), testSource{snapshot: Snapshot{
		CollectionStatus: "unknown-state",
		Issues:           []DeviceIssue{{Name: "bad"}, {ProblemCode: 10}},
	}}, DefaultLimit)
	if report.CollectionStatus != CollectionPartial || len(report.Issues) != 0 || len(report.Warnings) != 3 {
		t.Fatalf("invalid provider result was not downgraded: %+v", report)
	}
}

func TestProblemCodeDescriptionsAndFallback(t *testing.T) {
	if got := describeProblem(10); got.Name != "CM_PROB_FAILED_START" || got.Explanation == "" {
		t.Fatalf("known code description = %+v", got)
	}
	if got := describeProblem(250); got.Name != "CM_PROB_UNKNOWN" || got.Explanation == "" {
		t.Fatalf("unknown code description = %+v", got)
	}
}
