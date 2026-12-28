// Package windowsdrivers preserves INF-style third-party driver packages from
// a selected offline Windows installation. It does not install or restore them.
package windowsdrivers

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsoffline"
	"github.com/JavierGrecco/SOPTRAZ/internal/strictjson"
)

const (
	SchemaVersion                         = "1.0.0"
	ManifestFileName                      = "soptraz-driver-backup.json"
	ExportToolDISM                        = "DISM"
	SignatureNotVerified                  = "not_verified"
	CompatibilityNotAssessed              = "not_assessed"
	DestinationScopeOtherDisk             = "other-disk"
	DestinationScopeOtherPartition        = "other-partition"
	BackupTimeout                         = 30 * time.Minute
	MaxFiles                              = 20000
	MaxPackages                           = 10000
	MaxTotalBytes                  uint64 = 20 << 30
	MaxSingleFileBytes             uint64 = 8 << 30
	MaxINFBytes                    uint64 = 8 << 20
	MaxManifestBytes               uint64 = 32 << 20
)

var (
	ErrSelectionRejected     = errors.New("Windows installation selection rejected")
	ErrSourceTopologyChanged = errors.New("Windows source topology changed during driver backup")
	ErrDestinationRejected   = errors.New("driver backup destination is not verified as independent local storage")
	ErrExporterUnavailable   = errors.New("Windows DISM driver exporter is unavailable")
	ErrExportFailed          = errors.New("Windows DISM driver export failed")
	ErrBackupInventoryFailed = errors.New("driver backup inventory or manifest validation failed")
)

type Exporter interface {
	Export(ctx context.Context, imageRoot, destination string) error
}

type ExportFunc func(context.Context, string, string) error

func (fn ExportFunc) Export(ctx context.Context, imageRoot, destination string) error {
	if fn == nil {
		return ErrExporterUnavailable
	}
	return fn(ctx, imageRoot, destination)
}

type SelectionResolver func(context.Context, string) (windowsoffline.SelectionReport, error)
type DestinationVerifier func(context.Context, string, string, string, string) error

type Dependencies struct {
	Exporter          Exporter
	ResolveSelection  SelectionResolver
	VerifyDestination DestinationVerifier
	DestinationScope  string
	Now               func() time.Time
}

type FileRecord struct {
	Path   string `json:"path"`
	Size   uint64 `json:"size_bytes"`
	SHA256 string `json:"sha256"`
}

type DriverPackage struct {
	INFPath             string `json:"inf_path"`
	Provider            string `json:"provider,omitempty"`
	Class               string `json:"class,omitempty"`
	ClassGUID           string `json:"class_guid,omitempty"`
	DriverVersion       string `json:"driver_version,omitempty"`
	CatalogFileDeclared string `json:"catalog_file_declared,omitempty"`
	CatalogStatus       string `json:"catalog_status"`
	MetadataStatus      string `json:"metadata_status"`
}

type Manifest struct {
	SchemaVersion                         string          `json:"schema_version"`
	GeneratedAt                           time.Time       `json:"generated_at"`
	Status                                string          `json:"status"`
	SourceInstallationID                  string          `json:"source_installation_id"`
	SourceWindowsDirectory                string          `json:"source_windows_directory"`
	SourceFileSystem                      string          `json:"source_file_system"`
	SourcePhysicalDiskFingerprint         string          `json:"source_physical_disk_fingerprint"`
	SourceVolumeExtentCount               uint32          `json:"source_volume_extent_count"`
	ExportTool                            string          `json:"export_tool"`
	DestinationScope                      string          `json:"destination_scope"`
	FilesCount                            uint32          `json:"files_count"`
	PackagesCount                         uint32          `json:"packages_count"`
	TotalBytes                            uint64          `json:"total_bytes"`
	Files                                 []FileRecord    `json:"files"`
	Packages                              []DriverPackage `json:"packages"`
	DriverSignatureStatus                 string          `json:"driver_signature_status"`
	HardwareCompatibilityStatus           string          `json:"hardware_compatibility_status"`
	AutomaticRestoreEnabled               bool            `json:"automatic_restore_enabled"`
	DriverInstallationEnabled             bool            `json:"driver_installation_enabled"`
	SourceMutationsApplied                bool            `json:"source_mutations_applied"`
	SourceDiskWritesEnabled               bool            `json:"source_disk_writes_enabled"`
	SourcePhysicalReadOnlyProven          bool            `json:"source_physical_read_only_proven"`
	SourceExclusiveAccessProven           bool            `json:"source_exclusive_access_proven"`
	DestinationWritesPerformed            bool            `json:"destination_writes_performed"`
	DestinationVerifiedDifferentDisk      bool            `json:"destination_verified_different_disk"`
	DestinationVerifiedDifferentPartition bool            `json:"destination_verified_different_partition"`
	DestinationSharesSourcePhysicalDisk   bool            `json:"destination_shares_source_physical_disk"`
	SourceVolumeWritesEnabled             bool            `json:"source_volume_writes_enabled"`
	ToolsInvoked                          bool            `json:"tools_invoked"`
	Findings                              []string        `json:"findings"`
	PrivacyNotice                         string          `json:"privacy_notice"`
	ScopeNote                             string          `json:"scope_note"`
}

