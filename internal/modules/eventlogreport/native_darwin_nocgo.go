//go:build darwin && !cgo

package eventlogreport

import "context"

type nativeSource struct{}

// NewNativeSource reports unsupported when the native Objective-C bridge
// cannot be built. Cross-compilation never pretends to collect host logs.
func NewNativeSource() Source { return nativeSource{} }

func (nativeSource) Snapshot(ctx context.Context, hours, maximum int) (Snapshot, error) {
	reports := collectDarwinDiagnosticReports(ctx, hours, maximum)
	reports.Source = macOSDiagnosticReportsSource
	reports.Channels = append(reports.Channels, ChannelStatus{
		Name:             ChannelUnifiedLog,
		CollectionStatus: CollectionUnsupported,
	})
	appendDiagnosticWarning(&reports, "unified_log_unsupported_without_cgo", "Unified Logging requiere el puente nativo de macOS con CGO; Diagnostic Reports .ips permanece disponible sin CGO.")
	reports.CollectionStatus = CollectionPartial
	return reports, nil
}
