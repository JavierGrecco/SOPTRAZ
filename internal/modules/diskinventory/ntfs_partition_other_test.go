//go:build !windows

package diskinventory

import (
	"context"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/ntfsread"
)

func TestPhysicalNTFSInspectionFailsClosedOutsideWindows(t *testing.T) {
	report, err := InspectPhysicalPartitionNTFS(
		context.Background(),
		validNTFSSelectionFixture(),
		ntfsread.ScanOptions{},
		func(ntfsread.Entry) error { t.Fatal("unsupported native provider must not scan"); return nil },
	)
	if err == nil {
		t.Fatal("unsupported native provider should report an explicit error")
	}
	if report.Status != NTFSInspectionUnsupported ||
		report.ScanReport.Status != ntfsread.StatusUnsupported {
		t.Fatalf("unexpected unsupported report: %+v", report)
	}
	if report.ReadOnlyHandle || report.ExclusiveAccessProven ||
		report.MutationsApplied || report.PhysicalReadOnlyProven {
		t.Fatal("unsupported provider must not claim a physical handle or any write-state guarantee")
	}
}
