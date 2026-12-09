// Package windowsstartup reports configured Windows startup entries without
// reading command lines or changing the host.
package windowsstartup

import (
	"context"
	"sort"
	"strings"
	"time"
	"unicode"
)

const (
	SchemaVersion = "1.0.0"
	MaxEntries    = 512
)

type Entry struct {
	Source       string `json:"source"`
	Name         string `json:"name"`
	Kind         string `json:"kind"`
	Scope        string `json:"scope"`
	RegistryView string `json:"registry_view"`
	ValueType    string `json:"value_type"`
}

type Warning struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type Snapshot struct {
	CollectionStatus string
	InspectedKeys    int
	MissingKeys      int
	InspectedFolders int
	MissingFolders   int
	Entries          []Entry
	Warnings         []Warning
	Truncated        bool
}

// Source is injectable so normalization can be tested without reading the
// Windows registry.
type Source interface {
	Snapshot(context.Context) (Snapshot, error)
}

type Report struct {
	SchemaVersion    string    `json:"schema_version"`
	GeneratedAt      time.Time `json:"generated_at"`
	Status           string    `json:"status"`
	InspectedKeys    int       `json:"inspected_keys"`
	MissingKeys      int       `json:"missing_keys"`
	InspectedFolders int       `json:"inspected_folders"`
	MissingFolders   int       `json:"missing_folders"`
	EntryCount       int       `json:"entry_count"`
	Truncated        bool      `json:"truncated"`
	Entries          []Entry   `json:"entries"`
	Warnings         []Warning `json:"warnings"`
	ExecutionEnabled bool      `json:"execution_enabled"`
	MutationsApplied bool      `json:"mutations_applied"`
	PrivacyNotice    string    `json:"privacy_notice"`
	ScopeNote        string    `json:"scope_note"`
}

func NewNativeSource() Source { return nativeSource{} }

