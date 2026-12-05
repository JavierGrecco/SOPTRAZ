//go:build windows

package diskinventory

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/sys/windows"
)

const (
	windowsIOCTLVolumeGetDiskExtents uint32 = 0x00560000
	windowsIOCTLDiskGetLengthInfo    uint32 = 0x0007405C
	windowsIOCTLStorageQueryProperty uint32 = 0x002D1400

	windowsStorageDeviceProperty   uint32 = 0
	windowsStorageDeviceIDProperty uint32 = 2

	windowsStorageBusUnknown     uint32 = 0
	windowsStorageBusSCSI        uint32 = 1
	windowsStorageBusATAPI       uint32 = 2
	windowsStorageBusATA         uint32 = 3
	windowsStorageBusFibre       uint32 = 6
	windowsStorageBusUSB         uint32 = 7
	windowsStorageBusRAID        uint32 = 8
	windowsStorageBusiSCSI       uint32 = 9
	windowsStorageBusSAS         uint32 = 10
	windowsStorageBusSATA        uint32 = 11
	windowsStorageBusVirtual     uint32 = 14
	windowsStorageBusFileVirtual uint32 = 15
	windowsStorageBusSpaces      uint32 = 16
	windowsStorageBusNVMe        uint32 = 17

	windowsStorageCodeSetBinary uint32 = 1
	windowsStorageCodeSetASCII  uint32 = 2
	windowsStorageCodeSetUTF8   uint32 = 3

	windowsStorageIDTypeEUI64         uint32 = 2
	windowsStorageIDTypeSCSIName      uint32 = 8
	windowsStorageIDAssociationDevice uint32 = 0

	windowsVolumeHeaderSize = 8
	windowsDiskExtentSize   = 24
	windowsMaxDiskExtents   = 128
	windowsMaxVolumes       = 1024
	windowsMaxPhysicalDisks = 256
	windowsMaxStorageBytes  = 64 << 10
	windowsMaxVolumeChars   = 32 << 10
)

const (
	windowsIOCTLDefaultTimeout = 5 * time.Second
	windowsIOCTLPollInterval   = 50 * time.Millisecond
)

type windowsSource struct{}

type windowsDiskExtent struct {
	DiskNumber     uint32
	StartingOffset uint64
	ExtentLength   uint64
}

type windowsStorageDescriptor struct {
	Vendor  string
	Product string
	Serial  string
	BusType uint32
}

type windowsStorageIdentity struct {
	Kind  string
	Value string
}

type windowsPhysicalObservation struct {
	Device       PhysicalDevice
	BusType      uint32
	BusSupported bool
	IdentityOK   bool
}

func NewNativeSource() Source { return windowsSource{} }

