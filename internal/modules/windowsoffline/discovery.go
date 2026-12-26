// Package windowsoffline performs bounded, read-only discovery of Windows
// installations on volumes visible to a Windows recovery environment.
package windowsoffline

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"
	"unicode"
)

const (
	SchemaVersion = "1.0.0"

	StatusAvailable   = "available"
	StatusPartial     = "partial"
	StatusUnavailable = "unavailable"
	StatusUnsupported = "unsupported"

	VolumeAvailable   = "available"
	VolumePartial     = "partial"
	VolumeUnavailable = "unavailable"

	InstallProbable  = "probable"
	InstallCandidate = "candidate"
	InstallPartial   = "partial"

	MaxVolumes              = 128
	MaxInstallations        = 64
	MaxWarnings             = 32
	MaxDriveLetters         = 26
	MaxRootEntriesPerVolume = 256
	MaxRootEntriesTotal     = 4096
)

var (
	ErrUnsupported       = errors.New("Windows offline discovery is only available on Windows")
	ErrSourceUnavailable = errors.New("Windows volume discovery source unavailable")
)

type Volume struct {
	Ref                  string                                      "json:\"volume_ref\""
	FileSystem           string                                      "json:\"file_system\""
	DriveLetters         []string                                    "json:\"drive_letters\""
	InspectionStatus     string                                      "json:\"inspection_status\""
	RootEntriesInspected int                                         "json:\"root_entries_inspected\""
	RootEntriesTruncated bool                                        "json:\"root_entries_truncated\""
	PhysicalBacking      json.RawMessage "json:\"physical_backing,omitempty\""
}

type Installation struct {
	ID                  string "json:\"id\""
	VolumeRef           string "json:\"volume_ref\""
	WindowsDirectory    string "json:\"windows_directory\""
	Status              string "json:\"status\""
	SystemHivePresent   bool   "json:\"system_hive_present\""
	SoftwareHivePresent bool   "json:\"software_hive_present\""
	KernelImagePresent  bool   "json:\"kernel_image_present\""
	CoreLibraryPresent  bool   "json:\"core_library_present\""
}

type Warning struct {
	Code    string "json:\"code\""
	Message string "json:\"message\""
}

type Snapshot struct {
	CollectionStatus string
	InspectedVolumes int
	Volumes          []Volume
	Installations    []Installation
	Warnings         []Warning
	Truncated        bool
}

type Source interface {
	Snapshot(context.Context) (Snapshot, error)
}

type Report struct {
	SchemaVersion     string         "json:\"schema_version\""
	GeneratedAt       time.Time      "json:\"generated_at\""
	Status            string         "json:\"status\""
	InspectedVolumes  int            "json:\"inspected_volumes\""
	VolumeCount       int            "json:\"volume_count\""
	InstallationCount int            "json:\"installation_count\""
	Truncated         bool           "json:\"truncated\""
	Volumes           []Volume       "json:\"volumes\""
	Installations     []Installation "json:\"installations\""
	Warnings          []Warning      "json:\"warnings\""
	MutationsApplied  bool           "json:\"mutations_applied\""
	DiskWritesEnabled bool           "json:\"disk_writes_enabled\""
	ToolsInvoked      bool           "json:\"tools_invoked\""
	PrivacyNotice     string         "json:\"privacy_notice\""
	ScopeNote         string         "json:\"scope_note\""
}

func NewNativeSource() Source { return nativeSource{} }

