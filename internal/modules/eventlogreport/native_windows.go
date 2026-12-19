//go:build windows

package eventlogreport

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	windowsEventSource         = "windows-event-log-api"
	evtQueryChannelPath        = 0x00000001
	evtQueryReverseDirection   = 0x00000200
	evtRenderEventXML          = 1
	evtBatchSize               = 16
	minWindowsEventScanEntries = 512
	maxWindowsEventScanEntries = 20000
)

var (
	eventLogDLL   = windows.NewLazySystemDLL("wevtapi.dll")
	evtQueryProc  = eventLogDLL.NewProc("EvtQuery")
	evtNextProc   = eventLogDLL.NewProc("EvtNext")
	evtRenderProc = eventLogDLL.NewProc("EvtRender")
	evtCloseProc  = eventLogDLL.NewProc("EvtClose")
)

type nativeSource struct{}

// NewNativeSource returns the Windows Event Log API adapter. It does not
// invoke Event Viewer, PowerShell, wevtutil, or arbitrary shell commands.
func NewNativeSource() Source { return nativeSource{} }

func (nativeSource) Snapshot(ctx context.Context, hours, maximum int) (Snapshot, error) {
	if ctx == nil {
		return Snapshot{}, ErrSourceUnavailable
	}
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	if hours < MinWindowHours || hours > MaxWindowHours || maximum < MinLimit || maximum > MaxLimit {
		return Snapshot{}, ErrSourceUnavailable
	}
	for _, procedure := range []*windows.LazyProc{evtQueryProc, evtNextProc, evtRenderProc, evtCloseProc} {
		if err := procedure.Find(); err != nil {
			return Snapshot{}, ErrSourceUnavailable
		}
	}

	snapshot := Snapshot{
		Source:           windowsEventSource,
		CollectionStatus: CollectionOK,
		Channels:         []ChannelStatus{},
		Events:           []RawEvent{},
		Warnings:         []Warning{},
	}
	successfulChannels := 0
	permissionDenied := 0
	for _, channel := range []string{"System", "Application"} {
		if err := ctx.Err(); err != nil {
			snapshot.CollectionStatus = CollectionPartial
			snapshot.Warnings = appendWindowsEventWarning(
				snapshot.Warnings,
				"event_collection_interrupted",
				"La lectura de registros se interrumpió; el resultado es parcial.",
				1,
			)
			break
		}
		events, inspected, truncated, warnings, err := queryWindowsEventChannel(ctx, channel, hours, maximum)
		status := windowsEventChannelCollectionStatus(err, len(warnings))
		if err != nil {
			snapshot.CollectionStatus = CollectionPartial
			if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
				permissionDenied++
			}
			snapshot.Warnings = appendWindowsEventWarning(
				snapshot.Warnings,
				"event_channel_query_incomplete",
				"No se pudo completar la consulta de uno de los canales de eventos.",
				1,
			)
		} else {
			successfulChannels++
		}
		if status != CollectionOK {
			snapshot.CollectionStatus = CollectionPartial
		}
		snapshot.Channels = append(snapshot.Channels, ChannelStatus{
			Name: channel, CollectionStatus: status, InspectedCount: inspected, Truncated: truncated,
		})
		snapshot.Events = append(snapshot.Events, events...)
		snapshot.InspectedCount += inspected
		snapshot.Truncated = snapshot.Truncated || truncated
		for _, warning := range warnings {
			snapshot.Warnings = appendWindowsEventWarning(
				snapshot.Warnings, warning.Code, warning.Message, warning.Count,
			)
		}
		if truncated {
			snapshot.CollectionStatus = CollectionPartial
		}
	}

	if successfulChannels == 0 && len(snapshot.Events) == 0 {
		if permissionDenied > 0 {
			return Snapshot{}, ErrSourcePermissionDenied
		}
		if ctx.Err() != nil {
			return Snapshot{}, ctx.Err()
		}
		return Snapshot{}, ErrSourceUnavailable
	}
	return snapshot, nil
}

// windowsEventChannelCollectionStatus keeps channel-level status aligned with
// skipped records, query failures, permission failures and cancellation.
func windowsEventChannelCollectionStatus(err error, warningCount int) string {
	switch {
	case errors.Is(err, windows.ERROR_ACCESS_DENIED):
		return CollectionPermissionDenied
	case errors.Is(err, context.DeadlineExceeded):
		return CollectionTimedOut
	case errors.Is(err, context.Canceled):
		return CollectionUnavailable
	case err != nil || warningCount > 0:
		return CollectionPartial
	default:
		return CollectionOK
	}
}

// appendWindowsEventWarning bounds warning memory by the number of distinct
// warning codes, not by the number of malformed native records.
func appendWindowsEventWarning(warnings []Warning, code, message string, count int) []Warning {
	if count <= 0 {
		return warnings
	}
	for index := range warnings {
		if warnings[index].Code == code {
			warnings[index].Count += count
			return warnings
		}
	}
	return append(warnings, Warning{Code: code, Count: count, Message: message})
}

// windowsEventScanLimit caps native records inspected per channel separately
// from the maximum number of valid events returned.
func windowsEventScanLimit(maximum int) int {
	limit := maximum * 64
	if limit < minWindowsEventScanEntries {
		limit = minWindowsEventScanEntries
	}
	if limit > maxWindowsEventScanEntries {
		limit = maxWindowsEventScanEntries
	}
	return limit
}

