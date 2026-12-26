package bindings

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/ntfsread"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/partitionplan"
	"github.com/JavierGrecco/SOPTRAZ/internal/strictjson"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	physicalDiskInventoryTimeout      = 20 * time.Second
	physicalNTFSInspectionTimeout     = 2 * time.Minute
	physicalNTFSCopyTimeout           = 5 * time.Minute
	physicalNTFSPreviewEntries        = 200
	physicalNTFSPreviewIndexes        = 200
	physicalNTFSExportMaxBytes        = uint64(1 << 30)
	physicalNTFSJournalTimeout        = 90 * time.Second
	physicalNTFSDirectoryTimeout      = 90 * time.Second
	physicalNTFSDirectoryPage         = uint32(100)
	physicalNTFSDirectoryVisits       = uint64(100_000)
	physicalNTFSBatchExportMaxFiles   = 50
	physicalNTFSBatchExportMaxBytes   = uint64(5 << 30)
	physicalNTFSBatchExportTimeout    = 15 * time.Minute
	physicalNTFSEvidenceInputMaxBytes = 16 << 20
	physicalGPTMetadataBackupTimeout  = 3 * time.Minute
	physicalNTFSUSNMaxBytes           = uint64(16 << 20)
	physicalNTFSUSNMaxRecords         = uint64(1000)
	physicalNTFSLogMaxBytes           = uint64(64 << 20)
	physicalNTFSLogMaxRecords         = uint64(2500)
)

var ErrNTFSExportDestinationSamePhysicalDisk = errors.New("el destino está en el mismo disco físico que el origen")
var ErrNTFSExportDestinationUnverified = errors.New("no se pudo verificar que el destino esté en otro disco físico local y escribible")
var ErrPhysicalNTFSUSNScanAlreadyRunning = errors.New("ya hay una cronología USN física en ejecución")
var ErrPhysicalNTFSLogScanAlreadyRunning = errors.New("ya hay una inspección física de $LogFile en ejecución")

type PhysicalNTFSUSNJournalResponse struct {
	Report ntfsread.USNScanReport `json:"report"`
	Events []ntfsread.USNEvent    `json:"events"`
}

type PhysicalNTFSLogFileResponse struct {
	Report       ntfsread.LogFileScanReport    `json:"report"`
	Records      []ntfsread.LogFileEvent       `json:"records"`
	Transactions []ntfsread.LogFileTransaction `json:"transactions"`
}

type PhysicalNTFSDirectoryResponse struct {
	Report  ntfsread.DirectoryScanReport `json:"report"`
	Entries []ntfsread.Entry             `json:"entries"`
}

type PhysicalGPTMetadataBackupResult struct {
	Status                           string                                  `json:"status"`
	Manifest                         diskinventory.GPTMetadataBackupManifest `json:"manifest"`
	ArchiveBytes                     uint64                                  `json:"archive_bytes"`
	ArchiveSHA256                    string                                  `json:"archive_sha256"`
	DestinationPath                  string                                  `json:"destination_path,omitempty"`
	DestinationVerifiedDifferentDisk bool                                    `json:"destination_verified_different_disk"`
	RestoreEnabled                   bool                                    `json:"restore_enabled"`
	DiskWritesEnabled                bool                                    `json:"disk_writes_enabled"`
}

type PhysicalMBRMetadataBackupResult struct {
	Status                           string                                  `json:"status"`
	Manifest                         diskinventory.MBRMetadataBackupManifest `json:"manifest"`
	ArchiveBytes                     uint64                                  `json:"archive_bytes"`
	ArchiveSHA256                    string                                  `json:"archive_sha256"`
	DestinationPath                  string                                  `json:"destination_path,omitempty"`
	DestinationVerifiedDifferentDisk bool                                    `json:"destination_verified_different_disk"`
	RestoreEnabled                   bool                                    `json:"restore_enabled"`
	DiskWritesEnabled                bool                                    `json:"disk_writes_enabled"`
}

type PhysicalPartitionMetadataComparisonResult struct {
	Status            string                                          `json:"status"`
	Comparison        diskinventory.PartitionMetadataBackupComparison `json:"comparison"`
	MBRBackupName     string                                          `json:"mbr_backup_name,omitempty"`
	GPTBackupName     string                                          `json:"gpt_backup_name,omitempty"`
	RestoreEnabled    bool                                            `json:"restore_enabled"`
	DiskWritesEnabled bool                                            `json:"disk_writes_enabled"`
}

type PhysicalNTFSExportResult struct {
	CopyReport      diskinventory.NTFSStreamCopyReport `json:"copy_report"`
	DestinationPath string                             `json:"destination_path"`
}

type PhysicalNTFSBatchExportRequest struct {
	RecordNumber   uint64 `json:"record_number"`
	SequenceNumber uint16 `json:"sequence_number"`
	ExpectedSize   uint64 `json:"expected_size"`
}

type PhysicalNTFSBatchExportFile struct {
	Identity        ntfsread.FileIdentity `json:"identity"`
	BytesCopied     uint64                `json:"bytes_copied"`
	SHA256          string                `json:"sha256"`
	DestinationPath string                `json:"destination_path"`
}

type PhysicalNTFSBatchExportResponse struct {
	Status               string                        `json:"status"`
	DestinationDirectory string                        `json:"destination_directory,omitempty"`
	FilesRequested       int                           `json:"files_requested"`
	FilesExported        int                           `json:"files_exported"`
	BytesExported        uint64                        `json:"bytes_exported"`
	Files                []PhysicalNTFSBatchExportFile `json:"files"`
	FailedIdentity       *ntfsread.FileIdentity        `json:"failed_identity,omitempty"`
	Error                string                        `json:"error,omitempty"`
}

// DiskInventoryBinding exposes bounded physical-disk discovery, read-only
// partition inspection, and verified NTFS file export to Field Desktop.
type DiskInventoryBinding struct {
	mu                        sync.RWMutex
	ctx                       context.Context
	enumerate                 func(context.Context) (diskinventory.PhysicalDiskEnumeration, error)
	inspect                   func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error)
	inspectNTFS               func(context.Context, diskinventory.NTFSPartitionSelection, ntfsread.ScanOptions, diskinventory.NTFSInspectionEmitter, diskinventory.NTFSIndexInspectionEmitter) (diskinventory.NTFSPartitionInspection, error)
	verifyExportDestination   func(context.Context, string, string) error
	copyNTFSStream            func(context.Context, diskinventory.NTFSPartitionSelection, ntfsread.FileIdentity, string, io.Writer, uint64) (diskinventory.NTFSStreamCopyReport, error)
	chooseNTFSExportPath       func(string) (string, error)
	chooseNTFSExportDirectory  func() (string, error)
	chooseMetadataBackupPath  func(string) (string, error)
	captureGPTBackup           func(context.Context, diskinventory.PhysicalDiskCandidate) (diskinventory.GPTMetadataBackup, error)
	captureMBRBackup           func(context.Context, diskinventory.PhysicalDiskCandidate) (diskinventory.MBRMetadataBackup, error)
	exportBusy                 bool
	comparisonBusy             bool
	batchExportBusy           bool
	batchExportCancel         context.CancelFunc
	scanPhysicalUSN           func(context.Context, diskinventory.NTFSPartitionSelection, ntfsread.USNScanOptions, func(ntfsread.USNEvent) error) (ntfsread.USNScanReport, error)
	scanPhysicalLogFile       func(context.Context, diskinventory.NTFSPartitionSelection, ntfsread.LogFileScanOptions, func(ntfsread.LogFileEvent) error, func(ntfsread.LogFileTransaction) error) (ntfsread.LogFileScanReport, error)
	scanPhysicalDirectory     func(context.Context, diskinventory.NTFSPartitionSelection, ntfsread.FileIdentity, ntfsread.DirectoryScanOptions, func(ntfsread.Entry) error) (ntfsread.DirectoryScanReport, error)
	usnCancel                 context.CancelFunc
	logFileCancel             context.CancelFunc
	directoryCancel           context.CancelFunc
}

func NewDiskInventoryBinding() *DiskInventoryBinding {
	return NewDiskInventoryBindingWithProviders(
		diskinventory.EnumeratePhysicalDisks,
		diskinventory.InspectPhysicalDiskPartitions,
	)
}

