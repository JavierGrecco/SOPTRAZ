//go:build darwin

package diskinventory

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unsafe"
)

type fakeDarwinCFDictionary struct {
	dictionaryIDs    map[string]uintptr
	values           map[uintptr]map[string]uintptr
	strings          map[uintptr]string
	types            map[uintptr]uintptr
	createdKeys      map[uintptr]bool
	directProperties map[string]uintptr
	numbers          map[uintptr]int64
	releases         map[uintptr]int
	nextID           uintptr
}

func newFakeDarwinCFDictionaryAPI(
	deviceFields map[string]fakeDarwinCFValue,
	protocolFields map[string]fakeDarwinCFValue,
	deviceRootType uintptr,
	protocolRootType uintptr,
) (*darwinStorageAPI, *fakeDarwinCFDictionary) {
	fake := &fakeDarwinCFDictionary{
		dictionaryIDs:    map[string]uintptr{},
		values:           map[uintptr]map[string]uintptr{},
		strings:          map[uintptr]string{},
		types:            map[uintptr]uintptr{},
		createdKeys:      map[uintptr]bool{},
		directProperties: map[string]uintptr{},
		numbers:          map[uintptr]int64{},
		releases:         map[uintptr]int{},
		nextID:           100,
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
			name := fake.strings[key]
			if direct := fake.directProperties[name]; direct != 0 {
				return direct
			}
			return fake.dictionaryIDs[name]
		},
		cfRelease: func(reference uintptr) {
			fake.releases[reference]++
		},
		cfGetTypeID: func(reference uintptr) uintptr {
			return fake.types[reference]
		},
		cfStringGetTypeID:     func() uintptr { return 42 },
		cfBooleanGetTypeID:    func() uintptr { return 91 },
		cfBooleanGetValue:     func(uintptr) uint8 { return 0 },
		cfDictionaryGetTypeID: func() uintptr { return 80 },
		cfDictionaryGetValue: func(dictionary, key uintptr) uintptr {
			return fake.values[dictionary][fake.strings[key]]
		},
		registrySearchCFProp: func(_ uint32, plane *byte, key uintptr, _ uintptr, options uint32) uintptr {
			if !isFakeDarwinIOServicePlane(plane) || fake.strings[key] != "GUID" || options != 0x03 {
				return 0
			}
			return 0
		},
		cfNumberGetTypeID: func() uintptr { return 90 },
		cfNumberGetValue: func(reference uintptr, numberType int64, output *int64) uint8 {
			if numberType != 4 {
				return 0
			}
			number, exists := fake.numbers[reference]
			if !exists {
				return 0
			}
			*output = number
			return 1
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

func isFakeDarwinIOServicePlane(value *byte) bool {
	if value == nil {
		return false
	}
	const plane = "IOService"
	buffer := unsafe.Slice(value, len(plane)+1)
	return string(buffer[:len(plane)]) == plane && buffer[len(plane)] == 0
}

func TestDarwinIOKitStorageCharacteristicsJSONOmitsRawIdentityValues(t *testing.T) {
	const serial = "JSON-MUST-NOT-CONTAIN-THIS-SERIAL"
	const vendor = "JSON-MUST-NOT-CONTAIN-THIS-VENDOR"
	const model = "JSON-MUST-NOT-CONTAIN-THIS-MODEL"
	const guidHex = "0011223344556677"
	const mediaUUID = "IOMEDIA-UUID-MUST-NOT-LEAVE-THIS-STRUCT"

	value := darwinIOKitStorageCharacteristics{
		Device: darwinIOKitDeviceCharacteristics{
			Present: true, IsDictionary: true,
			VendorName:   darwinIOKitStringField{Present: true, Valid: true, Value: vendor},
			ProductName:  darwinIOKitStringField{Present: true, Valid: true, Value: model},
			SerialNumber: darwinIOKitStringField{Present: true, Valid: true, Value: serial},
		},
		Protocol: darwinIOKitProtocolCharacteristics{
			Present: true, IsDictionary: true,
			PhysicalInterconnect: darwinIOKitStringField{Present: true, Valid: true, Value: "SATA"},
		},
		DeviceGUID: darwinIOKitEUI64Field{Present: true, Valid: true, Value: 0x0011223344556677},
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatal("could not marshal redacted storage characteristics")
	}
	for _, secret := range []string{serial, vendor, model, guidHex, "SATA"} {
		if strings.Contains(string(encoded), secret) {
			t.Fatal("serialized IOKit storage characteristics exposed a raw device property")
		}
	}
	if !strings.Contains(string(encoded), "Present") || !strings.Contains(string(encoded), "Valid") {
		t.Fatal("safe property availability signals were omitted from JSON")
	}
	media := darwinIOKitMediaProperties{
		BSDName: darwinIOKitStringField{Present: true, Valid: true, Value: "disk9s2"},
		Content: darwinIOKitStringField{Present: true, Valid: true, Value: darwinAPFSPhysicalStoreContent},
		Whole:   darwinIOKitBooleanField{Present: true, Valid: true, Value: true},
		Size:    darwinIOKitNumberField{Present: true, Valid: true, Value: 1 << 40},
		UUID:    darwinIOKitStringField{Present: true, Valid: true, Value: mediaUUID},
	}
	mediaJSON, err := json.Marshal(media)
	if err != nil {
		t.Fatal("could not marshal redacted IOMedia properties")
	}
	for _, secret := range []string{"disk9s2", darwinAPFSPhysicalStoreContent, "1099511627776", mediaUUID} {
		if strings.Contains(string(mediaJSON), secret) {
			t.Fatal("serialized IOMedia properties exposed a raw media property")
		}
	}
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

func TestDarwinIOKitStorageCharacteristicsReadsNamespaceIDAsOptionalCFNumber(t *testing.T) {
	tests := []struct {
		name         string
		present      bool
		typeID       uintptr
		number       int64
		numberExists bool
		wantPresent  bool
		wantValid    bool
		wantValue    uint64
	}{
		{name: "absent"},
		{name: "valid namespace", present: true, typeID: 90, number: 7, numberExists: true, wantPresent: true, wantValid: true, wantValue: 7},
		{name: "zero namespace id", present: true, typeID: 90, number: 0, numberExists: true, wantPresent: true, wantValid: true},
		{name: "negative number", present: true, typeID: 90, number: -1, numberExists: true, wantPresent: true},
		{name: "wrong CF type", present: true, typeID: 42, wantPresent: true},
		{name: "failed CFNumber conversion", present: true, typeID: 90, wantPresent: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			api, fake := newFakeDarwinCFDictionaryAPI(nil, nil, 0, 0)
			const propertyID uintptr = 501
			if test.present {
				fake.directProperties[darwinIOKitNamespaceIDKey] = propertyID
				fake.types[propertyID] = test.typeID
				if test.numberExists {
					fake.numbers[propertyID] = test.number
				}
			}
			got, err := api.StorageCharacteristics(1)
			if err != nil {
				t.Fatal(err)
			}
			field := got.NamespaceID
			if field.Present != test.wantPresent || field.Valid != test.wantValid || field.Value != test.wantValue {
				t.Fatalf("NamespaceID = %#v, want present=%t valid=%t value=%d",
					field, test.wantPresent, test.wantValid, test.wantValue)
			}
			if test.present && fake.releases[propertyID] != 1 {
				t.Fatalf("NamespaceID CFNumber released %d times, want once", fake.releases[propertyID])
			}
			for reference := range fake.createdKeys {
				if fake.releases[reference] != 1 {
					t.Fatalf("created CFString key %d released %d times, want exactly once", reference, fake.releases[reference])
				}
			}
		})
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

type fakeDarwinEUI64API struct {
	propertyPresent bool
	propertyTypeID  uintptr
	numberValue     int64
	conversionWorks bool
	releases        map[uintptr]int
}

func newFakeDarwinEUI64API(fake *fakeDarwinEUI64API) *darwinStorageAPI {
	if fake == nil {
		panic("fake EUI-64 API state must not be nil")
	}
	if fake.releases == nil {
		fake.releases = map[uintptr]int{}
	}
	return &darwinStorageAPI{
		cfStringCreate: func(_ uintptr, key *byte, _ uint32) uintptr {
			if cStringFromPointer(key) != "GUID" {
				return 0
			}
			return 101
		},
		registrySearchCFProp: func(_ uint32, plane *byte, key uintptr, _ uintptr, options uint32) uintptr {
			if !isFakeDarwinIOServicePlane(plane) || key != 101 || options != 0x03 || !fake.propertyPresent {
				return 0
			}
			return 202
		},
		cfRelease: func(reference uintptr) {
			fake.releases[reference]++
		},
		cfGetTypeID: func(reference uintptr) uintptr {
			if reference == 202 {
				return fake.propertyTypeID
			}
			return 42
		},
		cfNumberGetTypeID: func() uintptr { return 90 },
		cfNumberGetValue: func(_ uintptr, numberType int64, value *int64) uint8 {
			if numberType != 4 || !fake.conversionWorks {
				return 0
			}
			*value = fake.numberValue
			return 1
		},
		cfStringGetTypeID: func() uintptr { return 42 },
	}
}

func TestDarwinIOKitDeviceGUIDDistinguishesAbsentWrongTypeAndFailedConversion(t *testing.T) {
	t.Run("absent", func(t *testing.T) {
		fake := fakeDarwinEUI64API{propertyPresent: false}
		field, err := newFakeDarwinEUI64API(&fake).DeviceGUID(1)
		if err != nil || field.Present || field.Valid {
			t.Fatalf("absent GUID was not kept distinct: %#v, %v", field, err)
		}
		if fake.releases[101] != 1 {
			t.Fatalf("GUID CFString key was not released exactly once: %#v", fake.releases)
		}
	})
	t.Run("wrong CF type", func(t *testing.T) {
		fake := fakeDarwinEUI64API{propertyPresent: true, propertyTypeID: 42, conversionWorks: true}
		field, err := newFakeDarwinEUI64API(&fake).DeviceGUID(1)
		if err != nil || !field.Present || field.Valid {
			t.Fatalf("wrong GUID CF type was not rejected: %#v, %v", field, err)
		}
		if fake.releases[101] != 1 || fake.releases[202] != 1 {
			t.Fatalf("GUID key/property references were not released exactly once: %#v", fake.releases)
		}
	})
	t.Run("number conversion fails", func(t *testing.T) {
		fake := fakeDarwinEUI64API{propertyPresent: true, propertyTypeID: 90, conversionWorks: false}
		field, err := newFakeDarwinEUI64API(&fake).DeviceGUID(1)
		if err != nil || !field.Present || field.Valid {
			t.Fatalf("failed CFNumber conversion was accepted: %#v, %v", field, err)
		}
		if fake.releases[101] != 1 || fake.releases[202] != 1 {
			t.Fatalf("GUID key/property references were not released after failed conversion: %#v", fake.releases)
		}
	})
}

func TestDarwinIOKitDeviceGUIDProvidesOnlyValidEUI64FingerprintCandidates(t *testing.T) {
	for _, test := range []struct {
		name      string
		value     int64
		available bool
	}{
		{name: "valid EUI-64", value: 0x0011223344556677, available: true},
		{name: "zero", value: 0, available: false},
		{name: "all ones", value: -1, available: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := fakeDarwinEUI64API{
				propertyPresent: true, propertyTypeID: 90,
				numberValue: test.value, conversionWorks: true,
			}
			field, err := newFakeDarwinEUI64API(&fake).DeviceGUID(1)
			if err != nil || !field.Present || !field.Valid || field.Value != uint64(test.value) {
				t.Fatalf("typed EUI-64 field was not preserved: %#v, %v", field, err)
			}
			summary := summarizeDarwinIOKitStorageCharacteristics(
				darwinIOKitStorageCharacteristics{DeviceGUID: field},
			)
			if summary.EUIFingerprintAvailable != test.available {
				t.Fatalf("EUI fingerprint availability = %t, want %t", summary.EUIFingerprintAvailable, test.available)
			}
			if strings.Contains(fmt.Sprintf("%#v", field), fmt.Sprintf("%016x", uint64(test.value))) {
				t.Fatal("raw EUI-64 value escaped into debug formatting")
			}
			if fake.releases[101] != 1 || fake.releases[202] != 1 {
				t.Fatalf("GUID key/property references were not released exactly once: %#v", fake.releases)
			}
		})
	}
}

func TestDarwinIOKitDeviceGUIDRejectsUnavailableAPIs(t *testing.T) {
	if _, err := (&darwinStorageAPI{}).DeviceGUID(1); err == nil {
		t.Fatal("missing IOKit/CoreFoundation GUID APIs were accepted")
	}
	if _, err := (&darwinStorageAPI{}).DeviceGUID(0); err == nil {
		t.Fatal("zero registry entry was accepted")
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

func TestParseDarwinNVMeSMARTCapabilityStringUsesExplicitTokens(t *testing.T) {
	for _, test := range []struct {
		value string
		want  bool
		valid bool
	}{
		{value: "true", want: true, valid: true},
		{value: " TRUE ", want: true, valid: true},
		{value: "yes", want: true, valid: true},
		{value: "1", want: true, valid: true},
		{value: "false", want: false, valid: true},
		{value: "NO", want: false, valid: true},
		{value: "0", want: false, valid: true},
		{value: "enabled", valid: false},
		{value: "maybe", valid: false},
		{value: "", valid: false},
	} {
		got, valid := parseDarwinNVMeSMARTCapabilityString(test.value)
		if got != test.want || valid != test.valid {
			t.Errorf("parseDarwinNVMeSMARTCapabilityString(%q) = (%t,%t), want (%t,%t)",
				test.value, got, valid, test.want, test.valid)
		}
	}
}

func TestDarwinNVMeSMARTCapabilityAcceptsTypedCoreFoundationValues(t *testing.T) {
	const (
		propertyID uintptr = 900
		booleanID  uintptr = 91
		numberID   uintptr = 92
		stringID   uintptr = 93
		wrongID    uintptr = 94
	)
	for _, test := range []struct {
		name      string
		typeID    uintptr
		boolean   uint8
		number    int64
		string    string
		present   bool
		want      bool
		wantValid bool
	}{
		{name: "CFBoolean true", typeID: booleanID, boolean: 1, present: true, want: true, wantValid: true},
		{name: "CFBoolean false", typeID: booleanID, boolean: 0, present: true, want: false, wantValid: true},
		{name: "CFNumber nonzero", typeID: numberID, number: 2, present: true, want: true, wantValid: true},
		{name: "CFNumber zero", typeID: numberID, number: 0, present: true, want: false, wantValid: true},
		{name: "CFString yes", typeID: stringID, string: "YES", present: true, want: true, wantValid: true},
		{name: "CFString false", typeID: stringID, string: "false", present: true, want: false, wantValid: true},
		{name: "CFString arbitrary", typeID: stringID, string: "enabled", present: true, want: false, wantValid: false},
		{name: "wrong CF type", typeID: wrongID, present: true, want: false, wantValid: false},
		{name: "missing property", present: false, want: false, wantValid: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			released := map[uintptr]int{}
			api := &darwinStorageAPI{
				cfStringCreate: func(uintptr, *byte, uint32) uintptr { return 1 },
				registryCreateCFProp: func(uint32, uintptr, uintptr, uint32) uintptr {
					if test.present {
						return propertyID
					}
					return 0
				},
				cfRelease:          func(reference uintptr) { released[reference]++ },
				cfGetTypeID:        func(uintptr) uintptr { return test.typeID },
				cfBooleanGetTypeID: func() uintptr { return booleanID },
				cfBooleanGetValue:  func(uintptr) uint8 { return test.boolean },
				cfNumberGetTypeID:  func() uintptr { return numberID },
				cfNumberGetValue: func(_ uintptr, numberType int64, output *int64) uint8 {
					if numberType != 4 {
						t.Fatalf("CFNumber requested type = %d, want kCFNumberSInt64Type (4)", numberType)
					}
					*output = test.number
					return 1
				},
				cfStringGetTypeID: func() uintptr { return stringID },
				cfStringGetCString: func(_ uintptr, output *byte, capacity int64, encoding uint32) uint8 {
					if encoding != darwinCFStringEncodingUTF8 || int64(len(test.string))+1 > capacity {
						return 0
					}
					copy(unsafe.Slice(output, int(capacity)), test.string+"\x00")
					return 1
				},
			}
			field, err := api.readBooleanProperty(1, darwinIOKitNVMeSMARTCapableKey)
			if err != nil {
				t.Fatal(err)
			}
			if field.Present != test.present || field.Valid != test.wantValid || field.Value != test.want {
				t.Fatalf("typed capability = %#v, want present=%t valid=%t value=%t",
					field, test.present, test.wantValid, test.want)
			}
			if released[1] != 1 {
				t.Fatalf("CF property key released %d times, want once", released[1])
			}
			wantPropertyReleases := 0
			if test.present {
				wantPropertyReleases = 1
			}
			if released[propertyID] != wantPropertyReleases {
				t.Fatalf("CF property released %d times, want %d", released[propertyID], wantPropertyReleases)
			}
		})
	}
}