type Report struct {
	Status                                string   `json:"status"`
	Manifest                              Manifest `json:"manifest"`
	DestinationPath                       string   `json:"destination_path,omitempty"`
	DestinationScope                      string   `json:"destination_scope"`
	DestinationVerifiedDifferentDisk      bool     `json:"destination_verified_different_disk"`
	DestinationVerifiedDifferentPartition bool     `json:"destination_verified_different_partition"`
	AutomaticRestoreEnabled               bool     `json:"automatic_restore_enabled"`
	DriverInstallationEnabled             bool     `json:"driver_installation_enabled"`
}

func newReport() Report {
	return Report{
		Status: "rejected",
		Manifest: Manifest{
			SchemaVersion:                         SchemaVersion,
			Status:                                "rejected",
			ExportTool:                            ExportToolDISM,
			Files:                                 []FileRecord{},
			Packages:                              []DriverPackage{},
			DriverSignatureStatus:                 SignatureNotVerified,
			HardwareCompatibilityStatus:           CompatibilityNotAssessed,
			AutomaticRestoreEnabled:               false,
			DriverInstallationEnabled:             false,
			SourceMutationsApplied:                false,
			SourceDiskWritesEnabled:               false,
			DestinationWritesPerformed:            false,
			DestinationVerifiedDifferentDisk:      false,
			DestinationVerifiedDifferentPartition: false,
			DestinationSharesSourcePhysicalDisk:   false,
			SourceVolumeWritesEnabled:             false,
			DestinationScope:                      DestinationScopeOtherDisk,
			ToolsInvoked:                          false,
			Findings:                              []string{},
			PrivacyNotice:                         "El respaldo contiene paquetes de controladores y metadatos INF del fabricante. Los nombres de paquete, proveedor, clase y versión pueden revelar información técnica del equipo; revisar antes de compartir.",
			ScopeNote:                             "Preservación de paquetes de terceros de tipo INF desde una instalación Windows offline seleccionada y revalidada. No incluye instaladores EXE/MSI, utilidades OEM, aplicaciones, perfiles, credenciales ni configuración de usuario. La firma Authenticode/CAT y la compatibilidad exacta con el hardware de destino no se verifican en esta etapa. No instala, inyecta, elimina ni restaura controladores. La identidad del disco fuente se correlaciona por extents exactos; no prueba exclusividad ni protección física frente a otros escritores.",
		},
		DestinationScope:                      DestinationScopeOtherDisk,
		DestinationVerifiedDifferentDisk:      false,
		DestinationVerifiedDifferentPartition: false,
		AutomaticRestoreEnabled:               false,
		DriverInstallationEnabled:             false,
	}
}