func Collect(ctx context.Context, source Source) Report {
	report := Report{
		SchemaVersion:     SchemaVersion,
		GeneratedAt:       time.Now().UTC().Round(0),
		Status:            StatusUnavailable,
		Volumes:           []Volume{},
		Installations:     []Installation{},
		Warnings:          []Warning{},
		MutationsApplied:  false,
		DiskWritesEnabled: false,
		ToolsInvoked:      false,
		PrivacyNotice:     "No se leen ni exportan nombres de usuario, etiquetas de volumen, números de serie, claves BitLocker, contenido de archivos, hives del Registro ni mensajes de eventos. Se muestran referencias Volume GUID, letras de unidad, nombres de carpetas raíz y huellas físicas SHA-256 pseudonimizadas; estas últimas son correlacionables entre informes y deben tratarse como dato técnico sensible.",
		ScopeNote:         "Descubrimiento local de solo lectura. Field Rescue complementa la enumeración de volúmenes GUID con una captura independiente de extents físicos y revalidación de tablas GPT/MBR antes de declarar una relación con particiones completas. También se inspeccionan únicamente entradas de primer nivel y la presencia de cuatro archivos indicadores (SYSTEM, SOFTWARE, ntoskrnl.exe y kernel32.dll). No se leen contenidos, no se desbloquean volúmenes, no se inspeccionan EVTX, no se determina build/edición/arquitectura y no se afirma que una instalación pueda arrancar. El descubrimiento depende de que el volumen esté accesible desde el entorno actual; una unidad bloqueada por cifrado o no expuesta por el controlador puede permanecer desconocida. No se asume que Windows esté en C:.",
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if source == nil {
		report.addWarning("windows_offline_source_unavailable", "No está disponible el adaptador de descubrimiento de volúmenes Windows.")
		return report
	}
	if err := ctx.Err(); err != nil {
		report.addWarning("windows_offline_discovery_interrupted", "La consulta se interrumpió antes de enumerar volúmenes.")
		return report
	}

	snapshot, err := source.Snapshot(ctx)
	if err != nil {
		switch {
		case errors.Is(err, ErrUnsupported):
			report.Status = StatusUnsupported
			report.addWarning("windows_offline_unsupported", "El descubrimiento nativo de instalaciones Windows solo está disponible en Windows o WinPE.")
		case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
			report.Status = StatusPartial
			report.addWarning("windows_offline_discovery_interrupted", "La consulta se interrumpió antes de completar la enumeración.")
		default:
			report.addWarning("windows_offline_source_failed", "No se pudo enumerar los volúmenes visibles para el entorno de rescate.")
		}
		return report
	}

	report.Status = normalizeStatus(snapshot.CollectionStatus)
	report.InspectedVolumes = nonNegative(snapshot.InspectedVolumes)
	report.Truncated = snapshot.Truncated

	volumeRefs := make(map[string]struct{}, MaxVolumes)
	volumeSeen := make(map[string]struct{}, MaxVolumes)
	for index, candidate := range snapshot.Volumes {
		if index >= MaxVolumes {
			report.Truncated = true
			break
		}
		candidate.Ref = strings.TrimSpace(candidate.Ref)
		if !validVolumeRef(candidate.Ref) {
			report.addWarning("windows_volume_reference_rejected", "Se omitió un volumen cuya referencia GUID no tiene el formato esperado.")
			continue
		}
		key := strings.ToUpper(candidate.Ref)
		if _, exists := volumeSeen[key]; exists {
			report.addWarning("windows_volume_duplicate", "Se omitió una referencia de volumen duplicada.")
			continue
		}
		volumeSeen[key] = struct{}{}
		candidate.FileSystem = normalizeFileSystem(candidate.FileSystem)
		candidate.InspectionStatus = normalizeVolumeStatus(candidate.InspectionStatus)
		candidate.RootEntriesInspected = nonNegative(candidate.RootEntriesInspected)
		candidate.DriveLetters = normalizeDriveLetters(candidate.DriveLetters)
		if candidate.DriveLetters == nil {
			candidate.DriveLetters = []string{}
		}
		if candidate.RootEntriesTruncated {
			report.Truncated = true
			if candidate.InspectionStatus == VolumeAvailable {
				candidate.InspectionStatus = VolumePartial
			}
		}
		if candidate.InspectionStatus != VolumeAvailable || candidate.FileSystem == "unknown" {
			if report.Status == StatusAvailable {
				report.Status = StatusPartial
			}
		}
		if len(candidate.PhysicalBacking) > 0 {
			if len(candidate.PhysicalBacking) > 1<<20 {
				candidate.PhysicalBacking = nil
				report.addWarning("windows_volume_backing_report_rejected", "Se descartó una relación de extents físicos fuera del límite de tamaño.")
				if report.Status == StatusAvailable {
					report.Status = StatusPartial
				}
			} else {
				var backing struct {
					SchemaVersion          string `json:"schema_version"`
					VolumeRef              string `json:"volume_ref"`
					Status                 string `json:"status"`
					CoverageComplete       bool   `json:"coverage_complete"`
					MutationsApplied       bool   `json:"mutations_applied"`
					DiskWritesEnabled      bool   `json:"disk_writes_enabled"`
					PhysicalReadOnlyProven bool   `json:"physical_read_only_proven"`
					ExclusiveAccessProven  bool   `json:"exclusive_access_proven"`
					ToolsInvoked           bool   `json:"tools_invoked"`
				}
				err := json.Unmarshal(candidate.PhysicalBacking, &backing)
				statusValid := backing.Status == "correlated" || backing.Status == "partial" ||
					backing.Status == "not_correlated" || backing.Status == "unavailable" ||
					backing.Status == "unsupported"
				if !json.Valid(candidate.PhysicalBacking) || err != nil ||
					backing.SchemaVersion != "1.0.0" || backing.VolumeRef != candidate.Ref ||
					!statusValid || (backing.Status == "correlated" && !backing.CoverageComplete) ||
					(backing.Status != "correlated" && backing.CoverageComplete) ||
					backing.MutationsApplied || backing.DiskWritesEnabled ||
					backing.PhysicalReadOnlyProven || backing.ExclusiveAccessProven || backing.ToolsInvoked {
					candidate.PhysicalBacking = nil
					report.addWarning("windows_volume_backing_report_rejected", "Se descartó una relación de extents físicos inválida, vinculada a otro volumen o que contradice el contrato de solo lectura.")
					if report.Status == StatusAvailable {
						report.Status = StatusPartial
					}
				}
			}
		}
		volumeRefs[key] = struct{}{}
		report.Volumes = append(report.Volumes, candidate)
	}
	if snapshot.InspectedVolumes < len(report.Volumes) {
		report.InspectedVolumes = len(report.Volumes)
	}
	sort.Slice(report.Volumes, func(i, j int) bool {
		return strings.ToUpper(report.Volumes[i].Ref) < strings.ToUpper(report.Volumes[j].Ref)
	})

	installSeen := make(map[string]struct{}, MaxInstallations)
	for index, item := range snapshot.Installations {
		if index >= MaxInstallations {
			report.Truncated = true
			break
		}
		item.VolumeRef = strings.TrimSpace(item.VolumeRef)
		if !validVolumeRef(item.VolumeRef) {
			report.addWarning("windows_installation_volume_rejected", "Se omitió una instalación vinculada a una referencia de volumen inválida.")
			continue
		}
		if _, exists := volumeRefs[strings.ToUpper(item.VolumeRef)]; !exists {
			report.addWarning("windows_installation_volume_missing", "Se omitió una instalación cuyo volumen no forma parte del inventario inspeccionado.")
			continue
		}
		item.WindowsDirectory = safeDirectoryName(item.WindowsDirectory)
		if item.WindowsDirectory == "" {
			report.addWarning("windows_installation_path_rejected", "Se omitió una carpeta candidata con nombre o ruta no válida.")
			continue
		}
		if !item.SystemHivePresent && !item.SoftwareHivePresent && !item.KernelImagePresent && !item.CoreLibraryPresent {
			report.addWarning("windows_installation_without_evidence", "Se omitió una carpeta sin archivos indicadores de instalación Windows.")
			continue
		}
		item.ID = stableInstallationID(item)
		item.Status = installationStatus(item)
		key := strings.ToUpper(item.VolumeRef) + "\x00" + strings.ToLower(item.WindowsDirectory)
		if _, exists := installSeen[key]; exists {
			continue
		}
		installSeen[key] = struct{}{}
		report.Installations = append(report.Installations, item)
	}
	sort.Slice(report.Installations, func(i, j int) bool {
		left, right := report.Installations[i], report.Installations[j]
		if strings.ToUpper(left.VolumeRef) != strings.ToUpper(right.VolumeRef) {
			return strings.ToUpper(left.VolumeRef) < strings.ToUpper(right.VolumeRef)
		}
		return strings.ToLower(left.WindowsDirectory) < strings.ToLower(right.WindowsDirectory)
	})
	report.VolumeCount = len(report.Volumes)
	report.InstallationCount = len(report.Installations)

	warningSeen := make(map[string]struct{}, len(snapshot.Warnings)+len(report.Warnings))
	allWarnings := append([]Warning{}, report.Warnings...)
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
		if len(report.Warnings) >= MaxWarnings {
			report.Truncated = true
			break
		}
		report.Warnings = append(report.Warnings, Warning{Code: code, Message: message})
	}
	sort.Slice(report.Warnings, func(i, j int) bool { return report.Warnings[i].Code < report.Warnings[j].Code })

	if report.Truncated || len(report.Warnings) > 0 {
		if report.Status == StatusAvailable {
			report.Status = StatusPartial
		}
	}
	if report.Status != StatusAvailable && report.Status != StatusPartial && report.Status != StatusUnsupported {
		report.Status = StatusUnavailable
	}
	return report
}