func (windowsSource) Inspect(ctx context.Context, sourcePath, destinationPath string) (Snapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if !filepath.IsAbs(sourcePath) || !filepath.IsAbs(destinationPath) {
		return Snapshot{}, ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}

	sourceDiskNumber, ok := parseWindowsPhysicalDrivePath(sourcePath)
	if !ok {
		return Snapshot{}, ErrNotBlockDevice
	}
	destinationRoot, destinationGUID, driveType, err := resolveWindowsDestination(destinationPath)
	if err != nil {
		return Snapshot{}, err
	}

	snapshot := Snapshot{
		CollectionStatus: CollectionPartial,
		Source: SourceDevice{
			Name:          fmt.Sprintf("PhysicalDrive%d", sourceDiskNumber),
			PhysicalMedia: []PhysicalDevice{},
		},
		Destination: DestinationVolume{
			PhysicalMedia: []PhysicalDevice{},
		},
		TopologyComplete:        true,
		SourceWholePhysicalDisk: false,
		DestinationLocalBlockFS: false,
		SourceUseCheckComplete:  false,
		Findings:                []Finding{},
	}

	cache := make(map[uint32]windowsPhysicalObservation)
	sourceObservation, sourceErr := inspectWindowsPhysicalDisk(ctx, sourceDiskNumber)
	if sourceErr != nil {
		markWindowsInventoryPartial(&snapshot, "windows_source_disk_unresolved",
			"No se pudo consultar el disco de origen mediante las APIs nativas de almacenamiento.")
	} else {
		cache[sourceDiskNumber] = sourceObservation
		snapshot.Source.CapacityBytes = sourceObservation.Device.CapacityBytes
		snapshot.Source.PhysicalMedia = append(snapshot.Source.PhysicalMedia, sourceObservation.Device)
		snapshot.SourceWholePhysicalDisk = sourceObservation.Device.CapacityBytes > 0 && sourceObservation.BusSupported
		if !sourceObservation.BusSupported {
			markWindowsInventoryPartial(&snapshot, "windows_source_bus_unsupported",
				"El bus del origen es desconocido, virtual, RAID, SAN o no está dentro del conjunto de transporte físico revisado.")
		}
		if !sourceObservation.IdentityOK {
			markWindowsInventoryPartial(&snapshot, "windows_source_identity_unavailable",
				"No se obtuvo una identidad física estable y pseudonimizable para el disco de origen.")
		}
	}

	volumes, enumerationComplete, err := enumerateWindowsVolumes(ctx)
	if err != nil {
		markWindowsInventoryPartial(&snapshot, "windows_volume_enumeration_failed",
			"No se pudo enumerar de forma completa la lista de volúmenes GUID de Windows.")
		return snapshot, nil
	}
	if !enumerationComplete {
		markWindowsInventoryPartial(&snapshot, "windows_volume_enumeration_incomplete",
			"La enumeración de volúmenes alcanzó su límite o terminó con un error; el conjunto de volúmenes puede estar incompleto.")
	}

	destinationFound := false
	destinationMountsKnown := false
	destinationDiskNumbers := make(map[uint32]struct{})
	for _, volumeGUID := range volumes {
		if err := ctx.Err(); err != nil {
			markWindowsInventoryPartial(&snapshot, "windows_inventory_interrupted",
				"La captura se interrumpió antes de inspeccionar todos los volúmenes.")
			return snapshot, nil
		}

		extents, extentErr := queryWindowsVolumeExtents(ctx, volumeGUID)
		if extentErr != nil {
			markWindowsInventoryPartial(&snapshot, "windows_volume_extents_unresolved",
				"Al menos un volumen no permitió recuperar todas sus extensiones físicas; no se acepta una lista truncada.")
			continue
		}
		mountPaths, mountErr := windowsVolumeMountPaths(volumeGUID)
		if mountErr != nil {
			markWindowsInventoryPartial(&snapshot, "windows_volume_mount_paths_unresolved",
				"Al menos un volumen no permitió comprobar todos sus puntos de montaje.")
			continue
		}

		isDestination := strings.EqualFold(volumeGUID, destinationGUID)
		if isDestination {
			destinationFound = true
			destinationMountsKnown = true
			filesystem, readOnly, infoErr := inspectWindowsVolumeInfo(destinationRoot)
			if infoErr != nil {
				markWindowsInventoryPartial(&snapshot, "windows_destination_filesystem_unavailable",
					"No se pudo leer de forma fiable el sistema de archivos ni el estado read-only del volumen destino.")
			} else {
				snapshot.Destination.Filesystem = filesystem
				snapshot.Destination.ReadOnly = readOnly
				snapshot.Destination.ReadOnlyKnown = true
			}
		}

		for _, extent := range extents {
			if err := ctx.Err(); err != nil {
				markWindowsInventoryPartial(&snapshot, "windows_inventory_interrupted",
					"La captura se interrumpió mientras resolvía los discos físicos de los volúmenes.")
				return snapshot, nil
			}
			observation, found := cache[extent.DiskNumber]
			if !found {
				var queryErr error
				observation, queryErr = inspectWindowsPhysicalDisk(ctx, extent.DiskNumber)
				if queryErr != nil {
					markWindowsInventoryPartial(&snapshot, "windows_physical_disk_unresolved",
						"No se pudo consultar uno de los discos físicos que respalda un volumen enumerado.")
					continue
				}
				cache[extent.DiskNumber] = observation
			}
			if extent.StartingOffset > observation.Device.CapacityBytes ||
				extent.ExtentLength > observation.Device.CapacityBytes-extent.StartingOffset {
				markWindowsInventoryPartial(&snapshot, "windows_extent_out_of_bounds",
					"Una extensión del volumen excede la capacidad informada por el disco físico correspondiente.")
				continue
			}
			if !observation.BusSupported {
				markWindowsInventoryPartial(&snapshot, "windows_physical_bus_unsupported",
					"Un volumen depende de un bus RAID, Storage Spaces, SAN, virtual o no reconocido; no se infiere el backing físico.")
			}
			if !observation.IdentityOK {
				markWindowsInventoryPartial(&snapshot, "windows_physical_identity_unavailable",
					"Un disco físico del árbol de volúmenes no tiene identificador de hardware aceptable.")
			}

			if extent.DiskNumber == sourceDiskNumber && len(mountPaths) > 0 {
				snapshot.SourceMounted = true
			}
			if isDestination {
				if _, exists := destinationDiskNumbers[extent.DiskNumber]; !exists {
					destinationDiskNumbers[extent.DiskNumber] = struct{}{}
					snapshot.Destination.PhysicalMedia = append(snapshot.Destination.PhysicalMedia, observation.Device)
				}
			}
		}
	}

	if !destinationFound || !destinationMountsKnown {
		markWindowsInventoryPartial(&snapshot, "windows_destination_volume_unresolved",
			"No se pudo asociar inequívocamente el directorio destino a un volumen GUID con extents completos.")
	}
	if len(snapshot.Destination.PhysicalMedia) == 0 {
		markWindowsInventoryPartial(&snapshot, "windows_destination_physical_media_missing",
			"No se resolvió ningún medio físico para el volumen de destino.")
	}

	filesystem := strings.ToLower(strings.TrimSpace(snapshot.Destination.Filesystem))
	localDrive := driveType == windows.DRIVE_FIXED || driveType == windows.DRIVE_REMOVABLE
	supportedFilesystem := filesystem == "ntfs" || filesystem == "refs" ||
		filesystem == "exfat" || filesystem == "fat" || filesystem == "fat32"
	allDestinationBusesSupported := len(snapshot.Destination.PhysicalMedia) > 0
	for _, device := range snapshot.Destination.PhysicalMedia {
		identity := cacheDeviceIdentity(cache, device.DeviceInstanceID)
		if !identity {
			allDestinationBusesSupported = false
		}
	}
	snapshot.DestinationLocalBlockFS = destinationFound && destinationMountsKnown &&
		localDrive && supportedFilesystem && allDestinationBusesSupported

	// Volume extents reveal mounted volume-to-disk relationships, not every
	// open handle, hidden namespace, filter driver or concurrent writer.
	// Keep this gate unknown even when every enumerated volume was resolved.
	snapshot.SourceUseCheckComplete = false
	snapshot.SourceBusy = false
	snapshot.CollectionStatus = CollectionPartial
	snapshot.TopologyComplete = snapshot.TopologyComplete && enumerationComplete &&
		destinationFound && destinationMountsKnown &&
		sourceErr == nil && sourceObservation.BusSupported && sourceObservation.IdentityOK
	snapshot.Findings = append(snapshot.Findings, Finding{
		Code: "windows_source_use_state_unverifiable", Severity: "blocker",
		Message: "Windows permitió enumerar volúmenes y extents, pero esta captura no demuestra ausencia de handles abiertos, escritores concurrentes, namespaces ocultos o filtros de almacenamiento.",
	})
	if snapshot.SourceMounted {
		snapshot.Findings = append(snapshot.Findings, Finding{
			Code: "windows_source_mounted", Severity: "blocker",
			Message: "Se observó al menos un volumen montado que tiene extensiones en el disco de origen.",
		})
	}
	if driveType != windows.DRIVE_FIXED && driveType != windows.DRIVE_REMOVABLE {
		snapshot.Findings = append(snapshot.Findings, Finding{
			Code: "windows_destination_not_local", Severity: "blocker",
			Message: "El destino no está en un volumen local fijo o removible compatible.",
		})
	}
	if !supportedFilesystem {
		snapshot.Findings = append(snapshot.Findings, Finding{
			Code: "windows_destination_filesystem_unsupported", Severity: "blocker",
			Message: "El sistema de archivos de destino no está dentro de la allowlist validada.",
		})
	}
	return snapshot, nil
}

