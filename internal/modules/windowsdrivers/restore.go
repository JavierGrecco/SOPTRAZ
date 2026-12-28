package windowsdrivers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/strictjson"
)

const (
	DriverRestoreTimeout               = 10 * time.Minute
	RestoreStatusBlocked               = "blocked"
	RestoreStatusFailed                = "failed"
	RestoreStatusPnPCompleted          = "pnp_request_completed"
	RestoreSignatureDelegatedToWindows = "delegated_to_windows_driver_store_policy"
	RestoreDeviceStateNotConfirmed     = "not_confirmed"
)

var (
	ErrRestoreApprovalRequired      = errors.New("explicit driver restore approval is required")
	ErrRestorePackageNotFound       = errors.New("selected driver package is not in the verified backup")
	ErrRestorePackageNotInstallable = errors.New("selected driver package lacks a resolvable catalog in the backup")
	ErrRestoreBundleInvalid         = errors.New("driver backup bundle failed integrity validation")
	ErrRestoreInstallerUnavailable  = errors.New("Windows PnPUtil installer is unavailable")
	ErrRestoreFailed                = errors.New("Windows PnPUtil driver restore request failed")
)

type PackageInstaller interface {
	Install(ctx context.Context, infPath string) (int, error)
}

type PackageInstallFunc func(context.Context, string) (int, error)

func (fn PackageInstallFunc) Install(ctx context.Context, infPath string) (int, error) {
	if fn == nil {
		return -1, ErrRestoreInstallerUnavailable
	}
	return fn(ctx, infPath)
}

type RestoreReport struct {
	Status                      string    `json:"status"`
	GeneratedAt                 time.Time `json:"generated_at"`
	PackageINFPath              string    `json:"package_inf_path"`
	Provider                    string    `json:"provider,omitempty"`
	Class                       string    `json:"class,omitempty"`
	DriverVersion               string    `json:"driver_version,omitempty"`
	CatalogFile                 string    `json:"catalog_file,omitempty"`
	BundleFilesVerified         uint32    `json:"bundle_files_verified"`
	BundleBytesVerified         uint64    `json:"bundle_bytes_verified"`
	Installer                   string    `json:"installer"`
	InstallerExitCode           int       `json:"installer_exit_code"`
	DriverStoreRequestCompleted bool      `json:"driver_store_request_completed"`
	DeviceInstallationConfirmed bool      `json:"device_installation_confirmed"`
	DeviceState                 string    `json:"device_state"`
	SignatureDecision           string    `json:"signature_decision"`
	IndependentSignatureCheck   bool      `json:"independent_signature_check"`
	HardwareCompatibility       string    `json:"hardware_compatibility"`
	AutomaticRebootEnabled      bool      `json:"automatic_reboot_enabled"`
	MutationsApplied            bool      `json:"mutations_applied"`
	MutationState               string    `json:"mutation_state"`
	ScopeNote                   string    `json:"scope_note"`
}

type VerifiedBundle struct {
	Root      string
	Manifest  Manifest
	Files     uint32
	Bytes     uint64
	filePaths map[string]struct{}
}