// CaptureDriverBackup exports a bounded driver store snapshot from a selected
// offline Windows installation. The selection is revalidated immediately
// before and after DISM. The destination is checked before and after export.
func CaptureDriverBackup(
	ctx context.Context,
	selected windowsoffline.SelectionReport,
	destinationRoot string,
	deps Dependencies,
) (Report, error) {
	report := newReport()
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, BackupTimeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return report, err
	}
	if deps.Exporter == nil || deps.ResolveSelection == nil || deps.VerifyDestination == nil {
		return report, ErrExporterUnavailable
	}
	destinationScope := deps.DestinationScope
	if destinationScope == "" {
		destinationScope = DestinationScopeOtherDisk
	}
	if destinationScope != DestinationScopeOtherDisk && destinationScope != DestinationScopeOtherPartition {
		return report, ErrDestinationRejected
	}
	root, err := validateDestinationRoot(destinationRoot)
	if err != nil {
		return report, fmt.Errorf("%w: %v", ErrDestinationRejected, err)
	}

	initialDisk, initialBacking, err := validateSelection(selected)
	if err != nil {
		return report, err
	}
	fresh, err := deps.ResolveSelection(ctx, selected.SelectionID)
	if err != nil {
		return report, fmt.Errorf("%w: no se pudo revalidar la selección antes de exportar", ErrSelectionRejected)
	}
	freshDisk, freshBacking, err := validateSelection(fresh)
	if err != nil || !sameSelectionTopology(selected, fresh, initialDisk, freshDisk, initialBacking, freshBacking) {
		return report, ErrSourceTopologyChanged
	}
	verifyDestination := func() error {
		return deps.VerifyDestination(ctx, destinationScope, initialDisk.SourcePhysicalDiskStableID, selected.Volume.Ref, root)
	}
	if err := verifyDestination(); err != nil {
		return report, fmt.Errorf("%w: la comprobación previa del destino no fue concluyente", ErrDestinationRejected)
	}
	if err := ctx.Err(); err != nil {
		return report, err
	}

	destination, err := os.MkdirTemp(root, "SOPTRAZ-Drivers-")
	if err != nil {
		return report, fmt.Errorf("%w: no se pudo crear un directorio nuevo en el destino", ErrDestinationRejected)
	}
	keepDestination := false
	defer func() {
		if !keepDestination {
			_ = os.RemoveAll(destination)
		}
	}()

	// The selected volume root is the DISM offline-image root. The Windows
	// discovery parser constrains WindowsDirectory to one safe root entry.
	if err := deps.Exporter.Export(ctx, selected.Volume.Ref, destination); err != nil {
		return report, fmt.Errorf("%w: el exportador DISM no completó la preservación", ErrExportFailed)
	}
	if err := ctx.Err(); err != nil {
		return report, err
	}

	after, err := deps.ResolveSelection(ctx, selected.SelectionID)
	if err != nil {
		return report, fmt.Errorf("%w: no se pudo revalidar la instalación después de DISM", ErrSourceTopologyChanged)
	}
	afterDisk, afterBacking, err := validateSelection(after)
	if err != nil || !sameSelectionTopology(selected, after, initialDisk, afterDisk, initialBacking, afterBacking) {
		return report, ErrSourceTopologyChanged
	}
	if err := verifyDestination(); err != nil {
		return report, fmt.Errorf("%w: la comprobación posterior del destino no fue concluyente", ErrDestinationRejected)
	}
	if err := ctx.Err(); err != nil {
		return report, err
	}

	generatedAt := time.Now().UTC().Round(0)
	if deps.Now != nil {
		generatedAt = deps.Now().UTC().Round(0)
	}
	files, totalBytes, err := inventoryFiles(ctx, destination)
	if err != nil {
		return report, fmt.Errorf("%w: no se pudo verificar el contenido exportado", ErrBackupInventoryFailed)
	}
	packages, findings, err := inventoryPackages(destination, files)
	if err != nil {
		return report, fmt.Errorf("%w: no se pudo analizar el inventario INF", ErrBackupInventoryFailed)
	}
	manifest := Manifest{
		SchemaVersion:                         SchemaVersion,
		GeneratedAt:                           generatedAt,
		Status:                                "captured",
		SourceInstallationID:                  selected.SelectionID,
		SourceWindowsDirectory:                selected.Installation.WindowsDirectory,
		SourceFileSystem:                      strings.ToUpper(selected.Volume.FileSystem),
		SourcePhysicalDiskFingerprint:         initialDisk.SourcePhysicalDiskStableID,
		SourceVolumeExtentCount:               initialDisk.ExtentCount,
		ExportTool:                            ExportToolDISM,
		FilesCount:                            uint32(len(files)),
		PackagesCount:                         uint32(len(packages)),
		TotalBytes:                            totalBytes,
		Files:                                 files,
		Packages:                              packages,
		DriverSignatureStatus:                 SignatureNotVerified,
		HardwareCompatibilityStatus:           CompatibilityNotAssessed,
		AutomaticRestoreEnabled:               false,
		DriverInstallationEnabled:             false,
		SourceMutationsApplied:                false,
		SourcePhysicalReadOnlyProven:          false,
		SourceExclusiveAccessProven:           false,
		DestinationWritesPerformed:            true,
		DestinationScope:                      destinationScope,
		DestinationVerifiedDifferentDisk:      destinationScope == DestinationScopeOtherDisk,
		DestinationVerifiedDifferentPartition: destinationScope == DestinationScopeOtherPartition,
		DestinationSharesSourcePhysicalDisk:   destinationScope == DestinationScopeOtherPartition,
		SourceDiskWritesEnabled:               destinationScope == DestinationScopeOtherPartition,
		SourceVolumeWritesEnabled:             false,
		ToolsInvoked:                          true,
		Findings:                              findings,
		PrivacyNotice:                         newReport().Manifest.PrivacyNotice,
		ScopeNote:                             driverBackupScopeNote(destinationScope),
	}
	if len(packages) == 0 {
		manifest.Findings = append(manifest.Findings, "No se encontraron archivos INF de paquetes de terceros en la salida de DISM.")
	}
	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil || uint64(len(manifestBytes)) > MaxManifestBytes {
		return report, fmt.Errorf("%w: el manifiesto excede el límite permitido", ErrBackupInventoryFailed)
	}
	if err := writeNewManifest(destination, manifestBytes); err != nil {
		return report, fmt.Errorf("%w: no se pudo escribir el manifiesto", ErrBackupInventoryFailed)
	}
	readBack, err := os.ReadFile(filepath.Join(destination, ManifestFileName))
	if err != nil || !bytes.Equal(readBack, manifestBytes) {
		return report, fmt.Errorf("%w: la lectura posterior del manifiesto no coincide", ErrBackupInventoryFailed)
	}
	if _, err := strictjson.Decode(readBack); err != nil {
		return report, fmt.Errorf("%w: el manifiesto serializado no es JSON estricto", ErrBackupInventoryFailed)
	}
	if err := ValidateManifest(manifest); err != nil {
		return report, fmt.Errorf("%w: el manifiesto generado no superó su validación", ErrBackupInventoryFailed)
	}
	if err := verifyDestination(); err != nil {
		return report, fmt.Errorf("%w: no se pudo volver a confirmar el destino al finalizar", ErrDestinationRejected)
	}

	report.Status = "captured"
	report.Manifest = manifest
	report.DestinationPath = destination
	report.DestinationScope = destinationScope
	report.DestinationVerifiedDifferentDisk = destinationScope == DestinationScopeOtherDisk
	report.DestinationVerifiedDifferentPartition = destinationScope == DestinationScopeOtherPartition
	keepDestination = true
	return report, nil
}

