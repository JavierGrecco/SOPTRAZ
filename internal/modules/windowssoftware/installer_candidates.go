package windowssoftware

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	MaxInstallerCandidateDirectoryEntries        = 4096
	MaxInstallerCandidates                       = 256
	MaxInstallerCandidateFileBytes        uint64 = 4 << 30
	MaxInstallerCandidateTotalBytes       uint64 = 20 << 30
	MaxInstallerCandidateWarnings                = 32
	InstallerCandidateReadTimeout                = 2 * time.Minute

	InstallerKindMSI        = "msi_installer"
	InstallerKindMSP        = "msi_patch"
	InstallerKindEXE        = "executable_installer_candidate"
	InstallerKindMSIX       = "msix_package"
	InstallerKindMSIXBundle = "msix_bundle"
	InstallerKindAPPX       = "appx_package"
	InstallerKindAPPXBundle = "appx_bundle"
	InstallerKindCAB        = "cabinet_package"
	InstallerKindMSU        = "windows_update_package"
	InstallerKindZIP        = "archive_unclassified"

	SignatureNotChecked         = "not_checked"
	SignatureTrusted            = "trusted"
	SignatureNotSigned          = "not_signed"
	SignatureVerificationFailed = "verification_failed"
	SignatureIndeterminate      = "indeterminate"
	SignatureUnsupported        = "unsupported"
	LicenseNotReviewed          = "not_reviewed"
)

type InstallerCandidate struct {
	FileName               string `json:"file_name"`
	Extension              string `json:"extension"`
	PackageKind            string `json:"package_kind"`
	SizeBytes              uint64 `json:"size_bytes"`
	SHA256                 string `json:"sha256"`
	SignatureStatus        string `json:"signature_status"`
	SignatureStatusCode    string `json:"signature_status_code,omitempty"`
	SignatureLastErrorCode string `json:"signature_last_error_code,omitempty"`
	LicenseStatus          string `json:"license_status"`
	RestoreReadiness       string `json:"restore_readiness"`
}

type InstallerCandidateReport struct {
	SchemaVersion             string               `json:"schema_version"`
	GeneratedAt               time.Time            `json:"generated_at"`
	Status                    string               `json:"status"`
	DirectoryEntriesInspected int                  `json:"directory_entries_inspected"`
	CandidatesHashed          int                  `json:"candidates_hashed"`
	CandidatesSkipped         int                  `json:"candidates_skipped"`
	BytesHashed               uint64               `json:"bytes_hashed"`
	Candidates                []InstallerCandidate `json:"candidates"`
	Warnings                  []Warning            `json:"warnings"`
	SourcePathExposed         bool                 `json:"source_path_exposed"`
	FilesCopied               bool                 `json:"files_copied"`
	ExecutionEnabled          bool                 `json:"execution_enabled"`
	MutationsApplied          bool                 `json:"mutations_applied"`
	SignatureVerification     string               `json:"signature_verification"`
	LicenseReview             string               `json:"license_review"`
	RestoreReadiness          string               `json:"restore_readiness"`
	PrivacyNotice             string               `json:"privacy_notice"`
	ScopeNote                 string               `json:"scope_note"`
}

type installerCandidateLimits struct {
	maxDirectoryEntries int
	maxCandidates       int
	maxFileBytes        uint64
	maxTotalBytes       uint64
	maxWarnings         int
}

var defaultInstallerCandidateLimits = installerCandidateLimits{
	maxDirectoryEntries: MaxInstallerCandidateDirectoryEntries,
	maxCandidates:       MaxInstallerCandidates,
	maxFileBytes:        MaxInstallerCandidateFileBytes,
	maxTotalBytes:       MaxInstallerCandidateTotalBytes,
	maxWarnings:         MaxInstallerCandidateWarnings,
}

// ScanInstallerCandidates hashes supported installer-like files in one
// explicitly selected local directory. On Windows it also checks Authenticode
// for formats supported by the current WinTrust adapter. It does not recurse,
// copy, execute or grant permission to restore any package.
func ScanInstallerCandidates(ctx context.Context, directory string) InstallerCandidateReport {
	return scanInstallerCandidates(ctx, directory, defaultInstallerCandidateLimits)
}

