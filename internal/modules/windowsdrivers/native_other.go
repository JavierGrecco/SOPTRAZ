//go:build !windows

package windowsdrivers

import "context"

type unsupportedExporter struct{}

func NewNativeExporter() Exporter { return unsupportedExporter{} }

func (unsupportedExporter) Export(context.Context, string, string) error {
	return ErrExporterUnavailable
}
