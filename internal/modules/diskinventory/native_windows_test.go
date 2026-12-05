//go:build windows

package diskinventory

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestParseWindowsPhysicalDrivePathRequiresCanonicalSelector(t *testing.T) {
	for _, tc := range []struct {
		path string
		want uint32
		ok   bool
	}{
		{path: "\\\\.\\PhysicalDrive0", want: 0, ok: true},
		{path: "\\\\.\\physicaldrive17", want: 17, ok: true},
		{path: "\\\\.\\PhysicalDrive4095", want: 4095, ok: true},
		{path: "\\\\.\\PhysicalDrive", ok: false},
		{path: "\\\\.\\PhysicalDrive-1", ok: false},
		{path: "\\\\.\\PhysicalDrive4096", ok: false},
		{path: "\\\\.\\PhysicalDrive1\\partition", ok: false},
		{path: "C:\\", ok: false},
		{path: "\\\\server\\share", ok: false},
	} {
		got, ok := parseWindowsPhysicalDrivePath(tc.path)
		if ok != tc.ok || got != tc.want {
			t.Errorf("parseWindowsPhysicalDrivePath(%q) = (%d, %v), want (%d, %v)", tc.path, got, ok, tc.want, tc.ok)
		}
	}
}

func TestValidWindowsVolumeGUIDPathIsStrict(t *testing.T) {
	for _, value := range []string{
		"\\\\?\\Volume{01234567-89ab-cdef-0123-456789abcdef}\\",
		"\\\\?\\volume{01234567-89AB-CDEF-0123-456789ABCDEF}\\",
	} {
		if !validWindowsVolumeGUIDPath(value) {
			t.Errorf("valid GUID volume path rejected: %q", value)
		}
	}
	for _, value := range []string{
		"\\\\?\\Volume{}\\",
		"\\\\?\\Volume{01234567-89ab-cdef-0123-456789abcdef}",
		"\\\\?\\Volume{0123456789ab-cdef-0123-456789abcdef}\\",
		"C:\\",
		"\\\\?\\Volume{01234567-89ab-cdef-0123-456789abcdeg}\\",
	} {
		if validWindowsVolumeGUIDPath(value) {
			t.Errorf("invalid GUID volume path accepted: %q", value)
		}
	}
}

func TestParseWindowsVolumeDiskExtentsRetainsAllDisks(t *testing.T) {
	data := make([]byte, windowsVolumeHeaderSize+2*windowsDiskExtentSize)
	binary.LittleEndian.PutUint32(data[0:4], 2)
	putWindowsExtent(data, 0, 3, 4096, 1<<20)
	putWindowsExtent(data, 1, 7, 2<<20, 4<<20)

	extents, err := parseWindowsVolumeDiskExtents(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(extents) != 2 {
		t.Fatalf("extent count = %d, want 2", len(extents))
	}
	if extents[0] != (windowsDiskExtent{DiskNumber: 3, StartingOffset: 4096, ExtentLength: 1 << 20}) {
		t.Fatalf("first extent = %#v", extents[0])
	}
	if extents[1] != (windowsDiskExtent{DiskNumber: 7, StartingOffset: 2 << 20, ExtentLength: 4 << 20}) {
		t.Fatalf("second extent = %#v", extents[1])
	}
}

func TestParseWindowsVolumeDiskExtentsRejectsMalformedAndTruncatedData(t *testing.T) {
	validOne := make([]byte, windowsVolumeHeaderSize+windowsDiskExtentSize)
	binary.LittleEndian.PutUint32(validOne[0:4], 1)
	putWindowsExtent(validOne, 0, 2, 0, 4096)

	cases := []struct {
		name string
		data []byte
	}{
		{name: "header truncated", data: validOne[:7]},
		{name: "zero extents", data: make([]byte, windowsVolumeHeaderSize)},
		{name: "too many extents", data: func() []byte {
			value := make([]byte, windowsVolumeHeaderSize)
			binary.LittleEndian.PutUint32(value, windowsMaxDiskExtents+1)
			return value
		}()},
		{name: "array truncated", data: validOne[:len(validOne)-1]},
		{name: "negative starting offset", data: func() []byte {
			value := append([]byte(nil), validOne...)
			binary.LittleEndian.PutUint64(value[windowsVolumeHeaderSize+8:], ^uint64(0))
			return value
		}()},
		{name: "zero length", data: func() []byte {
			value := append([]byte(nil), validOne...)
			binary.LittleEndian.PutUint64(value[windowsVolumeHeaderSize+16:], 0)
			return value
		}()},
		{name: "signed overflow", data: func() []byte {
			value := append([]byte(nil), validOne...)
			binary.LittleEndian.PutUint64(value[windowsVolumeHeaderSize+8:], uint64(^uint64(0)>>1)-1)
			binary.LittleEndian.PutUint64(value[windowsVolumeHeaderSize+16:], 8)
			return value
		}()},
		{name: "disk number outside limit", data: func() []byte {
			value := append([]byte(nil), validOne...)
			binary.LittleEndian.PutUint32(value[windowsVolumeHeaderSize:], 4096)
			return value
		}()},
		{name: "duplicate extent", data: func() []byte {
			value := make([]byte, windowsVolumeHeaderSize+2*windowsDiskExtentSize)
			binary.LittleEndian.PutUint32(value, 2)
			putWindowsExtent(value, 0, 2, 0, 4096)
			putWindowsExtent(value, 1, 2, 0, 4096)
			return value
		}()},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parseWindowsVolumeDiskExtents(tc.data); err == nil {
				t.Fatal("malformed extent data was accepted")
			}
		})
	}
}

