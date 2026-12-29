// Package windowsmigration composes read-only Windows migration evidence.
package windowsmigration

import (
	"context"
	"encoding/hex"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsdrivers"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowssoftware"
)

const (
	SchemaVersion             = "1.0.0"
	RestoreReadinessInventory = "inventory_only"
	DriverStatusVerified      = "verified"
)

type DriverBundleInput struct {
	Requested bool
	Directory string
}

type Inputs struct {
	GeneratedAt   time.Time
	Applications  windowssoftware.Report
	Drivers       DriverBundleInput
	InstallerScan *windowssoftware.InstallerCandidateReport
}

type Warning struct {
	Code    string "json:\"code\""
	Message string "json:\"message\""
}

type Report struct {
	SchemaVersion           string             "json:\"schema_version\""
	GeneratedAt             time.Time          "json:\"generated_at\""
	Status                  string             "json:\"status\""
	ApplicationInventory    ApplicationSection "json:\"application_inventory\""
	DriverBackup            DriverSection      "json:\"driver_backup\""
	InstallerCandidates     InstallerSection   "json:\"installer_candidates\""
	RestoreReadiness        string             "json:\"restore_readiness\""
	FinalBundleCreated      bool               "json:\"final_bundle_created\""
	FilesCopied             bool               "json:\"files_copied\""
	ExecutionEnabled        bool               "json:\"execution_enabled\""
	AutomaticRestoreEnabled bool               "json:\"automatic_restore_enabled\""
	MutationsApplied        bool               "json:\"mutations_applied\""
	SecretsCollected        bool               "json:\"secrets_collected\""
	SourcePathsExposed      bool               "json:\"source_paths_exposed\""
	Warnings                []Warning          "json:\"warnings\""
	PrivacyNotice           string             "json:\"privacy_notice\""
	ScopeNote               string             "json:\"scope_note\""
}

type ApplicationSection struct {
	Status                string                    "json:\"status\""
	InspectedRegistryKeys int                       "json:\"inspected_registry_keys\""
	MissingRegistryKeys   int                       "json:\"missing_registry_keys\""
	InspectedApplications int                       "json:\"inspected_applications\""
	EntryCount            int                       "json:\"entry_count\""
	Truncated             bool                      "json:\"truncated\""
	Entries               []windowssoftware.Entry   "json:\"entries\""
	Warnings              []windowssoftware.Warning "json:\"warnings\""
	RestoreReadiness      string                    "json:\"restore_readiness\""
}

type DriverSection struct {
	Status                       string                         "json:\"status\""
	FilesVerified                uint32                         "json:\"files_verified\""
	BytesVerified                uint64                         "json:\"bytes_verified\""
	Files                        []windowsdrivers.FileRecord    "json:\"files\""
	Packages                     []windowsdrivers.DriverPackage "json:\"packages\""
	DestinationScope             string                         "json:\"destination_scope,omitempty\""
	DestinationIsIndependentDisk bool                           "json:\"destination_is_independent_disk\""
	DestinationSharesSourceDisk  bool                           "json:\"destination_shares_source_disk\""
	SignatureStatus              string                         "json:\"driver_signature_status\""
	HardwareCompatibility        string                         "json:\"hardware_compatibility_status\""
	RestoreReadiness             string                         "json:\"restore_readiness\""
}

type InstallerSection struct {
	Status                string                               "json:\"status\""
	DirectoryEntries      int                                  "json:\"directory_entries_inspected\""
	CandidatesHashed      int                                  "json:\"candidates_hashed\""
	CandidatesSkipped     int                                  "json:\"candidates_skipped\""
	BytesHashed           uint64                               "json:\"bytes_hashed\""
	SignatureVerification string                               "json:\"signature_verification\""
	LicenseReview         string                               "json:\"license_review\""
	Candidates            []windowssoftware.InstallerCandidate "json:\"candidates\""
	Warnings              []windowssoftware.Warning            "json:\"warnings\""
	RestoreReadiness      string                               "json:\"restore_readiness\""
}

