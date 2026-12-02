//go:build darwin

package diskinventory

import (
	"fmt"
	"strings"
	"testing"
	"unsafe"
)

type fakeDarwinCFDictionary struct {
	dictionaryIDs map[string]uintptr
	values        map[uintptr]map[string]uintptr
	strings       map[uintptr]string
	types         map[uintptr]uintptr
	createdKeys   map[uintptr]bool
	releases      map[uintptr]int
	nextID        uintptr
}

func newFakeDarwinCFDictionaryAPI(
	deviceFields map[string]fakeDarwinCFValue,
	protocolFields map[string]fakeDarwinCFValue,
	deviceRootType uintptr,
	protocolRootType uintptr,
) (*darwinStorageAPI, *fakeDarwinCFDictionary) {
	fake := &fakeDarwinCFDictionary{
		dictionaryIDs: map[string]uintptr{},
		values:        map[uintptr]map[string]uintptr{},
		strings:       map[uintptr]string{},
		types:         map[uintptr]uintptr{},
		createdKeys:   map[uintptr]bool{},
		releases:      map[uintptr]int{},
		nextID:        100,
	}
	makeDictionary := func(name string, fields map[string]fakeDarwinCFValue, rootType uintptr) {
		if fields == nil && rootType == 0 {
			return
		}
		fake.nextID++
		dictionaryID := fake.nextID
		fake.dictionaryIDs[name] = dictionaryID
		fake.types[dictionaryID] = rootType
		fake.values[dictionaryID] = map[string]uintptr{}
		for fieldName, fieldValue := range fields {
			fake.nextID++
			valueID := fake.nextID
			fake.strings[valueID] = fieldValue.value
			fake.types[valueID] = fieldValue.typeID
			fake.values[dictionaryID][fieldName] = valueID
		}
	}
	makeDictionary(darwinIOKitDeviceCharacteristicsKey, deviceFields, deviceRootType)
	makeDictionary(darwinIOKitProtocolCharacteristicsKey, protocolFields, protocolRootType)

	api := &darwinStorageAPI{
		cfStringCreate: func(_ uintptr, value *byte, _ uint32) uintptr {
			name := cStringFromPointer(value)
			fake.nextID++
			id := fake.nextID
			fake.strings[id] = name
			fake.types[id] = 42
			fake.createdKeys[id] = true
			return id
		},
		registryCreateCFProp: func(_ uint32, key uintptr, _ uintptr, _ uint32) uintptr {
			return fake.dictionaryIDs[fake.strings[key]]
		},
		cfRelease: func(reference uintptr) {
			fake.releases[reference]++
		},
		cfGetTypeID: func(reference uintptr) uintptr {
			return fake.types[reference]
		},
		cfStringGetTypeID:     func() uintptr { return 42 },
		cfDictionaryGetTypeID: func() uintptr { return 80 },
		cfDictionaryGetValue: func(dictionary, key uintptr) uintptr {
			return fake.values[dictionary][fake.strings[key]]
		},
		cfStringGetCString: func(reference uintptr, destination *byte, capacity int64, _ uint32) uint8 {
			value, exists := fake.strings[reference]
			if !exists {
				return 0
			}
			encoded := append([]byte(value), 0)
			if int64(len(encoded)) > capacity {
				return 0
			}
			copy(unsafe.Slice(destination, int(capacity)), encoded)
			return 1
		},
	}
	return api, fake
}

type fakeDarwinCFValue struct {
	value  string
	typeID uintptr
}

func cStringFromPointer(value *byte) string {
	if value == nil {
		return ""
	}
	buffer := unsafe.Slice(value, maxPhysicalIdentityComponentBytes+1)
	terminator := 0
	for terminator < len(buffer) && buffer[terminator] != 0 {
		terminator++
	}
	return string(buffer[:terminator])
}