func (report *Report) addWarning(code, message string) {
	report.Warnings = append(report.Warnings, Warning{Code: code, Message: message})
}

func installationStatus(item Installation) string {
	if item.SystemHivePresent && item.SoftwareHivePresent && item.KernelImagePresent && item.CoreLibraryPresent {
		return InstallProbable
	}
	if item.SystemHivePresent && item.SoftwareHivePresent {
		return InstallCandidate
	}
	return InstallPartial
}

func validVolumeRef(value string) bool {
	const prefix = "\\\\?\\Volume{"
	upper := strings.ToUpper(value)
	if !strings.HasPrefix(upper, strings.ToUpper(prefix)) || !strings.HasSuffix(upper, "}\\") {
		return false
	}
	guid := upper[len(prefix) : len(upper)-2]
	if len(guid) != 36 {
		return false
	}
	for index, character := range guid {
		switch index {
		case 8, 13, 18, 23:
			if character != '-' {
				return false
			}
		default:
			if !(character >= '0' && character <= '9') && !(character >= 'A' && character <= 'F') {
				return false
			}
		}
	}
	return true
}

func safeDirectoryName(value string) string {
	value = safeText(value, 64)
	if value == "" || value == "." || value == ".." || strings.ContainsAny(value, "\\/:") {
		return ""
	}
	return value
}