func scanInstallerCandidates(ctx context.Context, directory string, limits installerCandidateLimits) InstallerCandidateReport {
	report := InstallerCandidateReport{
		SchemaVersion:         "1.0.0",
		GeneratedAt:           time.Now().UTC().Round(0),
		Status:                "blocked",
		Candidates:            []InstallerCandidate{},
		Warnings:              []Warning{},
		SourcePathExposed:     false,
		FilesCopied:           false,
		ExecutionEnabled:      false,
		MutationsApplied:      false,
		SignatureVerification: installerCandidateSignaturePolicy(),
		LicenseReview:         LicenseNotReviewed,
		RestoreReadiness:      RestoreReadinessInventoryOnly,
		PrivacyNotice:         "El informe muestra nombres de archivo, tipo aproximado, tamaño, hash y estado de firma; no publica la ruta de origen ni lee claves, comandos o datos internos de aplicaciones. Los nombres pueden contener información empresarial o personal y deben revisarse antes de compartir.",
		ScopeNote:             "Inspección no recursiva de una carpeta local elegida por el técnico. En Windows, EXE/MSI/MSP/CAB se verifican con Authenticode WinTrust V2 usando solo certificados y datos de revocación ya almacenados en caché; no se realizan consultas de red. MSIX/Appx, MSU y ZIP quedan sin verificador en esta etapa. No se extrae todavía la identidad del firmante ni se compara con el publicador esperado. El hash identifica los bytes observados, no autentica por sí solo al proveedor. Cada candidato sigue inventory_only; no se habilita la restauración.",
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, InstallerCandidateReadTimeout)
	defer cancel()
	if directory == "" || !filepath.IsAbs(directory) {
		appendInstallerCandidateWarning(&report, limits.maxWarnings, "installer_directory_rejected", "La carpeta debe ser una ruta absoluta.")
		return report
	}
	if err := ctx.Err(); err != nil {
		appendInstallerCandidateWarning(&report, limits.maxWarnings, "installer_scan_interrupted", "El análisis se canceló antes de comenzar.")
		return report
	}

	info, err := os.Lstat(directory)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		appendInstallerCandidateWarning(&report, limits.maxWarnings, "installer_directory_rejected", "La carpeta no existe, no es un directorio regular o es un enlace simbólico.")
		return report
	}
	canonicalDirectory, err := filepath.EvalSymlinks(directory)
	if err != nil {
		appendInstallerCandidateWarning(&report, limits.maxWarnings, "installer_directory_unavailable", "No se pudo resolver de forma segura la carpeta seleccionada.")
		return report
	}
	canonicalInfo, err := os.Lstat(canonicalDirectory)
	if err != nil || !canonicalInfo.IsDir() || canonicalInfo.Mode()&os.ModeSymlink != 0 {
		appendInstallerCandidateWarning(&report, limits.maxWarnings, "installer_directory_rejected", "La ruta resuelta no identifica un directorio regular.")
		return report
	}

	dir, err := os.Open(canonicalDirectory)
	if err != nil {
		appendInstallerCandidateWarning(&report, limits.maxWarnings, "installer_directory_unavailable", "No se pudo abrir la carpeta seleccionada.")
		return report
	}
	entries, readErr := dir.ReadDir(limits.maxDirectoryEntries + 1)
	closeErr := dir.Close()
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		appendInstallerCandidateWarning(&report, limits.maxWarnings, "installer_directory_read_failed", "No se pudo enumerar la carpeta seleccionada.")
		return report
	}
	if closeErr != nil {
		appendInstallerCandidateWarning(&report, limits.maxWarnings, "installer_directory_close_failed", "No se pudo cerrar de forma limpia la enumeración de la carpeta.")
		return report
	}
	if len(entries) > limits.maxDirectoryEntries {
		entries = entries[:limits.maxDirectoryEntries]
		report.Status = "partial"
		appendInstallerCandidateWarning(&report, limits.maxWarnings, "installer_directory_entry_limit", "Se alcanzó el límite de entradas de la carpeta; el resultado está incompleto.")
	}
	sort.Slice(entries, func(i, j int) bool {
		return strings.ToLower(entries[i].Name()) < strings.ToLower(entries[j].Name())
	})
	report.DirectoryEntriesInspected = len(entries)
	if report.Status != "partial" {
		report.Status = "available"
	}

	warningSeen := make(map[string]struct{}, limits.maxWarnings)
	for _, warning := range report.Warnings {
		warningSeen[warning.Code] = struct{}{}
	}
	addWarning := func(code, message string) {
		if _, exists := warningSeen[code]; exists || len(report.Warnings) >= limits.maxWarnings {
			return
		}
		warningSeen[code] = struct{}{}
		report.Warnings = append(report.Warnings, Warning{Code: code, Message: message})
		report.Status = "partial"
	}

	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			addWarning("installer_scan_interrupted", "El análisis se interrumpió; solo se incluyen archivos ya hasheados.")
			break
		}
		name := entry.Name()
		kind, extension, supported := classifyInstallerCandidate(name)
		if !supported {
			continue
		}
		if len(report.Candidates) >= limits.maxCandidates {
			addWarning("installer_candidate_limit", "Se alcanzó el límite de paquetes candidatos; el inventario está incompleto.")
			break
		}

		filePath := filepath.Join(canonicalDirectory, name)
		if before, statErr := os.Lstat(filePath); statErr == nil && before.Mode().IsRegular() &&
			before.Size() > 0 && uint64(before.Size()) > limits.maxTotalBytes-report.BytesHashed {
			report.CandidatesSkipped++
			addWarning("installer_total_size_limit", "Los archivos restantes superarían el límite total de bytes; no se leyeron.")
			break
		}
		candidate, ok, warningCode := hashInstallerCandidate(ctx, filePath, name, extension, kind, limits.maxFileBytes)
		if !ok {
			report.CandidatesSkipped++
			addWarning(warningCode, installerCandidateWarningMessage(warningCode))
			continue
		}
		if candidate.SizeBytes > limits.maxTotalBytes-report.BytesHashed {
			report.CandidatesSkipped++
			addWarning("installer_total_size_limit", "Los archivos restantes superarían el límite total de bytes; no se leyeron.")
			break
		}
		report.BytesHashed += candidate.SizeBytes
		report.Candidates = append(report.Candidates, candidate)
		report.CandidatesHashed++
		switch candidate.SignatureStatus {
		case SignatureTrusted:
			// A trusted Authenticode result is necessary but not sufficient for restoration.
		case SignatureNotSigned:
			addWarning("installer_signature_missing", "Uno o más candidatos no tienen una firma Authenticode verificable.")
		case SignatureVerificationFailed:
			addWarning("installer_signature_failed", "Windows no pudo validar la firma o la cadena de confianza de uno o más candidatos.")
		case SignatureIndeterminate:
			addWarning("installer_signature_indeterminate", "La verificación de uno o más candidatos quedó indeterminada; puede faltar información de revocación en caché.")
		case SignatureUnsupported:
			addWarning("installer_signature_unsupported", "Uno o más formatos todavía no tienen un verificador de firma integrado.")
		default:
			addWarning("installer_signature_unknown", "El estado de firma de uno o más candidatos no pudo determinarse.")
		}
	}
	sort.Slice(report.Candidates, func(i, j int) bool {
		return strings.ToLower(report.Candidates[i].FileName) < strings.ToLower(report.Candidates[j].FileName)
	})
	return report
}