// NewDiskInventoryBindingWithProviders supports deterministic tests while
// keeping production callers bound to the native read-only providers.
func NewDiskInventoryBindingWithProviders(
	enumerate func(context.Context) (diskinventory.PhysicalDiskEnumeration, error),
	inspect func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error),
) *DiskInventoryBinding {
	return &DiskInventoryBinding{
		enumerate: enumerate,
		inspect:   inspect,
		inspectNTFS: func(ctx context.Context, selection diskinventory.NTFSPartitionSelection, options ntfsread.ScanOptions, emit diskinventory.NTFSInspectionEmitter, indexEmit diskinventory.NTFSIndexInspectionEmitter) (diskinventory.NTFSPartitionInspection, error) {
			return diskinventory.InspectPhysicalPartitionNTFS(ctx, selection, options, emit, indexEmit)
		},
		verifyExportDestination:   verifyNTFSExportDestinationNative,
		copyNTFSStream:            diskinventory.CopyPhysicalPartitionNTFSStream,
		chooseNTFSExportPath:         choosePhysicalNTFSExportPath,
		chooseNTFSExportDirectory:    choosePhysicalNTFSExportDirectory,
		chooseMetadataBackupPath:    choosePhysicalMetadataBackupPath,
		captureGPTBackup:             diskinventory.CapturePhysicalDiskGPTMetadataBackup,
		captureMBRBackup:             diskinventory.CapturePhysicalDiskMBRMetadataBackup,
		scanPhysicalUSN:           diskinventory.ScanPhysicalPartitionNTFSUSNJournal,
		scanPhysicalLogFile:       diskinventory.ScanPhysicalPartitionNTFSLogFile,
		scanPhysicalDirectory:     diskinventory.ScanPhysicalPartitionNTFSDirectory,
	}
}

func (*DiskInventoryBinding) ServiceName() string {
	return "SOPTRAZ Field Physical Disk Inventory"
}

func (binding *DiskInventoryBinding) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	if binding == nil {
		return ErrBindingNotStarted
	}
	binding.mu.Lock()
	defer binding.mu.Unlock()
	if binding.ctx != nil {
		return ErrBindingStarted
	}
	if ctx == nil {
		ctx = context.Background()
	}
	binding.ctx = ctx
	return nil
}

func (binding *DiskInventoryBinding) ServiceShutdown() error {
	if binding == nil {
		return nil
	}
	binding.mu.Lock()
	cancelUSN, cancelLogFile, cancelDirectory, cancelBatchExport := binding.usnCancel, binding.logFileCancel, binding.directoryCancel, binding.batchExportCancel
	binding.usnCancel, binding.logFileCancel, binding.directoryCancel = nil, nil, nil
	binding.batchExportCancel = nil
	binding.batchExportBusy = false
	binding.exportBusy = false
	binding.ctx = nil
	binding.mu.Unlock()
	if cancelUSN != nil {
		cancelUSN()
	}
	if cancelLogFile != nil {
		cancelLogFile()
	}
	if cancelDirectory != nil {
		cancelDirectory()
	}
	if cancelBatchExport != nil {
		cancelBatchExport()
	}
	return nil
}

// GetPhysicalDiskEnumeration returns a fresh, bounded snapshot. It does not
// open volumes, read sectors, mount filesystems, or modify storage.
func (binding *DiskInventoryBinding) GetPhysicalDiskEnumeration() (diskinventory.PhysicalDiskEnumeration, error) {
	if binding == nil {
		return diskinventory.PhysicalDiskEnumeration{}, ErrBindingNotStarted
	}
	binding.mu.RLock()
	ctx, enumerate := binding.ctx, binding.enumerate
	binding.mu.RUnlock()
	if ctx == nil {
		return diskinventory.PhysicalDiskEnumeration{}, ErrBindingNotStarted
	}
	if enumerate == nil {
		return diskinventory.PhysicalDiskEnumeration{}, diskinventory.ErrSourceUnsupported
	}
	scanCtx, cancel := context.WithTimeout(ctx, physicalDiskInventoryTimeout)
	defer cancel()
	return enumerate(scanCtx)
}

// InspectPhysicalDiskPartitionsByIdentity re-enumerates the disks, resolves
// one unique verified fingerprint, and revalidates the same identity after
// the read-only partition inspection before returning its report.
func (binding *DiskInventoryBinding) InspectPhysicalDiskPartitionsByIdentity(
	stableID string,
) (diskinventory.PhysicalDiskPartitionInventory, error) {
	if binding == nil {
		return diskinventory.PhysicalDiskPartitionInventory{}, ErrBindingNotStarted
	}
	binding.mu.RLock()
	ctx, enumerate, inspect := binding.ctx, binding.enumerate, binding.inspect
	binding.mu.RUnlock()
	if ctx == nil {
		return diskinventory.PhysicalDiskPartitionInventory{}, ErrBindingNotStarted
	}
	if enumerate == nil || inspect == nil {
		return diskinventory.PhysicalDiskPartitionInventory{}, diskinventory.ErrSourceUnsupported
	}

	scanCtx, cancel := context.WithTimeout(ctx, physicalDiskInventoryTimeout)
	defer cancel()

	enumeration, err := enumerate(scanCtx)
	if err != nil {
		return diskinventory.PhysicalDiskPartitionInventory{}, err
	}
	candidate, err := diskinventory.SelectPhysicalDiskCandidate(enumeration, stableID)
	if err != nil {
		return diskinventory.PhysicalDiskPartitionInventory{}, err
	}
	report, err := inspect(scanCtx, candidate.DiskNumber)
	if err != nil {
		return diskinventory.PhysicalDiskPartitionInventory{}, err
	}
	if !diskinventory.DiskSelectionMatchesInventory(candidate, report) {
		report.CollectionStatus = diskinventory.CollectionPartial
		report.IdentityVerified = false
		report.PhysicalBusSupported = false
		report.Findings = append(report.Findings, diskinventory.Finding{
			Code:     "windows_disk_selection_revalidation_failed",
			Severity: "blocker",
			Message:  "La identidad, capacidad, bus o referencia temporal cambió entre la enumeración y la lectura de la tabla; se conserva la captura como evidencia parcial.",
		})
	}
	return report, nil
}

// ExportPhysicalDiskGPTMetadataBackup preserves the raw GPT metadata from
// a verified source disk in a new archive on a separately verified physical disk.
// The source handle remains read-only; restoration and disk writes are disabled.
func (binding *DiskInventoryBinding) ExportPhysicalDiskGPTMetadataBackup(
	stableID string,
) (PhysicalGPTMetadataBackupResult, error) {
	result := PhysicalGPTMetadataBackupResult{Status: "rejected"}
	if binding == nil {
		return result, ErrBindingNotStarted
	}
	binding.mu.Lock()
	ctx, enumerate := binding.ctx, binding.enumerate
	verifyDestination, choosePath, capture := binding.verifyExportDestination, binding.chooseNTFSExportPath, binding.captureGPTBackup
	if ctx == nil {
		binding.mu.Unlock()
		return result, ErrBindingNotStarted
	}
	if binding.exportBusy || binding.batchExportBusy {
		binding.mu.Unlock()
		return result, errors.New("ya hay una exportación de almacenamiento en ejecución")
	}
	if enumerate == nil || verifyDestination == nil || choosePath == nil || capture == nil {
		binding.mu.Unlock()
		return result, diskinventory.ErrSourceUnsupported
	}
	if !diskinventory.ValidPhysicalDiskFingerprint(stableID) {
		binding.mu.Unlock()
		return result, diskinventory.ErrInvalidPhysicalDiskFingerprint
	}
	binding.exportBusy = true
	binding.mu.Unlock()
	defer func() {
		binding.mu.Lock()
		binding.exportBusy = false
		binding.mu.Unlock()
	}()

	backupCtx, cancel := context.WithTimeout(ctx, physicalGPTMetadataBackupTimeout)
	defer cancel()
	enumeration, err := enumerate(backupCtx)
	if err != nil {
		return result, err
	}
	candidate, err := diskinventory.SelectPhysicalDiskCandidate(enumeration, stableID)
	if err != nil {
		return result, err
	}

	filename := "SOPTRAZ-GPT-METADATA-" + stableID[len("sha256:"):len("sha256:")+12] + ".zip"
	destinationPath, err := choosePath(filename)
	if err != nil {
		return result, err
	}
	if strings.TrimSpace(destinationPath) == "" {
		result.Status = "cancelled"
		return result, nil
	}
	destinationPath, err = filepath.Abs(destinationPath)
	if err != nil || filepath.Base(destinationPath) == "." || filepath.Base(destinationPath) == string(filepath.Separator) {
		return result, errors.New("la ruta elegida para el respaldo GPT no es válida")
	}
	backup, err := capture(backupCtx, candidate)
	if err != nil {
		return result, err
	}
	if err := diskinventory.ValidateGPTMetadataBackup(backup); err != nil {
		return result, err
	}
	return exportGPTMetadataBackupArchiveToPath(
		backupCtx, stableID, backup, destinationPath, verifyDestination,
	)
}