func queryWindowsEventChannel(
	ctx context.Context,
	channel string,
	hours int,
	maximum int,
) ([]RawEvent, int, bool, []Warning, error) {
	// EvtQuery returns a query handle that must only be used on the OS thread
	// that created it. Keep query, next, render and close on that same thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	path, err := windows.UTF16PtrFromString(channel)
	if err != nil {
		return nil, 0, false, nil, ErrSourceUnavailable
	}
	windowMilliseconds := hours * 60 * 60 * 1000
	eventFilter := "(Level=1 or Level=2 or Level=3)"
	if channel == "System" {
		eventFilter = "(Level=1 or Level=2 or Level=3 or EventID=12 or EventID=13 or EventID=19 or EventID=1074 or EventID=6005 or EventID=6006 or EventID=6009)"
	}
	queryText := fmt.Sprintf(
		"*[System[%s and TimeCreated[timediff(@SystemTime) <= %d]]]",
		eventFilter,
		windowMilliseconds,
	)
	query, err := windows.UTF16PtrFromString(queryText)
	if err != nil {
		return nil, 0, false, nil, ErrSourceUnavailable
	}

	handle, _, callErr := evtQueryProc.Call(
		0,
		uintptr(unsafe.Pointer(path)),
		uintptr(unsafe.Pointer(query)),
		evtQueryChannelPath|evtQueryReverseDirection,
	)
	runtime.KeepAlive(path)
	runtime.KeepAlive(query)
	if handle == 0 {
		if errors.Is(callErr, windows.ERROR_ACCESS_DENIED) {
			return nil, 0, false, nil, windows.ERROR_ACCESS_DENIED
		}
		return nil, 0, false, nil, ErrSourceUnavailable
	}
	defer func() { _, _, _ = evtCloseProc.Call(handle) }()

	events := make([]RawEvent, 0, min(maximum, 64))
	warnings := []Warning{}
	inspected := 0
	scanLimit := windowsEventScanLimit(maximum)

	for inspected < scanLimit {
		if err := ctx.Err(); err != nil {
			return events, inspected, false, warnings, err
		}
		batchCapacity := min(evtBatchSize, scanLimit-inspected)
		handles := make([]uintptr, batchCapacity)
		var returned uint32
		ok, _, nextErr := evtNextProc.Call(
			handle,
			uintptr(batchCapacity),
			uintptr(unsafe.Pointer(&handles[0])),
			0,
			0,
			uintptr(unsafe.Pointer(&returned)),
		)
		runtime.KeepAlive(handles)
		if ok == 0 {
			if errors.Is(nextErr, windows.ERROR_NO_MORE_ITEMS) {
				return events, inspected, false, warnings, nil
			}
			return events, inspected, false, warnings, nextErr
		}
		if returned > uint32(len(handles)) {
			for _, eventHandle := range handles {
				if eventHandle != 0 {
					_, _, _ = evtCloseProc.Call(eventHandle)
				}
			}
			warnings = appendWindowsEventWarning(
				warnings, "event_batch_invalid",
				"Windows devolvió un lote de eventos con tamaño no válido.", 1,
			)
			return events, inspected, true, warnings, ErrSourceUnavailable
		}
		if returned == 0 {
			return events, inspected, false, warnings, nil
		}

		for index, eventHandle := range handles[:returned] {
			inspected++
			rawXML, renderErr := renderWindowsEventXML(eventHandle)
			_, _, _ = evtCloseProc.Call(eventHandle)
			if renderErr != nil {
				warnings = appendWindowsEventWarning(
					warnings, "event_render_failed",
					"Se omitió un evento que Windows no pudo representar en formato XML.", 1,
				)
				continue
			}
			raw, parseErr := parseEventXML(rawXML)
			if parseErr != nil {
				warnings = appendWindowsEventWarning(
					warnings, "event_parse_failed",
					"Se omitió un registro con estructura o campos fuera del contrato esperado.", 1,
				)
				continue
			}
			events = append(events, raw)
			if len(events) >= maximum {
				for _, pendingHandle := range handles[index+1 : returned] {
					if pendingHandle != 0 {
						_, _, _ = evtCloseProc.Call(pendingHandle)
					}
				}
				warnings = appendWindowsEventWarning(
					warnings, "event_channel_limit",
					"Se alcanzó el límite de eventos válidos del canal; puede haber más eventos en el período.", 1,
				)
				return events, inspected, true, warnings, nil
			}
		}
	}

	warnings = appendWindowsEventWarning(
		warnings, "event_channel_scan_limit",
		"Se alcanzó el límite de inspección del canal; puede haber más eventos en el período.", 1,
	)
	return events, inspected, true, warnings, nil
}

func renderWindowsEventXML(eventHandle uintptr) (string, error) {
	var required uint32
	var propertyCount uint32
	ok, _, renderErr := evtRenderProc.Call(
		0, eventHandle, evtRenderEventXML, 0, 0,
		uintptr(unsafe.Pointer(&required)),
		uintptr(unsafe.Pointer(&propertyCount)),
	)
	if ok != 0 || !errors.Is(renderErr, windows.ERROR_INSUFFICIENT_BUFFER) {
		return "", ErrSourceUnavailable
	}
	if required == 0 || required > maxEventXMLBytes {
		return "", ErrSourceUnavailable
	}
	buffer := make([]uint16, (int(required)+1)/2)
	var used uint32
	ok, _, renderErr = evtRenderProc.Call(
		0, eventHandle, evtRenderEventXML,
		uintptr(len(buffer)*2),
		uintptr(unsafe.Pointer(&buffer[0])),
		uintptr(unsafe.Pointer(&used)),
		uintptr(unsafe.Pointer(&propertyCount)),
	)
	runtime.KeepAlive(buffer)
	if ok == 0 || used > uint32(len(buffer)*2) {
		return "", renderErr
	}
	return windows.UTF16ToString(buffer), nil
}