func cacheDeviceIdentity(cache map[uint32]windowsPhysicalObservation, instanceID string) bool {
	for _, observation := range cache {
		if observation.Device.DeviceInstanceID == instanceID {
			return observation.IdentityOK && observation.BusSupported
		}
	}
	return false
}

func markWindowsInventoryPartial(snapshot *Snapshot, code, message string) {
	snapshot.CollectionStatus = CollectionPartial
	snapshot.TopologyComplete = false
	snapshot.Findings = append(snapshot.Findings, Finding{Code: code, Severity: "blocker", Message: message})
}

func parseWindowsPhysicalDrivePath(path string) (uint32, bool) {
	const prefix = "\\\\.\\PHYSICALDRIVE"
	upper := strings.ToUpper(path)
	if !strings.HasPrefix(upper, prefix) {
		return 0, false
	}
	number := strings.TrimPrefix(upper, prefix)
	if number == "" {
		return 0, false
	}
	for _, digit := range number {
		if digit < '0' || digit > '9' {
			return 0, false
		}
	}
	value, err := strconv.ParseUint(number, 10, 32)
	if err != nil || value > 4095 {
		return 0, false
	}
	return uint32(value), true
}

func resolveWindowsDestination(path string) (volumeRoot, volumeGUID string, driveType uint32, err error) {
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", "", windows.DRIVE_UNKNOWN, ErrInvalidInput
	}
	pathChars, err := windows.UTF16FromString(path)
	if err != nil {
		return "", "", windows.DRIVE_UNKNOWN, ErrInvalidInput
	}
	attributes, attrErr := windows.GetFileAttributes(&pathChars[0])
	runtime.KeepAlive(pathChars)
	if attrErr != nil || attributes&0x00000400 != 0 { // FILE_ATTRIBUTE_REPARSE_POINT
		return "", "", windows.DRIVE_UNKNOWN, ErrInvalidInput
	}

	rootBuffer := make([]uint16, 1024)
	rootErr := windows.GetVolumePathName(&pathChars[0], &rootBuffer[0], uint32(len(rootBuffer)))
	runtime.KeepAlive(pathChars)
	if rootErr != nil {
		return "", "", windows.DRIVE_UNKNOWN, ErrInvalidInput
	}
	volumeRoot = windows.UTF16ToString(rootBuffer)
	if volumeRoot == "" || !strings.HasSuffix(volumeRoot, "\\") {
		return "", "", windows.DRIVE_UNKNOWN, ErrInvalidInput
	}
	rootChars, err := windows.UTF16FromString(volumeRoot)
	if err != nil {
		return "", "", windows.DRIVE_UNKNOWN, ErrInvalidInput
	}
	guidBuffer := make([]uint16, 1024)
	if err := windows.GetVolumeNameForVolumeMountPoint(&rootChars[0], &guidBuffer[0], uint32(len(guidBuffer))); err != nil {
		runtime.KeepAlive(rootChars)
		return "", "", windows.DRIVE_UNKNOWN, ErrInvalidInput
	}
	runtime.KeepAlive(rootChars)
	volumeGUID = windows.UTF16ToString(guidBuffer)
	if !validWindowsVolumeGUIDPath(volumeGUID) {
		return "", "", windows.DRIVE_UNKNOWN, ErrInvalidInput
	}
	driveType = windows.GetDriveType(&rootChars[0])
	runtime.KeepAlive(rootChars)
	return volumeRoot, volumeGUID, driveType, nil
}

