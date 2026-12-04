//go:build darwin && !cgo

package eventlogreport

import (
	"context"
	"testing"
)

func TestDarwinWithoutCGOKeepsIPSReportsAndMarksUnifiedLogUnsupported(t *testing.T) {
	report := Collect(context.Background(), NewNativeSource(), DefaultWindowHours, DefaultLimit)
	if report.CollectionStatus == CollectionOK || report.CollectionStatus == CollectionUnsupported {
		t.Fatalf("combined collection status = %q, want partial coverage", report.CollectionStatus)
	}
	statuses := map[string]string{}
	for _, channel := range report.Channels {
		statuses[channel.Name] = channel.CollectionStatus
	}
	if statuses[ChannelUnifiedLog] != CollectionUnsupported {
		t.Fatalf("Unified Logging status = %q, want unsupported", statuses[ChannelUnifiedLog])
	}
	if statuses[ChannelDiagnosticReports] == "" || statuses[ChannelDiagnosticReports] == CollectionUnsupported {
		t.Fatalf("Diagnostic Reports .ips must remain available without CGO: %#v", statuses)
	}
	if report.MutationsApplied {
		t.Fatal("Diagnostic Reports collection must remain read-only")
	}
}
