//go:build windows

package securityevidence

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	securityEventSource      = "windows-event-log-security"
	evtQueryChannelPath      = 0x00000001
	evtQueryReverseDirection = 0x00000200
	evtRenderEventXML        = 1
	securityEvtBatchSize     = 16
	minSecurityScanEntries   = 256
	maxSecurityScanEntries   = 12000
)

var (
	securityEventDLL      = windows.NewLazySystemDLL("wevtapi.dll")
	securityEvtQueryProc  = securityEventDLL.NewProc("EvtQuery")
	securityEvtNextProc   = securityEventDLL.NewProc("EvtNext")
	securityEvtRenderProc = securityEventDLL.NewProc("EvtRender")
	securityEvtCloseProc  = securityEventDLL.NewProc("EvtClose")
)

type nativeProvider struct{}

func NewNativeProvider() Provider { return nativeProvider{} }

func (nativeProvider) Snapshot(ctx context.Context, hours, maximum int, includeProcesses bool) (Snapshot, error) {
	if ctx == nil {
		return Snapshot{}, ErrUnavailable
	}
	if err := ValidateWindow(hours, maximum); err != nil {
		return Snapshot{}, ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	for _, procedure := range []*windows.LazyProc{securityEvtQueryProc, securityEvtNextProc, securityEvtRenderProc, securityEvtCloseProc} {
		if err := procedure.Find(); err != nil {
			return Snapshot{}, ErrUnavailable
		}
	}

	channel, err := windows.UTF16PtrFromString("Security")
	if err != nil {
		return Snapshot{}, ErrUnavailable
	}
	queryText := securityEventQuery(hours, includeProcesses)
	query, err := windows.UTF16PtrFromString(queryText)
	if err != nil {
		return Snapshot{}, ErrUnavailable
	}
	handle, _, queryErr := securityEvtQueryProc.Call(
		0,
		uintptr(unsafe.Pointer(channel)),
		uintptr(unsafe.Pointer(query)),
		evtQueryChannelPath|evtQueryReverseDirection,
	)
	runtime.KeepAlive(channel)
	runtime.KeepAlive(query)
	if handle == 0 {
		if errors.Is(queryErr, windows.ERROR_ACCESS_DENIED) {
			return Snapshot{}, ErrPermissionDenied
		}
		return Snapshot{}, fmt.Errorf("%w: Security channel query failed", ErrUnavailable)
	}
	defer func() { _, _, _ = securityEvtCloseProc.Call(handle) }()

	snapshot := Snapshot{
		Source:           securityEventSource,
		CollectionStatus: CollectionOK,
		Events:           []Event{},
		Warnings:         []Warning{},
	}
	scanLimit := securityEventScanLimit(maximum)
	for snapshot.InspectedCount < scanLimit {
		if err := ctx.Err(); err != nil {
			snapshot.CollectionStatus = CollectionPartial
			appendSecurityWarning(&snapshot.Warnings, "collection_interrupted", "La lectura se interrumpió; el informe es parcial.", 1)
			break
		}
		capacity := min(securityEvtBatchSize, scanLimit-snapshot.InspectedCount)
		handles := make([]uintptr, capacity)
		var returned uint32
		ok, _, nextErr := securityEvtNextProc.Call(
			handle,
			uintptr(capacity),
			uintptr(unsafe.Pointer(&handles[0])),
			0,
			0,
			uintptr(unsafe.Pointer(&returned)),
		)
		runtime.KeepAlive(handles)
		if ok == 0 {
			closeSecurityHandles(handles)
			if errors.Is(nextErr, windows.ERROR_NO_MORE_ITEMS) {
				break
			}
			if errors.Is(nextErr, windows.ERROR_ACCESS_DENIED) {
				if len(snapshot.Events) == 0 {
					return Snapshot{}, ErrPermissionDenied
				}
			}
			if len(snapshot.Events) == 0 {
				return Snapshot{}, fmt.Errorf("%w: Security event enumeration failed", ErrUnavailable)
			}
			snapshot.CollectionStatus = CollectionPartial
			appendSecurityWarning(&snapshot.Warnings, "event_enumeration_incomplete", "Windows no pudo continuar enumerando el canal Security.", 1)
			break
		}
		if returned > uint32(len(handles)) {
			closeSecurityHandles(handles)
			snapshot.CollectionStatus = CollectionPartial
			appendSecurityWarning(&snapshot.Warnings, "event_batch_invalid", "Windows devolvió un lote de eventos con tamaño no válido.", 1)
			break
		}
		if returned == 0 {
			break
		}

		for index, eventHandle := range handles[:returned] {
			snapshot.InspectedCount++
			rawXML, renderErr := renderSecurityEventXML(eventHandle)
			_, _, _ = securityEvtCloseProc.Call(eventHandle)
			if renderErr != nil {
				appendSecurityWarning(&snapshot.Warnings, "event_render_failed", "Se omitió un evento que Windows no pudo representar en XML.", 1)
				continue
			}
			parsed, parseErr := parseWindowsSecurityEventXML(rawXML, includeProcesses)
			if parseErr != nil {
				appendSecurityWarning(&snapshot.Warnings, "event_parse_failed", "Se omitió un registro fuera del contrato de eventos admitidos.", 1)
				continue
			}
			snapshot.Events = append(snapshot.Events, parsed.Event)
			if len(snapshot.Events) >= maximum {
				closeSecurityHandles(handles[index+1 : returned])
				snapshot.Truncated = true
				snapshot.CollectionStatus = CollectionPartial
				appendSecurityWarning(&snapshot.Warnings, "event_limit_reached", "Se alcanzó el límite de eventos; puede haber más registros en el período.", 1)
				return snapshot, nil
			}
		}
	}
	if snapshot.InspectedCount >= scanLimit {
		snapshot.Truncated = true
		snapshot.CollectionStatus = CollectionPartial
		appendSecurityWarning(&snapshot.Warnings, "event_scan_limit_reached", "Se alcanzó el límite de inspección; puede haber más registros en el período.", 1)
	}
	if len(snapshot.Warnings) > 0 && snapshot.CollectionStatus == CollectionOK {
		snapshot.CollectionStatus = CollectionPartial
	}
	return snapshot, nil
}

func securityEventIDs(includeProcesses bool) []uint32 {
	return QueriedEventIDs(includeProcesses)
}

func securityEventQuery(hours int, includeProcesses bool) string {
	ids := securityEventIDs(includeProcesses)
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		parts = append(parts, "EventID="+strconv.FormatUint(uint64(id), 10))
	}
	milliseconds := hours * 60 * 60 * 1000
	return "*[System[(" + strings.Join(parts, " or ") + ") and TimeCreated[timediff(@SystemTime) <= " + strconv.Itoa(milliseconds) + "]]]"
}

