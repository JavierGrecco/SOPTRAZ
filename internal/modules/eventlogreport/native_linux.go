//go:build linux

package eventlogreport

import (
	"bytes"
	"context"
	"errors"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

const (
	linuxJournalSource    = "linux-systemd-journal"
	journalOpenLocalOnly  = 1 << 0
	journalOpenSystem     = 1 << 2
	maxJournalFieldBytes  = 4096
	maxJournalScanEntries = 20000
	minJournalScanEntries = 512
)

type journalAPI struct {
	open            func(*uintptr, int32) int32
	close           func(uintptr)
	seekTail        func(uintptr) int32
	previous        func(uintptr) int32
	getRealtimeUsec func(uintptr, *uint64) int32
	getData         func(uintptr, string, *uintptr, *uintptr) int32
}

type nativeSource struct{}

// NewNativeSource loads libsystemd at runtime. The application remains
// buildable without CGO, systemd development headers, or a link-time
// dependency on libsystemd.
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

	api, library, err := loadJournalAPI()
	if err != nil {
		return Snapshot{}, err
	}
	defer func() { _ = purego.Dlclose(library) }()

	var journal uintptr
	status := api.open(&journal, int32(journalOpenLocalOnly|journalOpenSystem))
	if status < 0 {
		return Snapshot{}, journalAPIError(status)
	}
	if journal == 0 {
		return Snapshot{}, ErrSourceUnavailable
	}
	defer api.close(journal)

	if status := api.seekTail(journal); status < 0 {
		return Snapshot{}, journalAPIError(status)
	}

	// systemd may silently omit journal files that the caller cannot read.
	// The report therefore remains partial even when iteration succeeds.
	snapshot := Snapshot{
		Source:           linuxJournalSource,
		CollectionStatus: CollectionPartial,
		Channels:         []ChannelStatus{},
		Events:           []RawEvent{},
		Warnings: []Warning{{
			Code:    "journal_access_scope_unverified",
			Count:   1,
			Message: "systemd solo abre registros accesibles para el usuario actual y puede omitir archivos sin permiso; la cobertura total no puede certificarse.",
		}},
	}
	cutoff := time.Now().Add(-time.Duration(hours) * time.Hour)
	scanLimit := journalScanLimit(maximum)
	inspected := 0
	reachedOlderEntry := false
	moreMatchingEvents := false

	for inspected < scanLimit {
		if err := ctx.Err(); err != nil {
			snapshot.CollectionStatus = journalInterruptedStatus(err)
			appendJournalWarning(&snapshot, "journal_collection_interrupted", "La lectura del journal se interrumpió entre registros; la captura es parcial.")
			break
		}

		moved := api.previous(journal)
		if moved == 0 {
			break
		}
		if moved < 0 {
			snapshot.CollectionStatus = CollectionPartial
			appendJournalWarning(&snapshot, "journal_iteration_incomplete", "No se pudo continuar la lectura del journal; la captura es parcial.")
			break
		}
		inspected++

		var timestampUsec uint64
		if result := api.getRealtimeUsec(journal, &timestampUsec); result < 0 || timestampUsec > (uint64(1)<<63)-1 {
			snapshot.CollectionStatus = CollectionPartial
			appendJournalWarning(&snapshot, "journal_timestamp_unavailable", "Se omitió un registro cuya fecha no pudo verificarse.")
			continue
		}
		created := time.UnixMicro(int64(timestampUsec)).UTC()
		if created.Before(cutoff) {
			reachedOlderEntry = true
			break
		}

		priorityText, result := readJournalField(api, journal, "PRIORITY")
		if result == -int32(syscall.ENOENT) {
			continue
		}
		if result < 0 {
			snapshot.CollectionStatus = CollectionPartial
			appendJournalWarning(&snapshot, "journal_priority_unavailable", "Se omitió un registro cuya prioridad estructurada no pudo leerse.")
			continue
		}
		priorityValue, parseErr := strconv.ParseUint(priorityText, 10, 8)
		if parseErr != nil || priorityValue > 7 {
			snapshot.CollectionStatus = CollectionPartial
			appendJournalWarning(&snapshot, "journal_priority_invalid", "Se omitió un registro con prioridad nativa inválida.")
			continue
		}
		// Keep only emergency, alert, critical, error and warning priorities.
		if priorityValue > 4 {
			continue
		}

		provider, providerStatus := readJournalField(api, journal, "SYSLOG_IDENTIFIER")
		if providerStatus < 0 && providerStatus != -int32(syscall.ENOENT) {
			snapshot.CollectionStatus = CollectionPartial
			appendJournalWarning(&snapshot, "journal_provider_unavailable", "Un proveedor no pudo leerse; se conservó una etiqueta genérica.")
		}
		transport, transportStatus := readJournalField(api, journal, "_TRANSPORT")
		if transportStatus < 0 && transportStatus != -int32(syscall.ENOENT) {
			snapshot.CollectionStatus = CollectionPartial
			appendJournalWarning(&snapshot, "journal_transport_unavailable", "No se pudo distinguir el transporte de un registro.")
		}
		provider = sanitizeText(provider, 128)
		if provider == "" {
			provider = "Linux journal"
		}
		transport = sanitizeText(transport, 64)
		severity := journalPrioritySeverity(uint8(priorityValue))
		snapshot.Events = append(snapshot.Events, RawEvent{
			Channel:        ChannelJournal,
			Provider:       provider,
			NativeCategory: transport,
			Level:          uint32(priorityValue),
			Severity:       severity,
			TimeCreated:    &created,
		})
		if len(snapshot.Events) > maximum {
			moreMatchingEvents = true
			break
		}
	}

	snapshot.InspectedCount = inspected
	snapshot.Truncated = moreMatchingEvents || (inspected >= scanLimit && !reachedOlderEntry)
	if len(snapshot.Events) > maximum {
		snapshot.Events = snapshot.Events[:maximum]
	}
	if snapshot.Truncated {
		snapshot.CollectionStatus = CollectionPartial
		appendJournalWarning(&snapshot, "journal_scan_limited", "La consulta alcanzó el límite de inspección o resultados; puede haber más eventos dentro de la ventana.")
	}
	snapshot.Channels = []ChannelStatus{{
		Name:             ChannelJournal,
		CollectionStatus: snapshot.CollectionStatus,
		InspectedCount:   snapshot.InspectedCount,
		Truncated:        snapshot.Truncated,
	}}
	return snapshot, nil
}

