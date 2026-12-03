//go:build darwin && cgo

package eventlogreport

/*
#cgo LDFLAGS: -framework Foundation -framework OSLog
#include "oslog_darwin.h"
*/
import "C"

import (
	"context"
	"errors"
	"time"
)

const macOSUnifiedLogSource = "macos-oslog-store"

type nativeSource struct{}

// NewNativeSource uses Apple's local Unified Logging store. It does not invoke
// the log command, Console, shell commands, or DiagnosticReports export tools.
func NewNativeSource() Source { return nativeSource{} }

func snapshotDarwinUnifiedLog(ctx context.Context, hours, maximum int) (Snapshot, error) {
	if ctx == nil {
		return Snapshot{}, ErrSourceUnavailable
	}
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	if hours < MinWindowHours || hours > MaxWindowHours || maximum < MinLimit || maximum > MaxLimit {
		return Snapshot{}, ErrSourceUnavailable
	}

	entries := make([]C.soptraz_oslog_entry, maximum)
	var inspected C.int32_t
	var returned C.int32_t
	var truncated C.int32_t
	status := C.soptraz_oslog_collect(
		C.int32_t(hours),
		C.int32_t(maximum),
		&entries[0],
		&inspected,
		&returned,
		&truncated,
	)
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	switch status {
	case C.SOPTRAZ_OSLOG_PERMISSION_DENIED:
		return Snapshot{}, ErrSourcePermissionDenied
	case C.SOPTRAZ_OSLOG_UNAVAILABLE:
		return Snapshot{}, ErrSourceUnavailable
	case C.SOPTRAZ_OSLOG_OK:
	default:
		return Snapshot{}, ErrSourceUnavailable
	}
	if inspected < 0 || returned < 0 || int(returned) > len(entries) || returned > inspected {
		return Snapshot{}, ErrSourceUnavailable
	}

	events := make([]RawEvent, 0, int(returned))
	for index := 0; index < int(returned); index++ {
		entry := entries[index]
		created := time.Unix(0, int64(entry.timestamp_ns)).UTC()
		events = append(events, RawEvent{
			Channel:        ChannelUnifiedLog,
			Provider:       C.GoString(&entry.subsystem[0]),
			NativeCategory: C.GoString(&entry.category[0]),
			Level:          uint32(entry.level),
			Severity:       macOSUnifiedLogSeverity(uint32(entry.level)),
			TimeCreated:    &created,
		})
	}

	collectionStatus := CollectionOK
	isTruncated := truncated != 0
	warnings := []Warning{}
	if isTruncated {
		collectionStatus = CollectionPartial
		warnings = append(warnings, Warning{
			Code: "unified_log_scan_limited", Count: 1,
			Message: "La consulta alcanzó el límite de inspección o resultados; puede haber más eventos de nivel error/fault.",
		})
	}
	return Snapshot{
		Source:           macOSUnifiedLogSource,
		CollectionStatus: collectionStatus,
		InspectedCount:   int(inspected),
		Truncated:        isTruncated,
		Channels: []ChannelStatus{{
			Name:             ChannelUnifiedLog,
			CollectionStatus: collectionStatus,
			InspectedCount:   int(inspected),
			Truncated:        isTruncated,
		}},
		Events:   events,
		Warnings: warnings,
	}, nil
}

func (nativeSource) Snapshot(ctx context.Context, hours, maximum int) (Snapshot, error) {
	if ctx == nil {
		return Snapshot{}, ErrSourceUnavailable
	}
	reports := collectDarwinDiagnosticReports(ctx, hours, maximum)
	if err := ctx.Err(); err != nil {
		return reports, nil
	}
	unified, err := snapshotDarwinUnifiedLog(ctx, hours, maximum)
	if err != nil {
		status := CollectionUnavailable
		switch {
		case errors.Is(err, ErrSourcePermissionDenied):
			status = CollectionPermissionDenied
		case errors.Is(err, ErrSourceUnsupported):
			status = CollectionUnsupported
		case errors.Is(err, context.DeadlineExceeded):
			status = CollectionTimedOut
		}
		reports.Channels = append(reports.Channels, ChannelStatus{
			Name:             ChannelUnifiedLog,
			CollectionStatus: status,
		})
		appendDiagnosticWarning(&reports, "unified_log_unavailable", "No se pudo leer Unified Logging; se conserva la cobertura disponible de Diagnostic Reports.")
		reports.CollectionStatus = CollectionPartial
		if reports.Source == "" {
			reports.Source = macOSDiagnosticReportsSource
		}
		reports.Source = macOSUnifiedLogSource + "+" + reports.Source
		return reports, nil
	}
	return mergeDarwinEventSnapshots(unified, reports, maximum), nil
}

func macOSUnifiedLogSeverity(level uint32) string {
	switch level {
	case 5:
		return "critical"
	case 4:
		return "error"
	case 3, 2:
		return "information"
	case 1:
		return "verbose"
	default:
		return "unknown"
	}
}
