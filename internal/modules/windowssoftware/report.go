// Package windowssoftware inventories registered Windows desktop applications.
// It deliberately does not copy application files or claim that an entry is restorable.
package windowssoftware

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"
	"unicode"
)

const (
	SchemaVersion = "1.0.0"
	MaxEntries = 1000
	MaxWarnings = 32
	InstallerMSI = "msi"
	InstallerNotMSI = "not_msi"
	InstallerUnknown = "unknown"
	ScopeMachine = "machine"
	ScopeCurrentUser = "current_user"
	RegistryViewNative = "native"
	RegistryView32 = "32_bit"
	RegistryView64 = "64_bit"
	RestoreReadinessInventoryOnly = "inventory_only"
)

var ErrWindowsOnly = errors.New("Windows software inventory is only available on Windows")

type Entry struct {
	DisplayName string `json:"display_name"`
	DisplayVersion string `json:"display_version,omitempty"`
	Publisher string `json:"publisher,omitempty"`
	InstallScope string `json:"install_scope"`
	RegistryView string `json:"registry_view"`
	InstallerType string `json:"installer_type"`
	RestoreReadiness string `json:"restore_readiness"`
}
type Warning struct {
	Code string `json:"code"`
	Message string `json:"message"`
}
type Snapshot struct {
	CollectionStatus string
	InspectedKeys int
	MissingKeys int
	InspectedApplications int
	Truncated bool
	Entries []Entry
	Warnings []Warning
}
type Source interface {
	Snapshot(context.Context) (Snapshot, error)
}
type Report struct {
	SchemaVersion string `json:"schema_version"`
	GeneratedAt time.Time `json:"generated_at"`
	Status string `json:"status"`
	InspectedKeys int `json:"inspected_registry_keys"`
	MissingKeys int `json:"missing_registry_keys"`
	InspectedApplications int `json:"inspected_applications"`
	EntryCount int `json:"entry_count"`
	Truncated bool `json:"truncated"`
	Entries []Entry `json:"entries"`
	Warnings []Warning `json:"warnings"`
	RestoreReadiness string `json:"restore_readiness"`
	InstallerArtifactsCaptured bool `json:"installer_artifacts_captured"`
	AutomaticRestoreEnabled bool `json:"automatic_restore_enabled"`
	ExecutionEnabled bool `json:"execution_enabled"`
	MutationsApplied bool `json:"mutations_applied"`
	SecretsCollected bool `json:"secrets_collected"`
	PrivacyNotice string `json:"privacy_notice"`
	ScopeNote string `json:"scope_note"`
}

func NewNativeSource() Source { return nativeSource{} }