func TestDarwinIOKitStorageCharacteristicsReadsTypedDictionaries(t *testing.T) {
	api, fake := newFakeDarwinCFDictionaryAPI(
		map[string]fakeDarwinCFValue{
			darwinIOKitVendorNameKey:      {value: "Example Vendor", typeID: 42},
			darwinIOKitProductNameKey:     {value: "Example NVMe", typeID: 42},
			darwinIOKitProductRevisionKey: {value: "1.0", typeID: 42},
			darwinIOKitSerialNumberKey:    {value: "SECRET-SERIAL-MUST-NOT-BE-LOGGED", typeID: 42},
		},
		map[string]fakeDarwinCFValue{
			darwinIOKitPhysicalInterconnectKey: {value: "PCI-Express", typeID: 42},
			darwinIOKitInterconnectLocationKey: {value: "Internal", typeID: 42},
		},
		80,
		80,
	)
	got, err := api.StorageCharacteristics(1)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Device.Present || !got.Device.IsDictionary ||
		!got.Device.VendorName.Valid || got.Device.VendorName.Value != "Example Vendor" ||
		!got.Device.ProductName.Valid || got.Device.ProductName.Value != "Example NVMe" ||
		!got.Device.ProductRevisionLevel.Valid || got.Device.ProductRevisionLevel.Value != "1.0" ||
		!got.Device.SerialNumber.Valid || got.Device.SerialNumber.Value != "SECRET-SERIAL-MUST-NOT-BE-LOGGED" {
		t.Fatalf("device characteristics were not read as typed CFStrings: %#v", got.Device)
	}
	if !got.Protocol.Present || !got.Protocol.IsDictionary ||
		!got.Protocol.PhysicalInterconnect.Valid || got.Protocol.PhysicalInterconnect.Value != "PCI-Express" ||
		!got.Protocol.PhysicalInterconnectLocation.Valid || got.Protocol.PhysicalInterconnectLocation.Value != "Internal" {
		t.Fatalf("protocol characteristics were not read as typed CFStrings: %#v", got.Protocol)
	}

	for reference := range fake.createdKeys {
		if fake.releases[reference] != 1 {
			t.Fatalf("created CFString key %d released %d times, want exactly once", reference, fake.releases[reference])
		}
	}
	for _, fields := range fake.values {
		for _, borrowedValue := range fields {
			if fake.releases[borrowedValue] != 0 {
				t.Fatalf("borrowed dictionary value %d was incorrectly released", borrowedValue)
			}
		}
	}
}

func TestDarwinIOKitStorageCharacteristicsDistinguishesMissingAndWrongTypes(t *testing.T) {
	api, _ := newFakeDarwinCFDictionaryAPI(
		map[string]fakeDarwinCFValue{
			darwinIOKitVendorNameKey:   {value: "Vendor", typeID: 42},
			darwinIOKitSerialNumberKey: {value: "serial-bytes", typeID: 99},
		},
		map[string]fakeDarwinCFValue{
			darwinIOKitPhysicalInterconnectKey: {value: "Virtual Interface", typeID: 42},
		},
		80,
		99,
	)
	got, err := api.StorageCharacteristics(1)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Device.Present || !got.Device.IsDictionary {
		t.Fatalf("valid Device Characteristics dictionary was not recognized: %#v", got.Device)
	}
	if !got.Device.VendorName.Valid || got.Device.SerialNumber.Valid || !got.Device.SerialNumber.Present {
		t.Fatalf("wrong serial CF type was not rejected independently: %#v", got.Device)
	}
	if got.Device.ProductName.Present || got.Device.ProductRevisionLevel.Present {
		t.Fatalf("missing product/revision fields were fabricated: %#v", got.Device)
	}
	if !got.Protocol.Present || got.Protocol.IsDictionary {
		t.Fatalf("wrong Protocol Characteristics root type was not recorded: %#v", got.Protocol)
	}
	if got.Protocol.PhysicalInterconnect.Present {
		t.Fatalf("fields from a malformed Protocol Characteristics root were read: %#v", got.Protocol)
	}
}