func putWindowsExtent(data []byte, index int, disk uint32, start, length uint64) {
	offset := windowsVolumeHeaderSize + index*windowsDiskExtentSize
	binary.LittleEndian.PutUint32(data[offset:offset+4], disk)
	binary.LittleEndian.PutUint64(data[offset+8:offset+16], start)
	binary.LittleEndian.PutUint64(data[offset+16:offset+24], length)
}

func TestParseWindowsStorageDeviceDescriptorBoundsOffsets(t *testing.T) {
	data := make([]byte, 58)
	binary.LittleEndian.PutUint32(data[0:4], 36)
	binary.LittleEndian.PutUint32(data[4:8], uint32(len(data)))
	binary.LittleEndian.PutUint32(data[12:16], 36)
	binary.LittleEndian.PutUint32(data[16:20], 41)
	binary.LittleEndian.PutUint32(data[24:28], 51)
	binary.LittleEndian.PutUint32(data[28:32], windowsStorageBusNVMe)
	binary.LittleEndian.PutUint32(data[32:36], 22)
	copy(data[36:], []byte("Acme\x00DiskModel\x00SN-123\x00"))

	descriptor, err := parseWindowsStorageDeviceDescriptor(data)
	if err != nil {
		t.Fatal(err)
	}
	if descriptor.Vendor != "Acme" || descriptor.Product != "DiskModel" ||
		descriptor.Serial != "SN-123" || descriptor.BusType != windowsStorageBusNVMe {
		t.Fatalf("descriptor = %#v", descriptor)
	}
}