func validWindowsVolumeGUIDPath(path string) bool {
	const prefix = "\\\\?\\VOLUME{"
	upper := strings.ToUpper(path)
	if !strings.HasPrefix(upper, prefix) || !strings.HasSuffix(upper, "}\\") {
		return false
	}
	value := upper[len(prefix) : len(upper)-2]
	if len(value) != 36 {
		return false
	}
	for index, character := range value {
		switch index {
		case 8, 13, 18, 23:
			if character != '-' {
				return false
			}
		default:
			if !(character >= '0' && character <= '9') && !(character >= 'A' && character <= 'F') {
				return false
			}
		}
	}
	return true
}

func enumerateWindowsVolumes(ctx context.Context) ([]string, bool, error) {
	buffer := make([]uint16, 1024)
	handle, err := windows.FindFirstVolume(&buffer[0], uint32(len(buffer)))
	runtime.KeepAlive(buffer)
	if err != nil {
		return nil, false, err
	}
	defer windows.FindVolumeClose(handle)

	volumes := make([]string, 0, 32)
	for count := 0; count < windowsMaxVolumes; count++ {
		if err := ctx.Err(); err != nil {
			return volumes, false, err
		}
		name := windows.UTF16ToString(buffer)
		if !validWindowsVolumeGUIDPath(name) {
			return volumes, false, errors.New("volume GUID path malformed")
		}
		volumes = append(volumes, name)
		for index := range buffer {
			buffer[index] = 0
		}
		err := windows.FindNextVolume(handle, &buffer[0], uint32(len(buffer)))
		runtime.KeepAlive(buffer)
		if errors.Is(err, windows.ERROR_NO_MORE_FILES) {
			return volumes, true, nil
		}
		if err != nil {
			return volumes, false, err
		}
	}
	return volumes, false, nil
}

func windowsVolumeMountPaths(volumeGUID string) ([]string, error) {
	input, err := windows.UTF16FromString(volumeGUID)
	if err != nil {
		return nil, err
	}
	capacity := 4096
	for attempt := 0; attempt < 2; attempt++ {
		if capacity < 2 || capacity > windowsMaxVolumeChars {
			return nil, errors.New("volume mount path buffer exceeded")
		}
		buffer := make([]uint16, capacity)
		var returned uint32
		err := windows.GetVolumePathNamesForVolumeName(&input[0], &buffer[0], uint32(len(buffer)), &returned)
		runtime.KeepAlive(input)
		runtime.KeepAlive(buffer)
		if err == nil {
			if returned == 0 {
				return []string{}, nil
			}
			if returned > uint32(len(buffer)) {
				return nil, errors.New("volume mount path result length exceeds buffer")
			}
			return parseWindowsMultiString(buffer, int(returned))
		}
		if !errors.Is(err, windows.ERROR_MORE_DATA) || attempt != 0 ||
			returned <= uint32(capacity) || returned > windowsMaxVolumeChars {
			return nil, err
		}
		capacity = int(returned)
	}
	return nil, errors.New("volume mount path retry exhausted")
}

func parseWindowsMultiString(buffer []uint16, used int) ([]string, error) {
	if used < 2 || used > len(buffer) || buffer[used-1] != 0 || buffer[used-2] != 0 {
		return nil, errors.New("invalid UTF-16 MULTI_SZ boundary")
	}
	values := make([]string, 0, 4)
	for index := 0; index < used-1; {
		if buffer[index] == 0 {
			if index != used-2 {
				return nil, errors.New("unexpected empty element in MULTI_SZ")
			}
			break
		}
		end := index
		for end < used && buffer[end] != 0 {
			end++
		}
		if end >= used {
			return nil, errors.New("unterminated MULTI_SZ element")
		}
		value := windows.UTF16ToString(buffer[index:end])
		if value == "" {
			return nil, errors.New("empty MULTI_SZ value")
		}
		values = append(values, value)
		index = end + 1
	}
	return values, nil
}

func openWindowsReadOnlyQueryHandle(path string) (windows.Handle, error) {
	encoded, err := windows.UTF16FromString(path)
	if err != nil {
		return windows.InvalidHandle, err
	}
	handle, err := windows.CreateFile(
		&encoded[0],
		windows.GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_OVERLAPPED,
		0,
	)
	runtime.KeepAlive(encoded)
	if err != nil {
		return windows.InvalidHandle, err
	}
	return handle, nil
}