func validateSelection(selection windowsoffline.SelectionReport) (diskinventory.WindowsRunningSystemDiskReport, diskinventory.WindowsVolumeBackingReport, error) {
	if !selection.Selected ||
		selection.SelectionID == "" ||
		selection.SelectionID != selection.Installation.ID ||
		selection.MutationsApplied || selection.DiskWritesEnabled || selection.ToolsInvoked ||
		!validSelectionID(selection.SelectionID) ||
		(selection.Status != windowsoffline.StatusAvailable && selection.Status != windowsoffline.StatusPartial) ||
		selection.Installation.Status != windowsoffline.InstallProbable ||
		!selection.Installation.SystemHivePresent ||
		!selection.Installation.SoftwareHivePresent ||
		!selection.Installation.KernelImagePresent ||
		!selection.Installation.CoreLibraryPresent ||
		selection.Installation.WindowsDirectory != "Windows" ||
		selection.Installation.VolumeRef != selection.Volume.Ref ||
		selection.Volume.InspectionStatus != windowsoffline.VolumeAvailable ||
		!strings.EqualFold(selection.Volume.FileSystem, "NTFS") ||
		!validVolumeGUIDRef(selection.Volume.Ref) ||
		len(selection.Volume.PhysicalBacking) == 0 {
		return diskinventory.WindowsRunningSystemDiskReport{}, diskinventory.WindowsVolumeBackingReport{}, ErrSelectionRejected
	}
	if _, err := strictjson.Decode(selection.Volume.PhysicalBacking); err != nil {
		return diskinventory.WindowsRunningSystemDiskReport{}, diskinventory.WindowsVolumeBackingReport{}, ErrSelectionRejected
	}
	var backing diskinventory.WindowsVolumeBackingReport
	if err := json.Unmarshal(selection.Volume.PhysicalBacking, &backing); err != nil ||
		diskinventory.ValidateWindowsVolumeBackingReport(backing, selection.Volume.Ref) != nil {
		return diskinventory.WindowsRunningSystemDiskReport{}, diskinventory.WindowsVolumeBackingReport{}, ErrSelectionRejected
	}
	systemDisk := diskinventory.EvaluateWindowsRunningSystemDisk(selection.Volume.Ref, backing)
	if systemDisk.Status != diskinventory.WindowsRunningSystemDiskReady ||
		diskinventory.ValidateWindowsRunningSystemDiskReport(systemDisk, selection.Volume.Ref) != nil {
		return diskinventory.WindowsRunningSystemDiskReport{}, backing, ErrSelectionRejected
	}
	return systemDisk, backing, nil
}