func BuildInventory(ctx context.Context, input Inputs) (Report, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return Report{}, err
	}
	generated := input.GeneratedAt
	if generated.IsZero() {
		generated = time.Now().UTC()
	}
	report := Report{
		SchemaVersion:           SchemaVersion,
		GeneratedAt:             generated.UTC().Round(0),
		Status:                  "partial",
		ApplicationInventory:    buildApplications(input.Applications),
		DriverBackup:            buildDrivers(ctx, input.Drivers),
		InstallerCandidates:     buildInstallers(input.InstallerScan),
		RestoreReadiness:        RestoreReadinessInventory,
		FinalBundleCreated:      false,
		FilesCopied:             false,
		ExecutionEnabled:        false,
		AutomaticRestoreEnabled: false,
		MutationsApplied:        false,
		SecretsCollected:        false,
		SourcePathsExposed:      false,
		Warnings:                []Warning{},
		PrivacyNotice:           "El informe contiene nombres de aplicaciones, publicadores, nombres de instaladores, hashes y metadatos de drivers. Revisarlo antes de compartir. No incluye rutas absolutas de origen, comandos, credenciales, claves de producto ni datos de usuario.",
		ScopeNote:               "Inventario compuesto, no bundle final. Verifica un bundle INF existente, enumera aplicaciones registradas y resume candidatos de una carpeta seleccionada. No copia artefactos, perfiles, datos o licencias; no ejecuta instaladores ni restaura drivers. Las coincidencias entre aplicaciones e instaladores no se infieren por nombre. Todos los elementos siguen inventory_only hasta completar procedencia, publicador esperado, licencia, dependencias, compatibilidad y aprobación del técnico.",
	}
	addWarning := func(code, message string) {
		if len(report.Warnings) < 64 {
			report.Warnings = append(report.Warnings, Warning{Code: code, Message: message})
		}
	}
	if !input.Drivers.Requested {
		addWarning("driver_bundle_not_supplied", "No se proporcionó un bundle INF para verificar.")
	} else if report.DriverBackup.Status != DriverStatusVerified {
		addWarning("driver_bundle_invalid", "El bundle INF no superó la verificación de manifiesto y archivos.")
	} else {
		addWarning("driver_signature_not_independently_verified", "El hash del bundle está verificado, pero la firma Authenticode/CAT de cada driver no se verificó de forma independiente.")
		addWarning("driver_hardware_compatibility_not_assessed", "Los drivers no fueron comparados todavía con el hardware, arquitectura y build de Windows de destino.")
	}
	if report.ApplicationInventory.Status != "available" {
		addWarning("application_inventory_incomplete", "El inventario de aplicaciones está incompleto o no disponible.")
	}
	if input.InstallerScan == nil {
		addWarning("installer_scan_not_requested", "No se inspeccionó una carpeta de instaladores.")
	} else if report.InstallerCandidates.Status != "available" {
		addWarning("installer_scan_incomplete", "El escaneo de instaladores está incompleto o bloqueado.")
	}
	if len(report.InstallerCandidates.Candidates) > 0 {
		addWarning("installer_identity_and_license_pending", "No se comparó la identidad del firmante con el publicador esperado ni se revisaron licencias, dependencias o compatibilidad.")
	}
	if report.DriverBackup.Status == DriverStatusVerified &&
		report.ApplicationInventory.Status == "available" &&
		report.InstallerCandidates.Status == "available" {
		report.Status = "complete"
	}
	return report, nil
}

func buildDrivers(ctx context.Context, input DriverBundleInput) DriverSection {
	section := DriverSection{
		Status:                "not_supplied",
		Files:                 []windowsdrivers.FileRecord{},
		Packages:              []windowsdrivers.DriverPackage{},
		SignatureStatus:       windowsdrivers.SignatureNotVerified,
		HardwareCompatibility: windowsdrivers.CompatibilityNotAssessed,
		RestoreReadiness:      RestoreReadinessInventory,
	}
	if !input.Requested {
		if input.Directory != "" {
			section.Status = "invalid"
		}
		return section
	}
	if strings.TrimSpace(input.Directory) == "" || !filepath.IsAbs(input.Directory) {
		section.Status = "invalid"
		return section
	}
	// Re-read the strict manifest and hash every file. Do not trust a caller-
	// constructed VerifiedBundle object.
	bundle, err := windowsdrivers.VerifyBackupBundle(ctx, input.Directory)
	if err != nil {
		section.Status = "invalid"
		return section
	}
	manifest := bundle.Manifest
	section.Status = DriverStatusVerified
	section.FilesVerified = bundle.Files
	section.BytesVerified = bundle.Bytes
	section.Files = append(section.Files, manifest.Files...)
	section.Packages = append(section.Packages, manifest.Packages...)
	section.DestinationScope = manifest.DestinationScope
	section.DestinationIsIndependentDisk = manifest.DestinationVerifiedDifferentDisk
	section.DestinationSharesSourceDisk = manifest.DestinationSharesSourcePhysicalDisk
	section.SignatureStatus = manifest.DriverSignatureStatus
	section.HardwareCompatibility = manifest.HardwareCompatibilityStatus
	return section
}

func buildApplications(source windowssoftware.Report) ApplicationSection {
	section := ApplicationSection{
		Status:           normalizeApplicationStatus(source.Status),
		Entries:          []windowssoftware.Entry{},
		Warnings:         []windowssoftware.Warning{},
		RestoreReadiness: RestoreReadinessInventory,
	}
	section.InspectedRegistryKeys = nonNegative(source.InspectedKeys)
	section.MissingRegistryKeys = nonNegative(source.MissingKeys)
	section.InspectedApplications = nonNegative(source.InspectedApplications)
	section.Truncated = source.Truncated
	limit := len(source.Entries)
	if limit > windowssoftware.MaxEntries {
		limit = windowssoftware.MaxEntries
		section.Truncated = true
		section.Status = "partial"
	}
	for _, entry := range source.Entries[:limit] {
		if !validApplication(entry) {
			section.Status = "partial"
			continue
		}
		entry.RestoreReadiness = RestoreReadinessInventory
		section.Entries = append(section.Entries, entry)
	}
	section.EntryCount = len(section.Entries)
	warningLimit := len(source.Warnings)
	if warningLimit > windowssoftware.MaxWarnings {
		warningLimit = windowssoftware.MaxWarnings
		section.Status = "partial"
	}
	section.Warnings = append(section.Warnings, source.Warnings[:warningLimit]...)
	if section.Truncated || len(section.Warnings) > 0 ||
		source.EntryCount != len(source.Entries) || source.EntryCount != section.EntryCount {
		section.Status = "partial"
	}
	return section
}