func windowsDeviceIOControl(ctx context.Context, handle windows.Handle, code uint32, input, output []byte) (uint32, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if len(output) == 0 {
		return 0, errors.New("empty DeviceIoControl output buffer")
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

	var inputPointer *byte
	if len(input) > 0 {
		inputPointer = &input[0]
	}
	overlapped := windows.Overlapped{HEvent: event}
	defer func() {
		runtime.KeepAlive(input)
		runtime.KeepAlive(output)
		runtime.KeepAlive(&overlapped)
	}()

	var returned uint32
	err = windows.DeviceIoControl(
		handle, code, inputPointer, uint32(len(input)),
		&output[0], uint32(len(output)), &returned, &overlapped,
	)
	if err == nil {
		return returned, nil
	}
	if !errors.Is(err, windows.ERROR_IO_PENDING) {
		return returned, err
	}

	drainPending := func() error {
		// CancelIoEx only requests cancellation. GetOverlappedResult(wait=true)
		// is the completion barrier: keep OVERLAPPED, buffers and the event
		// alive until the driver reports a terminal I/O status.
		//
		// A driver/filter that does not honor cancellation can make this wait
		// exceed ctx's deadline. Returning earlier would release memory that
		// the kernel may still reference, so safety takes precedence.
		_ = windows.CancelIoEx(handle, &overlapped)
		for {
			var completed uint32
			err := windows.GetOverlappedResult(handle, &overlapped, &completed, true)
			if errors.Is(err, windows.ERROR_IO_INCOMPLETE) {
				continue
			}
			// A terminal I/O error (including ERROR_OPERATION_ABORTED) still
			// means the request has completed and its buffers may be released.
			return nil
		}
	}

	for {
		select {
		case <-ctx.Done():
			if drainErr := drainPending(); drainErr != nil {
				return 0, fmt.Errorf("%w; failed to retire pending DeviceIoControl: %v", ctx.Err(), drainErr)
			}
			return 0, ctx.Err()
		default:
		}

		waitResult, waitErr := windows.WaitForSingleObject(event, uint32(windowsIOCTLPollInterval/time.Millisecond))
		if waitErr != nil {
			if drainErr := drainPending(); drainErr != nil {
				return 0, fmt.Errorf("wait for DeviceIoControl: %v; failed to retire request: %w", waitErr, drainErr)
			}
			return 0, waitErr
		}
		switch waitResult {
		case windows.WAIT_OBJECT_0:
			err = windows.GetOverlappedResult(handle, &overlapped, &returned, false)
			return returned, err
		case uint32(windows.WAIT_TIMEOUT):
			continue
		default:
			if drainErr := drainPending(); drainErr != nil {
				return 0, fmt.Errorf("unexpected wait result %d; failed to retire request: %w", waitResult, drainErr)
			}
			return 0, fmt.Errorf("unexpected overlapped IOCTL wait result: %d", waitResult)
		}
	}
}

func queryWindowsStorageProperty(ctx context.Context, handle windows.Handle, propertyID uint32) ([]byte, error) {
	query := make([]byte, 12)
	binary.LittleEndian.PutUint32(query[0:4], propertyID)
	binary.LittleEndian.PutUint32(query[4:8], 0) // PropertyStandardQuery.
	// AdditionalParameters[1] makes sizeof(STORAGE_PROPERTY_QUERY) 12 bytes
	// after the C ABI applies four-byte structure alignment.
	output := make([]byte, windowsMaxStorageBytes)
	returned, err := windowsDeviceIOControl(ctx, handle, windowsIOCTLStorageQueryProperty, query, output)
	if err != nil {
		return nil, err
	}
	if returned < 8 || returned > uint32(len(output)) {
		return nil, errors.New("storage query returned an invalid size")
	}
	return append([]byte(nil), output[:returned]...), nil
}

func queryWindowsVolumeExtents(ctx context.Context, volumeGUID string) ([]windowsDiskExtent, error) {
	path := strings.TrimSuffix(volumeGUID, "\\")
	handle, err := openWindowsReadOnlyQueryHandle(path)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(handle)

	output := make([]byte, windowsVolumeHeaderSize+windowsDiskExtentSize)
	returned, err := windowsDeviceIOControl(ctx, handle, windowsIOCTLVolumeGetDiskExtents, nil, output)
	if err == nil {
		if returned > uint32(len(output)) {
			return nil, errors.New("volume extent size exceeds buffer")
		}
		return parseWindowsVolumeDiskExtents(output[:returned])
	}
	if !errors.Is(err, windows.ERROR_MORE_DATA) {
		return nil, err
	}
	if returned < 4 || returned > uint32(len(output)) {
		return nil, errors.New("ERROR_MORE_DATA did not include a valid extent count")
	}
	count := binary.LittleEndian.Uint32(output[:4])
	if count < 1 || count > windowsMaxDiskExtents {
		return nil, errors.New("volume extent count outside supported bounds")
	}
	required := windowsVolumeHeaderSize + int(count)*windowsDiskExtentSize
	if required <= len(output) || required > windowsVolumeHeaderSize+windowsMaxDiskExtents*windowsDiskExtentSize {
		return nil, errors.New("volume extent retry size invalid")
	}
	output = make([]byte, required)
	returned, err = windowsDeviceIOControl(ctx, handle, windowsIOCTLVolumeGetDiskExtents, nil, output)
	if err != nil {
		return nil, err
	}
	if returned > uint32(len(output)) {
		return nil, errors.New("volume extent retry size exceeds buffer")
	}
	return parseWindowsVolumeDiskExtents(output[:returned])
}

func parseWindowsVolumeDiskExtents(data []byte) ([]windowsDiskExtent, error) {
	if len(data) < windowsVolumeHeaderSize {
		return nil, errors.New("volume disk extents header truncated")
	}
	count := binary.LittleEndian.Uint32(data[0:4])
	if count < 1 || count > windowsMaxDiskExtents {
		return nil, errors.New("volume disk extents count invalid")
	}
	required := windowsVolumeHeaderSize + int(count)*windowsDiskExtentSize
	if required > len(data) {
		return nil, errors.New("volume disk extents array truncated")
	}
	extents := make([]windowsDiskExtent, 0, count)
	seen := make(map[string]struct{}, count)
	for index := uint32(0); index < count; index++ {
		offset := windowsVolumeHeaderSize + int(index)*windowsDiskExtentSize
		diskNumber := binary.LittleEndian.Uint32(data[offset : offset+4])
		start := int64(binary.LittleEndian.Uint64(data[offset+8 : offset+16]))
		length := int64(binary.LittleEndian.Uint64(data[offset+16 : offset+24]))
		if diskNumber > 4095 || start < 0 || length <= 0 ||
			start > int64(^uint64(0)>>1)-length {
			return nil, errors.New("volume disk extent contains invalid numeric values")
		}
		// Multiple ranges may point to the same disk. Retain every range for
		// bounds checking, but reject an identical disk/offset/length tuple.
		key := fmt.Sprintf("%d:%d:%d", diskNumber, start, length)
		if _, duplicate := seen[key]; duplicate {
			return nil, errors.New("duplicate volume disk extent")
		}
		seen[key] = struct{}{}
		extents = append(extents, windowsDiskExtent{
			DiskNumber: diskNumber, StartingOffset: uint64(start), ExtentLength: uint64(length),
		})
	}
	return extents, nil
}

func queryWindowsDiskLength(ctx context.Context, handle windows.Handle) (uint64, error) {
	output := make([]byte, 8)
	returned, err := windowsDeviceIOControl(ctx, handle, windowsIOCTLDiskGetLengthInfo, nil, output)
	if err != nil {
		return 0, err
	}
	if returned < 8 {
		return 0, errors.New("disk length information truncated")
	}
	length := int64(binary.LittleEndian.Uint64(output[:8]))
	if length <= 0 {
		return 0, errors.New("disk length is not positive")
	}
	return uint64(length), nil
}

func parseWindowsStorageDeviceDescriptor(data []byte) (windowsStorageDescriptor, error) {
	if len(data) < 36 {
		return windowsStorageDescriptor{}, errors.New("storage device descriptor header truncated")
	}
	version := binary.LittleEndian.Uint32(data[0:4])
	size := binary.LittleEndian.Uint32(data[4:8])
	if version < 36 || size < 36 || size > uint32(len(data)) || version > size {
		return windowsStorageDescriptor{}, errors.New("storage device descriptor size invalid")
	}
	rawLength := binary.LittleEndian.Uint32(data[32:36])
	if rawLength > size-36 {
		return windowsStorageDescriptor{}, errors.New("storage device raw property length invalid")
	}
	readString := func(offset uint32) (string, error) {
		if offset == 0 {
			return "", nil
		}
		if offset < 36 || offset >= size {
			return "", errors.New("storage device string offset outside descriptor")
		}
		end := offset
		for end < size && data[end] != 0 {
			end++
		}
		if end == size {
			return "", errors.New("storage device string is not terminated")
		}
		value := strings.TrimSpace(string(data[offset:end]))
		for _, character := range value {
			if character < 0x20 || character == 0x7f {
				return "", errors.New("storage device string contains control characters")
			}
		}
		return value, nil
	}
	vendor, err := readString(binary.LittleEndian.Uint32(data[12:16]))
	if err != nil {
		return windowsStorageDescriptor{}, err
	}
	product, err := readString(binary.LittleEndian.Uint32(data[16:20]))
	if err != nil {
		return windowsStorageDescriptor{}, err
	}
	serial, err := readString(binary.LittleEndian.Uint32(data[24:28]))
	if err != nil {
		return windowsStorageDescriptor{}, err
	}
	return windowsStorageDescriptor{
		Vendor:  vendor,
		Product: product,
		Serial:  serial,
		BusType: binary.LittleEndian.Uint32(data[28:32]),
	}, nil
}

func parseWindowsSCSILogicalUnitName(raw []byte) (string, bool) {
	if len(raw) == 0 {
		return "", false
	}
	name := raw
	if nul := strings.IndexByte(string(raw), 0); nul >= 0 {
		padding := raw[nul:]
		// T10 SCSI name strings end with one NULL byte and may have up
		// to three additional zero bytes to align the descriptor.
		if len(padding) > 4 {
			return "", false
		}
		for _, value := range padding {
			if value != 0 {
				return "", false
			}
		}
		name = raw[:nul]
	}
	if len(name) == 0 || len(name) > 255 || !utf8.Valid(name) {
		return "", false
	}
	for _, value := range name {
		if value < 0x20 || value > 0x7e {
			return "", false
		}
	}

	text := string(name)
	// For the accepted device association, T10 defines a logical-unit
	// extension suffix: ",L,0x" followed by exactly 16 hexadecimal digits.
	const extensionSuffixLength = 5 + 16
	if len(text) <= extensionSuffixLength {
		return "", false
	}
	suffix := text[len(text)-extensionSuffixLength:]
	if !strings.EqualFold(suffix[:5], ",L,0x") || !isWindowsHexString(suffix[5:], 16) {
		return "", false
	}
	base := text[:len(text)-extensionSuffixLength]
	switch {
	case len(base) > 4 && strings.EqualFold(base[:4], "naa."):
		if !isWindowsNAAName(base[4:]) {
			return "", false
		}
	case len(base) > 4 && strings.EqualFold(base[:4], "eui."):
		if !isWindowsHexString(base[4:], 8, 12, 16) {
			return "", false
		}
	default:
		// IQN and other SCSI name formats are not treated as physical-media
		// identities by this local-disk provider.
		return "", false
	}
	return text, true
}

func isWindowsNAAName(value string) bool {
	if !isWindowsHexString(value, 16, 32) {
		return false
	}
	switch value[0] {
	case '2', '5':
		return len(value) == 16
	case '6':
		return len(value) == 32
	case '3':
		// NAA 3 is locally assigned, not a globally authoritative identity.
		return false
	default:
		return false
	}
}

func isWindowsHexString(value string, lengths ...int) bool {
	validLength := false
	for _, length := range lengths {
		if len(value) == length {
			validLength = true
			break
		}
	}
	if !validLength {
		return false
	}
	for _, character := range value {
		if !(character >= '0' && character <= '9' ||
			character >= 'a' && character <= 'f' ||
			character >= 'A' && character <= 'F') {
			return false
		}
	}
	return true
}

func parseWindowsStorageIdentifiers(data []byte) ([]windowsStorageIdentity, error) {
	if len(data) < 12 {
		return nil, errors.New("storage device ID descriptor header truncated")
	}
	version := binary.LittleEndian.Uint32(data[0:4])
	size := binary.LittleEndian.Uint32(data[4:8])
	count := binary.LittleEndian.Uint32(data[8:12])
	if version < 12 || size < 12 || size > uint32(len(data)) || version > size ||
		count > 64 {
		return nil, errors.New("storage device ID descriptor size or count invalid")
	}
	identities := make([]windowsStorageIdentity, 0, 2)
	offset := 12
	for index := uint32(0); index < count; index++ {
		if offset < 12 || offset+16 > int(size) {
			return nil, errors.New("storage identifier header truncated")
		}
		codeSet := binary.LittleEndian.Uint32(data[offset : offset+4])
		identifierType := binary.LittleEndian.Uint32(data[offset+4 : offset+8])
		identifierSize := int(binary.LittleEndian.Uint16(data[offset+8 : offset+10]))
		nextOffset := int(binary.LittleEndian.Uint16(data[offset+10 : offset+12]))
		association := binary.LittleEndian.Uint32(data[offset+12 : offset+16])
		if identifierSize < 1 || identifierSize > 1024 || offset+16+identifierSize > int(size) {
			return nil, errors.New("storage identifier length outside descriptor")
		}
		value := data[offset+16 : offset+16+identifierSize]
		if association == windowsStorageIDAssociationDevice {
			switch {
			case identifierType == windowsStorageIDTypeEUI64 &&
				codeSet == windowsStorageCodeSetBinary && identifierSize == 8:
				identities = append(identities, windowsStorageIdentity{
					Kind: "eui", Value: fmt.Sprintf("eui64:%x", value),
				})
			case identifierType == windowsStorageIDTypeSCSIName &&
				(codeSet == windowsStorageCodeSetASCII || codeSet == windowsStorageCodeSetUTF8):
				text, valid := parseWindowsSCSILogicalUnitName(value)
				if codeSet == windowsStorageCodeSetUTF8 && !utf8.Valid(value) {
					return nil, errors.New("SCSI name identifier is not valid UTF-8")
				}
				if valid && normalizeIdentityComponent(text) != "" {
					identities = append(identities, windowsStorageIdentity{
						Kind: "vpd83", Value: "scsi-name:" + text,
					})
				}
			}
		}
		if nextOffset != 0 && (nextOffset < 16+identifierSize || offset+nextOffset > int(size)) {
			return nil, errors.New("storage identifier next offset invalid")
		}
		if index == count-1 {
			// NumberOfIdentifiers is authoritative for the final entry.
			// Some drivers retain a bounded, padded record length in NextOffset
			// even when no further identifier follows.
			break
		}
		if nextOffset == 0 {
			return nil, errors.New("non-final storage identifier has no next offset")
		}
		offset += nextOffset
	}
	return identities, nil
}

func chooseWindowsStorageIdentity(identities []windowsStorageIdentity) (windowsStorageIdentity, bool, error) {
	if len(identities) == 0 {
		return windowsStorageIdentity{}, false, nil
	}
	priority := []string{"eui", "vpd83"}
	for _, kind := range priority {
		selected := ""
		for _, identity := range identities {
			if identity.Kind != kind {
				continue
			}
			value := normalizeIdentityComponent(identity.Value)
			if value == "" {
				continue
			}
			if selected != "" && selected != value {
				return windowsStorageIdentity{}, false, errors.New("multiple conflicting device-scoped hardware identifiers")
			}
			selected = value
		}
		if selected != "" {
			return windowsStorageIdentity{Kind: kind, Value: selected}, true, nil
		}
	}
	return windowsStorageIdentity{}, false, nil
}

func windowsIdentityFingerprint(ctx context.Context, handle windows.Handle, descriptor windowsStorageDescriptor) (string, string, bool, error) {
	idData, idErr := queryWindowsStorageProperty(ctx, handle, windowsStorageDeviceIDProperty)
	if idErr == nil {
		identities, parseErr := parseWindowsStorageIdentifiers(idData)
		if parseErr != nil {
			return "", "", false, parseErr
		}
		identity, found, chooseErr := chooseWindowsStorageIdentity(identities)
		if chooseErr != nil {
			return "", "", false, chooseErr
		}
		if found {
			fingerprint, ok := fingerprintPhysicalIdentity(identity.Kind, identity.Value, "", "")
			return fingerprint, "vpd83", ok, nil
		}
	} else if !errors.Is(idErr, windows.ERROR_INVALID_FUNCTION) &&
		!errors.Is(idErr, windows.ERROR_NOT_SUPPORTED) &&
		!errors.Is(idErr, windows.ERROR_INVALID_PARAMETER) {
		return "", "", false, idErr
	}

	fingerprint, ok := fingerprintPhysicalIdentity(
		"serial", descriptor.Serial, descriptor.Vendor, descriptor.Product,
	)
	if !ok {
		return "", "unknown", false, nil
	}
	return fingerprint, "serial", true, nil
}

func windowsPhysicalBusSupported(busType uint32, identitySource string) bool {
	switch busType {
	case windowsStorageBusATA, windowsStorageBusSAS, windowsStorageBusSATA, windowsStorageBusNVMe:
		return identitySource != "unknown"
	case windowsStorageBusUSB:
		// A USB bridge may expose its own serial or VPD identifier rather than
		// the attached disk's identity. Do not claim physical-media identity.
		return false
	case windowsStorageBusSCSI:
		// Generic SCSI can represent a LUN. Require a device-associated
		// VPD identifier; a descriptor serial alone is not sufficient.
		return identitySource == "vpd83"
	default:
		return false
	}
}

func inspectWindowsPhysicalDisk(ctx context.Context, number uint32) (windowsPhysicalObservation, error) {
	path := fmt.Sprintf("\\\\.\\PhysicalDrive%d", number)
	handle, err := openWindowsReadOnlyQueryHandle(path)
	if err != nil {
		return windowsPhysicalObservation{}, err
	}
	defer windows.CloseHandle(handle)

	capacity, err := queryWindowsDiskLength(ctx, handle)
	if err != nil {
		return windowsPhysicalObservation{}, err
	}
	descriptorData, err := queryWindowsStorageProperty(ctx, handle, windowsStorageDeviceProperty)
	if err != nil {
		return windowsPhysicalObservation{}, err
	}
	descriptor, err := parseWindowsStorageDeviceDescriptor(descriptorData)
	if err != nil {
		return windowsPhysicalObservation{}, err
	}
	stableID, identitySource, identityOK, err := windowsIdentityFingerprint(ctx, handle, descriptor)
	if err != nil {
		return windowsPhysicalObservation{}, err
	}
	busSupported := windowsPhysicalBusSupported(descriptor.BusType, identitySource)
	if !identityOK {
		identitySource = "unknown"
	}
	return windowsPhysicalObservation{
		Device: PhysicalDevice{
			Name:             fmt.Sprintf("PhysicalDrive%d", number),
			DeviceInstanceID: fmt.Sprintf("windows:physicaldrive:%d", number),
			StableID:         stableID,
			IdentitySource:   identitySource,
			CapacityBytes:    capacity,
		},
		BusType:      descriptor.BusType,
		BusSupported: busSupported,
		IdentityOK:   identityOK,
	}, nil
}

func windowsVolumeReadOnlyFromFlags(flags uint32) bool {
	return flags&windows.FILE_READ_ONLY_VOLUME != 0
}

func inspectWindowsVolumeInfo(root string) (filesystem string, readOnly bool, err error) {
	path, err := windows.UTF16FromString(root)
	if err != nil {
		return "", false, err
	}
	volumeName := make([]uint16, 256)
	filesystemName := make([]uint16, 256)
	var serial, maxComponent, flags uint32
	err = windows.GetVolumeInformation(
		&path[0], &volumeName[0], uint32(len(volumeName)),
		&serial, &maxComponent, &flags,
		&filesystemName[0], uint32(len(filesystemName)),
	)
	runtime.KeepAlive(path)
	runtime.KeepAlive(volumeName)
	runtime.KeepAlive(filesystemName)
	if err != nil {
		return "", false, err
	}
	filesystem = windows.UTF16ToString(filesystemName)
	if filesystem == "" {
		return "", false, errors.New("filesystem name missing")
	}
	// Microsoft defines FILE_READ_ONLY_VOLUME as the specified volume
	// being read-only. This is volume-level state, not a check of the
	// current user's ACLs or ability to create an image file.
	return filesystem, windowsVolumeReadOnlyFromFlags(flags), nil
}