// ExportPhysicalDiskMBRMetadataBackup preserves the MBR sector and validated
// EBR chain in an archive on a separately verified physical disk.
// The source remains read-only; no physical restore path is exposed.
func (binding *DiskInventoryBinding) ExportPhysicalDiskMBRMetadataBackup(
	stableID string,
) (PhysicalMBRMetadataBackupResult, error) {
	result := PhysicalMBRMetadataBackupResult{Status: "rejected"}
	if binding == nil {
		return result, ErrBindingNotStarted
	}
	binding.mu.Lock()
	ctx, enumerate := binding.ctx, binding.enumerate
	verifyDestination, choosePath, capture := binding.verifyExportDestination, binding.chooseNTFSExportPath, binding.captureMBRBackup
	if ctx == nil {
		binding.mu.Unlock()
		return result, ErrBindingNotStarted
	}
	if binding.exportBusy || binding.batchExportBusy {
		binding.mu.Unlock()
		return result, errors.New("ya hay una exportación de almacenamiento en ejecución")
	}
	if enumerate == nil || verifyDestination == nil || choosePath == nil || capture == nil {
		binding.mu.Unlock()
		return result, diskinventory.ErrSourceUnsupported
	}
	if !diskinventory.ValidPhysicalDiskFingerprint(stableID) {
		binding.mu.Unlock()
		return result, diskinventory.ErrInvalidPhysicalDiskFingerprint
	}
	binding.exportBusy = true
	binding.mu.Unlock()
	defer func() {
		binding.mu.Lock()
		binding.exportBusy = false
		binding.mu.Unlock()
	}()

	backupCtx, cancel := context.WithTimeout(ctx, physicalGPTMetadataBackupTimeout)
	defer cancel()
	enumeration, err := enumerate(backupCtx)
	if err != nil {
		return result, err
	}
	candidate, err := diskinventory.SelectPhysicalDiskCandidate(enumeration, stableID)
	if err != nil {
		return result, err
	}
	filename := "SOPTRAZ-MBR-EBR-METADATA-" + stableID[len("sha256:"):len("sha256:")+12] + ".zip"
	destinationPath, err := choosePath(filename)
	if err != nil {
		return result, err
	}
	if strings.TrimSpace(destinationPath) == "" {
		result.Status = "cancelled"
		return result, nil
	}
	destinationPath, err = filepath.Abs(destinationPath)
	if err != nil || filepath.Base(destinationPath) == "." || filepath.Base(destinationPath) == string(filepath.Separator) {
		return result, errors.New("la ruta elegida para el respaldo MBR/EBR no es válida")
	}
	backup, err := capture(backupCtx, candidate)
	if err != nil {
		return result, err
	}
	if err := diskinventory.ValidateMBRMetadataBackup(backup); err != nil {
		return result, err
	}
	return exportMBRMetadataBackupArchiveToPath(
		backupCtx, stableID, backup, destinationPath, verifyDestination,
	)
}