func loadJournalAPI() (api journalAPI, library uintptr, err error) {
	library, err = purego.Dlopen("libsystemd.so.0", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return journalAPI{}, 0, ErrSourceUnsupported
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			_ = purego.Dlclose(library)
			library = 0
			api = journalAPI{}
			err = ErrSourceUnsupported
		}
	}()

	purego.RegisterLibFunc(&api.open, library, "sd_journal_open")
	purego.RegisterLibFunc(&api.close, library, "sd_journal_close")
	purego.RegisterLibFunc(&api.seekTail, library, "sd_journal_seek_tail")
	purego.RegisterLibFunc(&api.previous, library, "sd_journal_previous")
	purego.RegisterLibFunc(&api.getRealtimeUsec, library, "sd_journal_get_realtime_usec")
	purego.RegisterLibFunc(&api.getData, library, "sd_journal_get_data")
	return api, library, nil
}

func journalAPIError(status int32) error {
	if status == -int32(syscall.EACCES) || status == -int32(syscall.EPERM) {
		return ErrSourcePermissionDenied
	}
	return ErrSourceUnavailable
}

func journalInterruptedStatus(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return CollectionTimedOut
	}
	return CollectionUnavailable
}

func journalScanLimit(maximum int) int {
	limit := maximum * 64
	if limit < minJournalScanEntries {
		limit = minJournalScanEntries
	}
	if limit > maxJournalScanEntries {
		limit = maxJournalScanEntries
	}
	return limit
}

func readJournalField(api journalAPI, journal uintptr, field string) (string, int32) {
	var data uintptr
	var length uintptr
	status := api.getData(journal, field, &data, &length)
	if status < 0 {
		return "", status
	}
	if data == 0 || length == 0 || length > uintptr(maxJournalFieldBytes) {
		return "", -int32(syscall.EIO)
	}
	// sd_journal_get_data memory is valid only until another journal query.
	// Convert it to an owned Go string before reading the next field.
	valueBytes := unsafe.Slice((*byte)(unsafe.Pointer(data)), int(length))
	value, ok := parseJournalField(field, valueBytes)
	if !ok {
		return "", -int32(syscall.EIO)
	}
	return value, 0
}

func parseJournalField(field string, data []byte) (string, bool) {
	prefix := []byte(field + "=")
	if len(data) < len(prefix) || !bytes.Equal(data[:len(prefix)], prefix) {
		return "", false
	}
	return string(data[len(prefix):]), true
}

func journalPrioritySeverity(priority uint8) string {
	switch {
	case priority <= 2:
		return "critical"
	case priority == 3:
		return "error"
	case priority == 4:
		return "warning"
	case priority <= 6:
		return "information"
	case priority == 7:
		return "verbose"
	default:
		return "unknown"
	}
}

func appendJournalWarning(snapshot *Snapshot, code, message string) {
	for index := range snapshot.Warnings {
		if snapshot.Warnings[index].Code == code {
			snapshot.Warnings[index].Count++
			return
		}
	}
	snapshot.Warnings = append(snapshot.Warnings, Warning{Code: code, Count: 1, Message: message})
}
