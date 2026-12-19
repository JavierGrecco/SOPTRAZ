//go:build windows

package diskinventory

import (
	"context"
	"errors"
	"fmt"
	"io"
	"runtime"
	"time"

	"golang.org/x/sys/windows"
)

const windowsStorageAccessAlignmentProperty uint32 = 6 // StorageAccessAlignmentProperty.

// WindowsDiskPartitionInventory is a read-only snapshot of one Windows disk.
// Its shared handle does not prove exclusivity or prevent concurrent writers.
type WindowsDiskPartitionInventory struct {
	Device                  PhysicalDevice `json:"device"`
	BusType                 uint32         `json:"bus_type"`
	LogicalSectorSizeBytes  uint32         `json:"logical_sector_size_bytes"`
	PhysicalSectorSizeBytes uint32         `json:"physical_sector_size_bytes"`
	DiskSizeBytes           uint64         `json:"disk_size_bytes"`
	PartitionTable          PartitionTable `json:"partition_table"`
	CollectionStatus        string         `json:"collection_status"`
	IdentityVerified        bool           `json:"identity_verified"`
	PhysicalBusSupported    bool           `json:"physical_bus_supported"`
	ReadOnlyHandle          bool           `json:"read_only_handle"`
	ExclusiveAccessProven   bool           `json:"exclusive_access_proven"`
	MutationsApplied        bool           `json:"mutations_applied"`
	Findings                []Finding      `json:"findings"`
}

// InspectWindowsPhysicalDiskPartitions reads only MBR/GPT metadata from a
// PhysicalDriveN opened with GENERIC_READ and shared access. It never mounts,
// executes an external tool, or writes to the device.
func InspectWindowsPhysicalDiskPartitions(ctx context.Context, diskNumber uint32) (WindowsDiskPartitionInventory, error) {
	if diskNumber > 4095 {
		return WindowsDiskPartitionInventory{}, ErrInvalidInput
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return WindowsDiskPartitionInventory{}, err
	}

	path := fmt.Sprintf("\\\\.\\PhysicalDrive%d", diskNumber)
	handle, err := openWindowsReadOnlyQueryHandle(path)
	if err != nil {
		return WindowsDiskPartitionInventory{}, err
	}
	defer windows.CloseHandle(handle)

	capacity, err := queryWindowsDiskLength(ctx, handle)
	if err != nil {
		return WindowsDiskPartitionInventory{}, err
	}
	descriptorData, err := queryWindowsStorageProperty(ctx, handle, windowsStorageDeviceProperty)
	if err != nil {
		return WindowsDiskPartitionInventory{}, err
	}
	descriptor, err := parseWindowsStorageDeviceDescriptor(descriptorData)
	if err != nil {
		return WindowsDiskPartitionInventory{}, err
	}
	stableID, identitySource, identityOK, err := windowsIdentityFingerprint(ctx, handle, descriptor)
	if err != nil {
		return WindowsDiskPartitionInventory{}, err
	}
	if !identityOK {
		identitySource = "unknown"
	}

	alignmentData, err := queryWindowsStorageProperty(ctx, handle, windowsStorageAccessAlignmentProperty)
	if err != nil {
		return WindowsDiskPartitionInventory{}, fmt.Errorf("query storage access alignment: %w", err)
	}
	logicalSector, physicalSector, err := parseWindowsStorageAccessAlignment(alignmentData)
	if err != nil {
		return WindowsDiskPartitionInventory{}, err
	}

	table, err := ParsePartitionTable(windowsPhysicalDiskReaderAt{ctx: ctx, handle: handle, size: capacity}, logicalSector, capacity)
	if err != nil {
		return WindowsDiskPartitionInventory{}, err
	}
	busSupported := windowsPhysicalBusSupported(descriptor.BusType, identitySource)
	result := WindowsDiskPartitionInventory{
		Device: PhysicalDevice{
			Name:             fmt.Sprintf("PhysicalDrive%d", diskNumber),
			DeviceInstanceID: fmt.Sprintf("windows:physicaldrive:%d", diskNumber),
			StableID:         stableID,
			IdentitySource:   identitySource,
			CapacityBytes:    capacity,
		},
		BusType: descriptor.BusType, LogicalSectorSizeBytes: logicalSector,
		PhysicalSectorSizeBytes: physicalSector, DiskSizeBytes: capacity,
		PartitionTable: table, CollectionStatus: CollectionOK,
		IdentityVerified: identityOK, PhysicalBusSupported: busSupported,
		ReadOnlyHandle: true, ExclusiveAccessProven: false,
		MutationsApplied: false, Findings: []Finding{},
	}
	if !identityOK || !busSupported || table.Status != PartitionTableValid {
		result.CollectionStatus = CollectionPartial
		result.Findings = append(result.Findings, Finding{
			Code: "windows_partition_inventory_not_actionable", Severity: "blocker",
			Message: "La tabla se conserva como evidencia, pero identidad, bus o integridad no permiten planificar ni ejecutar cambios.",
		})
	}
	result.Findings = append(result.Findings, table.Findings...)
	result.Findings = append(result.Findings, Finding{
		Code: "windows_read_only_shared_handle_not_exclusive", Severity: "warning",
		Message: "El acceso GENERIC_READ impide que SOPTRAZ escriba mediante este handle, pero la compartición no demuestra exclusividad ni impide escrituras de otros procesos.",
	})
	return result, nil
}

