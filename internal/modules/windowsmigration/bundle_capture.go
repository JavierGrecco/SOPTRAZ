package windowsmigration

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsdrivers"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowssoftware"
)

const (
	BundleCaptureTimeout               = 60 * time.Minute
	BundleFreeSpaceSafetyMargin uint64 = 64 << 20
)

var (
	ErrBundleCaptureInvalid               = errors.New("migration bundle capture request is invalid")
	ErrBundleCaptureDestinationChanged    = errors.New("migration bundle destination identity changed")
	ErrBundleCaptureInsufficientSpace     = errors.New("migration bundle destination has insufficient free space")
	ErrBundleCaptureUnsupported           = errors.New("native migration bundle capture is unsupported on this platform")
	ErrBundleCaptureFileSystemUnavailable = errors.New("migration bundle file system is unavailable")
	ErrBundleCaptureCleanupRequired       = errors.New("migration bundle staging cleanup requires technician attention")
	ErrBundleCaptureDataSourceMismatch    = errors.New("selected migration data is not on the verified source physical disk")
	ErrBundleCaptureDataSourceChanged     = errors.New("selected migration data physical backing changed during capture")
)

type BundleSyncWriteCloser interface {
	io.WriteCloser
	Sync() error
}

// BundleFileSystem is the small native I/O boundary used by the capture
// transaction. Production Windows operations use no-reparse, non-hydrating
// handles; tests can inject a temporary-file implementation.
type BundleFileSystem interface {
	ValidateDirectory(path string) error
	ValidatePath(root, relativePath string, finalIsDirectory bool) error
	MkdirTemp(root, prefix string) (string, error)
	Mkdir(path string) error
	Lstat(path string) (os.FileInfo, error)
	OpenSource(path string) (io.ReadCloser, error)
	CreateExclusive(path string) (BundleSyncWriteCloser, error)
	OpenDestination(path string) (io.ReadCloser, error)
	AvailableBytes(path string) (uint64, error)
	Rename(oldPath, newPath string) error
	RemoveAll(path string) error
}

type BundleDestinationInspector func(context.Context, string, string) ([]string, error)

type BundleCaptureDependencies struct {
	Files                      BundleFileSystem
	InspectDestination         BundleDestinationInspector
	ValidateInstallerDirectory func(string) error
	ScanInstallers             func(context.Context, string) (windowssoftware.InstallerCandidateReport, error)
	InspectSourceData          BundleDestinationInspector
	Now                        func() time.Time
}

type SelectedMigrationInstaller struct {
	FileName string
	Category string
}

type MigrationBundleCaptureRequest struct {
	DriverBundleDirectory string
	InstallerDirectory    string
	SelectedInstallers    []SelectedMigrationInstaller
	DataDirectory         string
	SelectedDataFiles     []string
	DestinationDirectory  string
}

type MigrationBundleCaptureReport struct {
	Status                  string                  `json:"status"`
	DestinationDirectory    string                  `json:"destination_directory,omitempty"`
	DestinationScope        string                  `json:"destination_scope"`
	FilesCopied             int                     `json:"files_copied"`
	UserDataFiles           int                     `json:"user_data_files"`
	BytesCopied             uint64                  `json:"bytes_copied"`
	Manifest                MigrationBundleManifest `json:"manifest"`
	AutomaticRestoreEnabled bool                    `json:"automatic_restore_enabled"`
	ExecutionEnabled        bool                    `json:"execution_enabled"`
	MutationsApplied        bool                    `json:"mutations_applied"`
	CleanupRequired         bool                    `json:"cleanup_required"`
	Warnings                []Warning               `json:"warnings"`
}

type migrationBundleCopy struct {
	artifact       MigrationBundleArtifact
	sourceRoot     string
	sourceRelative string
	sourcePath     string
	inline         []byte
}

func NewNativeBundleFileSystem() BundleFileSystem {
	return newNativeBundleFileSystem()
}