func normalizeDriveLetters(values []string) []string {
	seen := make(map[string]struct{}, MaxDriveLetters)
	result := make([]string, 0, min(len(values), MaxDriveLetters))
	for _, value := range values {
		value = strings.ToUpper(strings.TrimSpace(value))
		if len(value) != 2 || value[1] != ':' || value[0] < 'A' || value[0] > 'Z' {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
		if len(result) >= MaxDriveLetters {
			break
		}
	}
	sort.Strings(result)
	return result
}

func normalizeFileSystem(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "ntfs":
		return "NTFS"
	case "refs":
		return "ReFS"
	case "fat":
		return "FAT"
	case "fat32":
		return "FAT32"
	case "exfat":
		return "exFAT"
	default:
		return "unknown"
	}
}

func normalizeStatus(value string) string {
	switch value {
	case StatusAvailable, StatusPartial, StatusUnsupported:
		return value
	default:
		return StatusUnavailable
	}
}

func normalizeVolumeStatus(value string) string {
	switch value {
	case VolumeAvailable, VolumePartial, VolumeUnavailable:
		return value
	default:
		return VolumeUnavailable
	}
}

func safeText(value string, maximum int) string {
	var builder strings.Builder
	count := 0
	for _, character := range value {
		if unicode.IsControl(character) || unicode.Is(unicode.Cf, character) {
			continue
		}
		if count >= maximum {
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
