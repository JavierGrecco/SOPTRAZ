package bindings

import (
	"context"
	"sync"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/bootmap"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/uefiboot"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsoffline"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	uefiBootReportTimeout = 12 * time.Second
	uefiBootMapTimeout    = 45 * time.Second
	efiFileSystemTimeout  = 45 * time.Second
)

// UEFIBootBinding exposes a bounded, read-only firmware boot inventory to Field.
type UEFIBootBinding struct {
	mu        sync.RWMutex
	ctx       context.Context
	source    uefiboot.Source
	enumerate bootmap.DiskEnumerator
	inspect   bootmap.DiskInspector
}

func NewUEFIBootBinding() *UEFIBootBinding {
	return NewUEFIBootBindingWithProviders(
		uefiboot.NewNativeSource(),
		diskinventory.EnumeratePhysicalDisks,
		diskinventory.InspectPhysicalDiskPartitions,
	)
}

func NewUEFIBootBindingWithSource(source uefiboot.Source) *UEFIBootBinding {
	return NewUEFIBootBindingWithProviders(source, nil, nil)
}

func NewUEFIBootBindingWithProviders(
	source uefiboot.Source,
	enumerate bootmap.DiskEnumerator,
	inspect bootmap.DiskInspector,
) *UEFIBootBinding {
	return &UEFIBootBinding{source: source, enumerate: enumerate, inspect: inspect}
}

func (*UEFIBootBinding) ServiceName() string {
	return "SOPTRAZ Field UEFI Boot Inventory"
}

func (binding *UEFIBootBinding) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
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

func (binding *UEFIBootBinding) ServiceShutdown() error {
	if binding == nil {
		return nil
	}
	binding.mu.Lock()
	binding.ctx = nil
	binding.mu.Unlock()
	return nil
}

// GetUEFIBootReport reads only the firmware variables allowlisted by the module.
// Access-denied and partial captures are returned as evidence, not hidden errors.
func (binding *UEFIBootBinding) GetUEFIBootReport() (uefiboot.Report, error) {
	if binding == nil {
		return uefiboot.Report{}, ErrBindingNotStarted
	}
	binding.mu.RLock()
	ctx, source := binding.ctx, binding.source
	binding.mu.RUnlock()
	if ctx == nil {
		return uefiboot.Report{}, ErrBindingNotStarted
	}
	scanCtx, cancel := context.WithTimeout(ctx, uefiBootReportTimeout)
	defer cancel()
	return uefiboot.Collect(scanCtx, source), nil
}

// GetUEFIBootMap links firmware Device Paths to the current read-only
// physical-disk and GPT/MBR inventory. Every disk is revalidated before its
// partition table can contribute evidence.
func (binding *UEFIBootBinding) GetUEFIBootMap() (bootmap.Report, error) {
	if binding == nil {
		return bootmap.Report{}, ErrBindingNotStarted
	}
	binding.mu.RLock()
	ctx, source, enumerate, inspect := binding.ctx, binding.source, binding.enumerate, binding.inspect
	binding.mu.RUnlock()
	if ctx == nil {
		return bootmap.Report{}, ErrBindingNotStarted
	}
	scanCtx, cancel := context.WithTimeout(ctx, uefiBootMapTimeout)
	defer cancel()
	firmware := uefiboot.Collect(scanCtx, source)
	return bootmap.Collect(scanCtx, firmware, enumerate, inspect), nil
}

// InspectEFIFileSystem inspects files on one exactly matched EFI partition.
// Selection is bound to the stable physical-disk fingerprint and the firmware
// partition signature/range. The response must satisfy the strict read-only
// contract before it is returned to the Desktop frontend.
func (binding *UEFIBootBinding) InspectEFIFileSystem(
	diskFingerprint string,
	partitionScheme string,
	partitionNumber uint32,
	partitionFirstLBA uint64,
	partitionLastLBA uint64,
	partitionSignatureSHA256 string,
	paths []string,
) (diskinventory.EFIFileSystemInspection, error) {
	if binding == nil {
		return diskinventory.EFIFileSystemInspection{}, ErrBindingNotStarted
	}
	binding.mu.RLock()
	ctx := binding.ctx
	binding.mu.RUnlock()
	if ctx == nil {
		return diskinventory.EFIFileSystemInspection{}, ErrBindingNotStarted
	}
	scanCtx, cancel := context.WithTimeout(ctx, efiFileSystemTimeout)
	defer cancel()
	report := diskinventory.InspectPhysicalPartitionEFIPaths(scanCtx, diskinventory.EFIFileSystemSelection{
		DiskFingerprint:          diskFingerprint,
		PartitionScheme:          partitionScheme,
		PartitionNumber:          partitionNumber,
		PartitionFirstLBA:        partitionFirstLBA,
		PartitionLastLBA:         partitionLastLBA,
		PartitionSignatureSHA256: partitionSignatureSHA256,
	}, paths)
	if err := diskinventory.ValidateEFIFileSystemInspectionReport(report); err != nil {
		return diskinventory.EFIFileSystemInspection{}, err
	}
	return report, nil
}

 
// CorrelateBCDBootPartitions compares the validated BCD Device and OSDevice
// references with a fresh read-only inspection of all visible physical disks.
func (binding *UEFIBootBinding) CorrelateBCDBootPartitions(
	configuration windowsoffline.BCDBootConfigurationReport,
) (bootmap.BCDBootPartitionMapReport, error) {
	if binding == nil {
		return bootmap.BCDBootPartitionMapReport{}, ErrBindingNotStarted
	}
	binding.mu.RLock()
	ctx, enumerate, inspect := binding.ctx, binding.enumerate, binding.inspect
	binding.mu.RUnlock()
	if ctx == nil {
		return bootmap.BCDBootPartitionMapReport{}, ErrBindingNotStarted
	}
	scanCtx, cancel := context.WithTimeout(ctx, uefiBootMapTimeout)
	defer cancel()
	report := bootmap.CorrelateBCDBootConfiguration(scanCtx, &configuration, enumerate, inspect)
	if err := bootmap.ValidateBCDBootPartitionMapReport(report); err != nil {
		return bootmap.BCDBootPartitionMapReport{}, err
	}
	return report, nil
}