func classifyInstallerCandidate(name string) (kind, extension string, ok bool) {
	extension = strings.ToLower(filepath.Ext(name))
	switch extension {
	case ".msi":
		return InstallerKindMSI, extension, true
	case ".msp":
		return InstallerKindMSP, extension, true
	case ".exe":
		return InstallerKindEXE, extension, true
	case ".msix":
		return InstallerKindMSIX, extension, true
	case ".msixbundle":
		return InstallerKindMSIXBundle, extension, true
	case ".appx":
		return InstallerKindAPPX, extension, true
	case ".appxbundle":
		return InstallerKindAPPXBundle, extension, true
	case ".cab":
		return InstallerKindCAB, extension, true
	case ".msu":
		return InstallerKindMSU, extension, true
	case ".zip":
		return InstallerKindZIP, extension, true
	default:
		return "", extension, false
	}
}

func hashInstallerCandidate(ctx context.Context, path, name, extension, kind string, maxFileBytes uint64) (InstallerCandidate, bool, string) {
	if isUnavailableInstallerCandidateFile(path) {
		return InstallerCandidate{}, false, "installer_file_rejected"
	}
	before, err := os.Lstat(path)
	if err != nil || !before.Mode().IsRegular() || before.Mode()&os.ModeSymlink != 0 {
		return InstallerCandidate{}, false, "installer_file_rejected"
	}
	if before.Size() <= 0 || uint64(before.Size()) > maxFileBytes {
		return InstallerCandidate{}, false, "installer_file_size_limit"
	}
	file, err := openInstallerCandidateFile(path)
	if err != nil {
		return InstallerCandidate{}, false, "installer_file_unavailable"
	}
	opened, statErr := file.Stat()
	if statErr != nil || !opened.Mode().IsRegular() || !os.SameFile(before, opened) || opened.Size() != before.Size() {
		_ = file.Close()
		return InstallerCandidate{}, false, "installer_file_changed"
	}

	hash := sha256.New()
	buffer := make([]byte, 128*1024)
	var bytesRead uint64
	for {
		if err := ctx.Err(); err != nil {
			_ = file.Close()
			return InstallerCandidate{}, false, "installer_scan_interrupted"
		}
		n, readErr := file.Read(buffer)
		if n > 0 {
			bytesRead += uint64(n)
			if bytesRead > maxFileBytes || bytesRead > uint64(opened.Size()) {
				_ = file.Close()
				return InstallerCandidate{}, false, "installer_file_changed"
			}
			_, _ = hash.Write(buffer[:n])
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			_ = file.Close()
			return InstallerCandidate{}, false, "installer_file_read_failed"
		}
	}

	signatureStatus, signatureStatusCode, signatureLastErrorCode := verifyInstallerCandidateAuthenticode(path, file, extension)
	after, afterErr := file.Stat()
	closeErr := file.Close()
	pathAfter, pathErr := os.Lstat(path)
	if afterErr != nil || closeErr != nil || pathErr != nil ||
		!os.SameFile(opened, after) || !os.SameFile(opened, pathAfter) ||
		after.Size() != opened.Size() || !after.ModTime().Equal(opened.ModTime()) ||
		bytesRead != uint64(opened.Size()) {
		return InstallerCandidate{}, false, "installer_file_changed"
	}
	safeName, nameOK := cleanText(name, 255, true)
	if !nameOK || filepath.Base(safeName) != safeName || strings.Contains(safeName, "/") || strings.Contains(safeName, string(rune(92))) {
		return InstallerCandidate{}, false, "installer_file_rejected"
	}
	return InstallerCandidate{
		FileName:               safeName,
		Extension:              extension,
		PackageKind:            kind,
		SizeBytes:              bytesRead,
		SHA256:                 hex.EncodeToString(hash.Sum(nil)),
		SignatureStatus:        signatureStatus,
		SignatureStatusCode:    signatureStatusCode,
		SignatureLastErrorCode: signatureLastErrorCode,
		LicenseStatus:          LicenseNotReviewed,
		RestoreReadiness:       RestoreReadinessInventoryOnly,
	}, true, ""
}