func buildInstallers(source *windowssoftware.InstallerCandidateReport) InstallerSection {
	section := InstallerSection{
		Status:           "not_scanned",
		Candidates:       []windowssoftware.InstallerCandidate{},
		Warnings:         []windowssoftware.Warning{},
		RestoreReadiness: RestoreReadinessInventory,
	}
	if source == nil {
		return section
	}
	section.Status = normalizeInstallerStatus(source.Status)
	section.DirectoryEntries = nonNegative(source.DirectoryEntriesInspected)
	section.CandidatesSkipped = nonNegative(source.CandidatesSkipped)
	section.BytesHashed = source.BytesHashed
	section.SignatureVerification = source.SignatureVerification
	section.LicenseReview = windowssoftware.LicenseNotReviewed
	limit := len(source.Candidates)
	if limit > windowssoftware.MaxInstallerCandidates {
		limit = windowssoftware.MaxInstallerCandidates
		section.Status = "partial"
	}
	for _, candidate := range source.Candidates[:limit] {
		if !validInstaller(candidate) {
			section.Status = "partial"
			continue
		}
		candidate.SHA256 = strings.ToLower(candidate.SHA256)
		candidate.LicenseStatus = windowssoftware.LicenseNotReviewed
		candidate.RestoreReadiness = RestoreReadinessInventory
		section.Candidates = append(section.Candidates, candidate)
	}
	section.CandidatesHashed = len(section.Candidates)
	warningLimit := len(source.Warnings)
	if warningLimit > windowssoftware.MaxInstallerCandidateWarnings {
		warningLimit = windowssoftware.MaxInstallerCandidateWarnings
		section.Status = "partial"
	}
	section.Warnings = append(section.Warnings, source.Warnings[:warningLimit]...)
	if section.Status == "available" && (len(section.Warnings) > 0 ||
		source.CandidatesHashed != len(source.Candidates) ||
		section.CandidatesHashed != source.CandidatesHashed || source.FilesCopied ||
		source.ExecutionEnabled || source.MutationsApplied || source.SourcePathExposed ||
		source.RestoreReadiness != windowssoftware.RestoreReadinessInventoryOnly) {
		section.Status = "partial"
	}
	return section
}

func validApplication(entry windowssoftware.Entry) bool {
	return entry.DisplayName != "" && safeField(entry.DisplayName, 256) &&
		safeField(entry.DisplayVersion, 128) && safeField(entry.Publisher, 256) &&
		(entry.InstallScope == windowssoftware.ScopeMachine || entry.InstallScope == windowssoftware.ScopeCurrentUser) &&
		(entry.RegistryView == windowssoftware.RegistryViewNative ||
			entry.RegistryView == windowssoftware.RegistryView32 ||
			entry.RegistryView == windowssoftware.RegistryView64) &&
		(entry.InstallerType == windowssoftware.InstallerMSI ||
			entry.InstallerType == windowssoftware.InstallerNotMSI ||
			entry.InstallerType == windowssoftware.InstallerUnknown)
}

func validInstaller(candidate windowssoftware.InstallerCandidate) bool {
	if candidate.FileName == "" || !safeField(candidate.FileName, 255) ||
		strings.ContainsAny(candidate.FileName, "/\\\\:") || candidate.FileName == "." || candidate.FileName == ".." ||
		candidate.Extension == "" || !safeField(candidate.Extension, 16) ||
		!strings.HasPrefix(candidate.Extension, ".") ||
		candidate.PackageKind == "" || !safeField(candidate.PackageKind, 64) ||
		candidate.SizeBytes == 0 || !validSHA256(candidate.SHA256) {
		return false
	}
	switch candidate.SignatureStatus {
	case windowssoftware.SignatureNotChecked, windowssoftware.SignatureTrusted,
		windowssoftware.SignatureNotSigned, windowssoftware.SignatureVerificationFailed,
		windowssoftware.SignatureIndeterminate, windowssoftware.SignatureUnsupported:
		return true
	default:
		return false
	}
}

func safeField(value string, max int) bool {
	if len(value) > max || strings.TrimSpace(value) != value {
		return false
	}
	for _, r := range value {
		if unicode.IsControl(r) || !unicode.IsPrint(r) {
			return false
		}
	}
	return true
}

func validSHA256(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func normalizeApplicationStatus(value string) string {
	if value == "available" || value == "partial" {
		return value
	}
	return "unavailable"
}

func normalizeInstallerStatus(value string) string {
	switch value {
	case "available", "partial", "blocked":
		return value
	default:
		return "invalid"
	}
}

func nonNegative(value int) int {
	if value < 0 {
		return 0
	}
	return value
}
