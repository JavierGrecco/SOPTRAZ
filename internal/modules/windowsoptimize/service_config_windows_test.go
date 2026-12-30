//go:build windows

package windowsoptimize

import (
	"testing"
	"unicode/utf16"
	"unsafe"
)

func TestReadServiceDependenciesRequiresPointerInsideQueryBuffer(t *testing.T) {
	buffer := make([]byte, 128)
	units := append(utf16.Encode([]rune("RpcSs")), 0, 0)
	pointer := (*uint16)(unsafe.Pointer(&buffer[16]))
	copy(unsafe.Slice(pointer, len(units)), units)

	got, known := readServiceDependencies(buffer, pointer)
	if !known || len(got) != 1 || got[0] != "RpcSs" {
		t.Fatalf("read dependencies = %#v, %v", got, known)
	}

	external := []uint16{'R', 'p', 'c', 'S', 's', 0, 0}
	if _, known := readServiceDependencies(buffer, &external[0]); known {
		t.Fatal("accepted a dependency pointer outside the QueryServiceConfig buffer")
	}
}
