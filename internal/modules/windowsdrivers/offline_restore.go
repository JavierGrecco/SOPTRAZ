package windowsdrivers

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsoffline"
)

const (
	RestoreStatusDISMCompleted = "offline_dism_request_completed"
	RestoreOfflineScopeNote    = "DISM completó la incorporación del paquete INF al Driver Store de la imagen Windows offline seleccionada. Esto no confirma que un dispositivo haya activado ese controlador, que el hardware destino sea compatible ni que Windows pueda arrancar. En el primer inicio, Windows hará la selección PnP. SOPTRAZ no usa /ForceUnsigned, /Recurse ni reinicia el equipo."
)

var (
	ErrOfflineRestoreDependencies = errors.New("offline driver restore dependencies are unavailable")
	ErrRestoreTargetIsRunning     = errors.New("selected Windows image is the running operating system")
	ErrRestoreTargetUnverified    = errors.New("selected Windows image could not be proven offline")
	ErrRestoreBundleSourceInvalid = errors.New("driver bundle is not on an independently verified source volume")
)

type OfflinePackageInstaller interface {
	AddDriver(ctx context.Context, imageRoot, infPath string) (int, error)
}

type OfflinePackageInstallFunc func(context.Context, string, string) (int, error)

func (fn OfflinePackageInstallFunc) AddDriver(ctx context.Context, imageRoot, infPath string) (int, error) {
	if fn == nil {
		return -1, ErrRestoreInstallerUnavailable
	}
	return fn(ctx, imageRoot, infPath)
}

type OfflineTargetVerifier func(context.Context, string) error
type BundleSourceVerifier func(context.Context, string, string, string, string) error

type OfflineRestoreDependencies struct {
	Installer           OfflinePackageInstaller
	ResolveSelection    SelectionResolver
	VerifyBundleSource  BundleSourceVerifier
	VerifyOfflineTarget OfflineTargetVerifier
	BundleScope         string
	Now                 func() time.Time
}

type OfflineRestoreReport struct {
	Status                        string    `json:"status"`
	GeneratedAt                   time.Time `json:"generated_at"`
	TargetInstallationID          string    `json:"target_installation_id"`
	TargetVolumeRef               string    `json:"target_volume_ref"`
	TargetPhysicalDiskFingerprint string    `json:"target_physical_disk_fingerprint"`
	BundleScope                   string    `json:"bundle_scope"`
	PackageINFPath                string    `json:"package_inf_path"`
	Provider                      string    `json:"provider,omitempty"`
	Class                         string    `json:"class,omitempty"`
	DriverVersion                 string    `json:"driver_version,omitempty"`
	CatalogFile                   string    `json:"catalog_file,omitempty"`
	BundleFilesVerified           uint32    `json:"bundle_files_verified"`
	BundleBytesVerified           uint64    `json:"bundle_bytes_verified"`
	Installer                     string    `json:"installer"`
	InstallerExitCode             int       `json:"installer_exit_code"`
	DriverStoreServicingCompleted bool      `json:"driver_store_servicing_completed"`
	DeviceActivationConfirmed     bool      `json:"device_activation_confirmed"`
	OperatingSystemBootVerified   bool      `json:"operating_system_boot_verified"`
	SignatureDecision             string    `json:"signature_decision"`
	IndependentSignatureCheck     bool      `json:"independent_signature_check"`
	HardwareCompatibility         string    `json:"hardware_compatibility"`
	AutomaticRebootEnabled        bool      `json:"automatic_reboot_enabled"`
	MutationsApplied              bool      `json:"mutations_applied"`
	MutationState                 string    `json:"mutation_state"`
	ScopeNote                     string    `json:"scope_note"`
}