// VerifyBackupBundle verifies the manifest and every listed file before a
// package can be passed to Windows. SHA-256 detects accidental corruption;
// Windows still makes the actual catalog/signature decision.
func VerifyBackupBundle(ctx context.Context, directory string) (VerifiedBundle, error) {
	var result VerifiedBundle
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	root, err := validateDestinationRoot(directory)
	if err != nil {
		return result, fmt.Errorf("%w: invalid bundle root", ErrRestoreBundleInvalid)
	}
	manifestPath := filepath.Join(root, ManifestFileName)
	manifestInfo, err := os.Lstat(manifestPath)
	if err != nil || !manifestInfo.Mode().IsRegular() || manifestInfo.Mode()&os.ModeSymlink != 0 ||
		manifestInfo.Size() <= 0 || uint64(manifestInfo.Size()) > MaxManifestBytes {
		return result, ErrRestoreBundleInvalid
	}
	manifestBytes, err := os.ReadFile(manifestPath)
	if err != nil {
		return result, ErrRestoreBundleInvalid
	}
	if _, err := strictjson.Decode(manifestBytes); err != nil {
		return result, ErrRestoreBundleInvalid
	}
	var manifest Manifest
	decoder := json.NewDecoder(bytes.NewReader(manifestBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil || ValidateManifest(manifest) != nil {
		return result, ErrRestoreBundleInvalid
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return result, ErrRestoreBundleInvalid
	}

	expected := make(map[string]FileRecord, len(manifest.Files))
	for _, record := range manifest.Files {
		expected[strings.ToLower(record.Path)] = record
	}
	seen := make(map[string]struct{}, len(manifest.Files))
	var total uint64
	entriesSeen := 0
	err = filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if path == root {
			return nil
		}
		entriesSeen++
		if entriesSeen > MaxFiles*2+8 {
			return errors.New("bundle directory contains too many entries")
		}
		if entry.IsDir() {
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil || !safeManifestPath(filepath.ToSlash(relative)) {
			return errors.New("unsafe bundle path")
		}
		relative = filepath.ToSlash(relative)
		if relative == ManifestFileName {
			return nil
		}
		key := strings.ToLower(relative)
		record, ok := expected[key]
		if !ok {
			return errors.New("bundle contains a file absent from the manifest")
		}
		if _, duplicate := seen[key]; duplicate {
			return errors.New("bundle contains a duplicate file path")
		}
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 ||
			info.Size() < 0 || uint64(info.Size()) != record.Size {
			return errors.New("bundle file is not a regular file with its declared size")
		}
		hash, size, err := hashStableFile(ctx, path, info)
		if err != nil || size != record.Size || !strings.EqualFold(hexSHA256(hash), record.SHA256) {
			return errors.New("bundle file SHA-256 does not match the manifest")
		}
		if size > MaxTotalBytes-total {
			return errors.New("bundle byte count exceeds the configured limit")
		}
		total += size
		seen[key] = struct{}{}
		return nil
	})
	if err != nil || len(seen) != len(expected) || total != manifest.TotalBytes {
		return result, ErrRestoreBundleInvalid
	}
	for _, pkg := range manifest.Packages {
		if pkg.CatalogStatus != "present_in_backup" {
			continue
		}
		catalogPath := filepath.ToSlash(filepath.Join(filepath.Dir(pkg.INFPath), pkg.CatalogFileDeclared))
		if !safeManifestPath(catalogPath) {
			return result, ErrRestoreBundleInvalid
		}
		if _, exists := seen[strings.ToLower(catalogPath)]; !exists {
			return result, ErrRestoreBundleInvalid
		}
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	return VerifiedBundle{
		Root: root, Manifest: manifest, Files: uint32(len(seen)), Bytes: total,
		filePaths: seen,
	}, nil
}

func hexSHA256(value [32]byte) string {
	const digits = "0123456789abcdef"
	var encoded [64]byte
	for index, part := range value {
		encoded[index*2] = digits[part>>4]
		encoded[index*2+1] = digits[part&0x0f]
	}
	return string(encoded[:])
}

// RestoreINFPackage performs one explicitly approved PnPUtil request. The
// selected package must have been present and hashed in the backup bundle.
// It deliberately does not claim that a device became operational.
func RestoreINFPackage(
	ctx context.Context,
	bundleDirectory string,
	packageINFPath string,
	approved bool,
	installer PackageInstaller,
) (RestoreReport, error) {
	report := RestoreReport{
		Status:                      RestoreStatusBlocked,
		GeneratedAt:                 time.Now().UTC().Round(0),
		PackageINFPath:              packageINFPath,
		Installer:                   "PnPUtil",
		InstallerExitCode:           -1,
		DriverStoreRequestCompleted: false,
		DeviceInstallationConfirmed: false,
		DeviceState:                 RestoreDeviceStateNotConfirmed,
		SignatureDecision:           RestoreSignatureDelegatedToWindows,
		IndependentSignatureCheck:   false,
		HardwareCompatibility:       CompatibilityNotAssessed,
		AutomaticRebootEnabled:      false,
		MutationsApplied:            false,
		MutationState:               "not_started",
		ScopeNote:                   "Una respuesta exitosa de PnPUtil confirma que Windows completó la solicitud de agregar/aplicar el INF; no confirma que el dispositivo esté operativo ni que haya quedado usando ese controlador. Windows aplica su política de catálogo/firma y selecciona paquetes para dispositivos coincidentes según su ranking. SOPTRAZ no habilita /forceunsigned ni /reboot; verificar Administrador de dispositivos, errores PnP y reinicio posterior. El manifiesto y SHA-256 detectan corrupción, pero no autentican por sí solos quién creó el bundle.",
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, DriverRestoreTimeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return report, err
	}
	if !approved {
		return report, ErrRestoreApprovalRequired
	}
	if installer == nil {
		return report, ErrRestoreInstallerUnavailable
	}
	bundle, err := VerifyBackupBundle(ctx, bundleDirectory)
	if err != nil {
		return report, err
	}
	if !safeManifestPath(packageINFPath) || !strings.EqualFold(filepath.Ext(packageINFPath), ".inf") {
		return report, ErrRestorePackageNotFound
	}
	var selected *DriverPackage
	for index := range bundle.Manifest.Packages {
		if strings.EqualFold(bundle.Manifest.Packages[index].INFPath, packageINFPath) {
			selected = &bundle.Manifest.Packages[index]
			break
		}
	}
	if selected == nil {
		return report, ErrRestorePackageNotFound
	}
	if selected.MetadataStatus != "parsed" || selected.CatalogStatus != "present_in_backup" ||
		selected.CatalogFileDeclared == "" {
		return report, ErrRestorePackageNotInstallable
	}
	catalogPath := filepath.ToSlash(filepath.Join(filepath.Dir(selected.INFPath), selected.CatalogFileDeclared))
	if !safeManifestPath(catalogPath) {
		return report, ErrRestorePackageNotInstallable
	}
	if _, exists := bundle.filePaths[strings.ToLower(catalogPath)]; !exists {
		return report, ErrRestorePackageNotInstallable
	}
	infPath := filepath.Join(bundle.Root, filepath.FromSlash(selected.INFPath))
	infInfo, err := os.Lstat(infPath)
	if err != nil || !infInfo.Mode().IsRegular() || infInfo.Mode()&os.ModeSymlink != 0 {
		return report, ErrRestoreBundleInvalid
	}
	report.PackageINFPath = selected.INFPath
	report.Provider = selected.Provider
	report.Class = selected.Class
	report.DriverVersion = selected.DriverVersion
	report.CatalogFile = selected.CatalogFileDeclared
	report.BundleFilesVerified = bundle.Files
	report.BundleBytesVerified = bundle.Bytes
	report.Status = "attempted"
	report.MutationState = "may_have_occurred"
	if err := ctx.Err(); err != nil {
		report.Status = RestoreStatusBlocked
		return report, err
	}
	exitCode, err := installer.Install(ctx, infPath)
	report.InstallerExitCode = exitCode
	if err != nil {
		report.Status = RestoreStatusFailed
		return report, fmt.Errorf("%w: %v", ErrRestoreFailed, err)
	}
	if exitCode != 0 {
		report.Status = RestoreStatusFailed
		return report, fmt.Errorf("%w: PnPUtil exit code %d", ErrRestoreFailed, exitCode)
	}
	report.Status = RestoreStatusPnPCompleted
	report.DriverStoreRequestCompleted = true
	report.MutationsApplied = true
	report.MutationState = "completed"
	return report, nil
}
