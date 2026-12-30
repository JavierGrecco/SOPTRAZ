package windowsmigration

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
	"github.com/JavierGrecco/SOPTRAZ/internal/strictjson"
)

const (
	BundleManifestSchemaVersion         = "1.1.0"
	BundleManifestPreviousSchemaVersion = "1.0.0"
	BundleManifestFileName              = "soptraz-migration.json"

	MaxBundleManifestBytes uint64 = 32 << 20
	MaxBundleArtifacts            = 20000
	MaxBundleArtifactBytes uint64 = 8 << 30
	MaxBundleTotalBytes    uint64 = 20 << 30
	MaxBundleWarnings             = 128

	// BundleStatusSealed is a lifecycle marker, not a cryptographic signature.
	BundleStatusSealed                  = "sealed"
	BundleRestoreReadinessInventoryOnly = "inventory_only"
	BundleDestinationScopeOtherDisk     = "other-disk"

	BundleCategoryDriverFile           = "driver_package_file"
	BundleCategoryDriverManifest       = "driver_backup_manifest"
	BundleCategoryOEMInstaller         = "oem_installer"
	BundleCategoryApplicationInstaller = "application_installer"
	BundleCategoryUserSelectedData     = "user_selected_data"
	BundleCategoryInventoryReport      = "inventory_report"

	BundleSourceDriverBackup         = "verified_driver_backup"
	BundleSourceDriverBackupManifest = "verified_driver_backup_manifest"
	BundleSourceSelectedInstaller    = "technician_selected_installer"
	BundleSourceSelectedData         = "technician_selected_data"
	BundleSourceInventory            = "system_inventory"

	BundleSignatureNotChecked         = "not_checked"
	BundleSignatureTrusted            = "trusted"
	BundleSignatureNotSigned          = "not_signed"
	BundleSignatureVerificationFailed = "verification_failed"
	BundleSignatureIndeterminate      = "indeterminate"
	BundleSignatureUnsupported        = "unsupported"
	BundleSignatureNotApplicable      = "not_applicable"

	BundleLicenseNotReviewed          = "not_reviewed"
	BundleLicenseNotApplicable        = "not_applicable"
	BundleLicenseConfirmedForTransfer = "technician_confirmed_for_transfer"
	BundleLicenseUnknown              = "unknown"
)

var ErrBundleManifestInvalid = errors.New("migration bundle manifest is invalid")

// MigrationBundleManifest describes already-copied artifacts. It is not a
// command file: no executable path, arguments, credentials or license keys
// are part of this schema.
type MigrationBundleManifest struct {
	SchemaVersion                        string                    `json:"schema_version"`
	Status                               string                    `json:"status"`
	CreatedAt                            time.Time                 `json:"created_at"`
	SourcePhysicalDiskFingerprint        string                    `json:"source_physical_disk_fingerprint"`
	DestinationScope                     string                    `json:"destination_scope"`
	DestinationPhysicalDiskFingerprints  []string                  `json:"destination_physical_disk_fingerprints"`
	DestinationVerifiedDifferentDisk     bool                      `json:"destination_verified_different_disk"`
	DestinationWritesPerformed           bool                      `json:"destination_writes_performed"`
	Artifacts                            []MigrationBundleArtifact `json:"artifacts"`
	Warnings                             []Warning                 `json:"warnings"`
	RestoreReadiness                     string                    `json:"restore_readiness"`
	FinalBundleCreated                   bool                      `json:"final_bundle_created"`
	FilesCopied                          bool                      `json:"files_copied"`
	ExecutionEnabled                     bool                      `json:"execution_enabled"`
	AutomaticRestoreEnabled              bool                      `json:"automatic_restore_enabled"`
	MutationsApplied                     bool                      `json:"mutations_applied"`
	SecretsIncluded                      bool                      `json:"secrets_included"`
	PotentiallySensitiveUserDataIncluded bool                      `json:"potentially_sensitive_user_data_included"`
}

