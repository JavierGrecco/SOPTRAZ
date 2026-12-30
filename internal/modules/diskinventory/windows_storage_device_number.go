package diskinventory

import (
	"encoding/binary"
	"errors"
)

const (
	windowsStorageDeviceNumberSize          = 12
	windowsFileDeviceDisk                   = 7
	windowsStoragePartitionNumberUnassigned = ^uint32(0)
)

var errInvalidWindowsStorageDeviceNumber = errors.New("invalid Windows storage device number")

// parseWindowsStorageDeviceNumber reads STORAGE_DEVICE_NUMBER from the
// 12-byte IOCTL_STORAGE_GET_DEVICE_NUMBER response. Partition interfaces and
// non-disk devices are skipped; MPIO and out-of-range numbers are rejected.
func parseWindowsStorageDeviceNumber(data []byte) (uint32, bool, error) {
	if len(data) != windowsStorageDeviceNumberSize {
		return 0, false, errInvalidWindowsStorageDeviceNumber
	}
	deviceType := binary.LittleEndian.Uint32(data[0:4])
	diskNumber := binary.LittleEndian.Uint32(data[4:8])
	partitionNumber := binary.LittleEndian.Uint32(data[8:12])
	if deviceType != windowsFileDeviceDisk {
		return 0, false, nil
	}
	if diskNumber == windowsStoragePartitionNumberUnassigned || diskNumber > 4095 {
		return 0, false, errInvalidWindowsStorageDeviceNumber
	}
	if partitionNumber != 0 && partitionNumber != windowsStoragePartitionNumberUnassigned {
		return 0, false, nil
	}
	return diskNumber, true, nil
}