// classifyInstallerSignatureHRESULT maps failed WinTrust HRESULT values to
// conservative states. TRUST_E_NOSIGNATURE is ambiguous: Windows documents it
// for both unsigned files and invalid signatures. Only classifyWinTrustResult
// may promote that HRESULT to not_signed when its captured LastError is one of
// the documented no-signature codes.
func classifyInstallerSignatureHRESULT(value uint32) (string, string) {
	statusCode := fmt.Sprintf("0x%08X", value)
	switch value {
	case 0x80092012, // CRYPT_E_NO_REVOCATION_CHECK
		0x80092013, // CRYPT_E_REVOCATION_OFFLINE
		0x800B010E: // CERT_E_REVOCATION_FAILURE
		return SignatureIndeterminate, statusCode
	default:
		return SignatureVerificationFailed, statusCode
	}
}

// classifyWinTrustResult uses the HRESULT and the last-error value captured
// by the same Proc.Call. TRUST_E_NOSIGNATURE alone is ambiguous; only the
// documented underlying no-signature codes allow a definitive not_signed state.
func classifyWinTrustResult(result, lastError uint32) (string, string, string) {
	if result == 0 {
		return SignatureTrusted, "0x00000000", ""
	}
	status, statusCode := classifyInstallerSignatureHRESULT(result)
	lastErrorCode := ""
	if lastError != 0 {
		lastErrorCode = fmt.Sprintf("0x%08X", lastError)
	}
	if result == 0x800B0100 {
		switch lastError {
		case 0x800B0100, // TRUST_E_NOSIGNATURE
			0x800B0003, // TRUST_E_SUBJECT_FORM_UNKNOWN
			0x800B0001: // TRUST_E_PROVIDER_UNKNOWN
			status = SignatureNotSigned
		}
	}
	return status, statusCode, lastErrorCode
}

