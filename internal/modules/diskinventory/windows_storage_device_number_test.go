package diskinventory

import (
	"encoding/binary"
	"errors"
	"testing"
)

func makeWindowsStorageDeviceNumber(deviceType, diskNumber, partitionNumber uint32) []byte {
	data := make([]byte, windowsStorageDeviceNumberSize)
	binary.LittleEndian.PutUint32(data[0:4], deviceType)
	binary.LittleEndian.PutUint32(data[4:8], diskNumber)
	binary.LittleEndian.PutUint32(data[8:12], partitionNumber)
	return data
}

func TestParseWindowsStorageDeviceNumber(t *testing.T) {
	for _, tc := range []struct {
		name      string
		data      []byte
		number    uint32
		isDisk    bool
		wantError bool
	}{
		{
			name:   "PhysicalDrive0",
			data:   makeWindowsStorageDeviceNumber(windowsFileDeviceDisk, 0, 0),
			number: 0, isDisk: true,
		},
		{
			name:   "unpartitioned whole disk",
			data:   makeWindowsStorageDeviceNumber(windowsFileDeviceDisk, 7, windowsStoragePartitionNumberUnassigned),
			number: 7, isDisk: true,
		},
		{
			name: "partition interface skipped",
			data: makeWindowsStorageDeviceNumber(windowsFileDeviceDisk, 2, 1),
		},
		{
			name: "non disk interface skipped",
			data: makeWindowsStorageDeviceNumber(3, 2, 0),
		},
		{
			name:      "MPIO number rejected",
			data:      makeWindowsStorageDeviceNumber(windowsFileDeviceDisk, windowsStoragePartitionNumberUnassigned, 0),
			wantError: true,
		},
		{
			name:      "out of range number rejected",
			data:      makeWindowsStorageDeviceNumber(windowsFileDeviceDisk, 4096, 0),
			wantError: true,
		},
		{
			name:      "truncated response rejected",
			data:      make([]byte, windowsStorageDeviceNumberSize-1),
			wantError: true,
		},
		{
			name:      "oversized response rejected",
			data:      make([]byte, windowsStorageDeviceNumberSize+1),
			wantError: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			number, isDisk, err := parseWindowsStorageDeviceNumber(tc.data)
			if tc.wantError {
				if !errors.Is(err, errInvalidWindowsStorageDeviceNumber) {
					t.Fatalf("error = %v, want invalid storage device number", err)
				}
				return
			}
			if err != nil || number != tc.number || isDisk != tc.isDisk {
				t.Fatalf("got (%d, %t, %v), want (%d, %t, nil)", number, isDisk, err, tc.number, tc.isDisk)
			}
		})
	}
}
