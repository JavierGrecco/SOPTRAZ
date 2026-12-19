//go:build windows

package diskinventory

import (
	"context"
	"errors"
	"io"
	"testing"

	"golang.org/x/sys/windows"
)

func TestWindowsPhysicalDiskReaderAtRejectsInvalidRangesBeforeIO(t *testing.T) {
	reader := windowsPhysicalDiskReaderAt{
		ctx:    context.Background(),
		handle: windows.InvalidHandle,
		size:   4096,
	}
	for _, tc := range []struct {
		name   string
		offset int64
		length int
	}{
		{name: "negative offset", offset: -1, length: 512},
		{name: "past end", offset: 4097, length: 1},
		{name: "crosses end", offset: 4095, length: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			buffer := make([]byte, tc.length)
			n, err := reader.ReadAt(buffer, tc.offset)
			if n != 0 || !errors.Is(err, io.ErrUnexpectedEOF) {
				t.Fatalf("ReadAt returned (%d, %v), want (0, io.ErrUnexpectedEOF)", n, err)
			}
		})
	}
}

func TestWindowsPhysicalDiskReaderAtHonorsCanceledContextBeforeIO(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	reader := windowsPhysicalDiskReaderAt{ctx: ctx, handle: windows.InvalidHandle, size: 4096}
	buffer := make([]byte, 512)
	if n, err := reader.ReadAt(buffer, 0); n != 0 || !errors.Is(err, context.Canceled) {
		t.Fatalf("ReadAt returned (%d, %v), want (0, context.Canceled)", n, err)
	}
}

func TestInspectWindowsPhysicalDiskPartitionsRejectsOutOfRangeDiskNumber(t *testing.T) {
	if _, err := InspectWindowsPhysicalDiskPartitions(context.Background(), 4096); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("unexpected error for out-of-range disk number: %v", err)
	}
}
