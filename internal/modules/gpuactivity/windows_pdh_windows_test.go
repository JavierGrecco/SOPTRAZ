//go:build windows

package gpuactivity

import (
	"errors"
	"testing"
	"unsafe"
)

func TestOpenWindowsGPUCounterSamplerRejectsInvalidTargetsBeforePDH(t *testing.T) {
	_, err := OpenWindowsGPUCounterSampler(nil, []int32{0, -1})
	if !errors.Is(err, ErrWindowsGPUCounterInvalidTargets) {
		t.Fatalf("invalid targets error = %v", err)
	}
}

func TestWindowsGPUCounterSamplerSampleRejectsNilOrClosed(t *testing.T) {
	var sampler *WindowsGPUCounterSampler
	if _, err := sampler.Sample(nil); !errors.Is(err, ErrWindowsGPUCounterSamplerClosed) {
		t.Fatalf("nil sampler sample error = %v", err)
	}
	if err := sampler.Close(); err != nil {
		t.Fatalf("nil sampler close error = %v", err)
	}
}

func TestPDHNativeHeaderLayouts(t *testing.T) {
	expectedOffset := uintptr(40)
	if unsafe.Sizeof(uintptr(0)) == 4 {
		expectedOffset = 32
	}
	if got := unsafe.Offsetof(pdhCounterInfoHeader{}.fullPath); got != expectedOffset {
		t.Fatalf("PDH_COUNTER_INFO_W szFullPath offset = %d, want %d", got, expectedOffset)
	}
	expectedValueSize := uintptr(16)
	if unsafe.Sizeof(uintptr(0)) == 4 {
		expectedValueSize = 12
	}
	if got := unsafe.Sizeof(pdhFormattedCounterValue{}); got != expectedValueSize {
		t.Fatalf("PDH_FMT_COUNTERVALUE size = %d, want %d", got, expectedValueSize)
	}
}

func TestWindowsGPUInstanceNameFromPDHCounterPath(t *testing.T) {
	path := `\\COMPUTER\GPU Engine(pid_1234_luid_0x00000000_0x0000D3A0_phys_0_eng_1_engtype_3D)\Utilization Percentage`
	name, ok := windowsGPUInstanceNameFromCounterPath(path)
	if !ok || name != "pid_1234_luid_0x00000000_0x0000D3A0_phys_0_eng_1_engtype_3D" {
		t.Fatalf("parsed path instance = %q, ok=%v", name, ok)
	}
	if _, ok := windowsGPUInstanceNameFromCounterPath(`\\COMPUTER\GPU Engine\Utilization Percentage`); ok {
		t.Fatal("counter path without an instance was accepted")
	}
}

func TestParseWindowsPDHMultiString(t *testing.T) {
	paths, truncated, err := parseWindowsPDHMultiString([]uint16{'a', 0, 'b', 0, 0})
	if err != nil {
		t.Fatal(err)
	}
	if truncated || len(paths) != 2 || paths[0] != "a" || paths[1] != "b" {
		t.Fatalf("multi-string paths = %#v, truncated=%v", paths, truncated)
	}
	if _, _, err := parseWindowsPDHMultiString([]uint16{'a', 'b'}); err == nil {
		t.Fatal("unterminated PDH multi-string accepted")
	}
}

func TestParseWindowsPDHMultiStringStopsAtInstanceLimit(t *testing.T) {
	values := make([]uint16, 0, (WindowsGPUCounterMaxInstances+1)*2+1)
	for index := 0; index < WindowsGPUCounterMaxInstances+1; index++ {
		values = append(values, 'x', 0)
	}
	values = append(values, 0)

	paths, truncated, err := parseWindowsPDHMultiString(values)
	if err != nil {
		t.Fatal(err)
	}
	if !truncated || len(paths) != WindowsGPUCounterMaxInstances {
		t.Fatalf("multi-string returned %d paths, truncated=%v", len(paths), truncated)
	}
}

func TestReadWindowsPDHUTF16PointerBounds(t *testing.T) {
	buffer := []byte{0x61, 0, 0, 0}
	base := uintptr(unsafe.Pointer(&buffer[0]))
	if value, ok := readWindowsPDHUTF16Pointer(buffer, base, 8); !ok || value != "a" {
		t.Fatalf("valid UTF-16 string = %q, ok=%v", value, ok)
	}
	if _, ok := readWindowsPDHUTF16Pointer(buffer, base+uintptr(len(buffer)), 8); ok {
		t.Fatal("pointer at end of buffer accepted")
	}
	if _, ok := readWindowsPDHUTF16Pointer(buffer, base+1, 8); ok {
		t.Fatal("unaligned UTF-16 pointer accepted")
	}
	if _, ok := readWindowsPDHUTF16Pointer(buffer, base, 0); ok {
		t.Fatal("zero-length UTF-16 read accepted")
	}
}

func TestReadWindowsPDHUTF16PointerUsesBoundedBufferOffset(t *testing.T) {
	buffer := []byte{
		0xAA, 0x00,
		0x47, 0x00, 0x50, 0x00, 0x55, 0x00, 0x20, 0x00, 0x94, 0x03, 0x00, 0x00,
	}
	base := uintptr(unsafe.Pointer(&buffer[0]))
	value, ok := readWindowsPDHUTF16Pointer(buffer, base+2, 8)
	if !ok || value != "GPU Δ" {
		t.Fatalf("offset UTF-16 string = %q, ok=%v", value, ok)
	}
	if _, ok := readWindowsPDHUTF16Pointer(buffer, base+2, 5); ok {
		t.Fatal("unterminated UTF-16 string accepted when maxUnits truncates it")
	}
}