// ComparePhysicalDiskPartitionMetadataBackups compares two previously exported
// archives. It works without the original disk being connected and performs
// no physical disk enumeration, mounting, extraction or writes.
func (binding *DiskInventoryBinding) ComparePhysicalDiskPartitionMetadataBackups() (PhysicalPartitionMetadataComparisonResult, error) {
	result := PhysicalPartitionMetadataComparisonResult{
		Status:            "rejected",
		RestoreEnabled:    false,
		DiskWritesEnabled: false,
		Comparison: diskinventory.PartitionMetadataBackupComparison{
			Status: "rejected", RestoreEnabled: false, DiskWritesEnabled: false,
			RangeMatches: []diskinventory.PartitionMetadataBackupRangeMatch{},
			MBROnly:      []diskinventory.PartitionMetadataBackupPartition{},
			GPTOnly:      []diskinventory.PartitionMetadataBackupPartition{},
		},
	}
	if binding == nil {
		return result, ErrBindingNotStarted
	}
	binding.mu.Lock()
	ctx, choosePath := binding.ctx, binding.chooseMetadataBackupPath
	if ctx == nil {
		binding.mu.Unlock()
		return result, ErrBindingNotStarted
	}
	if binding.comparisonBusy {
		binding.mu.Unlock()
		return result, errors.New("ya hay una comparación de respaldos en ejecución")
	}
	if choosePath == nil {
		binding.mu.Unlock()
		return result, diskinventory.ErrSourceUnsupported
	}
	binding.comparisonBusy = true
	binding.mu.Unlock()
	defer func() {
		binding.mu.Lock()
		binding.comparisonBusy = false
		binding.mu.Unlock()
	}()

	if err := ctx.Err(); err != nil {
		return result, err
	}
	mbrPath, err := choosePath("Seleccionar respaldo MBR/EBR original")
	if err != nil {
		return result, err
	}
	if strings.TrimSpace(mbrPath) == "" {
		result.Status = "cancelled"
		return result, nil
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	gptPath, err := choosePath("Seleccionar respaldo GPT posterior")
	if err != nil {
		return result, err
	}
	if strings.TrimSpace(gptPath) == "" {
		result.Status = "cancelled"
		return result, nil
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	mbrAbsolute, mbrErr := filepath.Abs(mbrPath)
	gptAbsolute, gptErr := filepath.Abs(gptPath)
	if mbrErr != nil || gptErr != nil || filepath.Clean(mbrAbsolute) == filepath.Clean(gptAbsolute) {
		return result, errors.New("los respaldos MBR y GPT deben ser dos archivos distintos")
	}
	mbrBackup, err := diskinventory.LoadMBRMetadataBackupArchive(mbrAbsolute)
	if err != nil {
		return result, fmt.Errorf("el respaldo MBR/EBR no superó la validación: %w", err)
	}
	gptBackup, err := diskinventory.LoadGPTMetadataBackupArchive(gptAbsolute)
	if err != nil {
		return result, fmt.Errorf("el respaldo GPT no superó la validación: %w", err)
	}
	comparison, err := diskinventory.ComparePartitionMetadataBackups(mbrBackup, gptBackup)
	if err != nil {
		return result, err
	}
	result.Status = "compared"
	result.Comparison = comparison
	result.MBRBackupName = filepath.Base(mbrAbsolute)
	result.GPTBackupName = filepath.Base(gptAbsolute)
	return result, nil
}

// exportGPTMetadataBackupArchiveToPath writes only a validated archive, refuses
// overwrite and symlink destinations, confirms a different physical disk both
// before and after the copy, and hashes the read-back bytes.
func exportGPTMetadataBackupArchiveToPath(
	ctx context.Context,
	stableID string,
	backup diskinventory.GPTMetadataBackup,
	destinationPath string,
	verifyDestination func(context.Context, string, string) error,
) (PhysicalGPTMetadataBackupResult, error) {
	result := PhysicalGPTMetadataBackupResult{Status: "rejected"}
	if ctx == nil || !diskinventory.ValidPhysicalDiskFingerprint(stableID) ||
		backup.Manifest.SourceStableID != stableID ||
		backup.Manifest.RestoreEnabled || backup.Manifest.DiskWritesEnabled {
		return result, errors.New("el respaldo GPT o su selección de origen no cumplen el contrato")
	}
	if err := diskinventory.ValidateGPTMetadataBackup(backup); err != nil {
		return result, err
	}
	absPath, err := exportVerifiedMetadataArchiveToDifferentDisk(
		ctx, stableID, backup.Archive, backup.ArchiveBytes, backup.ArchiveSHA256,
		destinationPath, verifyDestination, "respaldo GPT",
	)
	if err != nil {
		return result, err
	}
	result.Status = "completed"
	result.Manifest = backup.Manifest
	result.ArchiveBytes = backup.ArchiveBytes
	result.ArchiveSHA256 = backup.ArchiveSHA256
	result.DestinationPath = absPath
	result.DestinationVerifiedDifferentDisk = true
	result.RestoreEnabled = false
	result.DiskWritesEnabled = false
	return result, nil
}

func exportMBRMetadataBackupArchiveToPath(
	ctx context.Context,
	stableID string,
	backup diskinventory.MBRMetadataBackup,
	destinationPath string,
	verifyDestination func(context.Context, string, string) error,
) (PhysicalMBRMetadataBackupResult, error) {
	result := PhysicalMBRMetadataBackupResult{Status: "rejected"}
	manifest := backup.Manifest
	if ctx == nil || !diskinventory.ValidPhysicalDiskFingerprint(stableID) ||
		manifest.SourceStableID != stableID || !manifest.ReadOnlySource ||
		manifest.ExclusiveAccessProven || manifest.MutationsApplied ||
		manifest.RestoreEnabled || manifest.DiskWritesEnabled {
		return result, errors.New("el respaldo MBR/EBR o su selección de origen no cumplen el contrato")
	}
	if err := diskinventory.ValidateMBRMetadataBackup(backup); err != nil {
		return result, err
	}
	absPath, err := exportVerifiedMetadataArchiveToDifferentDisk(
		ctx, stableID, backup.Archive, backup.ArchiveBytes, backup.ArchiveSHA256,
		destinationPath, verifyDestination, "respaldo MBR/EBR",
	)
	if err != nil {
		return result, err
	}
	result.Status = "completed"
	result.Manifest = backup.Manifest
	result.ArchiveBytes = backup.ArchiveBytes
	result.ArchiveSHA256 = backup.ArchiveSHA256
	result.DestinationPath = absPath
	result.DestinationVerifiedDifferentDisk = true
	result.RestoreEnabled = false
	result.DiskWritesEnabled = false
	return result, nil
}

// exportVerifiedMetadataArchiveToDifferentDisk creates a new regular file,
// refuses overwrite, verifies the destination is another physical disk both
// before and after writing, and hashes the bytes read back from the file.
func exportVerifiedMetadataArchiveToDifferentDisk(
	ctx context.Context,
	stableID string,
	archive []byte,
	archiveBytes uint64,
	archiveSHA256 string,
	destinationPath string,
	verifyDestination func(context.Context, string, string) error,
	label string,
) (string, error) {
	return diskinventory.ExportVerifiedMetadataArchiveToDifferentDisk(
		ctx, stableID, archive, archiveBytes, archiveSHA256,
		destinationPath, verifyDestination, label,
	)
}

// PreviewPhysicalDiskPartitionPlan builds the same read-only GPT preview used
// by the CLI. It re-enumerates by stable fingerprint, inspects the selected disk,
// and fails closed if identity changes between those two observations.
func (binding *DiskInventoryBinding) PreviewPhysicalDiskPartitionPlan(
	stableID string,
	startLBA uint64,
	sizeBytes uint64,
	partitionType string,
) (partitionplan.Plan, error) {
	if binding == nil {
		return partitionplan.Plan{}, ErrBindingNotStarted
	}
	binding.mu.RLock()
	ctx, enumerate, inspect := binding.ctx, binding.enumerate, binding.inspect
	binding.mu.RUnlock()
	if ctx == nil {
		return partitionplan.Plan{}, ErrBindingNotStarted
	}
	if enumerate == nil || inspect == nil {
		return partitionplan.Plan{}, diskinventory.ErrSourceUnsupported
	}
	if !diskinventory.ValidPhysicalDiskFingerprint(stableID) ||
		startLBA == 0 || sizeBytes == 0 ||
		(partitionType != partitionplan.TypeWindowsData && partitionType != partitionplan.TypeLinuxFilesystem) {
		return partitionplan.Plan{}, errors.New("la selección o geometría del plan de particionado no es válida")
	}

	scanCtx, cancel := context.WithTimeout(ctx, physicalDiskInventoryTimeout)
	defer cancel()

	enumeration, err := enumerate(scanCtx)
	if err != nil {
		return partitionplan.Plan{}, err
	}
	candidate, err := diskinventory.SelectPhysicalDiskCandidate(enumeration, stableID)
	if err != nil {
		return partitionplan.Plan{}, err
	}
	inventory, err := inspect(scanCtx, candidate.DiskNumber)
	if err != nil {
		return partitionplan.Plan{}, err
	}
	if err := scanCtx.Err(); err != nil {
		return partitionplan.Plan{}, err
	}

	plan := partitionplan.Build(partitionplan.Request{
		Operation:                  partitionplan.OperationCreate,
		TargetStableID:             stableID,
		ExpectedDiskGUID:           inventory.PartitionTable.DiskGUID,
		ExpectedDiskSizeBytes:      candidate.Device.CapacityBytes,
		ExpectedLogicalSectorBytes: inventory.LogicalSectorSizeBytes,
		StartLBA:                   startLBA,
		SizeBytes:                  sizeBytes,
		PartitionType:              partitionType,
	}, inventory, true)
	if !diskinventory.DiskSelectionMatchesInventory(candidate, inventory) {
		plan.Status = partitionplan.StatusBlocked
		plan.IdentityVerified = false
		plan.FreeGap = nil
		plan.PlannedPartition = nil
		plan.After = append(plan.After[:0], plan.Before...)
		if len(plan.Findings) < partitionplan.MaxFindings {
			plan.Findings = append(plan.Findings, partitionplan.Finding{
				Code: "disk_selection_revalidation_failed", Severity: "blocker",
				Message: "La identidad, capacidad o bus cambió entre la enumeración y la inspección; la vista previa queda bloqueada.",
			})
		}
	}
	return plan, nil
}

// PhysicalNTFSScanPreview is a bounded Desktop view over the physical NTFS
// inspection. The complete counters remain in Inspection; only the first
// bounded entries are returned to keep the UI responsive.
type PhysicalNTFSScanPreview struct {
	Inspection            diskinventory.NTFSPartitionInspection `json:"inspection"`
	Entries               []ntfsread.Entry                      `json:"entries"`
	IndexEntries          []ntfsread.DirectoryIndexEvidence     `json:"index_entries"`
	EntriesTruncated      bool                                  `json:"entries_truncated"`
	IndexEntriesTruncated bool                                  `json:"index_entries_truncated"`
	ScanWarning           string                                `json:"scan_warning,omitempty"`
}

// BuildNTFSEvidenceReport applies the common NTFS evidence builder to bounded
// Desktop samples already collected by the existing panels. It performs no disk I/O.
// JSON input avoids exposing parser-package structs as public Wails binding types.
func (binding *DiskInventoryBinding) BuildNTFSEvidenceReport(rawInput string) (string, error) {
	if binding == nil {
		return "", ErrBindingNotStarted
	}
	if len(rawInput) == 0 || len(rawInput) > physicalNTFSEvidenceInputMaxBytes {
		return "", errors.New("el documento de evidencia NTFS está vacío o supera el límite de Desktop")
	}
	decoded, err := strictjson.Decode([]byte(rawInput))
	if err != nil {
		return "", fmt.Errorf("entrada de evidencia NTFS inválida: %w", err)
	}
	canonical, err := json.Marshal(decoded)
	if err != nil {
		return "", fmt.Errorf("no se pudo normalizar la entrada de evidencia NTFS: %w", err)
	}
	var input ntfsread.EvidenceReportInput
	if err := json.Unmarshal(canonical, &input); err != nil {
		return "", fmt.Errorf("la entrada no coincide con el contrato de evidencia NTFS: %w", err)
	}
	if len(input.MFTEntries) > physicalNTFSPreviewEntries ||
		len(input.IndexEntries) > physicalNTFSPreviewIndexes ||
		len(input.USNEvents) > int(physicalNTFSUSNMaxRecords) ||
		len(input.LogRecords) > int(physicalNTFSLogMaxRecords) ||
		len(input.LogTransactions) > int(physicalNTFSLogMaxRecords) {
		return "", errors.New("la muestra NTFS supera los límites de evidencia de Desktop")
	}
	report := ntfsread.BuildEvidenceReport(input)
	raw, err := json.Marshal(report)
	if err != nil {
		return "", fmt.Errorf("no se pudo serializar el informe correlacionado NTFS: %w", err)
	}
	return string(raw), nil
}

// InspectPhysicalDiskPartitionNTFSByIdentity derives the partition signature
// from a fresh verified inventory, then runs the same physical NTFS reader used
// by the CLI. It never accepts a caller-supplied device path or stale signature.
func (binding *DiskInventoryBinding) InspectPhysicalDiskPartitionNTFSByIdentity(
	stableID string,
	partitionNumber uint32,
	partitionFirstLBA uint64,
	partitionLastLBA uint64,
) (PhysicalNTFSScanPreview, error) {
	preview := PhysicalNTFSScanPreview{
		Entries:      []ntfsread.Entry{},
		IndexEntries: []ntfsread.DirectoryIndexEvidence{},
	}
	if binding == nil {
		return preview, ErrBindingNotStarted
	}
	binding.mu.RLock()
	ctx, enumerate, inspect, inspectNTFS := binding.ctx, binding.enumerate, binding.inspect, binding.inspectNTFS
	binding.mu.RUnlock()
	if ctx == nil {
		return preview, ErrBindingNotStarted
	}
	if enumerate == nil || inspect == nil || inspectNTFS == nil {
		return preview, diskinventory.ErrSourceUnsupported
	}
	if !diskinventory.ValidPhysicalDiskFingerprint(stableID) || partitionNumber == 0 || partitionLastLBA < partitionFirstLBA {
		return preview, errors.New("la selección de disco o partición no es válida")
	}

	scanCtx, cancel := context.WithTimeout(ctx, physicalNTFSInspectionTimeout)
	defer cancel()
	selection, err := resolvePhysicalNTFSPartitionSelection(
		scanCtx, stableID, partitionNumber, partitionFirstLBA, partitionLastLBA, enumerate, inspect,
	)
	if err != nil {
		return preview, err
	}

	options := ntfsread.ScanOptions{
		MaxEntries:                      50000,
		IncludeDeleted:                  true,
		IncludeStreams:                  true,
		IncludeIndexes:                  true,
		MaxIndexEntries:                 25000,
		MaxResidualIndexAllocationBytes: ntfsread.DefaultMaxResidualIndexAllocationBytes,
	}
	inspection, scanErr := inspectNTFS(
		scanCtx,
		selection,
		options,
		func(entry ntfsread.Entry) error {
			if len(preview.Entries) < physicalNTFSPreviewEntries {
				preview.Entries = append(preview.Entries, entry)
			} else {
				preview.EntriesTruncated = true
			}
			return nil
		},
		func(evidence ntfsread.DirectoryIndexEvidence) error {
			if len(preview.IndexEntries) < physicalNTFSPreviewIndexes {
				preview.IndexEntries = append(preview.IndexEntries, evidence)
			} else {
				preview.IndexEntriesTruncated = true
			}
			return nil
		},
	)
	if err := diskinventory.ValidateNTFSPartitionInspectionReport(inspection); err != nil {
		return preview, err
	}
	preview.Inspection = inspection
	if scanErr != nil {
		preview.ScanWarning = "La inspección terminó con errores o fue interrumpida; consultá el estado y las advertencias del informe antes de tomar decisiones."
	}
	return preview, nil
}

// resolvePhysicalNTFSPartitionSelection derives the signature from a fresh,
// verified inventory. A caller cannot inject a device path or stale signature.
func resolvePhysicalNTFSPartitionSelection(
	ctx context.Context,
	stableID string,
	partitionNumber uint32,
	partitionFirstLBA, partitionLastLBA uint64,
	enumerate func(context.Context) (diskinventory.PhysicalDiskEnumeration, error),
	inspect func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error),
) (diskinventory.NTFSPartitionSelection, error) {
	if !diskinventory.ValidPhysicalDiskFingerprint(stableID) || partitionNumber == 0 ||
		partitionLastLBA < partitionFirstLBA || enumerate == nil || inspect == nil {
		return diskinventory.NTFSPartitionSelection{}, errors.New("la selección de disco o partición no es válida")
	}
	enumeration, err := enumerate(ctx)
	if err != nil {
		return diskinventory.NTFSPartitionSelection{}, err
	}
	candidate, err := diskinventory.SelectPhysicalDiskCandidate(enumeration, stableID)
	if err != nil {
		return diskinventory.NTFSPartitionSelection{}, err
	}
	inventory, err := inspect(ctx, candidate.DiskNumber)
	if err != nil {
		return diskinventory.NTFSPartitionSelection{}, err
	}
	if !diskinventory.DiskSelectionMatchesInventory(candidate, inventory) ||
		inventory.CollectionStatus != diskinventory.CollectionOK ||
		!inventory.IdentityVerified || !inventory.PhysicalBusSupported ||
		inventory.PartitionTable.Status != diskinventory.PartitionTableValid ||
		!inventory.ReadOnlyHandle || inventory.MutationsApplied {
		return diskinventory.NTFSPartitionSelection{}, diskinventory.ErrPhysicalDiskEnumerationIncomplete
	}
	var selected *diskinventory.PartitionTableEntry
	for index := range inventory.PartitionTable.Partitions {
		partition := &inventory.PartitionTable.Partitions[index]
		if partition.Number == partitionNumber && partition.FirstLBA == partitionFirstLBA &&
			partition.LastLBA == partitionLastLBA {
			if selected != nil {
				return diskinventory.NTFSPartitionSelection{}, diskinventory.ErrInvalidPartitionTable
			}
			selected = partition
		}
	}
	if selected == nil {
		return diskinventory.NTFSPartitionSelection{}, diskinventory.ErrEFIFileSystemPartitionMismatch
	}
	partitionSignature, err := diskinventory.PartitionSignatureSHA256(inventory.PartitionTable, *selected)
	if err != nil {
		return diskinventory.NTFSPartitionSelection{}, err
	}
	return diskinventory.NTFSPartitionSelection{
		DiskFingerprint:          stableID,
		PartitionScheme:          inventory.PartitionTable.Scheme,
		PartitionNumber:          selected.Number,
		PartitionFirstLBA:        selected.FirstLBA,
		PartitionLastLBA:         selected.LastLBA,
		PartitionSignatureSHA256: partitionSignature,
	}, nil
}

// ExportPhysicalDiskPartitionNTFSFileByIdentity exports the unnamed $DATA
// stream of one active MFT record. The destination is selected with a native
// save dialog, verified to belong to a different physical medium, created
// exclusively, and read back for size and SHA-256 verification.
func (binding *DiskInventoryBinding) ExportPhysicalDiskPartitionNTFSFileByIdentity(
	stableID string,
	partitionNumber uint32,
	partitionFirstLBA, partitionLastLBA uint64,
	recordNumber uint64,
	sequenceNumber uint16,
	expectedSize uint64,
) (PhysicalNTFSExportResult, error) {
	result := PhysicalNTFSExportResult{}
	if binding == nil {
		return result, ErrBindingNotStarted
	}
	binding.mu.Lock()
	if binding.exportBusy {
		binding.mu.Unlock()
		return result, errors.New("ya hay una exportación NTFS en ejecución")
	}
	ctx, enumerate, inspect := binding.ctx, binding.enumerate, binding.inspect
	verifyDestination, copyStream, choosePath := binding.verifyExportDestination, binding.copyNTFSStream, binding.chooseNTFSExportPath
	if ctx == nil {
		binding.mu.Unlock()
		return result, ErrBindingNotStarted
	}
	if enumerate == nil || inspect == nil || verifyDestination == nil || copyStream == nil || choosePath == nil {
		binding.mu.Unlock()
		return result, diskinventory.ErrSourceUnsupported
	}
	binding.exportBusy = true
	binding.mu.Unlock()
	defer func() {
		binding.mu.Lock()
		binding.exportBusy = false
		binding.mu.Unlock()
	}()
	if recordNumber == 0 {
		return result, errors.New("no se puede exportar el registro MFT cero")
	}
	if expectedSize > physicalNTFSExportMaxBytes {
		return result, errors.New("el tamaño observado supera el límite de exportación de 1 GiB")
	}

	copyCtx, cancel := context.WithTimeout(ctx, physicalNTFSCopyTimeout)
	defer cancel()
	selection, err := resolvePhysicalNTFSPartitionSelection(
		copyCtx, stableID, partitionNumber, partitionFirstLBA, partitionLastLBA, enumerate, inspect,
	)
	if err != nil {
		return result, err
	}
	filename := fmt.Sprintf("SOPTRAZ-MFT-%d-%d.bin", recordNumber, sequenceNumber)
	destinationPath, err := choosePath(filename)
	if err != nil {
		return result, err
	}
	if strings.TrimSpace(destinationPath) == "" {
		return result, nil
	}
	destinationPath, err = filepath.Abs(destinationPath)
	if err != nil || filepath.Base(destinationPath) == "." || filepath.Base(destinationPath) == string(filepath.Separator) {
		return result, errors.New("la ruta elegida para exportar no es válida")
	}
	identity := ntfsread.FileIdentity{RecordNumber: recordNumber, SequenceNumber: sequenceNumber}
	return exportPhysicalNTFSStreamToPath(
		copyCtx, stableID, selection, identity, expectedSize, destinationPath, verifyDestination, copyStream,
	)
}

// exportPhysicalNTFSStreamToPath is shared by single and batch export. It
// verifies the destination medium before and after each copy and hashes the
// read-back file before considering it complete.
func exportPhysicalNTFSStreamToPath(
	ctx context.Context,
	stableID string,
	selection diskinventory.NTFSPartitionSelection,
	identity ntfsread.FileIdentity,
	expectedSize uint64,
	destinationPath string,
	verifyDestination func(context.Context, string, string) error,
	copyStream func(context.Context, diskinventory.NTFSPartitionSelection, ntfsread.FileIdentity, string, io.Writer, uint64) (diskinventory.NTFSStreamCopyReport, error),
) (PhysicalNTFSExportResult, error) {
	result := PhysicalNTFSExportResult{}
	if verifyDestination == nil || copyStream == nil || identity.RecordNumber == 0 || expectedSize > physicalNTFSExportMaxBytes {
		return result, errors.New("la solicitud de exportación no cumple los límites admitidos")
	}
	absPath, err := filepath.Abs(destinationPath)
	if err != nil || filepath.Base(absPath) == "." || filepath.Base(absPath) == string(filepath.Separator) {
		return result, errors.New("la ruta elegida para exportar no es válida")
	}
	destinationDirectory := filepath.Dir(absPath)
	directoryInfo, err := os.Lstat(destinationDirectory)
	if err != nil || !directoryInfo.IsDir() || directoryInfo.Mode()&os.ModeSymlink != 0 {
		return result, errors.New("la carpeta de destino no es un directorio local verificable")
	}
	if err := verifyDestination(ctx, stableID, destinationDirectory); err != nil {
		return result, err
	}
	destination, err := os.OpenFile(absPath, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return result, fmt.Errorf("no se pudo crear un archivo nuevo sin sobrescribir: %w", err)
	}
	createdInfo, statErr := destination.Stat()
	removePartial := true
	defer func() {
		_ = destination.Close()
		if removePartial {
			if currentInfo, currentErr := os.Stat(absPath); currentErr == nil &&
				statErr == nil && os.SameFile(createdInfo, currentInfo) {
				_ = os.Remove(absPath)
			}
		}
	}()
	if statErr != nil || !createdInfo.Mode().IsRegular() {
		return result, errors.New("el destino creado no es un archivo regular verificable")
	}
	copyReport, copyErr := copyStream(ctx, selection, identity, "", destination, physicalNTFSExportMaxBytes)
	result.CopyReport = copyReport
	if validationErr := diskinventory.ValidateNTFSStreamCopyReport(copyReport); validationErr != nil {
		return result, fmt.Errorf("el informe de copia no cumple el contrato read-only: %w", validationErr)
	}
	if copyReport.Identity != identity ||
		copyReport.DiskFingerprint != selection.DiskFingerprint ||
		copyReport.PartitionScheme != selection.PartitionScheme ||
		copyReport.PartitionNumber != selection.PartitionNumber ||
		copyReport.PartitionFirstLBA != selection.PartitionFirstLBA ||
		copyReport.PartitionLastLBA != selection.PartitionLastLBA ||
		copyReport.StreamName != "" ||
		copyReport.BytesCopied > physicalNTFSExportMaxBytes {
		return result, errors.New("el informe de copia no coincide con el archivo, stream o partición solicitados")
	}
	if copyErr != nil {
		return result, fmt.Errorf("no se pudo completar la copia NTFS: %w", copyErr)
	}
	if copyReport.Status != diskinventory.NTFSInspectionAvailable {
		return result, errors.New("la copia NTFS no alcanzó estado completo; el archivo parcial se descarta")
	}
	if copyReport.BytesCopied != expectedSize {
		return result, errors.New("el tamaño copiado no coincide con el tamaño observado en la vista NTFS; el archivo se descarta")
	}
	if err := verifyDestination(ctx, stableID, destinationDirectory); err != nil {
		return result, fmt.Errorf("la verificación posterior del destino falló; la copia se descarta: %w", err)
	}
	if err := destination.Sync(); err != nil {
		return result, fmt.Errorf("no se pudo sincronizar el archivo exportado: %w", err)
	}
	fileInfo, err := destination.Stat()
	if err != nil || !fileInfo.Mode().IsRegular() || fileInfo.Size() < 0 || uint64(fileInfo.Size()) != copyReport.BytesCopied {
		return result, errors.New("el tamaño del archivo exportado no coincide con el informe de copia")
	}
	if _, err := destination.Seek(0, io.SeekStart); err != nil {
		return result, fmt.Errorf("no se pudo verificar el archivo exportado: %w", err)
	}
	digest := sha256.New()
	readBackBytes, err := io.Copy(digest, destination)
	if err != nil || readBackBytes < 0 || uint64(readBackBytes) != copyReport.BytesCopied ||
		hex.EncodeToString(digest.Sum(nil)) != copyReport.SHA256 {
		return result, errors.New("la verificación SHA-256 de lectura posterior no coincide; el archivo parcial se descarta")
	}
	if err := destination.Close(); err != nil {
		return result, fmt.Errorf("no se pudo cerrar el archivo exportado: %w", err)
	}
	pathInfo, err := os.Stat(absPath)
	if err != nil || !os.SameFile(createdInfo, pathInfo) {
		return result, errors.New("el archivo de destino cambió de identidad durante la exportación")
	}
	removePartial = false
	result.DestinationPath = absPath
	return result, nil
}

func choosePhysicalMetadataBackupPath(title string) (string, error) {
	app := application.Get()
	if app == nil {
		return "", errors.New("el selector nativo de archivos no está disponible")
	}
	return app.Dialog.OpenFile().
		SetTitle(title).
		CanChooseDirectories(false).
		CanChooseFiles(true).
		AddFilter("Respaldos SOPTRAZ", "*.zip").
		PromptForSingleSelection()
}

func choosePhysicalNTFSExportPath(filename string) (string, error) {
	app := application.Get()
	if app == nil {
		return "", errors.New("el selector nativo de archivos no está disponible")
	}
	return app.Dialog.SaveFile().
		SetFilename(filename).
		AddFilter("Archivo exportado", "*.*").
		PromptForSingleSelection()
}

func choosePhysicalNTFSExportDirectory() (string, error) {
	app := application.Get()
	if app == nil {
		return "", errors.New("el selector nativo de carpetas no está disponible")
	}
	return app.Dialog.OpenFile().
		SetTitle("Seleccionar carpeta de exportación SOPTRAZ").
		CanChooseDirectories(true).
		CanChooseFiles(false).
		PromptForSingleSelection()
}

// ScanPhysicalDiskPartitionNTFSUSNJournalByIdentity scans the retained USN
// journal from one freshly resolved physical partition. The native provider
// independently revalidates the same disk identity and partition table.
func (binding *DiskInventoryBinding) ScanPhysicalDiskPartitionNTFSUSNJournalByIdentity(
	stableID string,
	partitionNumber uint32,
	partitionFirstLBA, partitionLastLBA uint64,
	since string,
) (PhysicalNTFSUSNJournalResponse, error) {
	response := PhysicalNTFSUSNJournalResponse{Events: []ntfsread.USNEvent{}}
	if binding == nil {
		return response, ErrBindingNotStarted
	}
	binding.mu.Lock()
	ctx, enumerate, inspect, scan := binding.ctx, binding.enumerate, binding.inspect, binding.scanPhysicalUSN
	if ctx == nil {
		binding.mu.Unlock()
		return response, ErrBindingNotStarted
	}
	if binding.usnCancel != nil {
		binding.mu.Unlock()
		return response, ErrPhysicalNTFSUSNScanAlreadyRunning
	}
	if enumerate == nil || inspect == nil || scan == nil {
		binding.mu.Unlock()
		return response, diskinventory.ErrSourceUnsupported
	}
	scanCtx, cancel := context.WithTimeout(ctx, physicalNTFSJournalTimeout)
	binding.usnCancel = cancel
	binding.mu.Unlock()
	defer func() {
		cancel()
		binding.mu.Lock()
		binding.usnCancel = nil
		binding.mu.Unlock()
	}()

	var sinceTime time.Time
	if strings.TrimSpace(since) != "" {
		parsed, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(since))
		if err != nil {
			return response, errors.New("la fecha inicial de la cronología USN no es válida")
		}
		sinceTime = parsed
	}
	selection, err := resolvePhysicalNTFSPartitionSelection(
		scanCtx, stableID, partitionNumber, partitionFirstLBA, partitionLastLBA, enumerate, inspect,
	)
	if err != nil {
		return response, err
	}
	options := ntfsread.USNScanOptions{
		Since: sinceTime, MaxBytes: physicalNTFSUSNMaxBytes, MaxRecords: physicalNTFSUSNMaxRecords,
	}
	report, err := scan(scanCtx, selection, options, func(event ntfsread.USNEvent) error {
		if uint64(len(response.Events)) >= options.MaxRecords {
			return errors.New("la cronología alcanzó el límite de eventos de Desktop")
		}
		response.Events = append(response.Events, event)
		return nil
	})
	if err != nil {
		return response, err
	}
	response.Report = report
	return response, nil
}