func sameSelectionTopology(
	before windowsoffline.SelectionReport,
	after windowsoffline.SelectionReport,
	beforeDisk, afterDisk diskinventory.WindowsRunningSystemDiskReport,
	beforeBacking, afterBacking diskinventory.WindowsVolumeBackingReport,
) bool {
	if !after.Selected ||
		after.SelectionID != before.SelectionID ||
		after.Installation.ID != before.Installation.ID ||
		after.Installation.VolumeRef != before.Installation.VolumeRef ||
		after.Installation.WindowsDirectory != before.Installation.WindowsDirectory ||
		after.Installation.Status != before.Installation.Status ||
		after.Volume.Ref != before.Volume.Ref ||
		after.Volume.FileSystem != before.Volume.FileSystem ||
		after.Volume.InspectionStatus != before.Volume.InspectionStatus ||
		beforeDisk.SourcePhysicalDiskStableID != afterDisk.SourcePhysicalDiskStableID ||
		beforeDisk.ExtentCount != afterDisk.ExtentCount ||
		beforeBacking.Status != afterBacking.Status ||
		beforeBacking.CoverageComplete != afterBacking.CoverageComplete ||
		len(beforeBacking.Extents) != len(afterBacking.Extents) {
		return false
	}
	for index := range beforeBacking.Extents {
		left, right := beforeBacking.Extents[index], afterBacking.Extents[index]
		if left.Index != right.Index ||
			left.DiskNumber != right.DiskNumber ||
			left.StartingOffset != right.StartingOffset ||
			left.ExtentLength != right.ExtentLength ||
			left.Status != right.Status ||
			left.DiskFingerprint != right.DiskFingerprint ||
			left.PartitionScheme != right.PartitionScheme ||
			left.LogicalSectorSizeBytes != right.LogicalSectorSizeBytes ||
			left.PartitionNumber != right.PartitionNumber ||
			left.PartitionFirstLBA != right.PartitionFirstLBA ||
			left.PartitionLastLBA != right.PartitionLastLBA {
			return false
		}
	}
	return true
}

func validSelectionID(value string) bool {
	if len(value) != len("win-")+sha256.Size*2 || !strings.HasPrefix(value, "win-") {
		return false
	}
	_, err := hex.DecodeString(strings.TrimPrefix(value, "win-"))
	return err == nil
}

func validVolumeGUIDRef(value string) bool {
	const prefix = `\\?\Volume{`
	const suffix = "}\\"
	if !strings.HasPrefix(strings.ToUpper(value), strings.ToUpper(prefix)) || !strings.HasSuffix(value, suffix) {
		return false
	}
	guid := value[len(prefix) : len(value)-len(suffix)]
	parts := strings.Split(guid, "-")
	if len(parts) != 5 {
		return false
	}
	lengths := []int{8, 4, 4, 4, 12}
	for index, part := range parts {
		if len(part) != lengths[index] {
			return false
		}
		if _, err := hex.DecodeString(part); err != nil {
			return false
		}
	}
	return true
}

func validateDestinationRoot(path string) (string, error) {
	if strings.TrimSpace(path) == "" || !filepath.IsAbs(path) {
		return "", errors.New("destination must be an absolute existing directory")
	}
	// Reject a link at the destination itself. Parent aliases (for example
	// macOS /var -> /private/var) are canonicalized and the resolved path is
	// used for every subsequent operation and physical-volume verification.
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("destination must be an existing non-symlink directory")
	}
	absolute, err := filepath.Abs(path)
	if err != nil || absolute == "" {
		return "", errors.New("destination path cannot be normalized")
	}
	absolute = filepath.Clean(absolute)
	resolved, err := filepath.EvalSymlinks(absolute)
	if err != nil || resolved == "" || !filepath.IsAbs(resolved) {
		return "", errors.New("destination path cannot be safely resolved")
	}
	resolved = filepath.Clean(resolved)
	resolvedInfo, err := os.Lstat(resolved)
	if err != nil || !resolvedInfo.IsDir() || resolvedInfo.Mode()&os.ModeSymlink != 0 ||
		!os.SameFile(info, resolvedInfo) {
		return "", errors.New("resolved destination is not the same existing directory")
	}
	return resolved, nil
}

func sameCanonicalPath(left, right string) bool {
	left, right = filepath.Clean(left), filepath.Clean(right)
	if left == right {
		return true
	}
	if os.PathSeparator == '\\' {
		return strings.EqualFold(left, right)
	}
	return false
}

