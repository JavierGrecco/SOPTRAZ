// Package cleanup inventories a narrowly allowlisted set of old temporary files.
// It never opens file contents, deletes files, or changes filesystem metadata.
package cleanup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	SchemaVersion        = "1.0.0"
	MinimumAge           = 7 * 24 * time.Hour
	MaxRoots             = 4
	MaxDepth             = 4
	MaxEntries           = 10000
	MaxCandidates        = 500
	MaxRelativePathBytes = 4096
	readDirectoryBatch   = 128
	maxReportWarnings    = 32
)

type Source interface {
	Snapshot(context.Context) SourceSnapshot
}

type Root struct {
	ID                   string
	Category             string
	Path                 string
	RequireSafeAncestors bool
}

type SourceSnapshot struct {
	Platform string
	Status   string
	Roots    []Root
	Warnings []Warning
}

type Report struct {
	SchemaVersion    string        `json:"schema_version"`
	GeneratedAt      time.Time     `json:"generated_at"`
	Platform         string        `json:"platform"`
	Status           string        `json:"status"`
	RootsInspected   int           `json:"roots_inspected"`
	InspectedEntries int           `json:"inspected_entries"`
	ExcludedEntries  int           `json:"excluded_entries"`
	CandidateCount   int           `json:"candidate_count"`
	PotentialBytes   uint64        `json:"potential_bytes"`
	Truncated        bool          `json:"truncated"`
	Roots            []RootSummary `json:"roots"`
	Candidates       []Candidate   `json:"candidates"`
	Warnings         []Warning     `json:"warnings"`
	ExecutionEnabled bool          `json:"execution_enabled"`
	MutationsApplied bool          `json:"mutations_applied"`
	ScopeNote        string        `json:"scope_note"`
	PrivacyNote      string        `json:"privacy_note"`
}

type RootSummary struct {
	ID         string `json:"id"`
	Category   string `json:"category"`
	Status     string `json:"status"`
	Entries    int    `json:"entries"`
	Candidates int    `json:"candidates"`
}

type Candidate struct {
	ID           string    `json:"id"`
	RootID       string    `json:"root_id"`
	Category     string    `json:"category"`
	RelativePath string    `json:"relative_path"`
	SizeBytes    uint64    `json:"size_bytes"`
	ModifiedAt   time.Time `json:"modified_at"`
	AgeSeconds   int64     `json:"age_seconds"`
}

type Warning struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type scanOptions struct {
	maxDepth      int
	maxEntries    int
	maxCandidates int
	minimumAge    time.Duration

	// Hooks make filesystem failures and races deterministic in tests.
	// Production scans leave them nil and use the operating system directly.
	beforeDirectoryOpen func(string)
	beforeFileRecheck   func(string)
	openDirectory       func(string) (*os.File, error)
}

type scanState struct {
	report        *Report
	options       scanOptions
	now           time.Time
	warningBy     map[string]struct{}
	partialEvents int
	stop          bool
}

var defaultScanOptions = scanOptions{
	maxDepth:      MaxDepth,
	maxEntries:    MaxEntries,
	maxCandidates: MaxCandidates,
	minimumAge:    MinimumAge,
}

const (
	statusAvailable   = "available"
	statusPartial     = "partial"
	statusUnavailable = "unavailable"
	statusUnsupported = "unsupported"
)

const scopeNote = "Análisis local de solo lectura: enumera archivos regulares de la carpeta temporal privada admitida que superan siete días. No abre contenidos, no sigue enlaces, no elimina ni modifica archivos. El tamaño medido de los candidatos no garantiza que todos puedan borrarse ni que esa cantidad exacta vaya a liberarse."
const privacyNote = "La ubicación absoluta de la carpeta temporal no se incluye en el informe. Las rutas relativas y nombres de archivos pueden revelar información del usuario; revisar antes de compartir o exportar el informe."

func Collect(ctx context.Context, source Source, generatedAt time.Time) Report {
	return collectWithOptions(ctx, source, generatedAt, defaultScanOptions)
}