// MigrationBundleArtifact contains only a relative path and content identity.
// Source paths and user credentials are intentionally absent.
type MigrationBundleArtifact struct {
	ArtifactID      string `json:"artifact_id"`
	Category        string `json:"category"`
	SourceKind      string `json:"source_kind"`
	Path            string `json:"path"`
	SizeBytes       uint64 `json:"size_bytes"`
	SHA256          string `json:"sha256"`
	SignatureStatus string `json:"signature_status"`
	LicenseStatus   string `json:"license_status"`
}

// MigrationBundleArtifactID creates a deterministic identifier for one
// artifact. It is an index, not a signature or proof of authenticity.
func MigrationBundleArtifactID(artifact MigrationBundleArtifact) string {
	value := strings.Join([]string{
		artifact.Category,
		artifact.Path,
		fmt.Sprintf("%d", artifact.SizeBytes),
		artifact.SHA256,
	}, "\x00")
	sum := sha256.Sum256([]byte(value))
	return "artifact-" + hex.EncodeToString(sum[:])
}

// ValidateMigrationBundleManifest validates a manifest that claims a bundle
// has been fully copied and sealed. It does not inspect the files on disk.
func ValidateMigrationBundleManifest(manifest MigrationBundleManifest) error {
	if (manifest.SchemaVersion != BundleManifestSchemaVersion && manifest.SchemaVersion != BundleManifestPreviousSchemaVersion) ||
		manifest.Status != BundleStatusSealed ||
		manifest.CreatedAt.IsZero() ||
		manifest.RestoreReadiness != BundleRestoreReadinessInventoryOnly ||
		!manifest.FinalBundleCreated ||
		!manifest.FilesCopied ||
		manifest.ExecutionEnabled ||
		manifest.AutomaticRestoreEnabled ||
		manifest.MutationsApplied ||
		manifest.SecretsIncluded ||
		!diskinventory.ValidPhysicalDiskFingerprint(manifest.SourcePhysicalDiskFingerprint) ||
		manifest.DestinationScope != BundleDestinationScopeOtherDisk ||
		!manifest.DestinationVerifiedDifferentDisk ||
		!manifest.DestinationWritesPerformed ||
		len(manifest.DestinationPhysicalDiskFingerprints) == 0 ||
		len(manifest.DestinationPhysicalDiskFingerprints) > 16 {
		return fmt.Errorf("%w: estado, versión o límites de ejecución inválidos", ErrBundleManifestInvalid)
	}
	if len(manifest.Artifacts) == 0 || len(manifest.Artifacts) > MaxBundleArtifacts {
		return fmt.Errorf("%w: cantidad de artefactos fuera de límites", ErrBundleManifestInvalid)
	}
	if len(manifest.Warnings) > MaxBundleWarnings {
		return fmt.Errorf("%w: demasiadas advertencias", ErrBundleManifestInvalid)
	}
	for _, warning := range manifest.Warnings {
		if !validBundleText(warning.Code, 64) || !validBundleText(warning.Message, 240) {
			return fmt.Errorf("%w: advertencia inválida", ErrBundleManifestInvalid)
		}
	}
	lastDestinationID := ""
	for _, stableID := range manifest.DestinationPhysicalDiskFingerprints {
		if !diskinventory.ValidPhysicalDiskFingerprint(stableID) ||
			stableID == manifest.SourcePhysicalDiskFingerprint ||
			stableID <= lastDestinationID {
			return fmt.Errorf("%w: identidad del disco destino inválida o duplicada", ErrBundleManifestInvalid)
		}
		lastDestinationID = stableID
	}

	paths := make(map[string]struct{}, len(manifest.Artifacts))
	ids := make(map[string]struct{}, len(manifest.Artifacts))
	var total uint64
	containsUserData := false
	for _, artifact := range manifest.Artifacts {
		if artifact.Category == BundleCategoryUserSelectedData {
			containsUserData = true
		}
		if err := validateBundleArtifact(artifact); err != nil {
			return err
		}
		foldedPath := strings.ToLower(artifact.Path)
		if _, exists := paths[foldedPath]; exists {
			return fmt.Errorf("%w: rutas duplicadas sin distinguir mayúsculas", ErrBundleManifestInvalid)
		}
		if _, exists := ids[artifact.ArtifactID]; exists {
			return fmt.Errorf("%w: identificadores de artefacto duplicados", ErrBundleManifestInvalid)
		}
		paths[foldedPath] = struct{}{}
		ids[artifact.ArtifactID] = struct{}{}
		if artifact.SizeBytes > MaxBundleTotalBytes-total {
			return fmt.Errorf("%w: tamaño total excedido", ErrBundleManifestInvalid)
		}
		total += artifact.SizeBytes
	}

	if containsUserData != manifest.PotentiallySensitiveUserDataIncluded ||
		(manifest.SchemaVersion == BundleManifestPreviousSchemaVersion && containsUserData) {
		return fmt.Errorf("%w: declaración de datos potencialmente sensibles incompatible con el esquema", ErrBundleManifestInvalid)
	}

	// A file cannot also be a parent directory of another artifact.
	for artifactPath := range paths {
		parts := strings.Split(artifactPath, "/")
		for index := 1; index < len(parts); index++ {
			parent := strings.Join(parts[:index], "/")
			if _, exists := paths[parent]; exists {
				return fmt.Errorf("%w: una ruta de archivo también es directorio padre", ErrBundleManifestInvalid)
			}
		}
	}
	return nil
}