// CaptureMigrationBundle copies a verified INF driver bundle, explicitly
// selected installer files, and explicitly selected regular user files from
// the verified source disk. It never executes software or promotes any
// artifact to restore-ready.
func CaptureMigrationBundle(
	ctx context.Context,
	request MigrationBundleCaptureRequest,
	dependencies BundleCaptureDependencies,
) (report MigrationBundleCaptureReport, resultErr error) {
	report = MigrationBundleCaptureReport{
		Status:                  "blocked",
		DestinationScope:        BundleDestinationScopeOtherDisk,
		AutomaticRestoreEnabled: false,
		ExecutionEnabled:        false,
		MutationsApplied:        false,
		CleanupRequired:         false,
		Warnings:                []Warning{},
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if dependencies.Files == nil || dependencies.InspectDestination == nil ||
		!filepath.IsAbs(request.DriverBundleDirectory) ||
		!filepath.IsAbs(request.DestinationDirectory) ||
		strings.TrimSpace(request.DriverBundleDirectory) == "" ||
		strings.TrimSpace(request.DestinationDirectory) == "" ||
		(len(request.SelectedDataFiles) > 0 && (!filepath.IsAbs(request.DataDirectory) || strings.TrimSpace(request.DataDirectory) == "")) ||
		(len(request.SelectedDataFiles) == 0 && request.DataDirectory != "") {
		return report, ErrBundleCaptureInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, BundleCaptureTimeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return report, err
	}

	files := dependencies.Files
	destinationRoot, err := canonicalBundleDirectory(request.DestinationDirectory, files)
	if err != nil {
		return report, fmt.Errorf("%w: destination directory rejected", ErrBundleCaptureInvalid)
	}
	driverBundle, err := windowsdrivers.VerifyBackupBundle(ctx, request.DriverBundleDirectory)
	if err != nil {
		return report, fmt.Errorf("%w: source driver bundle did not verify", windowsdrivers.ErrRestoreBundleInvalid)
	}
	if err := files.ValidateDirectory(driverBundle.Root); err != nil {
		return report, fmt.Errorf("%w: source driver bundle is not a regular directory", ErrBundleCaptureInvalid)
	}
	if bundlePathsOverlap(destinationRoot, driverBundle.Root) {
		return report, fmt.Errorf("%w: source and destination directories overlap", ErrBundleCaptureInvalid)
	}

	sourceDiskID := driverBundle.Manifest.SourcePhysicalDiskFingerprint
	if !diskinventory.ValidPhysicalDiskFingerprint(sourceDiskID) {
		return report, fmt.Errorf("%w: source physical disk identity is invalid", ErrBundleCaptureInvalid)
	}
	destinationIDs, err := inspectBundleDestination(ctx, dependencies.InspectDestination, sourceDiskID, destinationRoot, nil)
	if err != nil {
		return report, err
	}

	dataRoot := ""
	var dataSourceIDs []string
	if len(request.SelectedDataFiles) > 0 {
		if dependencies.InspectSourceData == nil {
			return report, fmt.Errorf("%w: selected user data requires native source-disk verification", ErrBundleCaptureInvalid)
		}
		dataRoot, err = canonicalBundleDirectory(request.DataDirectory, files)
		if err != nil || bundlePathsOverlap(destinationRoot, dataRoot) || bundlePathsOverlap(driverBundle.Root, dataRoot) {
			return report, fmt.Errorf("%w: selected data directory is invalid or overlaps another bundle source", ErrBundleCaptureInvalid)
		}
		dataSourceIDs, err = inspectBundleSourceData(ctx, dependencies.InspectSourceData, sourceDiskID, dataRoot, nil)
		if err != nil {
			return report, err
		}
	}

	copies := make([]migrationBundleCopy, 0, len(driverBundle.Manifest.Files)+len(request.SelectedInstallers)+len(request.SelectedDataFiles)+1)
	warnings := make([]Warning, 0, MaxBundleWarnings)
	appendWarning := func(code, message string) {
		appendUniqueBundleWarning(&warnings, code, message)
	}

	driverManifestBytes, err := json.MarshalIndent(driverBundle.Manifest, "", "  ")
	if err != nil || len(driverManifestBytes) == 0 || uint64(len(driverManifestBytes)) > windowsdrivers.MaxManifestBytes {
		return report, fmt.Errorf("%w: source driver manifest cannot be serialized safely", ErrBundleCaptureInvalid)
	}
	driverManifestArtifact, err := newBundleArtifact(
		BundleCategoryDriverManifest,
		BundleSourceDriverBackupManifest,
		"drivers/"+windowsdrivers.ManifestFileName,
		uint64(len(driverManifestBytes)),
		sha256Hex(driverManifestBytes),
		BundleSignatureNotApplicable,
		BundleLicenseNotApplicable,
	)
	if err != nil {
		return report, err
	}
	copies = append(copies, migrationBundleCopy{
		artifact: driverManifestArtifact,
		inline:   driverManifestBytes,
	})
	for _, file := range driverBundle.Manifest.Files {
		targetPath := "drivers/" + file.Path
		if !validBundlePath(targetPath) {
			return report, fmt.Errorf("%w: driver package path cannot be represented portably", ErrBundleCaptureInvalid)
		}
		artifact, err := newBundleArtifact(
			BundleCategoryDriverFile,
			BundleSourceDriverBackup,
			targetPath,
			file.Size,
			strings.ToLower(file.SHA256),
			BundleSignatureNotChecked,
			BundleLicenseNotReviewed,
		)
		if err != nil {
			return report, err
		}
		copies = append(copies, migrationBundleCopy{
			artifact:       artifact,
			sourceRoot:     driverBundle.Root,
			sourceRelative: file.Path,
			sourcePath:     filepath.Join(driverBundle.Root, filepath.FromSlash(file.Path)),
		})
	}

	if len(request.SelectedInstallers) > 0 {
		if !filepath.IsAbs(request.InstallerDirectory) || strings.TrimSpace(request.InstallerDirectory) == "" ||
			dependencies.ValidateInstallerDirectory == nil || dependencies.ScanInstallers == nil {
			return report, ErrBundleCaptureInvalid
		}
		installerRoot, err := canonicalBundleDirectory(request.InstallerDirectory, files)
		if err != nil || bundlePathsOverlap(destinationRoot, installerRoot) {
			return report, fmt.Errorf("%w: installer source directory is invalid or overlaps destination", ErrBundleCaptureInvalid)
		}
		if err := dependencies.ValidateInstallerDirectory(installerRoot); err != nil {
			return report, fmt.Errorf("%w: installer source directory is not an allowed local directory", ErrBundleCaptureInvalid)
		}
		scan, err := dependencies.ScanInstallers(ctx, installerRoot)
		if err != nil || (scan.Status != "available" && scan.Status != "partial") {
			return report, fmt.Errorf("%w: installer candidate scan is blocked", ErrBundleCaptureInvalid)
		}
		for _, warning := range scan.Warnings {
			appendWarning(warning.Code, warning.Message)
		}
		candidates := make(map[string]windowssoftware.InstallerCandidate, len(scan.Candidates))
		for _, candidate := range scan.Candidates {
			candidates[strings.ToLower(candidate.FileName)] = candidate
		}
		selected := make(map[string]struct{}, len(request.SelectedInstallers))
		for _, selection := range request.SelectedInstallers {
			name := selection.FileName
			if !validBundleText(name, 255) ||
				filepath.Base(name) != name ||
				strings.ContainsAny(name, "/\\:") {
				return report, fmt.Errorf("%w: selected installer name is unsafe", ErrBundleCaptureInvalid)
			}
			key := strings.ToLower(name)
			if _, duplicate := selected[key]; duplicate {
				return report, fmt.Errorf("%w: an installer was selected more than once", ErrBundleCaptureInvalid)
			}
			selected[key] = struct{}{}
			candidate, exists := candidates[key]
			if !exists || candidate.FileName == "" ||
				candidate.SizeBytes == 0 ||
				!validLowerSHA256(candidate.SHA256) {
				return report, fmt.Errorf("%w: selected installer was not verified by the current scan", ErrBundleCaptureInvalid)
			}
			targetPath := ""
			switch selection.Category {
			case BundleCategoryOEMInstaller:
				targetPath = "installers/oem/" + candidate.FileName
			case BundleCategoryApplicationInstaller:
				targetPath = "installers/applications/" + candidate.FileName
			default:
				return report, fmt.Errorf("%w: selected installer category is not supported", ErrBundleCaptureInvalid)
			}
			if !validBundlePath(targetPath) {
				return report, fmt.Errorf("%w: installer filename is not portable to the target filesystem", ErrBundleCaptureInvalid)
			}
			artifact, err := newBundleArtifact(
				selection.Category,
				BundleSourceSelectedInstaller,
				targetPath,
				candidate.SizeBytes,
				strings.ToLower(candidate.SHA256),
				candidate.SignatureStatus,
				BundleLicenseNotReviewed,
			)
			if err != nil {
				return report, err
			}
			copies = append(copies, migrationBundleCopy{
				artifact:       artifact,
				sourceRoot:     installerRoot,
				sourceRelative: candidate.FileName,
				sourcePath:     filepath.Join(installerRoot, candidate.FileName),
			})
		}
	} else if request.InstallerDirectory != "" {
		return report, fmt.Errorf("%w: an installer directory was supplied without explicit file selections", ErrBundleCaptureInvalid)
	}

	if len(request.SelectedDataFiles) > 0 {
		selectedData := make(map[string]struct{}, len(request.SelectedDataFiles))
		for _, relativePath := range request.SelectedDataFiles {
			key := strings.ToLower(relativePath)
			if _, duplicate := selectedData[key]; duplicate {
				return report, fmt.Errorf("%w: a user data file was selected more than once", ErrBundleCaptureInvalid)
			}
			selectedData[key] = struct{}{}
			planned, err := inspectSelectedMigrationDataFile(ctx, files, dataRoot, relativePath)
			if err != nil {
				return report, err
			}
			copies = append(copies, planned)
		}
	}

	if len(copies) == 0 || len(copies) > MaxBundleArtifacts {
		return report, fmt.Errorf("%w: artifact count is outside configured limits", ErrBundleCaptureInvalid)
	}
	sort.Slice(copies, func(i, j int) bool {
		return copies[i].artifact.Path < copies[j].artifact.Path
	})
	artifacts := make([]MigrationBundleArtifact, len(copies))
	var totalBytes uint64
	for index, copy := range copies {
		if copy.artifact.SizeBytes > MaxBundleTotalBytes-totalBytes {
			return report, fmt.Errorf("%w: aggregate artifact size exceeds configured limits", ErrBundleCaptureInvalid)
		}
		totalBytes += copy.artifact.SizeBytes
		artifacts[index] = copy.artifact
	}
	appendWarning(
		"driver_signature_not_independently_verified",
		"Los archivos INF se copiaron desde un bundle con hashes verificados; la firma Authenticode/CAT no fue validada de forma independiente.",
	)
	appendWarning(
		"driver_hardware_compatibility_not_assessed",
		"Los paquetes de drivers todavía no fueron comparados con hardware, arquitectura y build de Windows de destino.",
	)
	if len(request.SelectedInstallers) > 0 {
		appendWarning(
			"installer_license_review_pending",
			"Los instaladores elegidos se conservaron con su hash y estado de firma; sus licencias, dependencias y publicador esperado no fueron revisados.",
		)
	}
	if len(request.SelectedDataFiles) > 0 {
		appendWarning(
			"user_data_content_not_scanned",
			"Solo se conservaron archivos regulares elegidos expresamente. SOPTRAZ no inspeccionó su contenido para detectar credenciales o datos sensibles ni preservó ACL, ADS, marcas de tiempo, atributos o reparse points.",
		)
	}

	createdAt := time.Now().UTC().Round(0)
	if dependencies.Now != nil {
		createdAt = dependencies.Now().UTC().Round(0)
	}
	manifest := MigrationBundleManifest{
		SchemaVersion:                        BundleManifestSchemaVersion,
		Status:                               BundleStatusSealed,
		CreatedAt:                            createdAt,
		SourcePhysicalDiskFingerprint:        sourceDiskID,
		DestinationScope:                     BundleDestinationScopeOtherDisk,
		DestinationPhysicalDiskFingerprints:  destinationIDs,
		DestinationVerifiedDifferentDisk:     true,
		DestinationWritesPerformed:           true,
		Artifacts:                            artifacts,
		Warnings:                             warnings,
		RestoreReadiness:                     BundleRestoreReadinessInventoryOnly,
		FinalBundleCreated:                   true,
		FilesCopied:                          true,
		ExecutionEnabled:                     false,
		AutomaticRestoreEnabled:              false,
		MutationsApplied:                     false,
		SecretsIncluded:                      false,
		PotentiallySensitiveUserDataIncluded: len(request.SelectedDataFiles) > 0,
	}
	if err := ValidateMigrationBundleManifest(manifest); err != nil {
		return report, err
	}
	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil || uint64(len(manifestBytes)) == 0 || uint64(len(manifestBytes)) > MaxBundleManifestBytes {
		return report, fmt.Errorf("%w: migration manifest exceeds configured limits", ErrBundleManifestInvalid)
	}
	if _, err := DecodeMigrationBundleManifest(manifestBytes); err != nil {
		return report, err
	}
	requiredBytes := totalBytes
	if uint64(len(manifestBytes)) > ^uint64(0)-requiredBytes {
		return report, ErrBundleCaptureInsufficientSpace
	}
	requiredBytes += uint64(len(manifestBytes))
	if BundleFreeSpaceSafetyMargin > ^uint64(0)-requiredBytes {
		return report, ErrBundleCaptureInsufficientSpace
	}
	requiredBytes += BundleFreeSpaceSafetyMargin
	availableBytes, err := files.AvailableBytes(destinationRoot)
	if err != nil || availableBytes < requiredBytes {
		return report, ErrBundleCaptureInsufficientSpace
	}

	stagingDirectory, err := files.MkdirTemp(destinationRoot, ".SOPTRAZ-Migration-staging-")
	if err != nil {
		return report, fmt.Errorf("create migration staging directory: %w", err)
	}
	cleanupPath := stagingDirectory
	committed := false
	defer func() {
		if !committed && cleanupPath != "" {
			if cleanupErr := files.RemoveAll(cleanupPath); cleanupErr != nil {
				report.CleanupRequired = true
				report.Status = "cleanup_required"
				report.DestinationDirectory = cleanupPath
				appendUniqueBundleWarning(&report.Warnings, "staging_cleanup_failed", "No se pudo eliminar el staging incompleto; el técnico debe revisarlo y borrarlo manualmente.")
				if resultErr == nil {
					resultErr = fmt.Errorf("%w: %v", ErrBundleCaptureCleanupRequired, cleanupErr)
				} else {
					resultErr = fmt.Errorf("%w: %v", ErrBundleCaptureCleanupRequired, resultErr)
				}
			}
		}
	}()
	if err := files.ValidateDirectory(stagingDirectory); err != nil {
		return report, fmt.Errorf("%w: staging directory is not ordinary local storage", ErrBundleCaptureInvalid)
	}

	for _, planned := range copies {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		if err := ensureBundleParentDirectories(files, stagingDirectory, planned.artifact.Path); err != nil {
			return report, err
		}
		var source io.ReadCloser
		if planned.inline != nil {
			source = io.NopCloser(bytes.NewReader(planned.inline))
		} else {
			if err := files.ValidatePath(planned.sourceRoot, planned.sourceRelative, false); err != nil {
				return report, fmt.Errorf("%w: source artifact path rejected", ErrBundleCaptureInvalid)
			}
			source, err = files.OpenSource(planned.sourcePath)
			if err != nil {
				return report, fmt.Errorf("open migration source artifact: %w", err)
			}
		}
		targetPath := filepath.Join(stagingDirectory, filepath.FromSlash(planned.artifact.Path))
		target, createErr := files.CreateExclusive(targetPath)
		if createErr != nil {
			_ = source.Close()
			return report, fmt.Errorf("create staged migration artifact: %w", createErr)
		}
		verifyErr := VerifyMigrationBundleArtifactReader(ctx, planned.artifact, io.TeeReader(source, target))
		var syncErr error
		if verifyErr == nil {
			syncErr = target.Sync()
		}
		targetCloseErr := target.Close()
		sourceCloseErr := source.Close()
		if verifyErr != nil {
			return report, verifyErr
		}
		if syncErr != nil {
			return report, fmt.Errorf("flush staged migration artifact: %w", syncErr)
		}
		if targetCloseErr != nil || sourceCloseErr != nil {
			return report, fmt.Errorf("%w: migration artifact close failed", ErrBundleArtifactContentMismatch)
		}

		readBack, err := files.OpenDestination(targetPath)
		if err != nil {
			return report, fmt.Errorf("reopen staged migration artifact: %w", err)
		}
		readBackErr := VerifyMigrationBundleArtifactReader(ctx, planned.artifact, readBack)
		readBackCloseErr := readBack.Close()
		if readBackErr != nil {
			return report, readBackErr
		}
		if readBackCloseErr != nil {
			return report, readBackCloseErr
		}
	}

	if len(request.SelectedDataFiles) > 0 {
		if _, err := inspectBundleSourceData(ctx, dependencies.InspectSourceData, sourceDiskID, dataRoot, dataSourceIDs); err != nil {
			return report, err
		}
	}
	if _, err := inspectBundleDestination(ctx, dependencies.InspectDestination, sourceDiskID, destinationRoot, destinationIDs); err != nil {
		return report, err
	}
	manifestPath := filepath.Join(stagingDirectory, BundleManifestFileName)
	manifestFile, err := files.CreateExclusive(manifestPath)
	if err != nil {
		return report, fmt.Errorf("create migration manifest: %w", err)
	}
	written, writeErr := manifestFile.Write(manifestBytes)
	if writeErr == nil && written != len(manifestBytes) {
		writeErr = io.ErrShortWrite
	}
	if writeErr == nil {
		writeErr = manifestFile.Sync()
	}
	closeManifestErr := manifestFile.Close()
	if writeErr != nil {
		return report, fmt.Errorf("write migration manifest: %w", writeErr)
	}
	if closeManifestErr != nil {
		return report, fmt.Errorf("close migration manifest: %w", closeManifestErr)
	}
	if _, err := VerifyMigrationBundleDirectory(ctx, stagingDirectory, files); err != nil {
		return report, err
	}

	stageBase := filepath.Base(stagingDirectory)
	const stagingPrefix = ".SOPTRAZ-Migration-staging-"
	if !strings.HasPrefix(stageBase, stagingPrefix) || len(stageBase) == len(stagingPrefix) {
		return report, ErrBundleCaptureInvalid
	}
	finalDirectory := filepath.Join(destinationRoot, "SOPTRAZ-Migration-"+strings.TrimPrefix(stageBase, stagingPrefix))
	if _, err := files.Lstat(finalDirectory); err == nil || !errors.Is(err, fs.ErrNotExist) {
		return report, fmt.Errorf("%w: final bundle path already exists or cannot be checked", ErrBundleCaptureInvalid)
	}
	if _, err := inspectBundleDestination(ctx, dependencies.InspectDestination, sourceDiskID, destinationRoot, destinationIDs); err != nil {
		return report, err
	}
	if err := files.Rename(stagingDirectory, finalDirectory); err != nil {
		return report, fmt.Errorf("atomically publish migration bundle: %w", err)
	}
	cleanupPath = finalDirectory
	if err := files.ValidateDirectory(finalDirectory); err != nil {
		return report, fmt.Errorf("%w: published bundle directory is no longer valid", ErrBundleCaptureInvalid)
	}
	if _, err := VerifyMigrationBundleDirectory(ctx, finalDirectory, files); err != nil {
		return report, err
	}
	if _, err := inspectBundleDestination(ctx, dependencies.InspectDestination, sourceDiskID, destinationRoot, destinationIDs); err != nil {
		return report, err
	}

	committed = true
	cleanupPath = ""
	report.Status = BundleStatusSealed
	report.DestinationDirectory = finalDirectory
	report.FilesCopied = len(copies) + 1
	report.UserDataFiles = len(request.SelectedDataFiles)
	report.BytesCopied = totalBytes + uint64(len(manifestBytes))
	report.Manifest = manifest
	report.Warnings = append([]Warning(nil), warnings...)
	return report, nil
}

func inspectBundleSourceData(
	ctx context.Context,
	inspector BundleDestinationInspector,
	sourceDiskID, dataRoot string,
	expected []string,
) ([]string, error) {
	ids, err := inspector(ctx, sourceDiskID, dataRoot)
	if err != nil || len(ids) != 1 {
		return nil, fmt.Errorf("%w: the selected data root must resolve to one verified physical disk", ErrBundleCaptureDataSourceMismatch)
	}
	sort.Strings(ids)
	if !diskinventory.ValidPhysicalDiskFingerprint(ids[0]) || ids[0] != sourceDiskID {
		return nil, ErrBundleCaptureDataSourceMismatch
	}
	if expected != nil && !sameStrings(ids, expected) {
		return nil, ErrBundleCaptureDataSourceChanged
	}
	return append([]string(nil), ids...), nil
}

func inspectSelectedMigrationDataFile(
	ctx context.Context,
	files BundleFileSystem,
	root, relativePath string,
) (migrationBundleCopy, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if files == nil || !validBundlePath(relativePath) || !validBundlePath("data/"+relativePath) {
		return migrationBundleCopy{}, fmt.Errorf("%w: selected data path is not a safe portable relative path", ErrBundleCaptureInvalid)
	}
	if err := ctx.Err(); err != nil {
		return migrationBundleCopy{}, err
	}
	if err := files.ValidatePath(root, relativePath, false); err != nil {
		return migrationBundleCopy{}, fmt.Errorf("%w: selected data file is missing, linked, or not an ordinary local file", ErrBundleCaptureInvalid)
	}
	sourcePath := filepath.Join(root, filepath.FromSlash(relativePath))
	before, err := files.Lstat(sourcePath)
	if err != nil || !before.Mode().IsRegular() || before.Mode()&os.ModeSymlink != 0 ||
		before.Size() < 0 || uint64(before.Size()) > MaxBundleArtifactBytes {
		return migrationBundleCopy{}, fmt.Errorf("%w: selected data file type or size is outside the supported limits", ErrBundleCaptureInvalid)
	}
	source, err := files.OpenSource(sourcePath)
	if err != nil {
		return migrationBundleCopy{}, fmt.Errorf("%w: could not open selected data file without following links", ErrBundleCaptureInvalid)
	}
	statter, ok := source.(interface{ Stat() (os.FileInfo, error) })
	if !ok {
		_ = source.Close()
		return migrationBundleCopy{}, fmt.Errorf("%w: selected data source does not expose a stable file handle", ErrBundleCaptureInvalid)
	}
	opened, statErr := statter.Stat()
	if statErr != nil || !opened.Mode().IsRegular() || !os.SameFile(before, opened) ||
		!opened.ModTime().Equal(before.ModTime()) || opened.Size() != before.Size() {
		_ = source.Close()
		return migrationBundleCopy{}, fmt.Errorf("%w: selected data file identity changed before hashing", ErrBundleCaptureInvalid)
	}
	size, digest, hashErr := hashMigrationBundleReader(ctx, source, MaxBundleArtifactBytes)
	after, afterErr := statter.Stat()
	closeErr := source.Close()
	if hashErr != nil {
		return migrationBundleCopy{}, hashErr
	}
	if afterErr != nil || closeErr != nil || !os.SameFile(opened, after) ||
		after.Size() != before.Size() || !after.ModTime().Equal(opened.ModTime()) ||
		size != uint64(before.Size()) {
		return migrationBundleCopy{}, fmt.Errorf("%w: selected data file changed while it was being hashed", ErrBundleArtifactContentMismatch)
	}
	artifact, err := newBundleArtifact(
		BundleCategoryUserSelectedData,
		BundleSourceSelectedData,
		"data/"+relativePath,
		size,
		digest,
		BundleSignatureNotApplicable,
		BundleLicenseNotApplicable,
	)
	if err != nil {
		return migrationBundleCopy{}, err
	}
	return migrationBundleCopy{
		artifact:       artifact,
		sourceRoot:     root,
		sourceRelative: relativePath,
		sourcePath:     sourcePath,
	}, nil
}

func hashMigrationBundleReader(ctx context.Context, reader io.Reader, maximum uint64) (uint64, string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if reader == nil {
		return 0, "", fmt.Errorf("%w: selected data reader is nil", ErrBundleCaptureInvalid)
	}
	if err := ctx.Err(); err != nil {
		return 0, "", err
	}
	hasher := sha256.New()
	buffer := make([]byte, bundleArtifactVerifyBufferBytes)
	var total uint64
	emptyReads := 0
	for {
		if err := ctx.Err(); err != nil {
			return 0, "", err
		}
		n, readErr := reader.Read(buffer)
		if n < 0 || n > len(buffer) {
			return 0, "", fmt.Errorf("%w: selected data reader returned an invalid byte count", ErrBundleArtifactContentMismatch)
		}
		if n > 0 {
			emptyReads = 0
			if uint64(n) > maximum-total {
				return 0, "", fmt.Errorf("%w: selected data file exceeds the configured size limit", ErrBundleCaptureInvalid)
			}
			total += uint64(n)
			_, _ = hasher.Write(buffer[:n])
		} else if readErr == nil {
			emptyReads++
			if emptyReads >= 100 {
				return 0, "", ErrBundleArtifactReaderStalled
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return 0, "", fmt.Errorf("read selected migration data: %w", readErr)
		}
	}
	return total, hex.EncodeToString(hasher.Sum(nil)), nil
}

// VerifyMigrationBundleDirectory reopens the manifest and every artifact and
// rejects unlisted files, unexpected directories, links and content changes.
func VerifyMigrationBundleDirectory(
	ctx context.Context,
	directory string,
	files BundleFileSystem,
) (MigrationBundleManifest, error) {
	var empty MigrationBundleManifest
	if ctx == nil {
		ctx = context.Background()
	}
	if files == nil || directory == "" || !filepath.IsAbs(directory) {
		return empty, ErrBundleManifestInvalid
	}
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	if err := files.ValidateDirectory(directory); err != nil {
		return empty, ErrBundleManifestInvalid
	}
	manifestPath := filepath.Join(directory, BundleManifestFileName)
	manifestFile, err := files.OpenDestination(manifestPath)
	if err != nil {
		return empty, ErrBundleManifestInvalid
	}
	manifestBytes, readErr := io.ReadAll(io.LimitReader(manifestFile, int64(MaxBundleManifestBytes)+1))
	closeErr := manifestFile.Close()
	if readErr != nil || closeErr != nil {
		return empty, ErrBundleManifestInvalid
	}
	manifest, err := DecodeMigrationBundleManifest(manifestBytes)
	if err != nil {
		return empty, err
	}

	expected := make(map[string]MigrationBundleArtifact, len(manifest.Artifacts))
	expectedDirectories := map[string]struct{}{"": {}}
	for _, artifact := range manifest.Artifacts {
		key := strings.ToLower(artifact.Path)
		expected[key] = artifact
		parts := strings.Split(artifact.Path, "/")
		for index := 1; index < len(parts); index++ {
			expectedDirectories[strings.ToLower(strings.Join(parts[:index], "/"))] = struct{}{}
		}
	}
	seen := make(map[string]struct{}, len(expected))
	manifestSeen := false
	walkErr := filepath.WalkDir(directory, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if path == directory {
			return nil
		}
		relative, err := filepath.Rel(directory, path)
		if err != nil {
			return err
		}
		relative = filepath.ToSlash(relative)
		if relative != BundleManifestFileName {
			if err := files.ValidatePath(directory, relative, entry.IsDir()); err != nil {
				return ErrBundleManifestInvalid
			}
		} else if entry.IsDir() {
			return ErrBundleManifestInvalid
		}
		if entry.IsDir() {
			if _, ok := expectedDirectories[strings.ToLower(relative)]; !ok {
				return fmt.Errorf("%w: unexpected directory", ErrBundleManifestInvalid)
			}
			return nil
		}
		if relative == BundleManifestFileName {
			if manifestSeen {
				return ErrBundleManifestInvalid
			}
			manifestSeen = true
			return nil
		}
		key := strings.ToLower(relative)
		artifact, ok := expected[key]
		if !ok {
			return fmt.Errorf("%w: unlisted file in migration bundle", ErrBundleManifestInvalid)
		}
		if _, duplicate := seen[key]; duplicate {
			return ErrBundleManifestInvalid
		}
		file, err := files.OpenDestination(path)
		if err != nil {
			return ErrBundleManifestInvalid
		}
		verifyErr := VerifyMigrationBundleArtifactReader(ctx, artifact, file)
		closeErr := file.Close()
		if verifyErr != nil {
			return verifyErr
		}
		if closeErr != nil {
			return closeErr
		}
		seen[key] = struct{}{}
		return nil
	})
	if walkErr != nil || !manifestSeen || len(seen) != len(expected) {
		return empty, ErrBundleManifestInvalid
	}
	return manifest, nil
}

func newBundleArtifact(
	category, sourceKind, path string,
	size uint64,
	hash, signatureStatus, licenseStatus string,
) (MigrationBundleArtifact, error) {
	artifact := MigrationBundleArtifact{
		Category:        category,
		SourceKind:      sourceKind,
		Path:            path,
		SizeBytes:       size,
		SHA256:          strings.ToLower(hash),
		SignatureStatus: signatureStatus,
		LicenseStatus:   licenseStatus,
	}
	artifact.ArtifactID = MigrationBundleArtifactID(artifact)
	if err := validateBundleArtifact(artifact); err != nil {
		return MigrationBundleArtifact{}, err
	}
	return artifact, nil
}

func sha256Hex(data []byte) string {
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

func canonicalBundleDirectory(path string, files BundleFileSystem) (string, error) {
	if path == "" || !filepath.IsAbs(path) {
		return "", ErrBundleCaptureInvalid
	}
	info, err := files.Lstat(path)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", ErrBundleCaptureInvalid
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(filepath.Clean(absolute))
	if err != nil || resolved == "" || !filepath.IsAbs(resolved) {
		return "", ErrBundleCaptureInvalid
	}
	resolvedInfo, err := files.Lstat(resolved)
	if err != nil || !resolvedInfo.IsDir() || resolvedInfo.Mode()&os.ModeSymlink != 0 || !os.SameFile(info, resolvedInfo) {
		return "", ErrBundleCaptureInvalid
	}
	if err := files.ValidateDirectory(resolved); err != nil {
		return "", err
	}
	return filepath.Clean(resolved), nil
}

func bundlePathsOverlap(left, right string) bool {
	return bundlePathContains(left, right) || bundlePathContains(right, left)
}

func bundlePathContains(parent, child string) bool {
	relative, err := filepath.Rel(filepath.Clean(parent), filepath.Clean(child))
	if err != nil {
		return false
	}
	if relative == "." {
		return true
	}
	return relative != ".." && !filepath.IsAbs(relative) &&
		!strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

func inspectBundleDestination(
	ctx context.Context,
	inspector BundleDestinationInspector,
	sourceDiskID, destination string,
	expected []string,
) ([]string, error) {
	ids, err := inspector(ctx, sourceDiskID, destination)
	if err != nil {
		return nil, fmt.Errorf("%w: destination physical-media inspection failed", ErrBundleCaptureInvalid)
	}
	if len(ids) == 0 || len(ids) > 16 {
		return nil, fmt.Errorf("%w: destination physical-media identity is incomplete", ErrBundleCaptureInvalid)
	}
	sort.Strings(ids)
	for index, id := range ids {
		if !diskinventory.ValidPhysicalDiskFingerprint(id) ||
			id == sourceDiskID ||
			(index > 0 && ids[index-1] == id) {
			return nil, fmt.Errorf("%w: destination is not an independent physical disk", ErrBundleCaptureInvalid)
		}
	}
	if expected != nil && !sameStrings(ids, expected) {
		return nil, ErrBundleCaptureDestinationChanged
	}
	return append([]string(nil), ids...), nil
}

func sameStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func appendUniqueBundleWarning(warnings *[]Warning, code, message string) {
	for _, existing := range *warnings {
		if existing.Code == code {
			return
		}
	}
	if len(*warnings) >= MaxBundleWarnings ||
		!validBundleText(code, 64) ||
		!validBundleText(message, 240) {
		return
	}
	*warnings = append(*warnings, Warning{Code: code, Message: message})
}

func ensureBundleParentDirectories(files BundleFileSystem, root, relativeFile string) error {
	parent := filepath.ToSlash(filepath.Dir(filepath.FromSlash(relativeFile)))
	if parent == "." {
		return nil
	}
	current := root
	for _, part := range strings.Split(parent, "/") {
		current = filepath.Join(current, part)
		info, err := files.Lstat(current)
		if err == nil {
			if !info.IsDir() || files.ValidateDirectory(current) != nil {
				return ErrBundleManifestInvalid
			}
			continue
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err := files.Mkdir(current); err != nil {
			return err
		}
		if err := files.ValidateDirectory(current); err != nil {
			return err
		}
	}
	return nil
}
