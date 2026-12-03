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
	windowsEventSource       = "windows-event-log-api"
	evtQueryChannelPath      = 0x00000001
	evtQueryReverseDirection = 0x00000200
	evtRenderEventXML        = 1
	evtBatchSize             = 16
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
			snapshot.Warnings = append(snapshot.Warnings, Warning{
				Code: "event_collection_interrupted", Count: 1,
				Message: "La lectura de registros se interrumpió; el resultado es parcial.",
			})
			break
		}
		events, truncated, warnings, err := queryWindowsEventChannel(ctx, channel, hours, maximum)
		status := windowsEventChannelCollectionStatus(err, len(warnings))
		if err != nil {
			snapshot.CollectionStatus = CollectionPartial
			if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
				permissionDenied++
			}
			snapshot.Warnings = append(snapshot.Warnings, Warning{
				Code: "event_channel_query_incomplete", Count: 1,
				Message: "No se pudo completar la consulta de uno de los canales de eventos.",
			})
		} else {
			successfulChannels++
		}
		if status != CollectionOK {
			snapshot.CollectionStatus = CollectionPartial
		}
		snapshot.Channels = append(snapshot.Channels, ChannelStatus{
			Name: channel, CollectionStatus: status, InspectedCount: len(events), Truncated: truncated,
		})
		snapshot.Events = append(snapshot.Events, events...)
		snapshot.InspectedCount += len(events)
		snapshot.Truncated = snapshot.Truncated || truncated
		snapshot.Warnings = append(snapshot.Warnings, warnings...)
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

func queryWindowsEventChannel(
	ctx context.Context,
	channel string,
	hours int,
	maximum int,
) ([]RawEvent, bool, []Warning, error) {
	path, err := windows.UTF16PtrFromString(channel)
	if err != nil {
		return nil, false, nil, ErrSourceUnavailable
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
		return nil, false, nil, ErrSourceUnavailable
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
			return nil, false, nil, windows.ERROR_ACCESS_DENIED
		}
		return nil, false, nil, ErrSourceUnavailable
	}
	defer func() { _, _, _ = evtCloseProc.Call(handle) }()

	events := make([]RawEvent, 0, min(maximum, 64))
	warnings := []Warning{}
	for len(events) < maximum {
		if err := ctx.Err(); err != nil {
			return events, false, warnings, err
		}
		batchCapacity := min(evtBatchSize, maximum-len(events))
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
				return events, false, warnings, nil
			}
			return events, false, warnings, nextErr
		}
		if returned > uint32(len(handles)) {
			return events, true, append(warnings, Warning{
				Code: "event_batch_invalid", Count: 1,
				Message: "Windows devolvió un lote de eventos con tamaño no válido.",
			}), ErrSourceUnavailable
		}
		for _, eventHandle := range handles[:returned] {
			rawXML, renderErr := renderWindowsEventXML(eventHandle)
			_, _, _ = evtCloseProc.Call(eventHandle)
			if renderErr != nil {
				warnings = append(warnings, Warning{
					Code: "event_render_failed", Count: 1,
					Message: "Se omitió un evento que Windows no pudo representar en formato XML.",
				})
				continue
			}
			raw, parseErr := parseEventXML(rawXML)
			if parseErr != nil {
				warnings = append(warnings, Warning{
					Code: "event_parse_failed", Count: 1,
					Message: "Se omitió un registro con estructura o campos fuera del contrato esperado.",
				})
				continue
			}
			events = append(events, raw)
			if len(events) >= maximum {
				break
			}
		}
		if returned == 0 {
			return events, false, warnings, nil
		}
	}
	return events, true, append(warnings, Warning{
		Code: "event_channel_limit", Count: 1,
		Message: "Se alcanzó el límite de lectura del canal; puede haber más eventos en el período.",
	}), nil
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