func TestDarwinIOKitStorageCharacteristicsTreatsAbsentDictionariesAsUnknown(t *testing.T) {
	api, fake := newFakeDarwinCFDictionaryAPI(nil, nil, 0, 0)
	got, err := api.StorageCharacteristics(1)
	if err != nil {
		t.Fatal(err)
	}
	if got.Device.Present || got.Device.IsDictionary || got.Protocol.Present || got.Protocol.IsDictionary {
		t.Fatalf("absent properties were misreported as available: %#v", got)
	}
	for reference := range fake.createdKeys {
		if fake.releases[reference] != 1 {
			t.Fatalf("CF key %d was not released exactly once", reference)
		}
	}
}

func TestDarwinIOKitStorageCharacteristicsRejectsTruncatedStringsAndPreservesOtherFields(t *testing.T) {
	api, _ := newFakeDarwinCFDictionaryAPI(
		map[string]fakeDarwinCFValue{
			darwinIOKitVendorNameKey:   {value: strings.Repeat("v", maxPhysicalIdentityComponentBytes+1), typeID: 42},
			darwinIOKitProductNameKey:  {value: "Valid Product", typeID: 42},
			darwinIOKitSerialNumberKey: {value: "SERIAL-PRIVATE", typeID: 42},
		},
		nil,
		80,
		0,
	)
	got, err := api.StorageCharacteristics(1)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Device.VendorName.Present || got.Device.VendorName.Valid {
		t.Fatalf("truncated vendor field was accepted: %#v", got.Device.VendorName)
	}
	if !got.Device.ProductName.Valid || !got.Device.SerialNumber.Valid {
		t.Fatalf("a truncated field incorrectly invalidated independent values: %#v", got.Device)
	}
}

func TestDarwinIOKitStorageCharacteristicsRejectsInvalidEntryAndUnavailableAPI(t *testing.T) {
	if _, err := (&darwinStorageAPI{}).StorageCharacteristics(0); err == nil {
		t.Fatal("zero IOKit registry entry was accepted")
	}
	if _, err := (&darwinStorageAPI{}).StorageCharacteristics(1); err == nil {
		t.Fatal("missing Core Foundation dictionary APIs were accepted")
	}
}

func TestDarwinIOKitStorageCharacteristicsDoesNotAcceptPlaceholderAsIdentity(t *testing.T) {
	api, _ := newFakeDarwinCFDictionaryAPI(
		map[string]fakeDarwinCFValue{
			darwinIOKitVendorNameKey:   {value: "Generic Vendor", typeID: 42},
			darwinIOKitProductNameKey:  {value: "External Drive", typeID: 42},
			darwinIOKitSerialNumberKey: {value: "To Be Filled By O.E.M.", typeID: 42},
		},
		nil,
		80,
		0,
	)
	got, err := api.StorageCharacteristics(1)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := fingerprintPhysicalIdentity("serial", got.Device.SerialNumber.Value, got.Device.VendorName.Value, got.Device.ProductName.Value); ok {
		t.Fatal("placeholder serial was accepted as a stable hardware identity")
	}
}

func TestDarwinIOKitStorageCharacteristicsKeepsVirtualInterfaceAsExplicitSignal(t *testing.T) {
	api, _ := newFakeDarwinCFDictionaryAPI(
		nil,
		map[string]fakeDarwinCFValue{
			darwinIOKitPhysicalInterconnectKey: {value: "Virtual Interface", typeID: 42},
			darwinIOKitInterconnectLocationKey: {value: "File", typeID: 42},
		},
		0,
		80,
	)
	got, err := api.StorageCharacteristics(1)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Protocol.PhysicalInterconnect.Valid ||
		got.Protocol.PhysicalInterconnect.Value != "Virtual Interface" ||
		!got.Protocol.PhysicalInterconnectLocation.Valid ||
		got.Protocol.PhysicalInterconnectLocation.Value != "File" {
		t.Fatalf("explicit virtual provider signal was lost: %#v", got.Protocol)
	}
}

