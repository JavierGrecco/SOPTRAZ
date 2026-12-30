package diskinventory

import (
	"encoding/binary"
	"errors"
	"testing"
)

func makeWindowsStorageAccessAlignment(logical, physical, offset uint32) []byte {
	data := make([]byte, windowsStorageAccessAlignmentDescriptorSize)
	binary.LittleEndian.PutUint32(data[0:4], windowsStorageAccessAlignmentDescriptorSize)
	binary.LittleEndian.PutUint32(data[4:8], windowsStorageAccessAlignmentDescriptorSize)
	binary.LittleEndian.PutUint32(data[16:20], logical)
	binary.LittleEndian.PutUint32(data[20:24], physical)
	binary.LittleEndian.PutUint32(data[24:28], offset)
	return data
}

func TestParseWindowsStorageAccessAlignment(t *testing.T) {
	for _, tc := range []struct {
		name              string
		logical, physical uint32
	}{
		{name: "512 logical on 4K physical", logical: 512, physical: 4096},
		{name: "native 4Kn", logical: 4096, physical: 4096},
		{name: "512 native", logical: 512, physical: 512},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gotLogical, gotPhysical, err := parseWindowsStorageAccessAlignment(
				makeWindowsStorageAccessAlignment(tc.logical, tc.physical, 0),
			)
			if err != nil {
				t.Fatal(err)
			}
			if gotLogical != tc.logical || gotPhysical != tc.physical {
				t.Fatalf("geometry = (%d, %d), want (%d, %d)", gotLogical, gotPhysical, tc.logical, tc.physical)
			}
		})
	}
}

func TestParseWindowsStorageAccessAlignmentRejectsInvalidData(t *testing.T) {
	cases := []struct {
		name string
		data []byte
		want error
	}{
		{name: "truncated", data: make([]byte, windowsStorageAccessAlignmentDescriptorSize-1)},
		{name: "short version", data: func() []byte {
			data := makeWindowsStorageAccessAlignment(512, 512, 0)
			binary.LittleEndian.PutUint32(data[0:4], 27)
			return data
		}()},
		{name: "size exceeds buffer", data: func() []byte {
			data := makeWindowsStorageAccessAlignment(512, 512, 0)
			binary.LittleEndian.PutUint32(data[4:8], 29)
			return data
		}()},
		{name: "unsupported logical size", data: makeWindowsStorageAccessAlignment(2048, 4096, 0), want: ErrUnsupportedPartitionTable},
		{name: "physical smaller than logical", data: makeWindowsStorageAccessAlignment(4096, 512, 0)},
		{name: "physical not a logical multiple", data: makeWindowsStorageAccessAlignment(512, 768, 0)},
		{name: "alignment offset outside physical sector", data: makeWindowsStorageAccessAlignment(512, 4096, 4096)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := parseWindowsStorageAccessAlignment(tc.data)
			if err == nil {
				t.Fatal("invalid alignment descriptor was accepted")
			}
			if tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
		})
	}
}