func TestParseWindowsStorageDeviceDescriptorRejectsBadOffsetsAndLengths(t *testing.T) {
	valid := make([]byte, 48)
	binary.LittleEndian.PutUint32(valid[0:4], 36)
	binary.LittleEndian.PutUint32(valid[4:8], uint32(len(valid)))
	binary.LittleEndian.PutUint32(valid[12:16], 36)
	binary.LittleEndian.PutUint32(valid[32:36], 12)
	copy(valid[36:], []byte("Vendor\x00Other\x00"))
	cases := []struct {
		name string
		edit func([]byte)
	}{
		{name: "short header", edit: func(v []byte) { binary.LittleEndian.PutUint32(v[4:8], 35) }},
		{name: "size exceeds returned bytes", edit: func(v []byte) { binary.LittleEndian.PutUint32(v[4:8], 100) }},
		{name: "version exceeds size", edit: func(v []byte) { binary.LittleEndian.PutUint32(v[0:4], 49) }},
		{name: "string offset outside descriptor", edit: func(v []byte) { binary.LittleEndian.PutUint32(v[12:16], 48) }},
		{name: "raw length outside descriptor", edit: func(v []byte) { binary.LittleEndian.PutUint32(v[32:36], 100) }},
		{name: "unterminated string", edit: func(v []byte) {
			for index := 36; index < len(v); index++ {
				v[index] = 'A'
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := append([]byte(nil), valid...)
			tc.edit(data)
			if _, err := parseWindowsStorageDeviceDescriptor(data); err == nil {
				t.Fatal("malformed storage device descriptor was accepted")
			}
		})
	}
}

func TestParseWindowsSCSILogicalUnitNameRequiresT10Syntax(t *testing.T) {
	valid := []string{
		"naa.5000c500aabbccdd,L,0x0011223344556677",
		"naa.6000c500aabbccddeeff001122334455,L,0x0011223344556677",
		"eui.00112233,L,0x0011223344556677",
		"eui.001122334455,L,0x0011223344556677",
		"eui.0011223344556677,L,0x0011223344556677",
	}
	for _, value := range valid {
		got, ok := parseWindowsSCSILogicalUnitName([]byte(value))
		if !ok || got != value {
			t.Errorf("valid SCSI logical unit name %q rejected: got %q", value, got)
		}
		padded := append(append([]byte(nil), []byte(value)...), 0, 0, 0)
		if got, ok := parseWindowsSCSILogicalUnitName(padded); !ok || got != value {
			t.Errorf("zero-padded SCSI logical unit name %q rejected: got %q", value, got)
		}
	}

	invalid := []string{
		"naa.123,L,0x0011223344556677",
		"naa.5000c500aabbccdd",
		"naa.3000c500aabbccdd,L,0x0011223344556677", // NAA 3 is locally assigned.
		"naa.5000c500aabbccddeeff001122334455,L,0x0011223344556677",
		"naa.7000c500aabbccdd,L,0x0011223344556677",
		"naa.5000c500aabbccdg,L,0x0011223344556677",
		"eui.12345,L,0x0011223344556677",
		"iqn.2001-04.com.example:disk,L,0x0011223344556677",
		"naa.5000c500aabbccdd,L,0x001122334455667z",
	}
	for _, value := range invalid {
		if got, ok := parseWindowsSCSILogicalUnitName([]byte(value)); ok {
			t.Errorf("invalid SCSI logical unit name accepted: %q", got)
		}
	}
	if _, ok := parseWindowsSCSILogicalUnitName([]byte("naa.5000c500aabbccdd,L,0x0011223344556677\x00x")); ok {
		t.Fatal("non-zero data after SCSI name terminator accepted")
	}
}

func TestParseWindowsStorageIdentifiersPrefersDeviceAssociatedEUI64(t *testing.T) {
	scsiName := []byte("naa.5000c500aabbccdd,L,0x0011223344556677")
	scsiNamePadded := append(append([]byte(nil), scsiName...), 0, 0, 0)
	data := make([]byte, 12+24+60)
	binary.LittleEndian.PutUint32(data[0:4], 12)
	binary.LittleEndian.PutUint32(data[4:8], uint32(len(data)))
	binary.LittleEndian.PutUint32(data[8:12], 2)

	offset := 12
	binary.LittleEndian.PutUint32(data[offset:offset+4], windowsStorageCodeSetBinary)
	binary.LittleEndian.PutUint32(data[offset+4:offset+8], windowsStorageIDTypeEUI64)
	binary.LittleEndian.PutUint16(data[offset+8:offset+10], 8)
	binary.LittleEndian.PutUint16(data[offset+10:offset+12], 24)
	binary.LittleEndian.PutUint32(data[offset+12:offset+16], windowsStorageIDAssociationDevice)
	copy(data[offset+16:], []byte{0x00, 0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77})

	offset += 24
	binary.LittleEndian.PutUint32(data[offset:offset+4], windowsStorageCodeSetASCII)
	binary.LittleEndian.PutUint32(data[offset+4:offset+8], windowsStorageIDTypeSCSIName)
	binary.LittleEndian.PutUint16(data[offset+8:offset+10], uint16(len(scsiNamePadded)))
	binary.LittleEndian.PutUint16(data[offset+10:offset+12], 60) // Final descriptor length including alignment padding.
	binary.LittleEndian.PutUint32(data[offset+12:offset+16], windowsStorageIDAssociationDevice)
	copy(data[offset+16:], scsiNamePadded)

	identities, err := parseWindowsStorageIdentifiers(data)
	if err != nil {
		t.Fatal(err)
	}
	identity, ok, err := chooseWindowsStorageIdentity(identities)
	if err != nil || !ok {
		t.Fatalf("choose identity = %#v, %v, %v", identity, ok, err)
	}
	if identity.Kind != "eui" || identity.Value != "eui64:0011223344556677" {
		t.Fatalf("selected identity = %#v", identity)
	}
}

func TestParseWindowsStorageIdentifiersRejectsPortIDsAndVendorSpecificTypes(t *testing.T) {
	data := make([]byte, 12+16+8+16+7)
	binary.LittleEndian.PutUint32(data[0:4], 12)
	binary.LittleEndian.PutUint32(data[4:8], uint32(len(data)))
	binary.LittleEndian.PutUint32(data[8:12], 2)

	offset := 12
	binary.LittleEndian.PutUint32(data[offset:offset+4], windowsStorageCodeSetBinary)
	binary.LittleEndian.PutUint32(data[offset+4:offset+8], windowsStorageIDTypeEUI64)
	binary.LittleEndian.PutUint16(data[offset+8:offset+10], 8)
	binary.LittleEndian.PutUint16(data[offset+10:offset+12], 24)
	binary.LittleEndian.PutUint32(data[offset+12:offset+16], 1) // Port association.
	copy(data[offset+16:], []byte{0x00, 0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77})

	offset += 24
	binary.LittleEndian.PutUint32(data[offset:offset+4], windowsStorageCodeSetASCII)
	binary.LittleEndian.PutUint32(data[offset+4:offset+8], 0) // Vendor-specific.
	binary.LittleEndian.PutUint16(data[offset+8:offset+10], 7)
	binary.LittleEndian.PutUint32(data[offset+12:offset+16], windowsStorageIDAssociationDevice)
	copy(data[offset+16:], []byte("serial1"))

	identities, err := parseWindowsStorageIdentifiers(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(identities) != 0 {
		t.Fatalf("unsupported identifiers were retained: %#v", identities)
	}
	if _, ok, err := chooseWindowsStorageIdentity(identities); err != nil || ok {
		t.Fatalf("unsupported identifiers selected: ok=%v err=%v", ok, err)
	}
}

func TestParseWindowsStorageIdentifiersRejectsCorruptOffsetsAndConflictingIdentity(t *testing.T) {
	corrupt := make([]byte, 12+16+8)
	binary.LittleEndian.PutUint32(corrupt[0:4], 12)
	binary.LittleEndian.PutUint32(corrupt[4:8], uint32(len(corrupt)))
	binary.LittleEndian.PutUint32(corrupt[8:12], 1)
	binary.LittleEndian.PutUint32(corrupt[12:16], windowsStorageCodeSetBinary)
	binary.LittleEndian.PutUint32(corrupt[16:20], windowsStorageIDTypeEUI64)
	binary.LittleEndian.PutUint16(corrupt[20:22], 8)
	binary.LittleEndian.PutUint16(corrupt[22:24], 99)
	binary.LittleEndian.PutUint32(corrupt[24:28], windowsStorageIDAssociationDevice)
	if _, err := parseWindowsStorageIdentifiers(corrupt); err == nil {
		t.Fatal("invalid NextOffset accepted")
	}

	identities := []windowsStorageIdentity{
		{Kind: "eui", Value: "eui64:0011223344556677"},
		{Kind: "eui", Value: "eui64:8899aabbccddeeff"},
	}
	if _, _, err := chooseWindowsStorageIdentity(identities); err == nil {
		t.Fatal("conflicting device identifiers accepted")
	}
}

func TestParseWindowsMultiStringRequiresDoubleNullTermination(t *testing.T) {
	data := []uint16{'C', ':', '\\', 0, 'D', ':', '\\', 0, 0}
	values, err := parseWindowsMultiString(data, len(data))
	if err != nil {
		t.Fatal(err)
	}
	if len(values) != 2 || values[0] != "C:\\" || values[1] != "D:\\" {
		t.Fatalf("multi-string values = %#v", values)
	}
	for _, bad := range []struct {
		data []uint16
		used int
	}{
		{data: []uint16{'C', ':', '\\', 0}, used: 4},
		{data: data, used: len(data) + 1},
		{data: []uint16{0, 'x', 0}, used: 3},
	} {
		if _, err := parseWindowsMultiString(bad.data, bad.used); err == nil {
			t.Errorf("malformed MULTI_SZ accepted: %#v", bad)
		}
	}
}

func TestWindowsBusPolicyRejectsVirtualAndAmbiguousBuses(t *testing.T) {
	for _, bus := range []uint32{
		windowsStorageBusUnknown, windowsStorageBusFibre, windowsStorageBusRAID,
		windowsStorageBusiSCSI, windowsStorageBusVirtual, windowsStorageBusFileVirtual,
		windowsStorageBusSpaces, windowsStorageBusUSB, 99,
	} {
		if windowsPhysicalBusSupported(bus, "vpd83") {
			t.Errorf("unsupported bus type %d was accepted", bus)
		}
	}
	if !windowsPhysicalBusSupported(windowsStorageBusNVMe, "serial") {
		t.Fatal("NVMe device with validated serial was rejected")
	}
	if windowsPhysicalBusSupported(windowsStorageBusUSB, "vpd83") ||
		windowsPhysicalBusSupported(windowsStorageBusUSB, "serial") {
		t.Fatal("USB bridge identity was accepted as physical-media identity")
	}
	if windowsPhysicalBusSupported(windowsStorageBusSCSI, "serial") {
		t.Fatal("generic SCSI bus without VPD identity was accepted")
	}
	if !windowsPhysicalBusSupported(windowsStorageBusSCSI, "vpd83") {
		t.Fatal("generic SCSI device with device-scoped VPD identity was rejected")
	}
}

func TestWindowsVolumeReadOnlyFlagReflectsReportedVolumeState(t *testing.T) {
	if windowsVolumeReadOnlyFromFlags(0) {
		t.Fatal("volume without FILE_READ_ONLY_VOLUME was reported read-only")
	}
	if !windowsVolumeReadOnlyFromFlags(windows.FILE_READ_ONLY_VOLUME) {
		t.Fatal("FILE_READ_ONLY_VOLUME was not reported as read-only")
	}
	if !windowsVolumeReadOnlyFromFlags(windows.FILE_READ_ONLY_VOLUME | 0x00000008) {
		t.Fatal("other filesystem flags changed the read-only result")
	}
}

func TestWindowsNativeVolumeInventorySmoke(t *testing.T) {
	ctx := context.Background()
	volumes, complete, err := enumerateWindowsVolumes(ctx)
	if err != nil {
		t.Fatalf("enumerate Windows Volume GUID paths: %v", err)
	}
	if !complete || len(volumes) == 0 {
		t.Fatalf("volume enumeration incomplete or empty: complete=%v count=%d", complete, len(volumes))
	}

	destination := os.TempDir()
	root, volumeGUID, _, err := resolveWindowsDestination(destination)
	if err != nil {
		t.Fatalf("resolve temporary directory volume: %v", err)
	}
	found := false
	for _, candidate := range volumes {
		if strings.EqualFold(candidate, volumeGUID) {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("temporary directory volume was not present in Volume GUID enumeration")
	}

	mountPaths, err := windowsVolumeMountPaths(volumeGUID)
	if err != nil {
		t.Fatalf("query Volume GUID mount paths: %v", err)
	}
	if len(mountPaths) == 0 {
		t.Fatal("temporary directory volume has no reported mount paths")
	}

	filesystem, readOnly, err := inspectWindowsVolumeInfo(root)
	if err != nil {
		t.Fatalf("query temporary volume filesystem metadata: %v", err)
	}
	if filesystem == "" {
		t.Fatal("Windows returned an empty filesystem name")
	}
	extents, err := queryWindowsVolumeExtents(ctx, volumeGUID)
	if err != nil {
		t.Fatalf("query temporary volume disk extents: %v", err)
	}
	if len(extents) == 0 {
		t.Fatal("temporary volume returned no disk extents")
	}

	snapshot, err := (windowsSource{}).Inspect(
		ctx,
		fmt.Sprintf("\\\\.\\PhysicalDrive%d", extents[0].DiskNumber),
		destination,
	)
	if err != nil {
		t.Fatalf("run read-only Windows inventory smoke: %v", err)
	}
	if snapshot.CollectionStatus != CollectionPartial {
		t.Fatalf("Windows smoke must remain partial, got %q", snapshot.CollectionStatus)
	}
	if snapshot.SourceUseCheckComplete {
		t.Fatal("Windows smoke must not claim source-use verification")
	}
	if !snapshot.Destination.ReadOnlyKnown {
		t.Fatal("successful Windows volume query must report the read-only flag as known")
	}
	if snapshot.Destination.ReadOnly != readOnly {
		t.Fatal("snapshot read-only state differs from GetVolumeInformation")
	}
	if snapshot.Destination.Filesystem != filesystem {
		t.Fatal("snapshot filesystem differs from GetVolumeInformation")
	}
}

func TestWindowsPhysicalDiskMetadataIOCTLSmoke(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, volumeGUID, _, err := resolveWindowsDestination(os.TempDir())
	if err != nil {
		t.Fatalf("resolve temporary directory volume: %v", err)
	}
	extents, err := queryWindowsVolumeExtents(ctx, volumeGUID)
	if err != nil {
		t.Fatalf("query temporary volume disk extents: %v", err)
	}
	if len(extents) == 0 {
		t.Fatal("temporary volume returned no disk extents")
	}
	observation, err := inspectWindowsPhysicalDisk(ctx, extents[0].DiskNumber)
	if err != nil {
		t.Fatalf("query physical disk metadata through shared IOCTL handle: %v", err)
	}
	if observation.Device.CapacityBytes == 0 {
		t.Fatal("physical disk metadata query returned zero capacity")
	}
}

func TestWindowsDeviceIOControlRejectsCanceledContextBeforeCallingDevice(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := windowsDeviceIOControl(ctx, windows.InvalidHandle, windowsIOCTLStorageQueryProperty, nil, make([]byte, 16))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("windowsDeviceIOControl error = %v, want context.Canceled", err)
	}
}
