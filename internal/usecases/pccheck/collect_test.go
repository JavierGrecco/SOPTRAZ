package pccheckusecase

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/batteryreport"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/deviceerrors"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/eventlogreport"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/fieldinventory"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/graphics"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/processinventory"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/servicereport"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/thermalreport"
)

func collectorsWithObserver(observe func(context.Context)) Collectors {
	return Collectors{
		System: func(ctx context.Context) fieldinventory.Report {
			observe(ctx)
			return fieldinventory.Report{}
		},
		Processes: func(ctx context.Context) processinventory.Report {
			observe(ctx)
			return processinventory.Report{}
		},
		Services: func(ctx context.Context) servicereport.Report {
			observe(ctx)
			return servicereport.Report{}
		},
		Battery: func(ctx context.Context) batteryreport.Report {
			observe(ctx)
			return batteryreport.Report{}
		},
		Thermal: func(ctx context.Context) thermalreport.Report {
			observe(ctx)
			return thermalreport.Report{}
		},
		DeviceErrors: func(ctx context.Context) deviceerrors.Report {
			observe(ctx)
			return deviceerrors.Report{}
		},
		EventLogs: func(ctx context.Context) eventlogreport.Report {
			observe(ctx)
			return eventlogreport.Report{}
		},
		Graphics: func(ctx context.Context) graphics.Report {
			observe(ctx)
			return graphics.Report{CollectionStatus: graphics.CollectionUnsupported, Adapters: []graphics.Adapter{}, Warnings: []graphics.Warning{}}
		},
	}
}

func TestCollectRunsEverySourceWithItsOwnDeadline(t *testing.T) {
	var calls atomic.Int32
	var missingDeadline atomic.Bool
	observe := func(ctx context.Context) {
		calls.Add(1)
		if _, ok := ctx.Deadline(); !ok {
			missingDeadline.Store(true)
		}
	}

	report := newWithCollectors(collectorsWithObserver(observe)).Collect(context.Background())
	if got := calls.Load(); got != 8 {
		t.Fatalf("collector calls = %d, want 8", got)
	}
	if missingDeadline.Load() {
		t.Fatal("at least one collector did not receive a bounded context")
	}
	if report.EventLogs == nil {
		t.Fatal("event-log summary was not included in the assessment")
	}
	if report.Graphics == nil || report.Collections.Graphics != graphics.CollectionUnsupported {
		t.Fatalf("graphics inventory status was not included: %#v", report.Graphics)
	}
	if report.MutationsApplied || report.ActiveNetworkTests {
		t.Fatalf("mutations=%v active_network_tests=%v, want both false", report.MutationsApplied, report.ActiveNetworkTests)
	}
}

func TestCollectPropagatesCallerCancellationToEverySource(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	var calls atomic.Int32
	var missedCancellation atomic.Int32
	observe := func(sourceCtx context.Context) {
		calls.Add(1)
		if sourceCtx.Err() != context.Canceled {
			missedCancellation.Add(1)
		}
	}

	_ = newWithCollectors(collectorsWithObserver(observe)).Collect(ctx)
	if got := calls.Load(); got != 8 {
		t.Fatalf("collector calls = %d, want 8", got)
	}
	if got := missedCancellation.Load(); got != 0 {
		t.Fatalf("%d collectors did not receive caller cancellation", got)
	}
}