// Collect normalizes a bounded uninstall-registry snapshot. Missing keys are
// not interpreted as proof that an application is absent.
func Collect(ctx context.Context, source Source) Report {
	report := Report{
		SchemaVersion: SchemaVersion,
		GeneratedAt: time.Now().UTC().Round(0),
		Status: "unavailable",
		Entries: []Entry{},
		Warnings: []Warning{},
		RestoreReadiness: RestoreReadinessInventoryOnly,
		PrivacyNotice: "El informe contiene nombres, versiones y publicadores de aplicaciones; revisar antes de compartir porque pueden revelar software corporativo o personal. No recoge claves de producto, credenciales, comandos, rutas de instalación ni datos de usuario.",
		ScopeNote: "Inventario de entradas de desinstalación registradas para equipo y usuario actual, en las vistas disponibles. No cubre todos los perfiles, Appx/MSIX/Store, funciones opcionales, extensiones, aplicaciones portables ni software sin entrada de desinstalación. No copia instaladores, cachés MSI, ejecutables, carpetas, configuración ni licencias. WindowsInstaller=1 indica una entrada registrada como MSI; un valor cero no demuestra que sea EXE. Cada elemento queda inventory_only hasta disponer de un instalador original verificable y de una política de distribución aplicable.",
	}
	if ctx == nil { ctx = context.Background() }
	if source == nil {
		report.Warnings = append(report.Warnings, Warning{"software_source_unavailable", "No está disponible la fuente del inventario de aplicaciones Windows."})
		return report
	}
	if err := ctx.Err(); err != nil {
		report.Warnings = append(report.Warnings, Warning{"software_collection_interrupted", "La consulta se interrumpió antes de comenzar."})
		return report
	}
	snapshot, err := source.Snapshot(ctx)
	if err != nil {
		report.Warnings = append(report.Warnings, Warning{"software_collection_failed", "No se pudo completar la consulta del registro; no se infieren aplicaciones ausentes."})
		return report
	}
	report.InspectedKeys = nonNegative(snapshot.InspectedKeys)
	report.MissingKeys = nonNegative(snapshot.MissingKeys)
	report.InspectedApplications = nonNegative(snapshot.InspectedApplications)
	report.Truncated = snapshot.Truncated
	report.Status = normalizeStatus(snapshot.CollectionStatus)

	seen := make(map[string]struct{}, MaxEntries)
	rejected := false
	for i, item := range snapshot.Entries {
		if i >= MaxEntries { report.Truncated = true; break }
		entry, ok := normalizeEntry(item)
		if !ok { rejected = true; continue }
		key := strings.ToLower(strings.Join([]string{entry.DisplayName, entry.DisplayVersion, entry.Publisher, entry.InstallScope, entry.RegistryView, entry.InstallerType}, "\x00"))
		if _, exists := seen[key]; exists { continue }
		seen[key] = struct{}{}
		report.Entries = append(report.Entries, entry)
	}
	sort.Slice(report.Entries, func(i, j int) bool {
		a, b := report.Entries[i], report.Entries[j]
		if strings.ToLower(a.DisplayName) != strings.ToLower(b.DisplayName) { return strings.ToLower(a.DisplayName) < strings.ToLower(b.DisplayName) }
		if strings.ToLower(a.DisplayVersion) != strings.ToLower(b.DisplayVersion) { return strings.ToLower(a.DisplayVersion) < strings.ToLower(b.DisplayVersion) }
		if a.InstallScope != b.InstallScope { return a.InstallScope < b.InstallScope }
		return a.RegistryView < b.RegistryView
	})
	report.EntryCount = len(report.Entries)
	warnings := make(map[string]struct{}, MaxWarnings)
	appendWarning := func(w Warning) {
		code, okCode := cleanText(w.Code, 64, true)
		message, okMessage := cleanText(w.Message, 240, true)
		if !okCode || !okMessage || len(report.Warnings) >= MaxWarnings { return }
		if _, exists := warnings[code]; exists { return }
		warnings[code] = struct{}{}
		report.Warnings = append(report.Warnings, Warning{code, message})
	}
	for _, w := range snapshot.Warnings { appendWarning(w) }
	if rejected { appendWarning(Warning{"software_entries_rejected", "Se omitieron entradas con metadatos inválidos; la cobertura es parcial."}) }
	if report.Truncated { appendWarning(Warning{"software_inventory_truncated", "Se alcanzó un límite de enumeración; el inventario está incompleto."}) }
	sort.Slice(report.Warnings, func(i, j int) bool { return report.Warnings[i].Code < report.Warnings[j].Code })
	if report.Status == "unavailable" && (report.EntryCount > 0 || report.InspectedKeys > 0 || report.MissingKeys > 0) { report.Status = "partial" }
	if report.Truncated || len(report.Warnings) > 0 || report.Status == "partial" { report.Status = "partial" }
	if report.Status != "available" && report.Status != "partial" { report.Status = "unavailable" }
	return report
}

func normalizeEntry(e Entry) (Entry, bool) {
	var ok bool
	if e.DisplayName, ok = cleanText(e.DisplayName, 256, true); !ok { return Entry{}, false }
	if e.DisplayVersion, ok = cleanText(e.DisplayVersion, 128, false); !ok { return Entry{}, false }
	if e.Publisher, ok = cleanText(e.Publisher, 256, false); !ok { return Entry{}, false }
	switch e.InstallScope { case ScopeMachine, ScopeCurrentUser: default: return Entry{}, false }
	switch e.RegistryView { case RegistryViewNative, RegistryView32, RegistryView64: default: return Entry{}, false }
	switch e.InstallerType { case InstallerMSI, InstallerNotMSI, InstallerUnknown: default: return Entry{}, false }
	// Registry metadata alone can never mark an application restorable.
	e.RestoreReadiness = RestoreReadinessInventoryOnly
	return e, true
}
func cleanText(value string, limit int, required bool) (string, bool) {
	for _, r := range value { if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) { return "", false } }
	value = strings.TrimSpace(value)
	if required && value == "" { return "", false }
	n := 0
	for range value { n++; if n > limit { return "", false } }
	return value, true
}
func normalizeStatus(value string) string {
	switch value { case "available": return "available"; case "partial": return "partial"; default: return "unavailable" }
}
func nonNegative(value int) int { if value < 0 { return 0 }; return value }