// Collect normalizes a bounded registry snapshot. Missing Run/RunOnce keys are
// normal on Windows editions that do not use every startup source.
func Collect(ctx context.Context, source Source) Report {
	report := Report{
		SchemaVersion:    SchemaVersion,
		GeneratedAt:      time.Now().UTC().Round(0),
		Status:           "unavailable",
		Entries:          []Entry{},
		Warnings:         []Warning{},
		ExecutionEnabled: false,
		MutationsApplied: false,
		PrivacyNotice:    "Se muestran nombres de entradas del registro y nombres de archivos de las carpetas de inicio; esos nombres son texto arbitrario y podrían incluir información personal. No se leen comandos, argumentos, variables de entorno, rutas ejecutables o datos de valor, no se resuelven accesos directos y tampoco se consulta la identidad de la cuenta. Revisar antes de compartir el informe.",
		ScopeNote:        "Consulta local de solo lectura de Run y RunOnce en HKCU/HKLM y del primer nivel de FOLDERID_Startup (usuario actual) y FOLDERID_CommonStartup (equipo). Las carpetas se resuelven con Known Folder API, sin crear carpetas ni publicar sus rutas. Solo se inspeccionan rutas locales; las carpetas remotas se bloquean para evitar actividad de red inesperada. No se recorren subdirectorios ni se resuelven accesos directos. La presencia de una entrada en Run, RunOnce o las carpetas de inicio no demuestra que Windows la haya habilitado, intentado ejecutar o que siga activa. RunOnce es transitoria. No se consultan StartupApproved, tareas programadas, StartupTask/UWP ni servicios por usuario.",
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if source == nil {
		report.Warnings = append(report.Warnings, Warning{
			Code:    "startup_source_unavailable",
			Message: "No está disponible la fuente del inventario de inicio.",
		})
		return report
	}
	if err := ctx.Err(); err != nil {
		report.Warnings = append(report.Warnings, Warning{
			Code:    "startup_collection_interrupted",
			Message: "La consulta del inventario de inicio se interrumpió antes de comenzar.",
		})
		return report
	}

	snapshot, err := source.Snapshot(ctx)
	if err != nil {
		report.Warnings = append(report.Warnings, Warning{
			Code:    "startup_collection_failed",
			Message: "No se pudo completar la consulta del registro de inicio; no se infieren entradas ausentes.",
		})
		return report
	}
	report.InspectedKeys = nonNegative(snapshot.InspectedKeys)
	report.MissingKeys = nonNegative(snapshot.MissingKeys)
	report.InspectedFolders = nonNegative(snapshot.InspectedFolders)
	report.MissingFolders = nonNegative(snapshot.MissingFolders)
	report.Truncated = snapshot.Truncated
	report.Status = normalizeStatus(snapshot.CollectionStatus)

	seen := make(map[string]struct{}, MaxEntries)
	for index, item := range snapshot.Entries {
		if index > MaxEntries {
			report.Truncated = true
			break
		}
		entry, ok := normalizeEntry(item)
		if !ok {
			report.Warnings = append(report.Warnings, Warning{
				Code:    "startup_entry_rejected",
				Message: "Se omitió una entrada cuyo nombre o metadatos no pudieron normalizarse.",
			})
			continue
		}
		key := strings.Join([]string{entry.Name, entry.Kind, entry.Scope, entry.RegistryView, entry.ValueType}, "\x00")
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		if len(report.Entries) >= MaxEntries {
			report.Truncated = true
			break
		}
		report.Entries = append(report.Entries, entry)
	}
	sort.Slice(report.Entries, func(i, j int) bool {
		left, right := report.Entries[i], report.Entries[j]
		if left.Source != right.Source {
			return left.Source < right.Source
		}
		if left.Scope != right.Scope {
			return left.Scope < right.Scope
		}
		if left.RegistryView != right.RegistryView {
			return left.RegistryView < right.RegistryView
		}
		if left.Kind != right.Kind {
			return left.Kind < right.Kind
		}
		return strings.ToLower(left.Name) < strings.ToLower(right.Name)
	})

	warningSeen := make(map[string]struct{}, len(snapshot.Warnings)+len(report.Warnings))
	allWarnings := make([]Warning, 0, len(report.Warnings)+len(snapshot.Warnings))
	allWarnings = append(allWarnings, report.Warnings...)
	allWarnings = append(allWarnings, snapshot.Warnings...)
	report.Warnings = []Warning{}
	for _, item := range allWarnings {
		code := safeText(item.Code, 64)
		message := safeText(item.Message, 240)
		if code == "" || message == "" {
			continue
		}
		if _, exists := warningSeen[code]; exists {
			continue
		}
		warningSeen[code] = struct{}{}
		report.Warnings = append(report.Warnings, Warning{Code: code, Message: message})
	}
	sort.Slice(report.Warnings, func(i, j int) bool { return report.Warnings[i].Code < report.Warnings[j].Code })
	report.EntryCount = len(report.Entries)
	if report.Status == "unavailable" && len(report.Entries) > 0 {
		report.Status = "partial"
	}
	if report.Truncated || len(report.Warnings) > 0 || report.Status == "partial" {
		report.Status = "partial"
	}
	if report.Status != "available" && report.Status != "partial" {
		report.Status = "unavailable"
	}
	return report
}

func normalizeEntry(entry Entry) (Entry, bool) {
	entry.Name = safeText(entry.Name, 128)
	if entry.Name == "" {
		return Entry{}, false
	}
	if entry.Source == "" {
		switch entry.Kind {
		case "run", "run_once":
			entry.Source = "registry"
		case "startup_shortcut", "startup_script", "startup_executable", "startup_file":
			entry.Source = "startup_folder"
		}
	}
	switch entry.Scope {
	case "current_user", "machine":
	default:
		return Entry{}, false
	}
	switch entry.Source {
	case "registry":
		switch entry.Kind {
		case "run", "run_once":
		default:
			return Entry{}, false
		}
		switch entry.RegistryView {
		case "shared", "64_bit", "32_bit", "native":
		default:
			return Entry{}, false
		}
		switch entry.ValueType {
		case "REG_SZ", "REG_EXPAND_SZ", "REG_BINARY", "REG_DWORD", "REG_DWORD_BIG_ENDIAN", "REG_QWORD", "REG_MULTI_SZ", "REG_NONE", "REG_OTHER", "unknown":
		default:
			entry.ValueType = "unknown"
		}
	case "startup_folder":
		switch entry.Kind {
		case "startup_shortcut", "startup_script", "startup_executable", "startup_file":
		default:
			return Entry{}, false
		}
		if entry.RegistryView != "not_applicable" || entry.ValueType != "not_applicable" {
			return Entry{}, false
		}
	default:
		return Entry{}, false
	}
	return entry, true
}

func normalizeStatus(value string) string {
	switch value {
	case "available", "ok":
		return "available"
	case "partial":
		return "partial"
	default:
		return "unavailable"
	}
}

func safeText(value string, maxRunes int) string {
	var builder strings.Builder
	count := 0
	for _, character := range value {
		if unicode.IsControl(character) || unicode.Is(unicode.Cf, character) {
			continue
		}
		if count >= maxRunes {
			break
		}
		builder.WriteRune(character)
		count++
	}
	return strings.TrimSpace(builder.String())
}

func nonNegative(value int) int {
	if value < 0 {
		return 0
	}
	return value
}
