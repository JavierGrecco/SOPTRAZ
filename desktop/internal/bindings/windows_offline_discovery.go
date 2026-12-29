package bindings

import (
	"context"
	"sync"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsoffline"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsofflinephysical"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	windowsOfflineDiscoveryTimeout        = 20 * time.Second
	windowsOfflineRegistryMetadataTimeout = 2 * time.Minute
	windowsOfflineEVTXProbeTimeout        = 2 * time.Minute
)

// WindowsOfflineDiscoveryBinding exposes bounded, read-only Windows volume
// discovery. It never unlocks volumes or reads hive/event-log contents.
type WindowsOfflineDiscoveryBinding struct {
	mu                sync.RWMutex
	ctx               context.Context
	source            windowsoffline.Source
	snapshotSource    windowsoffline.RegistryHiveSnapshotSource
	evtxStagingSource windowsoffline.EVTXStagingSource
	evtxProbeSource   windowsoffline.EVTXStagedProbeSource
}

func NewWindowsOfflineDiscoveryBinding() *WindowsOfflineDiscoveryBinding {
	return NewWindowsOfflineDiscoveryBindingWithEVTXSources(
		windowsofflinephysical.NewNativeSource(),
		windowsoffline.NewNativeRegistryHiveSnapshotSource(),
		windowsoffline.NewNativeEVTXStagingSource(),
		windowsoffline.NewNativeEVTXProbeSource(),
	)
}

func NewWindowsOfflineDiscoveryBindingWithSource(source windowsoffline.Source) *WindowsOfflineDiscoveryBinding {
	return NewWindowsOfflineDiscoveryBindingWithSources(source, windowsoffline.NewNativeRegistryHiveSnapshotSource())
}

func NewWindowsOfflineDiscoveryBindingWithSources(
	source windowsoffline.Source,
	snapshotSource windowsoffline.RegistryHiveSnapshotSource,
) *WindowsOfflineDiscoveryBinding {
	return NewWindowsOfflineDiscoveryBindingWithEVTXSources(
		source,
		snapshotSource,
		windowsoffline.NewNativeEVTXStagingSource(),
		windowsoffline.NewNativeEVTXProbeSource(),
	)
}

// NewWindowsOfflineDiscoveryBindingWithEVTXSources injects bounded native/fake
// providers without exposing a caller-controlled file path or Event Log query.
func NewWindowsOfflineDiscoveryBindingWithEVTXSources(
	source windowsoffline.Source,
	snapshotSource windowsoffline.RegistryHiveSnapshotSource,
	evtxStagingSource windowsoffline.EVTXStagingSource,
	evtxProbeSource windowsoffline.EVTXStagedProbeSource,
) *WindowsOfflineDiscoveryBinding {
	return &WindowsOfflineDiscoveryBinding{
		source:            source,
		snapshotSource:    snapshotSource,
		evtxStagingSource: evtxStagingSource,
		evtxProbeSource:   evtxProbeSource,
	}
}

func (*WindowsOfflineDiscoveryBinding) ServiceName() string {
	return "SOPTRAZ Field Windows Offline Discovery"
}

func (binding *WindowsOfflineDiscoveryBinding) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	if binding == nil {
		return ErrBindingNotStarted
	}
	binding.mu.Lock()
	defer binding.mu.Unlock()
	if binding.ctx != nil {
		return ErrBindingStarted
	}
	if ctx == nil {
		ctx = context.Background()
	}
	binding.ctx = ctx
	return nil
}

func (binding *WindowsOfflineDiscoveryBinding) ServiceShutdown() error {
	if binding == nil {
		return nil
	}
	binding.mu.Lock()
	binding.ctx = nil
	binding.mu.Unlock()
	return nil
}

// GetWindowsOfflineDiscoveryReport returns the same read-only discovery
// contract used by the CLI. Unsupported platforms are represented explicitly
// in the report, not disguised as an empty inventory.
func (binding *WindowsOfflineDiscoveryBinding) GetWindowsOfflineDiscoveryReport() (windowsoffline.Report, error) {
	if binding == nil {
		return windowsoffline.Report{}, ErrBindingNotStarted
	}
	binding.mu.RLock()
	ctx, source := binding.ctx, binding.source
	binding.mu.RUnlock()
	if ctx == nil {
		return windowsoffline.Report{}, ErrBindingNotStarted
	}
	scanCtx, cancel := context.WithTimeout(ctx, windowsOfflineDiscoveryTimeout)
	defer cancel()
	return windowsoffline.Collect(scanCtx, source), nil
}

// SelectWindowsOfflineInstallation re-enumerates current volumes before
// confirming the stable candidate token. It does not read the Registry.
func (binding *WindowsOfflineDiscoveryBinding) SelectWindowsOfflineInstallation(selectionID string) (windowsoffline.SelectionReport, error) {
	if binding == nil {
		return windowsoffline.SelectionReport{}, ErrBindingNotStarted
	}
	binding.mu.RLock()
	ctx, source := binding.ctx, binding.source
	binding.mu.RUnlock()
	if ctx == nil {
		return windowsoffline.SelectionReport{}, ErrBindingNotStarted
	}
	scanCtx, cancel := context.WithTimeout(ctx, windowsOfflineDiscoveryTimeout)
	defer cancel()
	return windowsoffline.SelectInstallation(scanCtx, source, selectionID), nil
}

// ReadWindowsOfflineRegistryMetadata revalidates the installation and reads
// only the fixed SOFTWARE/SYSTEM allowlists. It exposes no generic registry API.
func (binding *WindowsOfflineDiscoveryBinding) ReadWindowsOfflineRegistryMetadata(selectionID string) (windowsoffline.SelectedRegistryMetadataBundleReport, error) {
	if binding == nil {
		return windowsoffline.SelectedRegistryMetadataBundleReport{}, ErrBindingNotStarted
	}
	binding.mu.RLock()
	ctx, source, snapshotSource := binding.ctx, binding.source, binding.snapshotSource
	binding.mu.RUnlock()
	if ctx == nil {
		return windowsoffline.SelectedRegistryMetadataBundleReport{}, ErrBindingNotStarted
	}
	scanCtx, cancel := context.WithTimeout(ctx, windowsOfflineRegistryMetadataTimeout)
	defer cancel()
	return windowsoffline.ReadSelectedRegistryMetadataBundle(scanCtx, source, snapshotSource, selectionID), nil
}

// ProbeWindowsOfflineEVTX revalidates the selected Windows installation and
// analyzes a bounded sample from the allowlisted System/Application log through private staging.
// It returns normalized allowlisted summaries, never raw XML or localized messages.
func (binding *WindowsOfflineDiscoveryBinding) ProbeWindowsOfflineEVTX(
	selectionID string,
	channel string,
) (windowsoffline.SelectedOfflineEVTXProbeReport, error) {
	if binding == nil {
		return windowsoffline.SelectedOfflineEVTXProbeReport{}, ErrBindingNotStarted
	}
	binding.mu.RLock()
	ctx, source := binding.ctx, binding.source
	stagingSource, probeSource := binding.evtxStagingSource, binding.evtxProbeSource
	binding.mu.RUnlock()
	if ctx == nil {
		return windowsoffline.SelectedOfflineEVTXProbeReport{}, ErrBindingNotStarted
	}
	probeCtx, cancel := context.WithTimeout(ctx, windowsOfflineEVTXProbeTimeout)
	defer cancel()
	return windowsoffline.ProbeSelectedOfflineEVTX(
		probeCtx, source, stagingSource, probeSource, selectionID, channel,
	), nil
}