// DecodeMigrationBundleManifest rejects duplicate JSON keys, malformed UTF-8,
// unpaired UTF-16 escapes, unknown fields and trailing JSON values.
func DecodeMigrationBundleManifest(raw []byte) (MigrationBundleManifest, error) {
	var manifest MigrationBundleManifest
	if uint64(len(raw)) == 0 || uint64(len(raw)) > MaxBundleManifestBytes {
		return manifest, fmt.Errorf("%w: tamaño del manifiesto fuera de límites", ErrBundleManifestInvalid)
	}
	if _, err := strictjson.Decode(raw); err != nil {
		return manifest, fmt.Errorf("%w: JSON estricto: %v", ErrBundleManifestInvalid, err)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil {
		return MigrationBundleManifest{}, fmt.Errorf("%w: estructura JSON: %v", ErrBundleManifestInvalid, err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return MigrationBundleManifest{}, fmt.Errorf("%w: contenido JSON adicional", ErrBundleManifestInvalid)
	}
	if err := ValidateMigrationBundleManifest(manifest); err != nil {
		return MigrationBundleManifest{}, err
	}
	return manifest, nil
}

func validateBundleArtifact(artifact MigrationBundleArtifact) error {
	if !validBundleText(artifact.ArtifactID, 80) ||
		!validBundlePath(artifact.Path) ||
		(artifact.SizeBytes == 0 && artifact.Category != BundleCategoryUserSelectedData) ||
		artifact.SizeBytes > MaxBundleArtifactBytes ||
		!validLowerSHA256(artifact.SHA256) ||
		artifact.ArtifactID != MigrationBundleArtifactID(artifact) ||
		!validBundleSignatureStatus(artifact.SignatureStatus) ||
		!validBundleLicenseStatus(artifact.LicenseStatus) {
		return fmt.Errorf("%w: identidad, ruta, tamaño, hash o estado de artefacto inválido", ErrBundleManifestInvalid)
	}

	switch artifact.Category {
	case BundleCategoryDriverFile:
		if artifact.SourceKind != BundleSourceDriverBackup || artifact.SignatureStatus != BundleSignatureNotChecked {
			return fmt.Errorf("%w: procedencia o firma de paquete INF no admitida", ErrBundleManifestInvalid)
		}
	case BundleCategoryDriverManifest:
		if artifact.SourceKind != BundleSourceDriverBackupManifest ||
			artifact.SignatureStatus != BundleSignatureNotApplicable ||
			artifact.LicenseStatus != BundleLicenseNotApplicable {
			return fmt.Errorf("%w: manifiesto de drivers con procedencia inválida", ErrBundleManifestInvalid)
		}
	case BundleCategoryOEMInstaller, BundleCategoryApplicationInstaller:
		if artifact.SourceKind != BundleSourceSelectedInstaller ||
			artifact.SignatureStatus == BundleSignatureNotApplicable {
			return fmt.Errorf("%w: procedencia o estado de firma de instalador no admitido", ErrBundleManifestInvalid)
		}
	case BundleCategoryUserSelectedData:
		if artifact.SourceKind != BundleSourceSelectedData ||
			artifact.SignatureStatus != BundleSignatureNotApplicable ||
			artifact.LicenseStatus != BundleLicenseNotApplicable {
			return fmt.Errorf("%w: datos de usuario deben ser seleccionados expresamente y no requieren estado de firma/licencia de software", ErrBundleManifestInvalid)
		}
	case BundleCategoryInventoryReport:
		if artifact.SourceKind != BundleSourceInventory ||
			artifact.SignatureStatus != BundleSignatureNotApplicable ||
			artifact.LicenseStatus != BundleLicenseNotApplicable {
			return fmt.Errorf("%w: metadatos de inventario con procedencia inválida", ErrBundleManifestInvalid)
		}
	default:
		return fmt.Errorf("%w: categoría de artefacto desconocida", ErrBundleManifestInvalid)
	}
	return nil
}

func validBundlePath(value string) bool {
	if value == "" || len(value) > 1024 ||
		strings.HasPrefix(value, "/") ||
		strings.ContainsAny(value, "\\:") ||
		strings.Contains(value, "//") ||
		strings.EqualFold(value, BundleManifestFileName) {
		return false
	}
	parts := strings.Split(value, "/")
	if len(parts) == 0 {
		return false
	}
	totalUTF16 := 0
	for _, part := range parts {
		if part == "" || part == "." || part == ".." ||
			strings.TrimSpace(part) != part ||
			strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") ||
			strings.ContainsAny(part, "<>\"|?*") ||
			!validBundleText(part, 255) {
			return false
		}
		units := len(utf16.Encode([]rune(part)))
		if units > 255 {
			return false
		}
		totalUTF16 += units
		base := strings.ToUpper(strings.TrimRight(strings.SplitN(part, ".", 2)[0], " ."))
		if reservedWindowsBundleName(base) {
			return false
		}
	}
	return totalUTF16 <= 2048
}

func reservedWindowsBundleName(base string) bool {
	switch base {
	case "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9",
		"COM¹", "COM²", "COM³", "LPT¹", "LPT²", "LPT³":
		return true
	default:
		return false
	}
}

func validBundleText(value string, max int) bool {
	if value == "" || !utf8.ValidString(value) || len(value) > max || strings.TrimSpace(value) != value {
		return false
	}
	for _, character := range value {
		if unicode.IsControl(character) || unicode.Is(unicode.Cf, character) || !unicode.IsPrint(character) {
			return false
		}
	}
	return true
}

func validLowerSHA256(value string) bool {
	if len(value) != sha256.Size*2 || value != strings.ToLower(value) {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func validBundleSignatureStatus(value string) bool {
	switch value {
	case BundleSignatureNotChecked, BundleSignatureTrusted,
		BundleSignatureNotSigned, BundleSignatureVerificationFailed,
		BundleSignatureIndeterminate, BundleSignatureUnsupported,
		BundleSignatureNotApplicable:
		return true
	default:
		return false
	}
}

func validBundleLicenseStatus(value string) bool {
	switch value {
	case BundleLicenseNotReviewed, BundleLicenseNotApplicable,
		BundleLicenseConfirmedForTransfer, BundleLicenseUnknown:
		return true
	default:
		return false
	}
}