func TestSummarizeDarwinIOKitStorageCharacteristicsKeepsOnlySafeSignals(t *testing.T) {
	valid := darwinIOKitStorageCharacteristics{
		Device: darwinIOKitDeviceCharacteristics{
			Present: true, IsDictionary: true,
			VendorName:   darwinIOKitStringField{Present: true, Valid: true, Value: "Vendor"},
			ProductName:  darwinIOKitStringField{Present: true, Valid: true, Value: "Model"},
			SerialNumber: darwinIOKitStringField{Present: true, Valid: true, Value: "SERIAL-PRIVATE"},
		},
		Protocol: darwinIOKitProtocolCharacteristics{
			Present: true, IsDictionary: true,
			PhysicalInterconnect:         darwinIOKitStringField{Present: true, Valid: true, Value: "SATA"},
			PhysicalInterconnectLocation: darwinIOKitStringField{Present: true, Valid: true, Value: "Internal"},
		},
	}
	got := summarizeDarwinIOKitStorageCharacteristics(valid)
	if !got.DevicePropertyPresent || !got.DeviceDictionaryValid ||
		!got.VendorNamePresent || !got.VendorNameValid ||
		!got.ProductNamePresent || !got.ProductNameValid ||
		!got.SerialNumberPresent || !got.SerialNumberValid || !got.SerialFingerprintAvailable ||
		!got.ProtocolPropertyPresent || !got.ProtocolDictionaryValid ||
		!got.PhysicalInterconnectPresent || !got.PhysicalInterconnectValid ||
		!got.InterconnectLocationPresent || !got.InterconnectLocationValid || got.VirtualInterface {
		t.Fatalf("safe storage metadata summary is incorrect: %#v", got)
	}

	valid.Device.SerialNumber.Value = "To Be Filled By O.E.M."
	got = summarizeDarwinIOKitStorageCharacteristics(valid)
	if !got.SerialNumberValid || got.SerialFingerprintAvailable {
		t.Fatalf("placeholder serial incorrectly became a fingerprint candidate: %#v", got)
	}

	valid.Protocol.PhysicalInterconnect.Value = "Virtual Interface"
	got = summarizeDarwinIOKitStorageCharacteristics(valid)
	if !got.VirtualInterface {
		t.Fatalf("explicit virtual interconnect was not recognised: %#v", got)
	}
}

func TestSummarizeDarwinIOKitStorageCharacteristicsDistinguishesMissingFromInvalidFields(t *testing.T) {
	missing := summarizeDarwinIOKitStorageCharacteristics(darwinIOKitStorageCharacteristics{})
	if missing.DevicePropertyPresent || missing.DeviceDictionaryValid ||
		missing.VendorNamePresent || missing.VendorNameValid ||
		missing.ProtocolPropertyPresent || missing.ProtocolDictionaryValid {
		t.Fatalf("missing dictionaries/fields were reported as present: %#v", missing)
	}

	invalid := summarizeDarwinIOKitStorageCharacteristics(darwinIOKitStorageCharacteristics{
		Device: darwinIOKitDeviceCharacteristics{
			Present: true, IsDictionary: true,
			VendorName: darwinIOKitStringField{Present: true, Valid: false},
		},
		Protocol: darwinIOKitProtocolCharacteristics{
			Present: true, IsDictionary: false,
		},
	})
	if !invalid.DevicePropertyPresent || !invalid.DeviceDictionaryValid ||
		!invalid.VendorNamePresent || invalid.VendorNameValid ||
		!invalid.ProtocolPropertyPresent || invalid.ProtocolDictionaryValid {
		t.Fatalf("present but invalid properties were not distinguished: %#v", invalid)
	}
}

func TestDarwinIOKitStringFieldFormattingRedactsSensitiveValue(t *testing.T) {
	const secret = "SERIAL-MUST-NEVER-APPEAR-IN-DEBUG-OUTPUT"
	field := darwinIOKitStringField{Present: true, Valid: true, Value: secret}
	storage := darwinIOKitStorageCharacteristics{
		Device: darwinIOKitDeviceCharacteristics{
			Present: true, IsDictionary: true,
			SerialNumber: field,
		},
	}

	for _, rendered := range []string{
		fmt.Sprintf("%v", field),
		fmt.Sprintf("%+v", field),
		fmt.Sprintf("%#v", field),
		fmt.Sprintf("%#v", storage),
	} {
		if strings.Contains(rendered, secret) {
			t.Fatalf("sensitive field value escaped into formatter output: %q", rendered)
		}
	}
}