func inventoryFiles(ctx context.Context, root string) ([]FileRecord, uint64, error) {
	files := make([]FileRecord, 0)
	var total uint64
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if path == root {
			return nil
		}
		if entry.IsDir() {
			return nil
		}
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() < 0 {
			return errors.New("export contains a non-regular or symbolic entry")
		}
		if len(files) >= MaxFiles || uint64(info.Size()) > MaxSingleFileBytes ||
			uint64(info.Size()) > MaxTotalBytes-total {
			return errors.New("export exceeds the file count or byte limits")
		}
		relative, err := filepath.Rel(root, path)
		manifestPath := filepath.ToSlash(relative)
		if err != nil || !safeManifestPath(manifestPath) {
			return errors.New("export contains an unsafe relative path")
		}
		hash, size, err := hashStableFile(ctx, path, info)
		if err != nil {
			return err
		}
		total += size
		files = append(files, FileRecord{
			Path:   manifestPath,
			Size:   size,
			SHA256: hex.EncodeToString(hash[:]),
		})
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, total, nil
}

func hashStableFile(ctx context.Context, path string, inspected os.FileInfo) ([sha256.Size]byte, uint64, error) {
	var empty [sha256.Size]byte
	file, err := os.Open(path)
	if err != nil {
		return empty, 0, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(inspected, opened) || opened.Size() != inspected.Size() || !opened.Mode().IsRegular() {
		return empty, 0, errors.New("export file changed identity between inspection and open")
	}
	hasher := sha256.New()
	buffer := make([]byte, 1<<20)
	var total uint64
	for {
		if err := ctx.Err(); err != nil {
			return empty, 0, err
		}
		n, readErr := file.Read(buffer)
		if n > 0 {
			total += uint64(n)
			if total > MaxSingleFileBytes {
				return empty, 0, errors.New("export file exceeds the per-file limit")
			}
			if _, err := hasher.Write(buffer[:n]); err != nil {
				return empty, 0, err
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return empty, 0, readErr
		}
	}
	after, err := file.Stat()
	if err != nil || !os.SameFile(opened, after) || after.Size() != opened.Size() ||
		!after.ModTime().Equal(opened.ModTime()) || total != uint64(opened.Size()) {
		return empty, 0, errors.New("export file changed while hashing")
	}
	copy(empty[:], hasher.Sum(nil))
	return empty, total, nil
}

func safeManifestPath(value string) bool {
	if value == "" || strings.ContainsRune(value, 0) ||
		strings.Contains(value, "\\") || strings.Contains(value, ":") ||
		strings.HasPrefix(value, "/") {
		return false
	}
	clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(value)))
	if clean != value || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return false
	}
	for _, component := range strings.Split(value, "/") {
		if component == "" || component == "." || component == ".." {
			return false
		}
	}
	return true
}

func sameFileInventory(left, right []FileRecord) bool {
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

func inventoryPackages(root string, files []FileRecord) ([]DriverPackage, []string, error) {
	packages := make([]DriverPackage, 0)
	findings := []string{}
	fileSet := make(map[string]struct{}, len(files))
	for _, file := range files {
		fileSet[strings.ToLower(filepath.ToSlash(file.Path))] = struct{}{}
	}
	for _, file := range files {
		if !strings.EqualFold(filepath.Ext(file.Path), ".inf") {
			continue
		}
		if len(packages) >= MaxPackages {
			return nil, nil, errors.New("driver package count exceeds the configured limit")
		}
		packageInfo := DriverPackage{
			INFPath:        file.Path,
			CatalogStatus:  "not_declared",
			MetadataStatus: "unavailable",
		}
		if file.Size > MaxINFBytes {
			packages = append(packages, packageInfo)
			findings = append(findings, "Uno o más archivos INF superan el límite de análisis; el archivo se preservó pero sus metadatos no se interpretaron.")
			continue
		}
		raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(file.Path)))
		if err != nil {
			return nil, nil, err
		}
		metadata, parseErr := parseINFMetadata(raw)
		if parseErr != nil {
			packages = append(packages, packageInfo)
			findings = append(findings, "Uno o más INF se preservaron sin interpretación de metadatos por codificación o sintaxis no compatible.")
			continue
		}
		packageInfo.Provider = metadata.Provider
		packageInfo.Class = metadata.Class
		packageInfo.ClassGUID = metadata.ClassGUID
		packageInfo.DriverVersion = metadata.DriverVersion
		packageInfo.CatalogFileDeclared = metadata.CatalogFile
		packageInfo.MetadataStatus = "parsed"
		if metadata.CatalogFile == "" {
			packageInfo.CatalogStatus = "not_declared"
		} else if strings.Contains(metadata.CatalogFile, "%") {
			packageInfo.CatalogStatus = "not_resolved"
		} else {
			candidate := filepath.ToSlash(filepath.Join(filepath.Dir(file.Path), filepath.FromSlash(metadata.CatalogFile)))
			if _, exists := fileSet[strings.ToLower(candidate)]; exists {
				packageInfo.CatalogStatus = "present_in_backup"
			} else {
				packageInfo.CatalogStatus = "not_found_in_backup"
			}
		}
		packages = append(packages, packageInfo)
	}
	return packages, findings, nil
}