func appendInstallerCandidateWarning(report *InstallerCandidateReport, limit int, code, message string) {
	if limit <= 0 || len(report.Warnings) >= limit {
		return
	}
	for _, warning := range report.Warnings {
		if warning.Code == code {
			return
		}
	}
	report.Warnings = append(report.Warnings, Warning{Code: code, Message: message})
}

func installerCandidateWarningMessage(code string) string {
	switch code {
	case "installer_file_rejected":
		return "Se omitió una entrada que no es un archivo regular o no tiene un nombre admitido."
	case "installer_file_size_limit":
		return "Se omitió un archivo vacío o que supera el límite individual."
	case "installer_file_unavailable":
		return "No se pudo abrir un candidato para lectura."
	case "installer_file_changed":
		return "Se omitió un candidato cuya identidad o metadatos cambiaron durante la lectura."
	case "installer_file_read_failed":
		return "Se omitió un candidato que produjo un error de lectura."
	case "installer_scan_interrupted":
		return "La lectura se interrumpió antes de completar el hash."
	case "installer_total_size_limit":
		return "Se alcanzó el límite total de bytes del inventario."
	default:
		return fmt.Sprintf("Se omitió un candidato no verificable (%s).", code)
	}
}

func BlockedInstallerCandidateReport(message string) InstallerCandidateReport {
	report := InstallerCandidateReport{
		SchemaVersion:         "1.0.0",
		GeneratedAt:           time.Now().UTC().Round(0),
		Status:                "blocked",
		Candidates:            []InstallerCandidate{},
		Warnings:              []Warning{},
		SourcePathExposed:     false,
		FilesCopied:           false,
		ExecutionEnabled:      false,
		MutationsApplied:      false,
		SignatureVerification: installerCandidateSignaturePolicy(),
		LicenseReview:         LicenseNotReviewed,
		RestoreReadiness:      RestoreReadinessInventoryOnly,
		PrivacyNotice:         "No se publica la ruta seleccionada ni se leen datos de usuario.",
		ScopeNote:             "La carpeta fue rechazada antes de enumerar archivos. No se copió ni ejecutó ningún instalador.",
	}
	appendInstallerCandidateWarning(&report, MaxInstallerCandidateWarnings, "installer_directory_rejected", message)
	return report
}

func ValidateInstallerCandidateDirectoryNative(directory string) error {
	return validateInstallerCandidateDirectoryNative(directory)
}