func collectWithOptions(ctx context.Context, source Source, generatedAt time.Time, options scanOptions) Report {
	if ctx == nil {
		ctx = context.Background()
	}
	if generatedAt.IsZero() {
		generatedAt = time.Now().UTC()
	} else {
		generatedAt = generatedAt.UTC()
	}

	report := Report{
		SchemaVersion:    SchemaVersion,
		GeneratedAt:      generatedAt,
		Status:           statusUnavailable,
		Roots:            []RootSummary{},
		Candidates:       []Candidate{},
		Warnings:         []Warning{},
		ExecutionEnabled: false,
		MutationsApplied: false,
		ScopeNote:        scopeNote,
		PrivacyNote:      privacyNote,
	}
	if source == nil {
		report.Warnings = append(report.Warnings, Warning{
			Code:    "cleanup_source_unavailable",
			Message: "No se configuró una fuente de carpetas temporales admitidas.",
		})
		return report
	}

	snapshot := source.Snapshot(ctx)
	report.Platform = snapshot.Platform
	report.Status = snapshot.Status
	state := scanState{
		report:    &report,
		options:   options,
		now:       generatedAt,
		warningBy: make(map[string]struct{}),
	}
	for _, warning := range snapshot.Warnings {
		state.addWarning(warning.Code, warning.Message, true)
	}
	if report.Status == "" {
		report.Status = statusUnavailable
	}
	if report.Status == statusUnsupported || report.Status == statusUnavailable {
		return report
	}
	if report.Status != statusAvailable && report.Status != statusPartial {
		report.Status = statusUnavailable
		state.addWarning("cleanup_source_status_invalid", "La fuente devolvió un estado no reconocido; no se inspeccionaron carpetas.", true)
		return report
	}
	if len(snapshot.Roots) == 0 {
		report.Status = statusUnavailable
		state.addWarning("cleanup_no_allowlisted_roots", "No hay carpetas temporales privadas admitidas para inspeccionar en este sistema.", true)
		return report
	}

	seenRoots := make(map[string]struct{}, len(snapshot.Roots))
	for index, root := range snapshot.Roots {
		if ctx.Err() != nil || state.stop {
			state.markPartial("cleanup_collection_interrupted", "La inspección se interrumpió; el resultado contiene solo entradas observadas.")
			break
		}
		if index >= MaxRoots {
			state.markTruncated("cleanup_root_limit", "Se alcanzó el límite de carpetas admitidas; las restantes no se inspeccionaron.")
			break
		}
		if _, exists := seenRoots[root.ID]; exists {
			state.markPartial("cleanup_duplicate_root", "La fuente devolvió una carpeta duplicada; se omitió para evitar contarla dos veces.")
			continue
		}
		seenRoots[root.ID] = struct{}{}

		rootSummary := RootSummary{ID: root.ID, Category: root.Category, Status: statusUnavailable}
		if !validRootID(root.ID) || root.Category != "user_temporary" {
			state.addWarning("cleanup_root_not_allowlisted", "Se omitió una carpeta cuyo identificador o categoría no pertenece a la lista permitida.", true)
			report.Roots = append(report.Roots, rootSummary)
			continue
		}
		canonical, err := validateRoot(root.Path)
		if err == nil && root.RequireSafeAncestors {
			err = validateRootAncestors(canonical)
		}
		if err != nil {
			state.addWarning("cleanup_root_rejected", "Se omitió una carpeta temporal porque no se pudo demostrar que sea un directorio local real y sin enlaces.", true)
			report.Roots = append(report.Roots, rootSummary)
			continue
		}

		beforeEntries := report.InspectedEntries
		beforeCandidates := len(report.Candidates)
		beforePartialEvents := state.partialEvents
		if err := state.walk(ctx, root, canonical, canonical, 0); err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			state.markPartial("cleanup_root_scan_failed", "No se pudo completar la inspección de una carpeta temporal; los datos faltantes permanecen desconocidos.")
		}
		rootSummary.Status = statusAvailable
		if state.partialEvents > beforePartialEvents {
			rootSummary.Status = statusPartial
		}
		rootSummary.Entries = report.InspectedEntries - beforeEntries
		rootSummary.Candidates = len(report.Candidates) - beforeCandidates
		report.RootsInspected++
		report.Roots = append(report.Roots, rootSummary)
		if state.stop {
			break
		}
	}
	report.CandidateCount = len(report.Candidates)
	if report.Status != statusUnsupported && report.Status != statusUnavailable && (report.Truncated || report.Status == statusPartial) {
		report.Status = statusPartial
	}
	sort.Slice(report.Candidates, func(i, j int) bool {
		left, right := report.Candidates[i], report.Candidates[j]
		if left.SizeBytes != right.SizeBytes {
			return left.SizeBytes > right.SizeBytes
		}
		if left.RelativePath != right.RelativePath {
			return left.RelativePath < right.RelativePath
		}
		return left.RootID < right.RootID
	})
	return report
}