// CancelPhysicalDiskPartitionNTFSUSNJournalScan requests cancellation of the
// current physical USN scan.
func (binding *DiskInventoryBinding) CancelPhysicalDiskPartitionNTFSUSNJournalScan() error {
	if binding == nil {
		return ErrBindingNotStarted
	}
	binding.mu.RLock()
	cancel := binding.usnCancel
	binding.mu.RUnlock()
	if cancel == nil {
		return errors.New("no hay una cronología USN física en ejecución")
	}
	cancel()
	return nil
}

// ScanPhysicalDiskPartitionNTFSLogFileByIdentity reads bounded transaction
// metadata from the selected physical NTFS partition. LSN values are order
// tokens and are not interpreted as wall-clock timestamps.
func (binding *DiskInventoryBinding) ScanPhysicalDiskPartitionNTFSLogFileByIdentity(
	stableID string,
	partitionNumber uint32,
	partitionFirstLBA, partitionLastLBA uint64,
) (PhysicalNTFSLogFileResponse, error) {
	response := PhysicalNTFSLogFileResponse{
		Records: []ntfsread.LogFileEvent{}, Transactions: []ntfsread.LogFileTransaction{},
	}
	if binding == nil {
		return response, ErrBindingNotStarted
	}
	binding.mu.Lock()
	ctx, enumerate, inspect, scan := binding.ctx, binding.enumerate, binding.inspect, binding.scanPhysicalLogFile
	if ctx == nil {
		binding.mu.Unlock()
		return response, ErrBindingNotStarted
	}
	if binding.logFileCancel != nil {
		binding.mu.Unlock()
		return response, ErrPhysicalNTFSLogScanAlreadyRunning
	}
	if enumerate == nil || inspect == nil || scan == nil {
		binding.mu.Unlock()
		return response, diskinventory.ErrSourceUnsupported
	}
	scanCtx, cancel := context.WithTimeout(ctx, physicalNTFSJournalTimeout)
	binding.logFileCancel = cancel
	binding.mu.Unlock()
	defer func() {
		cancel()
		binding.mu.Lock()
		binding.logFileCancel = nil
		binding.mu.Unlock()
	}()

	selection, err := resolvePhysicalNTFSPartitionSelection(
		scanCtx, stableID, partitionNumber, partitionFirstLBA, partitionLastLBA, enumerate, inspect,
	)
	if err != nil {
		return response, err
	}
	options := ntfsread.LogFileScanOptions{
		MaxBytes: physicalNTFSLogMaxBytes, MaxRecords: physicalNTFSLogMaxRecords,
	}
	report, err := scan(
		scanCtx, selection, options,
		func(event ntfsread.LogFileEvent) error {
			if uint64(len(response.Records)) >= options.MaxRecords {
				return errors.New("el registro $LogFile alcanzó el límite de eventos de Desktop")
			}
			response.Records = append(response.Records, event)
			return nil
		},
		func(transaction ntfsread.LogFileTransaction) error {
			if len(response.Transactions) >= 2500 {
				return errors.New("el registro $LogFile alcanzó el límite de transacciones de Desktop")
			}
			response.Transactions = append(response.Transactions, transaction)
			return nil
		},
	)
	if err != nil {
		return response, err
	}
	response.Report = report
	return response, nil
}

