//go:build darwin

package eventlogreport

import (
	"testing"
	"time"
)

func TestMergeDarwinEventSnapshotsSortsBeforeApplyingGlobalLimit(t *testing.T) {
	older := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	middle := time.Date(2026, 12, 3, 11, 0, 0, 0, time.UTC)
	newest := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	primary := Snapshot{
		Source:           "oslog",
		CollectionStatus: CollectionOK,
		InspectedCount:   20,
		Events: []RawEvent{
			{Channel: ChannelUnifiedLog, Provider: "older", TimeCreated: &older},
			{Channel: ChannelUnifiedLog, Provider: "middle", TimeCreated: &middle},
		},
		Channels: []ChannelStatus{{Name: ChannelUnifiedLog, CollectionStatus: CollectionOK}},
	}
	secondary := Snapshot{
		Source:           "ips",
		CollectionStatus: CollectionOK,
		InspectedCount:   2,
		Events:           []RawEvent{{Channel: ChannelDiagnosticReports, Provider: "newest-crash", TimeCreated: &newest}},
		Channels:         []ChannelStatus{{Name: ChannelDiagnosticReports, CollectionStatus: CollectionOK}},
	}
	merged := mergeDarwinEventSnapshots(primary, secondary, 2)
	if len(merged.Events) != 2 || merged.Events[0].Provider != "newest-crash" || merged.Events[1].Provider != "middle" {
		t.Fatalf("global limit did not retain newest events: %#v", merged.Events)
	}
	if !merged.Truncated || merged.CollectionStatus != CollectionPartial {
		t.Fatalf("truncated combined report was not marked partial: %#v", merged)
	}
	if merged.InspectedCount != 22 || len(merged.Channels) != 2 {
		t.Fatalf("combined counts/channels were not preserved: %#v", merged)
	}
	foundWarning := false
	for _, warning := range merged.Warnings {
		if warning.Code == "diagnostic_combined_result_limit" {
			foundWarning = true
		}
	}
	if !foundWarning {
		t.Fatal("missing explicit global truncation warning")
	}
}

func TestMergeDarwinEventSnapshotsSortsUnknownTimesLast(t *testing.T) {
	created := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	merged := mergeDarwinEventSnapshots(
		Snapshot{
			CollectionStatus: CollectionOK,
			Events:           []RawEvent{{Provider: "unknown-time"}, {Provider: "known-time", TimeCreated: &created}},
		},
		Snapshot{CollectionStatus: CollectionOK},
		10,
	)
	if len(merged.Events) != 2 || merged.Events[0].Provider != "known-time" || merged.Events[1].Provider != "unknown-time" {
		t.Fatalf("nil timestamps were not sorted last: %#v", merged.Events)
	}
}
