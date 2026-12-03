//go:build darwin

package eventlogreport

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const (
	macOSDiagnosticReportsSource  = "macos-diagnostic-reports-ips"
	maxDiagnosticReportEntries    = 4096
	maxDiagnosticReportFiles      = 512
	maxDiagnosticReportTotalBytes = 32 << 20
)

type darwinDiagnosticCandidate struct {
	directory *os.File
	name      string
}

// collectDarwinDiagnosticReports reads only regular .ips files from the
// current user's and system DiagnosticReports directories. It never follows
// symlinks, invokes external tools, or requests elevated privileges.
func collectDarwinDiagnosticReports(ctx context.Context, hours, maximum int) Snapshot {
	snapshot := Snapshot{
		Source:           macOSDiagnosticReportsSource,
		CollectionStatus: CollectionOK,
		Channels:         []ChannelStatus{},
		Events:           []RawEvent{},
		Warnings:         []Warning{},
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		snapshot.CollectionStatus = darwinDiagnosticInterruptedStatus(err)
		return snapshot
	}
	if hours < MinWindowHours || hours > MaxWindowHours || maximum < MinLimit || maximum > MaxLimit {
		snapshot.CollectionStatus = CollectionUnavailable
		appendDiagnosticWarning(&snapshot, "invalid_diagnostic_report_limits", "Los límites solicitados para Diagnostic Reports no son válidos.")
		return snapshot
	}

	directories := make([]*os.File, 0, 2)
	defer func() {
		for _, directory := range directories {
			_ = directory.Close()
		}
	}()
	paths := []string{"/Library/Logs/DiagnosticReports"}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		paths = append(paths, filepath.Join(home, "Library", "Logs", "DiagnosticReports"))
	}
	candidates := make([]darwinDiagnosticCandidate, 0, 128)
	entryCount := 0
	permissionDenied := 0
	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			snapshot.CollectionStatus = darwinDiagnosticInterruptedStatus(err)
			appendDiagnosticWarning(&snapshot, "diagnostic_report_scan_interrupted", "La enumeración de crash reports se interrumpió; la cobertura es parcial.")
			break
		}
		fd, err := unix.Open(path, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_DIRECTORY|unix.O_NOFOLLOW, 0)
		if err != nil {
			if errors.Is(err, unix.ENOENT) {
				continue
			}
			if errors.Is(err, unix.EACCES) || errors.Is(err, unix.EPERM) {
				permissionDenied++
				appendDiagnosticWarning(&snapshot, "diagnostic_report_directory_denied", "macOS no permitió leer uno de los directorios de informes; no se elevaron privilegios.")
			} else {
				appendDiagnosticWarning(&snapshot, "diagnostic_report_directory_unavailable", "No se pudo consultar uno de los directorios locales de informes.")
			}
			continue
		}
		directory := os.NewFile(uintptr(fd), path)
		directories = append(directories, directory)
		names, readErr := directory.Readdirnames(maxDiagnosticReportEntries + 1)
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			appendDiagnosticWarning(&snapshot, "diagnostic_report_directory_partial", "No se pudo enumerar completamente un directorio de informes.")
		}
		if len(names) > maxDiagnosticReportEntries {
			names = names[:maxDiagnosticReportEntries]
			snapshot.Truncated = true
			appendDiagnosticWarning(&snapshot, "diagnostic_report_directory_limit", "Se alcanzó el límite de entradas del directorio de informes.")
		}
		sort.Sort(sort.Reverse(sort.StringSlice(names)))
		for _, name := range names {
			entryCount++
			if entryCount > maxDiagnosticReportEntries {
				snapshot.Truncated = true
				break
			}
			if name == "" || filepath.Base(name) != name || strings.ContainsAny(name, "/\\") || !strings.HasSuffix(strings.ToLower(name), ".ips") {
				continue
			}
			candidates = append(candidates, darwinDiagnosticCandidate{directory: directory, name: name})
		}
		if entryCount > maxDiagnosticReportEntries {
			break
		}
	}

	if len(candidates) > maxDiagnosticReportFiles {
		candidates = candidates[:maxDiagnosticReportFiles]
		snapshot.Truncated = true
		appendDiagnosticWarning(&snapshot, "diagnostic_report_file_limit", "Se alcanzó el límite de archivos .ips inspeccionables en una captura.")
	}
	cutoff := time.Now().Add(-time.Duration(hours) * time.Hour)
	readBytes := 0
	inspected := 0
	moreEvents := false
	for _, candidate := range candidates {
		if err := ctx.Err(); err != nil {
			snapshot.CollectionStatus = darwinDiagnosticInterruptedStatus(err)
			appendDiagnosticWarning(&snapshot, "diagnostic_report_read_interrupted", "La lectura de crash reports se interrumpió; la captura es parcial.")
			break
		}
		fd, err := unix.Openat(int(candidate.directory.Fd()), candidate.name, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
		if err != nil {
			if errors.Is(err, unix.EACCES) || errors.Is(err, unix.EPERM) {
				permissionDenied++
				appendDiagnosticWarning(&snapshot, "diagnostic_report_file_denied", "macOS no permitió leer uno de los crash reports; no se elevaron privilegios.")
			} else if !errors.Is(err, unix.ENOENT) {
				appendDiagnosticWarning(&snapshot, "diagnostic_report_file_unavailable", "No se pudo abrir un crash report sin seguir enlaces simbólicos.")
			}
			continue
		}
		var stat unix.Stat_t
		if err := unix.Fstat(fd, &stat); err != nil {
			_ = unix.Close(fd)
			appendDiagnosticWarning(&snapshot, "diagnostic_report_stat_failed", "No se pudo verificar el tipo y tamaño de un crash report.")
			continue
		}
		if stat.Mode&unix.S_IFMT != unix.S_IFREG || stat.Size <= 0 || stat.Size > maxDiagnosticReportFileBytes {
			_ = unix.Close(fd)
			appendDiagnosticWarning(&snapshot, "diagnostic_report_file_rejected", "Se omitió un archivo que no era regular o excedía el tamaño máximo permitido.")
			continue
		}
		if readBytes+int(stat.Size) > maxDiagnosticReportTotalBytes {
			_ = unix.Close(fd)
			snapshot.Truncated = true
			appendDiagnosticWarning(&snapshot, "diagnostic_report_byte_limit", "Se alcanzó el presupuesto máximo de bytes para leer crash reports.")
			break
		}
		file := os.NewFile(uintptr(fd), candidate.name)
		data, readErr := io.ReadAll(io.LimitReader(file, maxDiagnosticReportFileBytes+1))
		_ = file.Close()
		inspected++
		readBytes += len(data)
		if readErr != nil || len(data) == 0 || len(data) > maxDiagnosticReportFileBytes {
			appendDiagnosticWarning(&snapshot, "diagnostic_report_read_failed", "No se pudo leer íntegramente un crash report dentro del límite permitido.")
			continue
		}
		event, recognized, parseErr := parseDarwinCrashReportIPS(data)
		if parseErr != nil {
			appendDiagnosticWarning(&snapshot, "diagnostic_report_invalid", "Se omitió un archivo .ips con estructura inválida o incompleta.")
			continue
		}
		if !recognized || event.TimeCreated == nil || event.TimeCreated.Before(cutoff) {
			continue
		}
		snapshot.Events = append(snapshot.Events, event)
		if len(snapshot.Events) > maximum {
			moreEvents = true
		}
	}
	sort.Slice(snapshot.Events, func(i, j int) bool {
		left, right := snapshot.Events[i], snapshot.Events[j]
		if left.TimeCreated == nil || right.TimeCreated == nil {
			return left.TimeCreated != nil && right.TimeCreated == nil
		}
		return left.TimeCreated.After(*right.TimeCreated)
	})
	snapshot.InspectedCount = inspected
	if len(snapshot.Events) > maximum {
		snapshot.Events = snapshot.Events[:maximum]
	}
	snapshot.Truncated = snapshot.Truncated || moreEvents
	if snapshot.Truncated {
		appendDiagnosticWarning(&snapshot, "diagnostic_report_scan_limited", "La consulta alcanzó un límite de archivos o resultados; puede haber más crash reports dentro de la ventana.")
	}
	if permissionDenied > 0 || len(snapshot.Warnings) > 0 || snapshot.Truncated {
		snapshot.CollectionStatus = CollectionPartial
	}
	if len(paths) > 0 && len(directories) == 0 && permissionDenied > 0 {
		snapshot.CollectionStatus = CollectionPermissionDenied
	}
	snapshot.Channels = []ChannelStatus{{
		Name:             ChannelDiagnosticReports,
		CollectionStatus: snapshot.CollectionStatus,
		InspectedCount:   snapshot.InspectedCount,
		Truncated:        snapshot.Truncated,
	}}
	return snapshot
}

