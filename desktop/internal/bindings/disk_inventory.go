package bindings

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/ntfsread"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	physicalDiskInventoryTimeout  = 20 * time.Second
	physicalNTFSInspectionTimeout = 2 * time.Minute
	physicalNTFSPreviewEntries    = 200
	physicalNTFSPreviewIndexes    = 200
)

// DiskInventoryBinding exposes bounded physical-disk discovery and
// read-only partition inspection to the Field desktop application.
type DiskInventoryBinding struct {
	mu          sync.RWMutex
	ctx         context.Context
	enumerate   func(context.Context) (diskinventory.PhysicalDiskEnumeration, error)
	inspect     func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error)
	inspectNTFS func(context.Context, diskinventory.NTFSPartitionSelection, ntfsread.ScanOptions, diskinventory.NTFSInspectionEmitter, diskinventory.NTFSIndexInspectionEmitter) (diskinventory.NTFSPartitionInspection, error)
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
	binding.ctx = nil
	binding.mu.Unlock()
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
	enumeration, err := enumerate(scanCtx)
	if err != nil {
		return preview, err
	}
	candidate, err := diskinventory.SelectPhysicalDiskCandidate(enumeration, stableID)
	if err != nil {
		return preview, err
	}
	inventory, err := inspect(scanCtx, candidate.DiskNumber)
	if err != nil {
		return preview, err
	}
	if !diskinventory.DiskSelectionMatchesInventory(candidate, inventory) ||
		inventory.CollectionStatus != diskinventory.CollectionOK ||
		!inventory.IdentityVerified || !inventory.PhysicalBusSupported ||
		inventory.PartitionTable.Status != diskinventory.PartitionTableValid ||
		!inventory.ReadOnlyHandle || inventory.MutationsApplied {
		return preview, diskinventory.ErrPhysicalDiskEnumerationIncomplete
	}

	var selected *diskinventory.PartitionTableEntry
	for index := range inventory.PartitionTable.Partitions {
		partition := &inventory.PartitionTable.Partitions[index]
		if partition.Number == partitionNumber && partition.FirstLBA == partitionFirstLBA &&
			partition.LastLBA == partitionLastLBA {
			if selected != nil {
				return preview, diskinventory.ErrInvalidPartitionTable
			}
			selected = partition
		}
	}
	if selected == nil {
		return preview, diskinventory.ErrEFIFileSystemPartitionMismatch
	}
	partitionSignature, err := diskinventory.PartitionSignatureSHA256(inventory.PartitionTable, *selected)
	if err != nil {
		return preview, err
	}
	selection := diskinventory.NTFSPartitionSelection{
		DiskFingerprint:          stableID,
		PartitionScheme:          inventory.PartitionTable.Scheme,
		PartitionNumber:          selected.Number,
		PartitionFirstLBA:        selected.FirstLBA,
		PartitionLastLBA:         selected.LastLBA,
		PartitionSignatureSHA256: partitionSignature,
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
