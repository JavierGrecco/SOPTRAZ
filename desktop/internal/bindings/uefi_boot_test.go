package bindings

import (
	"context"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/uefiboot"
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
