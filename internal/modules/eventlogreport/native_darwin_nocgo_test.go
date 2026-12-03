//go:build darwin && !cgo

package eventlogreport

import (
	"context"
	"testing"
)

func TestDarwinWithoutCGOReportsUnsupported(t *testing.T) {
	report := Collect(context.Background(), NewNativeSource(), DefaultWindowHours, DefaultLimit)
	if report.CollectionStatus != CollectionUnsupported {
		t.Fatalf("collection status = %q, want unsupported", report.CollectionStatus)
	}
}
