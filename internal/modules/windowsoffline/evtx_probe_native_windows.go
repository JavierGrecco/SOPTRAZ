//go:build windows

package windowsoffline

import (
	"context"
	"errors"
	"path/filepath"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	evtQueryFilePath          = 0x00000002
	evtQueryForwardDirection  = 0x00000100
	evtRenderEventXML         = 1
	evtxProbeMaxFileBytes     = EVTXStagedMaxFileBytes
	evtxProbeMaxRenderedBytes = 1 << 20
	evtxProbeNextTimeoutMs    = 5000
)

var (
	evtxProbeDLL        = windows.NewLazySystemDLL("wevtapi.dll")
	evtxProbeQueryProc  = evtxProbeDLL.NewProc("EvtQuery")
	evtxProbeNextProc   = evtxProbeDLL.NewProc("EvtNext")
	evtxProbeRenderProc = evtxProbeDLL.NewProc("EvtRender")
	evtxProbeCloseProc  = evtxProbeDLL.NewProc("EvtClose")
)

type nativeEVTXProbeSource struct{}

func (nativeEVTXProbeSource) Probe(ctx context.Context, fixturePath string) EVTXProbeReport {
	if err := validateEVTXProbeFixturePath(fixturePath); err != nil {
		report := newEVTXProbeReport()
		report.ErrorStage = "fixture_validation"
		report.addProbeWarning("evtx_probe_fixture_rejected", "La ruta del archivo de prueba no cumple el contrato.")
		return report
	}
	return nativeEVTXProbeSource{}.probePath(ctx, fixturePath, windows.FILE_SHARE_READ)
}

func (nativeEVTXProbeSource) ProbeStaged(ctx context.Context, staged *EVTXStagedFile) EVTXProbeReport {
	if staged == nil || validateEVTXStagedPath(staged.path) != nil {
		report := newEVTXProbeReport()
		report.ErrorStage = "staging_validation"
		report.addProbeWarning("evtx_probe_staging_rejected", "La copia privada no cumple el contrato de ruta local.")
		return report
	}
	// The staging lease holds a writable/deletable handle open with a restrictive
	// share mode. This read-only query handle must share those existing rights.
	return nativeEVTXProbeSource{}.probePath(
		ctx, staged.path, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
	)
}

