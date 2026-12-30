package diskinventory

import (
	"encoding/binary"
	"errors"
)

const windowsStorageAccessAlignmentDescriptorSize = 28

// parseWindowsStorageAccessAlignment extracts logical and physical sector
// sizes from STORAGE_ACCESS_ALIGNMENT_DESCRIPTOR. It rejects truncated,
// inconsistent, or unsupported geometry instead of guessing a sector size.
func parseWindowsStorageAccessAlignment(data []byte) (logicalSectorSize, physicalSectorSize uint32, err error) {
	if len(data) < windowsStorageAccessAlignmentDescriptorSize {
		return 0, 0, errors.New("storage access alignment descriptor truncated")
	}
	version := binary.LittleEndian.Uint32(data[0:4])
	size := binary.LittleEndian.Uint32(data[4:8])
	if version < windowsStorageAccessAlignmentDescriptorSize ||
		size < windowsStorageAccessAlignmentDescriptorSize ||
		size > uint32(len(data)) || version > size {
		return 0, 0, errors.New("storage access alignment descriptor size invalid")
	}

	logicalSectorSize = binary.LittleEndian.Uint32(data[16:20])
	physicalSectorSize = binary.LittleEndian.Uint32(data[20:24])
	alignmentOffset := binary.LittleEndian.Uint32(data[24:28])
	if logicalSectorSize != 512 && logicalSectorSize != 4096 {
		return 0, 0, ErrUnsupportedPartitionTable
	}
	if physicalSectorSize < logicalSectorSize || physicalSectorSize%logicalSectorSize != 0 ||
		alignmentOffset >= physicalSectorSize {
		return 0, 0, errors.New("storage access alignment geometry inconsistent")
	}
	return logicalSectorSize, physicalSectorSize, nil
}
