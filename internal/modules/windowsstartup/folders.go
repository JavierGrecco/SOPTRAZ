package windowsstartup

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const MaxStartupFolderEntries = 512

// scanStartupFolder enumerates only regular files immediately inside a known
// startup folder. It never follows symbolic links, resolves shortcuts, reads
// file contents, or descends into subdirectories.
func scanStartupFolder(ctx context.Context, folderPath, scope string, limit int) (entries []Entry, inspected, missing, truncated bool, warnings []Warning) {
	if ctx == nil {
		ctx = context.Background()
	}
	if scope != "current_user" && scope != "machine" {
		return nil, false, false, false, []Warning{{Code: "startup_folder_scope_invalid", Message: "Se omitió una carpeta de inicio cuya clasificación no era válida."}}
	}
	if folderPath == "" {
		return nil, false, false, false, []Warning{{Code: "startup_folder_path_unavailable", Message: "No se obtuvo la ubicación de una carpeta de inicio conocida."}}
	}
	if limit <= 0 {
		return nil, false, false, true, []Warning{{Code: "startup_folder_report_limit", Message: "Se alcanzó el límite global de entradas antes de inspeccionar todas las carpetas de inicio."}}
	}
	if limit > MaxStartupFolderEntries {
		limit = MaxStartupFolderEntries
	}
	if err := ctx.Err(); err != nil {
		return nil, false, false, false, []Warning{{Code: "startup_collection_interrupted", Message: "La consulta de las carpetas de inicio se interrumpió antes de comenzar."}}
	}
	directory, err := os.Open(folderPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, true, false, nil
		}
		return nil, false, false, false, []Warning{{Code: "startup_folder_access_denied", Message: "No se pudo abrir una carpeta de inicio; su contenido permanece desconocido."}}
	}
	defer directory.Close()
	children, readErr := directory.ReadDir(limit + 1)
	inspected = true
	if len(children) > limit {
		children = children[:limit]
		truncated = true
		warnings = append(warnings, Warning{Code: "startup_folder_entry_limit", Message: "Una carpeta de inicio superó el límite de entradas; el inventario es parcial."})
	}
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		warnings = append(warnings, Warning{Code: "startup_folder_read_failed", Message: "No se pudo enumerar completamente una carpeta de inicio; el contenido restante permanece desconocido."})
	}
	entries = make([]Entry, 0, len(children))
	for _, child := range children {
		if err := ctx.Err(); err != nil {
			truncated = true
			warnings = append(warnings, Warning{Code: "startup_collection_interrupted", Message: "La enumeración de una carpeta de inicio se interrumpió; el resultado es parcial."})
			break
		}
		if child.Name() == "" || child.IsDir() || child.Type()&os.ModeSymlink != 0 {
			continue
		}
		fullPath := filepath.Join(folderPath, child.Name())
		info, statErr := os.Lstat(fullPath)
		if statErr != nil {
			if errors.Is(statErr, os.ErrNotExist) {
				warnings = append(warnings, Warning{Code: "startup_folder_entry_changed", Message: "Un elemento cambió o desapareció durante el inventario; no se infiere su estado."})
				continue
			}
			warnings = append(warnings, Warning{Code: "startup_folder_entry_metadata_unavailable", Message: "No se pudieron consultar metadatos de uno o más elementos de inicio."})
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			continue
		}
		entries = append(entries, Entry{
			Source: "startup_folder", Name: child.Name(), Kind: classifyStartupFile(child.Name()),
			Scope: scope, RegistryView: "not_applicable", ValueType: "not_applicable",
		})
	}
	return entries, inspected, false, truncated, warnings
}

func classifyStartupFile(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".lnk", ".url":
		return "startup_shortcut"
	case ".bat", ".cmd", ".ps1", ".vbs", ".js", ".wsf":
		return "startup_script"
	case ".exe":
		return "startup_executable"
	default:
		return "startup_file"
	}
}