// CancelPhysicalDiskPartitionNTFSLogFileScan requests cancellation of the
// current physical NTFS transaction-log scan.
func (binding *DiskInventoryBinding) CancelPhysicalDiskPartitionNTFSLogFileScan() error {
	if binding == nil {
		return ErrBindingNotStarted
	}
	binding.mu.RLock()
	cancel := binding.logFileCancel
	binding.mu.RUnlock()
	if cancel == nil {
		return errors.New("no hay una inspección física de $LogFile en ejecución")
	}
	cancel()
	return nil
}

// ExportPhysicalDiskPartitionNTFSBatchByIdentity exports up to 50 verified
// active NTFS streams into one user-selected local folder. Every file is
// independently created with O_EXCL and verified by size and SHA-256.
// A failed file is removed; earlier complete exports remain as partial results.
func (binding *DiskInventoryBinding) ExportPhysicalDiskPartitionNTFSBatchByIdentity(
	stableID string,
	partitionNumber uint32,
	partitionFirstLBA, partitionLastLBA uint64,
	requests []PhysicalNTFSBatchExportRequest,
) (PhysicalNTFSBatchExportResponse, error) {
	response := PhysicalNTFSBatchExportResponse{
		Status: "rejected", Files: []PhysicalNTFSBatchExportFile{}, FilesRequested: len(requests),
	}
	if binding == nil {
		return response, ErrBindingNotStarted
	}
	if len(requests) == 0 || len(requests) > physicalNTFSBatchExportMaxFiles {
		return response, fmt.Errorf("la exportación por lotes admite entre 1 y %d archivos", physicalNTFSBatchExportMaxFiles)
	}
	var totalBytes uint64
	seen := make(map[ntfsread.FileIdentity]struct{}, len(requests))
	for _, request := range requests {
		identity := ntfsread.FileIdentity{RecordNumber: request.RecordNumber, SequenceNumber: request.SequenceNumber}
		if identity.RecordNumber == 0 || request.ExpectedSize > physicalNTFSExportMaxBytes {
			return response, errors.New("la selección incluye un registro MFT o tamaño no exportable")
		}
		if _, exists := seen[identity]; exists {
			return response, errors.New("la selección contiene identidades MFT duplicadas")
		}
		seen[identity] = struct{}{}
		if request.ExpectedSize > physicalNTFSBatchExportMaxBytes-totalBytes {
			return response, fmt.Errorf("la exportación por lotes supera el límite total de %d GiB", physicalNTFSBatchExportMaxBytes>>30)
		}
		totalBytes += request.ExpectedSize
	}

	binding.mu.Lock()
	ctx, enumerate, inspect := binding.ctx, binding.enumerate, binding.inspect
	verifyDestination, copyStream, chooseDirectory := binding.verifyExportDestination, binding.copyNTFSStream, binding.chooseNTFSExportDirectory
	if ctx == nil {
		binding.mu.Unlock()
		return response, ErrBindingNotStarted
	}
	if binding.exportBusy {
		binding.mu.Unlock()
		return response, errors.New("ya hay una exportación NTFS en ejecución")
	}
	if binding.batchExportBusy {
		binding.mu.Unlock()
		return response, errors.New("ya hay una exportación NTFS por lotes en ejecución")
	}
	if enumerate == nil || inspect == nil || verifyDestination == nil || copyStream == nil || chooseDirectory == nil {
		binding.mu.Unlock()
		return response, diskinventory.ErrSourceUnsupported
	}
	binding.exportBusy = true
	binding.batchExportBusy = true
	binding.mu.Unlock()
	defer func() {
		binding.mu.Lock()
		if binding.batchExportCancel != nil {
			binding.batchExportCancel()
		}
		binding.batchExportCancel = nil
		binding.batchExportBusy = false
		binding.exportBusy = false
		binding.mu.Unlock()
	}()

	destinationDirectory, err := chooseDirectory()
	if err != nil {
		return response, err
	}
	if strings.TrimSpace(destinationDirectory) == "" {
		response.Status = "cancelled"
		return response, nil
	}
	destinationDirectory, err = filepath.Abs(destinationDirectory)
	if err != nil {
		return response, errors.New("la carpeta de destino no tiene una ruta absoluta válida")
	}
	directoryInfo, err := os.Lstat(destinationDirectory)
	if err != nil || !directoryInfo.IsDir() || directoryInfo.Mode()&os.ModeSymlink != 0 {
		return response, errors.New("la carpeta de destino no es un directorio local verificable")
	}
	copyCtx, cancel := context.WithTimeout(ctx, physicalNTFSBatchExportTimeout)
	binding.mu.Lock()
	binding.batchExportCancel = cancel
	binding.mu.Unlock()
	defer cancel()

	selection, err := resolvePhysicalNTFSPartitionSelection(
		copyCtx, stableID, partitionNumber, partitionFirstLBA, partitionLastLBA, enumerate, inspect,
	)
	if err != nil {
		return response, err
	}
	if err := verifyDestination(copyCtx, stableID, destinationDirectory); err != nil {
		return response, err
	}
	response.Status = "completed"
	response.DestinationDirectory = destinationDirectory
	for _, request := range requests {
		identity := ntfsread.FileIdentity{RecordNumber: request.RecordNumber, SequenceNumber: request.SequenceNumber}
		if err := copyCtx.Err(); err != nil {
			response.Status = "partial"
			if len(response.Files) == 0 {
				response.Status = "cancelled"
			}
			response.FailedIdentity = &identity
			response.Error = "La exportación se canceló antes de completar todos los archivos."
			break
		}
		filename := fmt.Sprintf("SOPTRAZ-MFT-%d-%d.bin", identity.RecordNumber, identity.SequenceNumber)
		destinationPath := filepath.Join(destinationDirectory, filename)
		fileResult, exportErr := exportPhysicalNTFSStreamToPath(
			copyCtx, stableID, selection, identity, request.ExpectedSize,
			destinationPath, verifyDestination, copyStream,
		)
		if exportErr != nil {
			response.Status = "partial"
			if len(response.Files) == 0 && (errors.Is(exportErr, context.Canceled) || errors.Is(exportErr, context.DeadlineExceeded)) {
				response.Status = "cancelled"
			}
			response.FailedIdentity = &identity
			response.Error = exportErr.Error()
			break
		}
		response.Files = append(response.Files, PhysicalNTFSBatchExportFile{
			Identity: identity, BytesCopied: fileResult.CopyReport.BytesCopied,
			SHA256: fileResult.CopyReport.SHA256, DestinationPath: fileResult.DestinationPath,
		})
		response.FilesExported++
		response.BytesExported += fileResult.CopyReport.BytesCopied
	}
	return response, nil
}

