package bindings

import (
	"context"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/bootmap"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/uefiboot"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsoffline"
	"github.com/wailsapp/wails/v3/pkg/application"
)

type testUEFISource struct {
	firmware string
}

func (source testUEFISource) FirmwareType(context.Context) (string, error) {
	return source.firmware, nil
}

func (testUEFISource) ReadVariable(context.Context, string) ([]byte, error) {
	return nil, uefiboot.ErrVariableNotFound
}

func TestUEFIBootBindingRequiresStartup(t *testing.T) {
	binding := NewUEFIBootBinding()
	if _, err := binding.GetUEFIBootReport(); err != ErrBindingNotStarted {
		t.Fatalf("report error = %v", err)
	}
}

func TestUEFIBootBindingReturnsUnsupportedBIOSReportReadOnly(t *testing.T) {
	binding := NewUEFIBootBindingWithSource(testUEFISource{firmware: uefiboot.FirmwareBIOS})
	if err := binding.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	report, err := binding.GetUEFIBootReport()
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != uefiboot.StatusUnsupported || report.FirmwareType != uefiboot.FirmwareBIOS {
		t.Fatalf("unexpected report: %+v", report)
	}
	if report.MutationsApplied || report.FirmwareWritesEnabled {
		t.Fatal("firmware report must remain read-only")
	}
}

func TestUEFIBootBindingMapKeepsBIOSUnsupportedAndReadOnly(t *testing.T) {
	binding := NewUEFIBootBindingWithProviders(
		testUEFISource{firmware: uefiboot.FirmwareBIOS},
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			return diskinventory.PhysicalDiskEnumeration{CollectionStatus: diskinventory.CollectionOK}, nil
		},
		func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
			t.Fatal("BIOS mode must not inspect physical partitions through the UEFI map")
			return diskinventory.PhysicalDiskPartitionInventory{}, nil
		},
	)
	if err := binding.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	report, err := binding.GetUEFIBootMap()
	if err != nil {
		t.Fatal(err)
	}
	if report.MutationsApplied || report.FirmwareReport.MutationsApplied || report.FirmwareReport.FirmwareWritesEnabled {
		t.Fatal("UEFI boot map must remain read-only")
	}
	if report.Status != bootmap.StatusUnsupported {
		t.Fatalf("unexpected BIOS map status: %s", report.Status)
	}
}

func TestUEFIBootBindingMapRequiresStartup(t *testing.T) {
	binding := NewUEFIBootBinding()
	if _, err := binding.GetUEFIBootMap(); err != ErrBindingNotStarted {
		t.Fatalf("map error = %v", err)
	}
}

func TestUEFIBootBindingBCDBootPartitionMapRequiresStartup(t *testing.T) {
	binding := NewUEFIBootBinding()
	if _, err := binding.CorrelateBCDBootPartitions(windowsoffline.BCDBootConfigurationReport{}); err != ErrBindingNotStarted {
		t.Fatalf("BCD partition map error = %v, want not started", err)
	}
}

func TestUEFIBootBindingBCDBootPartitionMapRejectsInvalidConfigurationBeforeDiskAccess(t *testing.T) {
	binding := NewUEFIBootBindingWithProviders(
		testUEFISource{firmware: uefiboot.FirmwareUEFI},
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			t.Fatal("invalid BCD configuration must be rejected before disk enumeration")
			return diskinventory.PhysicalDiskEnumeration{}, nil
		},
		func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
			t.Fatal("invalid BCD configuration must be rejected before disk inspection")
			return diskinventory.PhysicalDiskPartitionInventory{}, nil
		},
	)
	if err := binding.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := binding.CorrelateBCDBootPartitions(windowsoffline.BCDBootConfigurationReport{}); err == nil {
		t.Fatal("invalid BCD configuration was accepted")
	}
}

func TestUEFIBootBindingEFIFileSystemInspectionRequiresStartup(t *testing.T) {
	binding := NewUEFIBootBinding()
	if _, err := binding.InspectEFIFileSystem("", "", 0, 0, 0, "", nil); err != ErrBindingNotStarted {
		t.Fatalf("filesystem inspection error = %v, want not started", err)
	}
}

func TestUEFIBootBindingEFIFileSystemInspectionRejectsInvalidSelectionBeforeOpening(t *testing.T) {
	binding := NewUEFIBootBindingWithSource(testUEFISource{firmware: uefiboot.FirmwareBIOS})
	if err := binding.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	report, err := binding.InspectEFIFileSystem(
		"PhysicalDrive0", "gpt", 1, 2048, 4095, "invalid-signature",
		[]string{`\EFI\BOOT\BOOTX64.EFI`},
	)
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != diskinventory.EFIInspectionUnavailable ||
		report.ReadOnlyHandle || report.ExclusiveAccessProven || report.MutationsApplied ||
		report.FilesystemReport.VolumeMounted || report.FilesystemReport.FilesExecuted ||
		report.FilesystemReport.MutationsApplied {
		t.Fatalf("invalid selection did not fail closed before opening a disk: %+v", report)
	}
}
