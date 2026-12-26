package bindings

import (
	"context"
	"testing"

	coredesktop "github.com/JavierGrecco/SOPTRAZ/internal/app/desktop"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestUSNJournalBindingLifecycle(t *testing.T) {
	binding := NewUSNJournalBinding()
	if err := binding.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := binding.ScanUSNJournal(structUSNRequest()); err == ErrBindingNotStarted {
		t.Fatal("started binding was treated as stopped")
	}
	if err := binding.ServiceShutdown(); err != nil {
		t.Fatal(err)
	}
	if err := binding.CancelUSNJournalScan(); err == nil {
		t.Fatal("cancel without active scan should fail")
	}
}

func structUSNRequest() coredesktop.USNJournalRequest {
	return coredesktop.USNJournalRequest{SourcePath: "missing.img", Size: 512}
}