func securityEventScanLimit(maximum int) int {
	limit := maximum * 20
	if limit < minSecurityScanEntries {
		return minSecurityScanEntries
	}
	if limit > maxSecurityScanEntries {
		return maxSecurityScanEntries
	}
	return limit
}

func renderSecurityEventXML(eventHandle uintptr) (string, error) {
	var required uint32
	var propertyCount uint32
	ok, _, renderErr := securityEvtRenderProc.Call(
		0, eventHandle, evtRenderEventXML, 0, 0,
		uintptr(unsafe.Pointer(&required)),
		uintptr(unsafe.Pointer(&propertyCount)),
	)
	if ok != 0 || !errors.Is(renderErr, windows.ERROR_INSUFFICIENT_BUFFER) {
		return "", ErrUnavailable
	}
	if required == 0 || required > maxSecurityEventXMLBytes {
		return "", ErrUnavailable
	}
	buffer := make([]uint16, (int(required)+1)/2)
	var used uint32
	ok, _, renderErr = securityEvtRenderProc.Call(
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

func appendSecurityWarning(warnings *[]Warning, code, message string, count int) {
	if count <= 0 {
		return
	}
	for index := range *warnings {
		if (*warnings)[index].Code == code {
			(*warnings)[index].Count += count
			return
		}
	}
	*warnings = append(*warnings, Warning{Code: code, Count: count, Message: message})
}

func closeSecurityHandles(handles []uintptr) {
	for _, handle := range handles {
		if handle != 0 {
			_, _, _ = securityEvtCloseProc.Call(handle)
		}
	}
}