// CancelPhysicalDiskPartitionNTFSBatchExport requests cancellation. The file
// currently being copied is removed unless it has passed all verifications.
func (binding *DiskInventoryBinding) CancelPhysicalDiskPartitionNTFSBatchExport() error {
	if binding == nil {
		return ErrBindingNotStarted
	}
	binding.mu.RLock()
	cancel, busy := binding.batchExportCancel, binding.batchExportBusy
	binding.mu.RUnlock()
	if !busy {
		return errors.New("no hay una exportación NTFS por lotes en ejecución")
	}
	if cancel == nil {
		return errors.New("la selección de carpeta todavía está abierta; cerrala para cancelar")
	}
	cancel()
	return nil
}

// ListPhysicalDiskPartitionNTFSDirectoryByIdentity reads a bounded page from
// one active directory on a freshly resolved physical NTFS partition.
func (binding *DiskInventoryBinding) ListPhysicalDiskPartitionNTFSDirectoryByIdentity(
	stableID string,
	partitionNumber uint32,
	partitionFirstLBA, partitionLastLBA uint64,
	directoryRecord uint64,
	directorySequence uint16,
	offset uint64,
	limit uint32,
) (PhysicalNTFSDirectoryResponse, error) {
	response := PhysicalNTFSDirectoryResponse{Entries: []ntfsread.Entry{}}
	if directoryRecord == 0 || offset > ntfsread.MaxDirectoryOffset || limit > ntfsread.MaxDirectoryPageLimit {
		return response, ntfsread.ErrDirectoryOptionsInvalid
	}
	if limit == 0 {
		limit = physicalNTFSDirectoryPage
	}
	if binding == nil {
		return response, ErrBindingNotStarted
	}
	binding.mu.Lock()
	ctx, enumerate, inspect, scan := binding.ctx, binding.enumerate, binding.inspect, binding.scanPhysicalDirectory
	if ctx == nil {
		binding.mu.Unlock()
		return response, ErrBindingNotStarted
	}
	if binding.directoryCancel != nil {
		binding.mu.Unlock()
		return response, errors.New("ya hay una consulta de directorio NTFS en ejecución")
	}
	if enumerate == nil || inspect == nil || scan == nil {
		binding.mu.Unlock()
		return response, diskinventory.ErrSourceUnsupported
	}
	scanCtx, cancel := context.WithTimeout(ctx, physicalNTFSDirectoryTimeout)
	binding.directoryCancel = cancel
	binding.mu.Unlock()
	defer func() {
		cancel()
		binding.mu.Lock()
		binding.directoryCancel = nil
		binding.mu.Unlock()
	}()

	selection, err := resolvePhysicalNTFSPartitionSelection(
		scanCtx, stableID, partitionNumber, partitionFirstLBA, partitionLastLBA, enumerate, inspect,
	)
	if err != nil {
		return response, err
	}
	options := ntfsread.DirectoryScanOptions{
		Offset: offset, Limit: limit, MaxVisited: physicalNTFSDirectoryVisits,
	}
	report, err := scan(scanCtx, selection, ntfsread.FileIdentity{
		RecordNumber: directoryRecord, SequenceNumber: directorySequence,
	}, options, func(entry ntfsread.Entry) error {
		if uint64(len(response.Entries)) >= uint64(ntfsread.MaxDirectoryPageLimit) {
			return errors.New("la página del explorador NTFS superó el máximo de entradas de Desktop")
		}
		response.Entries = append(response.Entries, entry)
		return nil
	})
	response.Report = report
	return response, err
}

// CancelPhysicalDiskPartitionNTFSDirectoryScan requests cancellation of the
// current physical NTFS directory page query.
func (binding *DiskInventoryBinding) CancelPhysicalDiskPartitionNTFSDirectoryScan() error {
	if binding == nil {
		return ErrBindingNotStarted
	}
	binding.mu.RLock()
	cancel := binding.directoryCancel
	binding.mu.RUnlock()
	if cancel == nil {
		return errors.New("no hay una consulta de directorio NTFS en ejecución")
	}
	cancel()
	return nil
}
