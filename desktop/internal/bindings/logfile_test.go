package bindings

import (
	"context"
	"testing"

	coredesktop "github.com/JavierGrecco/SOPTRAZ/internal/app/desktop"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestLogFileBindingLifecycle(t *testing.T) {
	binding := NewLogFileBinding()
	if err := binding.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := binding.ScanLogFile(coredesktop.LogFileRequest{SourcePath: "missing.img", Size: 512}); err == ErrBindingNotStarted {
		t.Fatal("started binding was treated as stopped")
	}
	if err := binding.ServiceShutdown(); err != nil {
		t.Fatal(err)
	}
	if err := binding.CancelLogFileScan(); err == nil {
		t.Fatal("cancel without active scan should fail")
	}
}