func (nativeEVTXProbeSource) probePath(ctx context.Context, path string, shareMode uint32) (report EVTXProbeReport) {
	report = newEVTXProbeReport()
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		report.Status = EVTXProbePartial
		report.ErrorStage = "cancelled"
		report.addProbeWarning("evtx_probe_interrupted", "La comprobación se interrumpió antes de abrir el archivo.")
		return report
	}

	cleanPath := filepath.Clean(path)
	pathPtr, err := windows.UTF16PtrFromString(cleanPath)
	if err != nil {
		report.ErrorStage = "fixture_path"
		report.addProbeWarning("evtx_probe_fixture_path_invalid", "No se pudo codificar la ruta del archivo EVTX de prueba.")
		return report
	}

	fileHandle, err := windows.CreateFile(
		pathPtr,
		windows.FILE_READ_DATA|windows.FILE_READ_ATTRIBUTES|windows.SYNCHRONIZE,
		shareMode,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_SEQUENTIAL_SCAN,
		0,
	)
	runtime.KeepAlive(pathPtr)
	if err != nil {
		report.ErrorStage = "fixture_open"
		report.addProbeWarning("evtx_probe_fixture_open_failed", "No se pudo abrir el EVTX de prueba en modo de solo lectura.")
		return report
	}
	defer windows.CloseHandle(fileHandle)

	before, err := windowsEVTXProbeFileInfo(fileHandle)
	if err != nil {
		report.ErrorStage = "fixture_validation"
		report.addProbeWarning("evtx_probe_fixture_unsafe", "El archivo de prueba es un reparse point, directorio, dispositivo o no pudo validarse.")
		return report
	}
	size := uint64(before.FileSizeHigh)<<32 | uint64(before.FileSizeLow)
	if size < 4096 || size > evtxProbeMaxFileBytes {
		report.ErrorStage = "fixture_size"
		report.addProbeWarning("evtx_probe_fixture_size_rejected", "El EVTX de prueba debe medir entre 4 KiB y 64 MiB.")
		return report
	}
	report.FileSizeBytes = int64(size)

	for _, procedure := range []*windows.LazyProc{
		evtxProbeQueryProc, evtxProbeNextProc, evtxProbeRenderProc, evtxProbeCloseProc,
	} {
		if err := procedure.Find(); err != nil {
			report.Status = EVTXProbeUnsupported
			report.ErrorStage = "api_load"
			report.addProbeWarning("evtx_probe_api_unavailable", "Wevtapi.dll o alguna función requerida no está disponible en este entorno.")
			return report
		}
	}
	report.APIAvailable = true

	if err := ctx.Err(); err != nil {
		report.Status = EVTXProbePartial
		report.ErrorStage = "cancelled"
		report.addProbeWarning("evtx_probe_interrupted", "La comprobación se interrumpió antes de crear la consulta.")
		return report
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer func() {
		after, infoErr := windowsEVTXProbeFileInfo(fileHandle)
		if infoErr != nil || !sameWindowsEVTXProbeFileInfo(before, after) {
			report.Status = EVTXProbePartial
			report.ErrorStage = "fixture_changed"
			report.addProbeWarning("evtx_probe_fixture_changed", "La identidad o metadatos del archivo cambiaron durante la consulta; el resultado no se considera completo.")
		}
	}()

	handle, _, queryErr := evtxProbeQueryProc.Call(
		0,
		uintptr(unsafe.Pointer(pathPtr)),
		0,
		evtQueryFilePath|evtQueryForwardDirection,
	)
	runtime.KeepAlive(pathPtr)
	if handle == 0 {
		report.Status = EVTXProbePartial
		report.ErrorStage = "evt_query"
		report.addProbeWarning("evtx_probe_query_failed", "EvtQueryFilePath no pudo abrir la consulta sobre el EVTX de prueba.")
		_ = queryErr
		return report
	}
	report.QuerySucceeded = true
	defer func() {
		ok, _, _ := evtxProbeCloseProc.Call(handle)
		report.QueryClosed = ok != 0
		if !report.QueryClosed {
			report.Status = EVTXProbePartial
			report.ErrorStage = "evt_close_query"
			report.addProbeWarning("evtx_probe_query_close_failed", "Windows no confirmó el cierre del handle de consulta.")
		}
	}()

	if err := ctx.Err(); err != nil {
		report.Status = EVTXProbePartial
		report.ErrorStage = "cancelled"
		report.addProbeWarning("evtx_probe_interrupted", "La comprobación se interrumpió antes de recuperar el evento de prueba.")
		return report
	}

	var eventHandles [1]uintptr
	var returned uint32
	ok, _, nextErr := evtxProbeNextProc.Call(
		handle,
		1,
		uintptr(unsafe.Pointer(&eventHandles[0])),
		evtxProbeNextTimeoutMs,
		0,
		uintptr(unsafe.Pointer(&returned)),
	)
	runtime.KeepAlive(eventHandles)
	if ok == 0 || returned != 1 || eventHandles[0] == 0 {
		report.Status = EVTXProbePartial
		report.ErrorStage = "evt_next"
		if errors.Is(nextErr, windows.ERROR_NO_MORE_ITEMS) {
			report.addProbeWarning("evtx_probe_fixture_empty", "La consulta se abrió, pero el EVTX de prueba no contiene eventos para recuperar.")
		} else {
			report.addProbeWarning("evtx_probe_next_failed", "EvtNext no pudo recuperar un evento válido del EVTX de prueba.")
		}
		if eventHandles[0] != 0 {
			closed, _, _ := evtxProbeCloseProc.Call(eventHandles[0])
			report.EventClosed = closed != 0
		}
		return report
	}
	report.EventRetrieved = true
	eventHandle := eventHandles[0]
	defer func() {
		closed, _, _ := evtxProbeCloseProc.Call(eventHandle)
		report.EventClosed = closed != 0
		if !report.EventClosed {
			report.Status = EVTXProbePartial
			report.ErrorStage = "evt_close_event"
			report.addProbeWarning("evtx_probe_event_close_failed", "Windows no confirmó el cierre del handle de evento.")
		}
	}()

	if err := ctx.Err(); err != nil {
		report.Status = EVTXProbePartial
		report.ErrorStage = "cancelled"
		report.addProbeWarning("evtx_probe_interrupted", "La comprobación se interrumpió antes de renderizar el evento.")
		return report
	}

	var required uint32
	var propertyCount uint32
	ok, _, renderErr := evtxProbeRenderProc.Call(
		0, eventHandle, evtRenderEventXML, 0, 0,
		uintptr(unsafe.Pointer(&required)),
		uintptr(unsafe.Pointer(&propertyCount)),
	)
	if ok != 0 || !errors.Is(renderErr, windows.ERROR_INSUFFICIENT_BUFFER) ||
		required == 0 || required > evtxProbeMaxRenderedBytes || required%2 != 0 {
		report.Status = EVTXProbePartial
		report.ErrorStage = "evt_render_size"
		report.addProbeWarning("evtx_probe_render_size_failed", "EvtRender no devolvió un tamaño XML válido y acotado.")
		return report
	}

	buffer := make([]uint16, int(required)/2)
	defer clear(buffer)
	var used uint32
	ok, _, renderErr = evtxProbeRenderProc.Call(
		0,
		eventHandle,
		evtRenderEventXML,
		uintptr(len(buffer)*2),
		uintptr(unsafe.Pointer(&buffer[0])),
		uintptr(unsafe.Pointer(&used)),
		uintptr(unsafe.Pointer(&propertyCount)),
	)
	runtime.KeepAlive(buffer)
	if ok == 0 || used == 0 || used > uint32(len(buffer)*2) {
		report.Status = EVTXProbePartial
		report.ErrorStage = "evt_render"
		report.addProbeWarning("evtx_probe_render_failed", "EvtRender no pudo representar el evento dentro del límite; no se conservó XML.")
		_ = renderErr
		return report
	}

	report.EventRendered = true
	report.Status = EVTXProbeAvailable
	return report
}