func (state *scanState) walk(ctx context.Context, root Root, canonicalRoot, directory string, depth int) error {
	if ctx.Err() != nil {
		state.markPartial("cleanup_collection_interrupted", "La inspección se interrumpió; el resultado contiene solo entradas observadas.")
		return ctx.Err()
	}
	if state.stop {
		return nil
	}
	if depth > state.options.maxDepth {
		state.markTruncated("cleanup_depth_limit", "Se alcanzó la profundidad máxima; las carpetas restantes no se inspeccionaron.")
		return nil
	}
	if err := ensurePathWithinRoot(canonicalRoot, directory); err != nil {
		state.markPartial("cleanup_path_outside_root", "Se omitió una ruta que no permanece dentro de la carpeta temporal admitida.")
		return nil
	}
	if reparse, err := isReparsePoint(directory); err != nil || reparse {
		state.markPartial("cleanup_directory_reparse_or_unavailable", "Se omitió una carpeta cuyo tipo o identidad no pudo verificarse con seguridad.")
		return nil
	}

	before, err := os.Lstat(directory)
	if err != nil || !before.IsDir() || before.Mode()&os.ModeSymlink != 0 {
		state.markPartial("cleanup_directory_unavailable", "No se pudo verificar una carpeta durante la inspección.")
		return nil
	}
	if state.options.beforeDirectoryOpen != nil {
		state.options.beforeDirectoryOpen(directory)
	}
	openDirectory := os.Open
	if state.options.openDirectory != nil {
		openDirectory = state.options.openDirectory
	}
	handle, err := openDirectory(directory)
	if err != nil {
		state.markPartial("cleanup_directory_open_failed", "No se pudo abrir una carpeta temporal para enumerar sus entradas.")
		return nil
	}
	defer handle.Close()
	opened, err := handle.Stat()
	afterOpen, statErr := os.Lstat(directory)
	if err != nil || statErr != nil || !opened.IsDir() || !os.SameFile(before, opened) || !os.SameFile(opened, afterOpen) {
		state.markPartial("cleanup_directory_identity_changed", "La identidad de una carpeta cambió mientras se abría; se omitió su contenido.")
		return nil
	}

	for {
		if ctx.Err() != nil {
			state.markPartial("cleanup_collection_interrupted", "La inspección se interrumpió; el resultado contiene solo entradas observadas.")
			return ctx.Err()
		}
		remaining := state.options.maxEntries - state.report.InspectedEntries
		if remaining <= 0 {
			// The entry budget alone does not prove truncation. Probe one
			// additional directory entry to distinguish an exact fit from
			// an actually incomplete scan.
			extra, extraErr := handle.ReadDir(1)
			if len(extra) > 0 {
				state.markTruncated("cleanup_entry_limit", "Se alcanzó el límite de entradas; el informe es parcial.")
			} else if extraErr != nil && !errors.Is(extraErr, io.EOF) {
				state.markPartial("cleanup_directory_read_failed", "No se pudo enumerar completamente una carpeta temporal; su contenido restante permanece desconocido.")
			}
			return nil
		}
		batchSize := readDirectoryBatch
		if remaining < batchSize {
			// Read one extra entry when near the budget so an over-limit
			// directory is detected without falsely truncating exact fits.
			batchSize = remaining + 1
		}
		entries, readErr := handle.ReadDir(batchSize)
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		for _, entry := range entries {
			if state.stop {
				return nil
			}
			if ctx.Err() != nil {
				state.markPartial("cleanup_collection_interrupted", "La inspección se interrumpió; el resultado contiene solo entradas observadas.")
				return ctx.Err()
			}
			if state.report.InspectedEntries >= state.options.maxEntries {
				state.markTruncated("cleanup_entry_limit", "Se alcanzó el límite de entradas; el informe es parcial.")
				return nil
			}
			state.report.InspectedEntries++
			name := entry.Name()
			if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\") {
				state.report.ExcludedEntries++
				continue
			}
			fullPath := filepath.Join(directory, name)
			if err := ensurePathWithinRoot(canonicalRoot, fullPath); err != nil {
				state.report.ExcludedEntries++
				state.markPartial("cleanup_path_outside_root", "Se omitió una entrada cuya ruta no permanece dentro de la carpeta temporal admitida.")
				continue
			}
			reparse, reparseErr := isReparsePoint(fullPath)
			if reparseErr != nil {
				state.report.ExcludedEntries++
				state.markPartial("cleanup_entry_type_unknown", "Se omitió una entrada cuyo tipo no pudo verificarse.")
				continue
			}
			if reparse {
				state.report.ExcludedEntries++
				continue
			}
			info, infoErr := os.Lstat(fullPath)
			if infoErr != nil {
				state.report.ExcludedEntries++
				state.markPartial("cleanup_entry_metadata_unavailable", "No se pudieron consultar los metadatos de una o más entradas; no se infiere que estén vacías.")
				continue
			}
			if info.Mode()&os.ModeSymlink != 0 || info.Mode()&os.ModeIrregular != 0 {
				state.report.ExcludedEntries++
				continue
			}
			relativePath, relErr := filepath.Rel(canonicalRoot, fullPath)
			if relErr != nil || relativePath == "." || filepath.IsAbs(relativePath) || strings.HasPrefix(relativePath, ".."+string(os.PathSeparator)) || relativePath == ".." {
				state.report.ExcludedEntries++
				state.markPartial("cleanup_relative_path_invalid", "Se omitió una entrada cuya ubicación relativa no pudo validarse.")
				continue
			}
			if len(relativePath) > MaxRelativePathBytes {
				state.report.ExcludedEntries++
				state.markPartial("cleanup_relative_path_too_long", "Se omitió una ruta que supera el tamaño permitido.")
				continue
			}

			if info.IsDir() {
				if depth >= state.options.maxDepth {
					state.markTruncated("cleanup_depth_limit", "Se alcanzó la profundidad máxima; algunas subcarpetas no se inspeccionaron.")
					return nil
				}
				if err := state.walk(ctx, root, canonicalRoot, fullPath, depth+1); err != nil {
					if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
						return err
					}
				}
				if state.stop {
					return nil
				}
				continue
			}
			if !info.Mode().IsRegular() {
				state.report.ExcludedEntries++
				continue
			}
			if info.Size() <= 0 || info.ModTime().IsZero() || info.ModTime().After(state.now) {
				continue
			}
			age := state.now.Sub(info.ModTime())
			if age < state.options.minimumAge {
				continue
			}
			if state.options.beforeFileRecheck != nil {
				state.options.beforeFileRecheck(fullPath)
			}
			afterInfo, afterErr := os.Lstat(fullPath)
			if afterErr != nil || !afterInfo.Mode().IsRegular() || !os.SameFile(info, afterInfo) ||
				info.Size() != afterInfo.Size() || !info.ModTime().Equal(afterInfo.ModTime()) {
				state.report.ExcludedEntries++
				state.markPartial("cleanup_file_identity_changed", "Un archivo cambió durante la inspección; se omitió para evitar atribuirle datos inconsistentes.")
				continue
			}
			if len(state.report.Candidates) >= state.options.maxCandidates {
				state.markTruncated("cleanup_candidate_limit", "Se alcanzó el límite de candidatos; los restantes no se inspeccionaron.")
				return nil
			}
			size := uint64(info.Size())
			if math.MaxUint64-state.report.PotentialBytes < size {
				state.markPartial("cleanup_size_overflow", "El total de bytes superó el rango numérico permitido; no se acumuló el último tamaño.")
				continue
			}
			state.report.PotentialBytes += size
			state.report.Candidates = append(state.report.Candidates, Candidate{
				ID:           candidateID(root.ID, relativePath),
				RootID:       root.ID,
				Category:     root.Category,
				RelativePath: filepath.ToSlash(relativePath),
				SizeBytes:    size,
				ModifiedAt:   info.ModTime().UTC(),
				AgeSeconds:   int64(age / time.Second),
			})
		}
		if readErr != nil {
			if !errors.Is(readErr, io.EOF) {
				state.markPartial("cleanup_directory_read_failed", "No se pudo enumerar completamente una carpeta temporal; su contenido restante permanece desconocido.")
			}
			return nil
		}
		if len(entries) == 0 {
			return nil
		}
	}
}

