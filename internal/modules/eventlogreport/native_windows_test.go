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
