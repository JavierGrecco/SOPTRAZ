//go:build !windows

package diskinventory

import (
	"context"
	"strings"
	"testing"
)

func TestInspectPhysicalPartitionEFIPathsReportsUnsupportedOutsideWindows(t *testing.T) {
	selection := EFIFileSystemSelection{
		DiskFingerprint:          "sha256:" + strings.Repeat("a", 64),
		PartitionScheme:          PartitionSchemeGPT,
		PartitionNumber:          1,
		PartitionFirstLBA:        2048,
		PartitionLastLBA:         4095,
		PartitionSignatureSHA256: gptUniquePartitionGUIDSHA256("04030201-0605-0807-090a-0b0c0d0e0f10"),
	}
	report := InspectPhysicalPartitionEFIPaths(context.Background(), selection, []string{`\EFI\BOOT\BOOTX64.EFI`})
	if report.Status != EFIInspectionUnsupported {
		t.Fatalf("status = %q, want unsupported", report.Status)
	}
	if report.ReadOnlyHandle || report.ExclusiveAccessProven || report.MutationsApplied ||
		report.FilesystemReport.VolumeMounted || report.FilesystemReport.FilesExecuted ||
		report.FilesystemReport.MutationsApplied {
		t.Fatal("unsupported native implementation must not claim that it opened or inspected a disk")
	}
}