func (state *scanState) addWarning(code, message string, partial bool) {
	if code == "" || message == "" {
		return
	}
	if partial {
		state.partialEvents++
	}
	if _, exists := state.warningBy[code]; exists {
		return
	}
	if len(state.report.Warnings) >= maxReportWarnings {
		state.report.Truncated = true
		state.report.Status = statusPartial
		return
	}
	state.warningBy[code] = struct{}{}
	state.report.Warnings = append(state.report.Warnings, Warning{Code: code, Message: message})
	if partial && state.report.Status != statusUnsupported && state.report.Status != statusUnavailable {
		state.report.Status = statusPartial
	}
}

func (state *scanState) markPartial(code, message string) {
	state.addWarning(code, message, true)
}

func (state *scanState) markTruncated(code, message string) {
	state.report.Truncated = true
	state.stop = true
	state.addWarning(code, message, true)
}

func validRootID(value string) bool {
	if len(value) < 3 || len(value) > 64 || value[0] < 'a' || value[0] > 'z' {
		return false
	}
	for _, char := range value {
		if (char >= 'a' && char <= 'z') || (char >= '0' && char <= '9') || char == '-' {
			continue
		}
		return false
	}
	return true
}

func validateRoot(path string) (string, error) {
	if path == "" || !filepath.IsAbs(path) || strings.IndexByte(path, 0) >= 0 {
		return "", fmt.Errorf("root path must be absolute")
	}
	clean := filepath.Clean(path)
	info, err := os.Lstat(clean)
	if err != nil {
		return "", err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("root is not a regular directory")
	}
	reparse, err := isReparsePoint(clean)
	if err != nil || reparse {
		return "", fmt.Errorf("root is a reparse point or its type is unavailable")
	}
	absolute, err := filepath.Abs(clean)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(absolute)
	if err != nil || resolved == "" {
		return "", fmt.Errorf("root path cannot be canonicalized")
	}
	return resolved, nil
}

func ensurePathWithinRoot(root, path string) error {
	if path == "" || !filepath.IsAbs(path) {
		return fmt.Errorf("path is not absolute")
	}
	relative, err := filepath.Rel(root, path)
	if err != nil || relative == ".." || filepath.IsAbs(relative) || strings.HasPrefix(relative, ".."+string(os.PathSeparator)) {
		return fmt.Errorf("path escapes root")
	}
	return nil
}

func candidateID(rootID, relativePath string) string {
	digest := sha256.Sum256([]byte(rootID + "\x00" + filepath.ToSlash(relativePath)))
	return hex.EncodeToString(digest[:16])
}
