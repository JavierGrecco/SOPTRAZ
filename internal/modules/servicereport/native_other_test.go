//go:build !linux && !windows

package servicereport

import (
	"context"
	"errors"
	"testing"
)

func TestUnsupportedPlatformsAreReportedExplicitly(t *testing.T) {
	_, err := NewNativeSource().Snapshot(context.Background(), DefaultLimit)
	if !errors.Is(err, ErrSourceUnsupported) {
		t.Fatalf("Snapshot() error = %v, want ErrSourceUnsupported", err)
	}
	report := Collect(context.Background(), NewNativeSource(), DefaultLimit)
	if report.CollectionStatus != CollectionUnsupported {
		t.Fatalf("collection status = %q, want unsupported", report.CollectionStatus)
	}
	if report.MutationsApplied {
		t.Fatal("unsupported diagnostic must still be read-only")
	}
}
