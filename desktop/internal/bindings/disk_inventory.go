package bindings

import (
	"context"
	"sync"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const physicalDiskInventoryTimeout = 20 * time.Second

// DiskInventoryBinding exposes bounded physical-disk discovery and
// read-only partition inspection to the Field desktop application.
type DiskInventoryBinding struct {
	mu        sync.RWMutex
	ctx       context.Context
	enumerate func(context.Context) (diskinventory.PhysicalDiskEnumeration, error)
	inspect   func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error)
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
	return &DiskInventoryBinding{enumerate: enumerate, inspect: inspect}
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
