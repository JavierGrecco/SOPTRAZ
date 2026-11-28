package catalog

import (
	"errors"
	"fmt"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/diagnostics"
)

type diagnosticEventCollector struct {
	events []diagnostics.Event
	err    error
}

func (collector *diagnosticEventCollector) Record(event diagnostics.Event) error {
	collector.events = append(collector.events, event)
	return collector.err
}

func TestRecordRootCaptureDiagnosticDistinguishesEquivocation(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		severity diagnostics.Severity
		code     string
	}{
		{
			name:     "conflicting root bytes",
			err:      fmt.Errorf("%w: version 7", ErrConflictingRootCapture),
			severity: diagnostics.SeverityCritical,
			code:     "tuf.root_equivocation_detected",
		},
		{
			name:     "capture I/O failure",
			err:      errors.New("underlying transport error with sensitive details"),
			severity: diagnostics.SeverityError,
			code:     "tuf.root_capture_failed",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			collector := &diagnosticEventCollector{err: errors.New("local diagnostics unavailable")}
			recordRootCaptureDiagnostic(collector, test.err)

			if len(collector.events) != 1 {
				t.Fatalf("recorded events = %d, want 1", len(collector.events))
			}
			event := collector.events[0]
			if event.Severity != test.severity || event.Code != test.code {
				t.Fatalf("event = %#v, want severity %q and code %q", event, test.severity, test.code)
			}
			if event.Component != "catalog.tuf" || event.Operation != "refresh" {
				t.Fatalf("event context = %#v", event)
			}
			if event.Cause == "underlying transport error with sensitive details" || event.Message == "underlying transport error with sensitive details" {
				t.Fatalf("diagnostic leaked raw capture error: %#v", event)
			}
		})
	}
}

func TestRecordRootCaptureDiagnosticIgnoresNilRecorder(t *testing.T) {
	recordRootCaptureDiagnostic(nil, ErrConflictingRootCapture)
}