// RestoreINFPackageOffline adds exactly one verified INF package to a selected
// offline Windows image. The bundle must be on another physical disk or a
// separately verified partition of the target disk. The selection is
// re-enumerated before and after DISM and the running Windows image is rejected.
func RestoreINFPackageOffline(
	ctx context.Context,
	selected windowsoffline.SelectionReport,
	bundleDirectory, packageINFPath string,
	approved bool,
	deps OfflineRestoreDependencies,
) (OfflineRestoreReport, error) {
	report := OfflineRestoreReport{
		Status:                    RestoreStatusBlocked,
		GeneratedAt:               time.Now().UTC().Round(0),
		TargetInstallationID:      selected.SelectionID,
		TargetVolumeRef:           selected.Volume.Ref,
		PackageINFPath:            packageINFPath,
		Installer:                 "DISM /Add-Driver",
		InstallerExitCode:         -1,
		SignatureDecision:         RestoreSignatureDelegatedToWindows,
		IndependentSignatureCheck: false,
		HardwareCompatibility:     CompatibilityNotAssessed,
		AutomaticRebootEnabled:    false,
		MutationsApplied:          false,
		MutationState:             "not_started",
		ScopeNote:                 RestoreOfflineScopeNote,
	}
	if deps.Now != nil {
		report.GeneratedAt = deps.Now().UTC().Round(0)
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
	if deps.Installer == nil || deps.ResolveSelection == nil ||
		deps.VerifyBundleSource == nil || deps.VerifyOfflineTarget == nil {
		return report, ErrOfflineRestoreDependencies
	}
	bundleScope := deps.BundleScope
	if bundleScope == "" {
		bundleScope = DestinationScopeOtherDisk
	}
	if bundleScope != DestinationScopeOtherDisk && bundleScope != DestinationScopeOtherPartition {
		return report, ErrRestoreBundleSourceInvalid
	}
	if !filepath.IsAbs(bundleDirectory) || strings.TrimSpace(bundleDirectory) == "" {
		return report, ErrRestoreBundleInvalid
	}
	targetDisk, targetBacking, err := validateSelection(selected)
	if err != nil {
		return report, err
	}
	report.TargetPhysicalDiskFingerprint = targetDisk.SourcePhysicalDiskStableID
	report.BundleScope = bundleScope

	bundle, err := VerifyBackupBundle(ctx, bundleDirectory)
	if err != nil {
		return report, err
	}
	pkg, infPath, err := resolveVerifiedINFPackage(bundle, packageINFPath)
	if err != nil {
		return report, err
	}
	report.PackageINFPath = pkg.INFPath
	report.Provider = pkg.Provider
	report.Class = pkg.Class
	report.DriverVersion = pkg.DriverVersion
	report.CatalogFile = pkg.CatalogFileDeclared
	report.BundleFilesVerified = bundle.Files
	report.BundleBytesVerified = bundle.Bytes

	verifySource := func() error {
		err := deps.VerifyBundleSource(ctx, bundleScope,
			targetDisk.SourcePhysicalDiskStableID, selected.Volume.Ref, bundle.Root)
		if err != nil {
			return fmt.Errorf("%w: %v", ErrRestoreBundleSourceInvalid, err)
		}
		return nil
	}
	if err := verifySource(); err != nil {
		return report, err
	}
	if err := deps.VerifyOfflineTarget(ctx, selected.Volume.Ref); err != nil {
		return report, fmt.Errorf("%w: %v", ErrRestoreTargetUnverified, err)
	}
	if err := ctx.Err(); err != nil {
		return report, err
	}

	fresh, err := deps.ResolveSelection(ctx, selected.SelectionID)
	if err != nil {
		return report, fmt.Errorf("%w: could not revalidate selected Windows image before DISM", ErrSelectionRejected)
	}
	freshDisk, freshBacking, err := validateSelection(fresh)
	if err != nil || !sameSelectionTopology(selected, fresh, targetDisk, freshDisk, targetBacking, freshBacking) {
		return report, ErrSourceTopologyChanged
	}
	if err := verifySource(); err != nil {
		return report, err
	}

	// Re-hash the complete bundle immediately before handing one exact INF
	// path to DISM. The manifest never supplies a command or wildcard.
	bundle, err = VerifyBackupBundle(ctx, bundle.Root)
	if err != nil {
		return report, err
	}
	pkg, infPath, err = resolveVerifiedINFPackage(bundle, packageINFPath)
	if err != nil {
		return report, err
	}
	report.BundleFilesVerified = bundle.Files
	report.BundleBytesVerified = bundle.Bytes
	// Re-resolve both safety boundaries after the final bundle hash and
	// immediately before DISM. The current WinPE volume or the bundle mount
	// must not have changed while the bundle was being read.
	if err := deps.VerifyOfflineTarget(ctx, fresh.Volume.Ref); err != nil {
		return report, fmt.Errorf("%w: %v", ErrRestoreTargetUnverified, err)
	}
	if err := verifySource(); err != nil {
		return report, err
	}
	if err := ctx.Err(); err != nil {
		return report, err
	}
	report.Status = "attempted"
	report.MutationState = "may_have_occurred"

	exitCode, installErr := deps.Installer.AddDriver(ctx, fresh.Volume.Ref, infPath)
	report.InstallerExitCode = exitCode
	if installErr != nil || exitCode != 0 {
		report.Status = RestoreStatusFailed
		if installErr != nil {
			return report, fmt.Errorf("%w: %v", ErrRestoreFailed, installErr)
		}
		return report, fmt.Errorf("%w: DISM exit code %d", ErrRestoreFailed, exitCode)
	}
	report.Status = RestoreStatusDISMCompleted
	report.DriverStoreServicingCompleted = true
	report.MutationsApplied = true
	report.MutationState = "completed"

	after, resolveErr := deps.ResolveSelection(ctx, selected.SelectionID)
	if resolveErr != nil {
		report.Status = "completed_revalidation_incomplete"
		return report, fmt.Errorf("%w: DISM finished but target topology could not be revalidated", ErrSourceTopologyChanged)
	}
	afterDisk, afterBacking, validationErr := validateSelection(after)
	if validationErr != nil || !sameSelectionTopology(selected, after, targetDisk, afterDisk, targetBacking, afterBacking) {
		report.Status = "completed_topology_changed"
		return report, ErrSourceTopologyChanged
	}
	if err := verifySource(); err != nil {
		report.Status = "completed_bundle_source_revalidation_failed"
		return report, err
	}
	if err := ctx.Err(); err != nil {
		report.Status = "completed_after_cancellation"
		return report, err
	}
	return report, nil
}

func resolveVerifiedINFPackage(bundle VerifiedBundle, packageINFPath string) (DriverPackage, string, error) {
	if !safeManifestPath(packageINFPath) || !strings.EqualFold(filepath.Ext(packageINFPath), ".inf") {
		return DriverPackage{}, "", ErrRestorePackageNotFound
	}
	var selected *DriverPackage
	for index := range bundle.Manifest.Packages {
		if strings.EqualFold(bundle.Manifest.Packages[index].INFPath, packageINFPath) {
			selected = &bundle.Manifest.Packages[index]
			break
		}
	}
	if selected == nil {
		return DriverPackage{}, "", ErrRestorePackageNotFound
	}
	if selected.MetadataStatus != "parsed" || selected.CatalogStatus != "present_in_backup" ||
		selected.CatalogFileDeclared == "" {
		return DriverPackage{}, "", ErrRestorePackageNotInstallable
	}
	catalogPath := filepath.ToSlash(filepath.Join(filepath.Dir(selected.INFPath), selected.CatalogFileDeclared))
	if !safeManifestPath(catalogPath) {
		return DriverPackage{}, "", ErrRestorePackageNotInstallable
	}
	if _, exists := bundle.filePaths[strings.ToLower(catalogPath)]; !exists {
		return DriverPackage{}, "", ErrRestorePackageNotInstallable
	}
	infPath := filepath.Join(bundle.Root, filepath.FromSlash(selected.INFPath))
	info, err := os.Lstat(infPath)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return DriverPackage{}, "", ErrRestoreBundleInvalid
	}
	return *selected, infPath, nil
}
