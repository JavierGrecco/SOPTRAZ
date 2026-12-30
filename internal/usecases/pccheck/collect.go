// Package pccheckusecase owns the shared, read-only first-pass PC
// diagnostic used by both the command-line adapter and future desktop clients.
package pccheckusecase

import (
	"context"
	"sync"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/batteryreport"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/deviceerrors"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/eventlogreport"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/fieldinventory"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/graphics"
	assessment "github.com/JavierGrecco/SOPTRAZ/internal/modules/pccheck"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/processinventory"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/servicereport"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/thermalreport"
)

const (
	systemTimeout       = 15 * time.Second
	processesTimeout    = 10 * time.Second
	servicesTimeout     = 12 * time.Second
	batteryTimeout      = 5 * time.Second
	thermalTimeout      = 5 * time.Second
	deviceErrorsTimeout = 10 * time.Second
	eventLogsTimeout    = 15 * time.Second
	graphicsTimeout     = 8 * time.Second
)

// Collectors contains the independent read-only collectors that feed the
// diagnostic. Keeping these seams at the use-case boundary lets tests exercise
// orchestration without depending on the host running the test suite.
type Collectors struct {
	System       func(context.Context) fieldinventory.Report
	Processes    func(context.Context) processinventory.Report
	Services     func(context.Context) servicereport.Report
	Battery      func(context.Context) batteryreport.Report
	Thermal      func(context.Context) thermalreport.Report
	DeviceErrors func(context.Context) deviceerrors.Report
	EventLogs    func(context.Context) eventlogreport.Report
	Graphics     func(context.Context) graphics.Report
}

// UseCase coordinates local snapshots and creates the canonical PC-check
// assessment. It does not run repairs, external tools, or active network tests.
type UseCase struct {
	collectors Collectors
}

// New returns the production use case wired to native, read-only collectors.
func New() *UseCase {
	return &UseCase{collectors: nativeCollectors()}
}

func newWithCollectors(collectors Collectors) *UseCase {
	return &UseCase{collectors: collectors}
}

func nativeCollectors() Collectors {
	return Collectors{
		System: func(ctx context.Context) fieldinventory.Report {
			return fieldinventory.Collect(ctx, false)
		},
		Processes: func(ctx context.Context) processinventory.Report {
			return processinventory.Collect(ctx, processinventory.NewNativeSource(), processinventory.DefaultLimit)
		},
		Services: func(ctx context.Context) servicereport.Report {
			return servicereport.Collect(ctx, servicereport.NewNativeSource(), servicereport.DefaultLimit)
		},
		Battery: func(ctx context.Context) batteryreport.Report {
			return batteryreport.Collect(ctx, batteryreport.NewNativeSource())
		},
		Thermal: func(ctx context.Context) thermalreport.Report {
			return thermalreport.Collect(ctx, thermalreport.NewNativeSource())
		},
		DeviceErrors: func(ctx context.Context) deviceerrors.Report {
			return deviceerrors.Collect(ctx, deviceerrors.NewNativeSource(), deviceerrors.DefaultLimit)
		},
		EventLogs: func(ctx context.Context) eventlogreport.Report {
			return eventlogreport.Collect(ctx, eventlogreport.NewNativeSource(), eventlogreport.DefaultWindowHours, eventlogreport.DefaultLimit)
		},
		Graphics: func(ctx context.Context) graphics.Report {
			return graphics.Collect(ctx, graphics.NewNativeSource())
		},
	}
}

// Collect runs all eight local sources concurrently. Each source receives a
// child context with its own hard deadline, derived from the caller's context.
// A caller can therefore cancel the whole operation without changing the
// timeout or assessment rules of any individual source.
func (useCase *UseCase) Collect(ctx context.Context) assessment.Report {
	if ctx == nil {
		ctx = context.Background()
	}

	var system fieldinventory.Report
	var processes processinventory.Report
	var services servicereport.Report
	var battery batteryreport.Report
	var thermal thermalreport.Report
	var deviceErrors deviceerrors.Report
	var eventLogs eventlogreport.Report
	var graphicsReport graphics.Report

	var wait sync.WaitGroup
	launch := func(timeout time.Duration, collect func(context.Context)) {
		wait.Add(1)
		go func() {
			defer wait.Done()
			sourceCtx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			collect(sourceCtx)
		}()
	}

	launch(systemTimeout, func(sourceCtx context.Context) {
		system = useCase.collectors.System(sourceCtx)
	})
	launch(processesTimeout, func(sourceCtx context.Context) {
		processes = useCase.collectors.Processes(sourceCtx)
	})
	launch(servicesTimeout, func(sourceCtx context.Context) {
		services = useCase.collectors.Services(sourceCtx)
	})
	launch(batteryTimeout, func(sourceCtx context.Context) {
		battery = useCase.collectors.Battery(sourceCtx)
	})
	launch(thermalTimeout, func(sourceCtx context.Context) {
		thermal = useCase.collectors.Thermal(sourceCtx)
	})
	launch(deviceErrorsTimeout, func(sourceCtx context.Context) {
		deviceErrors = useCase.collectors.DeviceErrors(sourceCtx)
	})
	launch(eventLogsTimeout, func(sourceCtx context.Context) {
		eventLogs = useCase.collectors.EventLogs(sourceCtx)
	})
	launch(graphicsTimeout, func(sourceCtx context.Context) {
		graphicsReport = useCase.collectors.Graphics(sourceCtx)
	})

	wait.Wait()
	report := assessment.AssessWithEventLogs(system, processes, services, battery, thermal, deviceErrors, eventLogs)
	return assessment.WithGraphicsReport(report, graphicsReport)
}