type infMetadata struct {
	Provider      string
	Class         string
	ClassGUID     string
	DriverVersion string
	CatalogFile   string
}

func parseINFMetadata(raw []byte) (infMetadata, error) {
	var result infMetadata
	text, err := decodeINFText(raw)
	if err != nil {
		return result, err
	}
	scanner := bufio.NewScanner(strings.NewReader(text))
	scanner.Buffer(make([]byte, 64<<10), int(MaxINFBytes))
	section := ""
	for scanner.Scan() {
		line := strings.TrimSpace(strings.TrimPrefix(scanner.Text(), "\uFEFF"))
		if line == "" || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") && len(line) > 2 {
			section = strings.ToLower(strings.TrimSpace(line[1 : len(line)-1]))
			continue
		}
		if section != "version" {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(parts[0]))
		value := strings.Trim(strings.TrimSpace(parts[1]), "\"")
		switch key {
		case "provider":
			result.Provider = safeMetadataValue(value)
		case "class":
			result.Class = safeMetadataValue(value)
		case "classguid":
			result.ClassGUID = safeMetadataValue(value)
		case "driverver":
			result.DriverVersion = safeMetadataValue(value)
		default:
			if key == "catalogfile" || strings.HasPrefix(key, "catalogfile.") {
				if result.CatalogFile == "" {
					result.CatalogFile = safeMetadataValue(value)
				}
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return result, err
	}
	return result, nil
}

func decodeINFText(raw []byte) (string, error) {
	if len(raw) >= 2 && raw[0] == 0xFF && raw[1] == 0xFE {
		if (len(raw)-2)%2 != 0 {
			return "", errors.New("invalid UTF-16LE INF")
		}
		units := make([]uint16, (len(raw)-2)/2)
		for index := range units {
			units[index] = binary.LittleEndian.Uint16(raw[2+index*2 : 4+index*2])
		}
		return string(utf16.Decode(units)), nil
	}
	if len(raw) >= 2 && raw[0] == 0xFE && raw[1] == 0xFF {
		if (len(raw)-2)%2 != 0 {
			return "", errors.New("invalid UTF-16BE INF")
		}
		units := make([]uint16, (len(raw)-2)/2)
		for index := range units {
			units[index] = binary.BigEndian.Uint16(raw[2+index*2 : 4+index*2])
		}
		return string(utf16.Decode(units)), nil
	}
	if !utf8.Valid(raw) {
		return "", errors.New("unsupported INF text encoding")
	}
	return string(raw), nil
}

func safeMetadataValue(value string) string {
	value = strings.TrimSpace(value)
	var cleaned strings.Builder
	for _, character := range value {
		if !unicode.IsControl(character) {
			cleaned.WriteRune(character)
		}
		if cleaned.Len() >= 512 {
			break
		}
	}
	return cleaned.String()
}

func writeNewManifest(destination string, data []byte) error {
	path := filepath.Join(destination, ManifestFileName)
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	written, err := file.Write(data)
	if err != nil {
		_ = file.Close()
		return err
	}
	if written != len(data) {
		_ = file.Close()
		return io.ErrShortWrite
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

// ValidateManifest checks the portability and safety flags before a backup
// leaves the collection workflow or is later considered by another module.
func ValidateManifest(manifest Manifest) error {
	if manifest.SchemaVersion != SchemaVersion || manifest.Status != "captured" ||
		manifest.SourceInstallationID == "" || !validSelectionID(manifest.SourceInstallationID) ||
		manifest.SourceWindowsDirectory != "Windows" ||
		manifest.SourceFileSystem != "NTFS" ||
		!diskinventory.ValidPhysicalDiskFingerprint(manifest.SourcePhysicalDiskFingerprint) ||
		manifest.SourceVolumeExtentCount == 0 ||
		manifest.ExportTool != ExportToolDISM ||
		manifest.FilesCount != uint32(len(manifest.Files)) ||
		manifest.PackagesCount != uint32(len(manifest.Packages)) ||
		manifest.FilesCount > MaxFiles || manifest.PackagesCount > MaxPackages ||
		manifest.TotalBytes > MaxTotalBytes ||
		manifest.DriverSignatureStatus != SignatureNotVerified ||
		manifest.HardwareCompatibilityStatus != CompatibilityNotAssessed ||
		manifest.AutomaticRestoreEnabled || manifest.DriverInstallationEnabled ||
		manifest.SourceMutationsApplied ||
		manifest.SourcePhysicalReadOnlyProven || manifest.SourceExclusiveAccessProven ||
		manifest.SourceVolumeWritesEnabled ||
		!manifest.DestinationWritesPerformed || !manifest.ToolsInvoked {
		return errors.New("driver backup manifest violates the source-preservation safety contract")
	}
	switch manifest.DestinationScope {
	case DestinationScopeOtherDisk:
		if !manifest.DestinationVerifiedDifferentDisk ||
			manifest.DestinationVerifiedDifferentPartition ||
			manifest.DestinationSharesSourcePhysicalDisk ||
			manifest.SourceDiskWritesEnabled {
			return errors.New("other-disk driver backup manifest claims an unsafe destination scope")
		}
	case DestinationScopeOtherPartition:
		if manifest.DestinationVerifiedDifferentDisk ||
			!manifest.DestinationVerifiedDifferentPartition ||
			!manifest.DestinationSharesSourcePhysicalDisk ||
			!manifest.SourceDiskWritesEnabled {
			return errors.New("same-disk partition staging manifest does not disclose its reduced assurance")
		}
	default:
		return errors.New("driver backup manifest has an unknown destination scope")
	}
	var total uint64
	lastPath := ""
	lastPackagePath := ""
	packagePaths := make(map[string]struct{}, len(manifest.Packages))
	infCount := uint32(0)
	fileSet := make(map[string]struct{}, len(manifest.Files))
	for _, file := range manifest.Files {
		pathKey := strings.ToLower(file.Path)
		if !safeManifestPath(file.Path) ||
			file.Path <= lastPath || file.Size > MaxSingleFileBytes ||
			!validSHA256(file.SHA256) || file.Size > MaxTotalBytes-total {
			return errors.New("driver backup manifest contains an invalid, duplicate or out-of-order file record")
		}
		if _, duplicate := fileSet[pathKey]; duplicate {
			return errors.New("driver backup manifest contains case-insensitive duplicate file paths")
		}
		lastPath = file.Path
		total += file.Size
		fileSet[pathKey] = struct{}{}
		if strings.EqualFold(filepath.Ext(file.Path), ".inf") {
			infCount++
		}
	}
	if infCount != manifest.PackagesCount {
		return errors.New("driver package count does not match the INF files in the inventory")
	}
	if total != manifest.TotalBytes {
		return errors.New("driver backup manifest total byte count does not match its files")
	}
	for _, pkg := range manifest.Packages {
		key := strings.ToLower(pkg.INFPath)
		if !safeManifestPath(pkg.INFPath) || pkg.INFPath <= lastPackagePath {
			return errors.New("driver package manifest contains an unsafe, duplicate or out-of-order INF path")
		}
		if _, duplicate := packagePaths[key]; duplicate {
			return errors.New("driver package manifest contains case-insensitive duplicate INF paths")
		}
		lastPackagePath = pkg.INFPath
		packagePaths[key] = struct{}{}
		if !strings.EqualFold(filepath.Ext(pkg.INFPath), ".inf") {
			return errors.New("driver package manifest references a non-INF file")
		}
		if _, exists := fileSet[key]; !exists {
			return errors.New("driver package manifest references an INF absent from the file inventory")
		}
		if pkg.MetadataStatus != "parsed" && pkg.MetadataStatus != "unavailable" {
			return errors.New("driver package has an unknown metadata status")
		}
		switch pkg.CatalogStatus {
		case "not_declared":
			if pkg.CatalogFileDeclared != "" {
				return errors.New("driver package declares an unresolved catalog as not_declared")
			}
		case "not_resolved", "not_found_in_backup", "present_in_backup":
			if pkg.CatalogFileDeclared == "" {
				return errors.New("driver package catalog status lacks a declared catalog path")
			}
		default:
			return errors.New("driver package has an unknown catalog status")
		}
	}
	return nil
}

func validSHA256(value string) bool {
	if len(value) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func driverBackupScopeNote(scope string) string {
	base := newReport().Manifest.ScopeNote
	if scope == DestinationScopeOtherPartition {
		return base + " DESTINO DE MENOR GARANTÍA: los archivos se escriben en otra partición del mismo disco físico que contiene Windows. Esto puede servir como staging si se conserva esa partición al reinstalar, pero NO es un respaldo independiente: una avería del disco, un borrado/reinicialización del dispositivo o una instalación que afecte el disco completo puede destruir origen y respaldo. No usar este modo ante señales de daño físico ni como única copia."
	}
	return base + " El destino se verificó en otro disco físico; sigue siendo necesario comprobar la integridad y disponibilidad del medio externo."
}