func appendDiagnosticWarning(snapshot *Snapshot, code, message string) {
	for index := range snapshot.Warnings {
		if snapshot.Warnings[index].Code == code {
			snapshot.Warnings[index].Count++
			return
		}
	}
	snapshot.Warnings = append(snapshot.Warnings, Warning{Code: code, Count: 1, Message: message})
}
func darwinDiagnosticInterruptedStatus(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return CollectionTimedOut
	}
	return CollectionUnavailable
}

func mergeDarwinEventSnapshots(primary, secondary Snapshot, maximum int) Snapshot {
	if primary.Source == "" {
		primary.Source = secondary.Source
	} else if secondary.Source != "" {
		primary.Source += "+" + secondary.Source
	}
	primary.InspectedCount += secondary.InspectedCount
	primary.Truncated = primary.Truncated || secondary.Truncated
	primary.Events = append(primary.Events, secondary.Events...)
	sort.Slice(primary.Events, func(i, j int) bool {
		left, right := primary.Events[i], primary.Events[j]
		if left.TimeCreated == nil || right.TimeCreated == nil {
			return left.TimeCreated != nil && right.TimeCreated == nil
		}
		return left.TimeCreated.After(*right.TimeCreated)
	})
	primary.Channels = append(primary.Channels, secondary.Channels...)
	primary.Warnings = append(primary.Warnings, secondary.Warnings...)
	if len(primary.Events) > maximum {
		primary.Events = primary.Events[:maximum]
		primary.Truncated = true
		appendDiagnosticWarning(&primary, "diagnostic_combined_result_limit", "La combinación de Unified Logging y Diagnostic Reports alcanzó el límite global solicitado.")
	}
	if primary.CollectionStatus != CollectionOK || secondary.CollectionStatus != CollectionOK || primary.Truncated {
		primary.CollectionStatus = CollectionPartial
	}
	return primary
}