func windowsEVTXProbeFileInfo(handle windows.Handle) (windows.ByHandleFileInformation, error) {
	var info windows.ByHandleFileInformation
	if handle == 0 || handle == windows.InvalidHandle {
		return info, windows.ERROR_INVALID_HANDLE
	}
	if err := windows.GetFileInformationByHandle(handle, &info); err != nil {
		return info, err
	}
	if info.FileAttributes&(windows.FILE_ATTRIBUTE_REPARSE_POINT|
		windows.FILE_ATTRIBUTE_DIRECTORY|windows.FILE_ATTRIBUTE_DEVICE) != 0 {
		return info, errors.New("unsafe EVTX probe fixture")
	}
	return info, nil
}

func sameWindowsEVTXProbeFileInfo(before, after windows.ByHandleFileInformation) bool {
	return before.VolumeSerialNumber == after.VolumeSerialNumber &&
		before.FileIndexHigh == after.FileIndexHigh &&
		before.FileIndexLow == after.FileIndexLow &&
		before.FileSizeHigh == after.FileSizeHigh &&
		before.FileSizeLow == after.FileSizeLow &&
		before.CreationTime == after.CreationTime &&
		before.LastWriteTime == after.LastWriteTime &&
		after.FileAttributes&(windows.FILE_ATTRIBUTE_REPARSE_POINT|
			windows.FILE_ATTRIBUTE_DIRECTORY|windows.FILE_ATTRIBUTE_DEVICE) == 0
}
