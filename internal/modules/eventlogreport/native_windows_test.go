//go:build windows

package eventlogreport

import (
	"context"
	"testing"

	"golang.org/x/sys/windows"
)

func TestWindowsEventChannelCollectionStatusReflectsIncompleteReads(t *testing.T) {
	cases := []struct {
		name         string
		err          error
		warningCount int
		want         string
	}{
		{name: "complete", want: CollectionOK},
		{name: "skipped malformed records", warningCount: 1, want: CollectionPartial},
		{name: "query failure", err: ErrSourceUnavailable, want: CollectionPartial},
		{name: "permission denied", err: windows.ERROR_ACCESS_DENIED, want: CollectionPermissionDenied},
		{name: "deadline exceeded", err: context.DeadlineExceeded, want: CollectionTimedOut},
		{name: "caller cancelled", err: context.Canceled, want: CollectionUnavailable},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			got := windowsEventChannelCollectionStatus(test.err, test.warningCount)
			if got != test.want {
				t.Fatalf("status = %q, want %q", got, test.want)
			}
		})
	}
}

func TestWindowsEventScanLimitIsFinite(t *testing.T) {
	cases := []struct {
		maximum int
		want    int
	}{
		{maximum: 1, want: minWindowsEventScanEntries},
		{maximum: 150, want: 9600},
		{maximum: 500, want: maxWindowsEventScanEntries},
	}
	for _, test := range cases {
		if got := windowsEventScanLimit(test.maximum); got != test.want {
			t.Errorf("scan limit for %d returned %d, want %d", test.maximum, got, test.want)
		}
		if got := windowsEventScanLimit(test.maximum); got > maxWindowsEventScanEntries {
			t.Errorf("scan limit %d exceeded hard bound", got)
		}
	}
}

func TestAppendWindowsEventWarningAggregatesRepeatedFailures(t *testing.T) {
	warnings := appendWindowsEventWarning(nil, "event_render_failed", "No se pudo representar el evento.", 1)
	warnings = appendWindowsEventWarning(warnings, "event_render_failed", "No se pudo representar el evento.", 3)
	warnings = appendWindowsEventWarning(warnings, "event_parse_failed", "No se pudo analizar el evento.", 2)

	if len(warnings) != 2 {
		t.Fatalf("warning entries = %d, want 2", len(warnings))
	}
	if warnings[0].Code != "event_render_failed" || warnings[0].Count != 4 {
		t.Fatalf("aggregated render warning = %#v, want count 4", warnings[0])
	}
	if warnings[1].Code != "event_parse_failed" || warnings[1].Count != 2 {
		t.Fatalf("parse warning = %#v, want count 2", warnings[1])
	}
	if got := appendWindowsEventWarning(warnings, "ignored", "ignored", 0); len(got) != 2 {
		t.Fatalf("zero-count warning changed entries: %#v", got)
	}
}