type windowsPhysicalDiskReaderAt struct {
	ctx    context.Context
	handle windows.Handle
	size   uint64
}

func (reader windowsPhysicalDiskReaderAt) ReadAt(buffer []byte, offset int64) (int, error) {
	if offset < 0 || uint64(offset) > reader.size || uint64(len(buffer)) > reader.size-uint64(offset) ||
		uint64(len(buffer)) > uint64(^uint32(0)) {
		return 0, io.ErrUnexpectedEOF
	}
	if len(buffer) == 0 {
		return 0, nil
	}
	ctx := reader.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, windowsIOCTLDefaultTimeout)
		defer cancel()
	}

	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(event)
	overlapped := windows.Overlapped{HEvent: event}
	overlapped.Offset = uint32(uint64(offset))
	overlapped.OffsetHigh = uint32(uint64(offset) >> 32)
	var completed uint32
	err = windows.ReadFile(reader.handle, buffer, &completed, &overlapped)
	runtime.KeepAlive(buffer)
	runtime.KeepAlive(&overlapped)
	if err == nil {
		if int(completed) != len(buffer) {
			return int(completed), io.EOF
		}
		return int(completed), nil
	}
	if !errors.Is(err, windows.ERROR_IO_PENDING) {
		return int(completed), err
	}

	retire := func() {
		// Cancellation is only a request. Do not release kernel-owned memory
		// until GetOverlappedResult reports terminal completion.
		_ = windows.CancelIoEx(reader.handle, &overlapped)
		for {
			var ignored uint32
			if !errors.Is(windows.GetOverlappedResult(reader.handle, &overlapped, &ignored, true), windows.ERROR_IO_INCOMPLETE) {
				return
			}
		}
	}
	for {
		select {
		case <-ctx.Done():
			retire()
			return 0, ctx.Err()
		default:
		}
		wait, waitErr := windows.WaitForSingleObject(event, uint32(windowsIOCTLPollInterval/time.Millisecond))
		if waitErr != nil {
			retire()
			return 0, waitErr
		}
		switch wait {
		case windows.WAIT_OBJECT_0:
			err = windows.GetOverlappedResult(reader.handle, &overlapped, &completed, false)
			if errors.Is(err, windows.ERROR_IO_INCOMPLETE) {
				continue
			}
			if err != nil {
				return int(completed), err
			}
			if int(completed) != len(buffer) {
				return int(completed), io.EOF
			}
			return int(completed), nil
		case uint32(windows.WAIT_TIMEOUT):
			continue
		default:
			retire()
			return 0, fmt.Errorf("unexpected disk read wait result: %d", wait)
		}
	}
}
