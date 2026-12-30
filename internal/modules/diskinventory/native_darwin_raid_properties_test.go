//go:build darwin

package diskinventory

import (
	"reflect"
	"strings"
	"testing"
	"unsafe"
)

type fakeDarwinRAIDArrayCFAPI struct {
	keyID              uintptr
	propertyID         uintptr
	arrayTypeID        uintptr
	stringTypeID       uintptr
	propertyPresent    bool
	propertyTypeID     uintptr
	count              int64
	elementIDs         []uintptr
	values             map[uintptr]string
	types              map[uintptr]uintptr
	conversionFailures map[uintptr]bool
	releases           map[uintptr]int
	arrayValueReads    int
}

func newFakeDarwinRAIDArrayCFAPI() (*darwinStorageAPI, *fakeDarwinRAIDArrayCFAPI) {
	fake := &fakeDarwinRAIDArrayCFAPI{
		keyID:              101,
		propertyID:         202,
		arrayTypeID:        80,
		stringTypeID:       42,
		propertyPresent:    true,
		propertyTypeID:     80,
		values:             map[uintptr]string{},
		types:              map[uintptr]uintptr{},
		conversionFailures: map[uintptr]bool{},
		releases:           map[uintptr]int{},
	}
	api := &darwinStorageAPI{
		cfStringCreate: func(_ uintptr, value *byte, _ uint32) uintptr {
			if nativeCString(value) != darwinAppleRAIDMembersKey {
				return 0
			}
			return fake.keyID
		},
		registryCreateCFProp: func(entry uint32, key uintptr, _ uintptr, _ uint32) uintptr {
			if entry != 71 || key != fake.keyID || !fake.propertyPresent {
				return 0
			}
			return fake.propertyID
		},
		cfRelease: func(reference uintptr) {
			fake.releases[reference]++
		},
		cfGetTypeID: func(reference uintptr) uintptr {
			if reference == fake.propertyID {
				return fake.propertyTypeID
			}
			return fake.types[reference]
		},
		cfArrayGetTypeID: func() uintptr {
			return fake.arrayTypeID
		},
		cfArrayGetCount: func(reference uintptr) int64 {
			if reference != fake.propertyID {
				return -1
			}
			return fake.count
		},
		cfArrayGetValueAtIndex: func(reference uintptr, index int64) uintptr {
			if reference != fake.propertyID || index < 0 || index >= int64(len(fake.elementIDs)) {
				return 0
			}
			fake.arrayValueReads++
			return fake.elementIDs[index]
		},
		cfStringGetTypeID: func() uintptr {
			return fake.stringTypeID
		},
		cfStringGetCString: func(reference uintptr, destination *byte, capacity int64, _ uint32) uint8 {
			value, exists := fake.values[reference]
			if !exists || fake.conversionFailures[reference] || destination == nil || capacity <= 0 {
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

func nativeCString(value *byte) string {
	if value == nil {
		return ""
	}
	buffer := unsafe.Slice(value, maxPhysicalIdentityComponentBytes+1)
	end := 0
	for end < len(buffer) && buffer[end] != 0 {
		end++
	}
	return string(buffer[:end])
}

func assertDarwinRAIDArrayReferenceReleases(t *testing.T, fake *fakeDarwinRAIDArrayCFAPI, propertyOwned bool) {
	t.Helper()
	if fake.releases[fake.keyID] != 1 {
		t.Fatalf("CFString property key released %d times, want once: %#v", fake.releases[fake.keyID], fake.releases)
	}
	wantPropertyReleases := 0
	if propertyOwned {
		wantPropertyReleases = 1
	}
	if fake.releases[fake.propertyID] != wantPropertyReleases {
		t.Fatalf("CFArray property released %d times, want %d: %#v",
			fake.releases[fake.propertyID], wantPropertyReleases, fake.releases)
	}
	for _, elementID := range fake.elementIDs {
		if fake.releases[elementID] != 0 {
			t.Fatalf("borrowed CFArray element %d was released: %#v", elementID, fake.releases)
		}
	}
}

func TestDarwinAppleRAIDStringArrayPropertyParsesAndRedactsBorrowedCFStrings(t *testing.T) {
	api, fake := newFakeDarwinRAIDArrayCFAPI()
	first := uintptr(301)
	second := uintptr(302)
	fake.count = 2
	fake.elementIDs = []uintptr{first, second}
	fake.values[first] = "00000000-0000-4000-8000-000000000001"
	fake.values[second] = "00000000-0000-4000-8000-000000000002"
	fake.types[first] = fake.stringTypeID
	fake.types[second] = fake.stringTypeID

	got, err := api.optionalStringArrayProperty(71, darwinAppleRAIDMembersKey)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Present || !got.Valid ||
		!reflect.DeepEqual(got.Values, []string{fake.values[first], fake.values[second]}) {
		t.Fatalf("CFArray<CFString> parse = %#v, want two valid strings", got)
	}
	for _, secret := range got.Values {
		if strings.Contains(got.String(), secret) || strings.Contains(got.GoString(), secret) {
			t.Fatalf("raw member UUID leaked through debug formatting: %q", secret)
		}
	}
	if fake.arrayValueReads != 2 {
		t.Fatalf("CFArray element reads = %d, want two", fake.arrayValueReads)
	}
	assertDarwinRAIDArrayReferenceReleases(t, fake, true)
}

func TestDarwinAppleRAIDStringArrayPropertyPreservesAnEmptyTypedArray(t *testing.T) {
	api, fake := newFakeDarwinRAIDArrayCFAPI()
	fake.count = 0

	got, err := api.optionalStringArrayProperty(71, darwinAppleRAIDMembersKey)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Present || !got.Valid || len(got.Values) != 0 {
		t.Fatalf("empty CFArray<CFString> should be present and well-typed, got %#v", got)
	}
	assertDarwinRAIDArrayReferenceReleases(t, fake, true)
}

func TestDarwinAppleRAIDStringArrayPropertyRejectsMalformedAndUnavailableValues(t *testing.T) {
	tests := []struct {
		name   string
		config func(*fakeDarwinRAIDArrayCFAPI)
	}{
		{
			name: "property absent",
			config: func(fake *fakeDarwinRAIDArrayCFAPI) {
				fake.propertyPresent = false
			},
		},
		{
			name: "wrong container type",
			config: func(fake *fakeDarwinRAIDArrayCFAPI) {
				fake.propertyTypeID = 99
			},
		},
		{
			name: "negative CFArray count",
			config: func(fake *fakeDarwinRAIDArrayCFAPI) {
				fake.count = -1
			},
		},
		{
			name: "CFArray count exceeds traversal limit",
			config: func(fake *fakeDarwinRAIDArrayCFAPI) {
				fake.count = int64(maxDarwinRegistryNodes + 1)
			},
		},
		{
			name: "element has non-string CF type",
			config: func(fake *fakeDarwinRAIDArrayCFAPI) {
				fake.count = 1
				fake.elementIDs = []uintptr{301}
				fake.types[301] = 99
			},
		},
		{
			name: "string conversion fails",
			config: func(fake *fakeDarwinRAIDArrayCFAPI) {
				fake.count = 1
				fake.elementIDs = []uintptr{301}
				fake.types[301] = fake.stringTypeID
				fake.conversionFailures[301] = true
			},
		},
		{
			name: "blank string",
			config: func(fake *fakeDarwinRAIDArrayCFAPI) {
				fake.count = 1
				fake.elementIDs = []uintptr{301}
				fake.types[301] = fake.stringTypeID
				fake.values[301] = " \t "
			},
		},
		{
			name: "null element reference",
			config: func(fake *fakeDarwinRAIDArrayCFAPI) {
				fake.count = 1
				fake.elementIDs = []uintptr{0}
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			api, fake := newFakeDarwinRAIDArrayCFAPI()
			test.config(fake)

			got, err := api.optionalStringArrayProperty(71, darwinAppleRAIDMembersKey)
			if err != nil {
				t.Fatal(err)
			}
			if !got.Present && test.name != "property absent" {
				t.Fatalf("existing malformed property was reported absent: %#v", got)
			}
			if got.Valid || len(got.Values) != 0 {
				t.Fatalf("malformed/unavailable array was accepted: %#v", got)
			}
			assertDarwinRAIDArrayReferenceReleases(t, fake, fake.propertyPresent)
		})
	}
}

func TestDarwinAppleRAIDStringArrayPropertyRejectsMissingAPIAndInvalidEntry(t *testing.T) {
	if _, err := (&darwinStorageAPI{}).optionalStringArrayProperty(1, darwinAppleRAIDMembersKey); err == nil {
		t.Fatal("unavailable Core Foundation functions were accepted")
	}
	api, _ := newFakeDarwinRAIDArrayCFAPI()
	if _, err := api.optionalStringArrayProperty(0, darwinAppleRAIDMembersKey); err == nil {
		t.Fatal("zero IOKit registry entry was accepted")
	}
	if _, err := api.optionalStringArrayProperty(1, ""); err == nil {
		t.Fatal("empty Core Foundation property key was accepted")
	}
}

func TestValidDarwinAppleRAIDMemberUUIDRejectsSentinelsAndMalformedValues(t *testing.T) {
	tests := []struct {
		name  string
		value string
		valid bool
	}{
		{name: "canonical lowercase UUID", value: "00000000-0000-4000-8000-000000000001", valid: true},
		{name: "canonical uppercase UUID", value: "00000000-0000-4000-8000-00000000000A", valid: true},
		{name: "trimmed UUID", value: " 00000000-0000-4000-8000-000000000001 ", valid: true},
		{name: "missing sentinel", value: darwinAppleRAIDMissingUUID, valid: false},
		{name: "deleted sentinel", value: darwinAppleRAIDDeletedUUID, valid: false},
		{name: "short value", value: "00000000-0000", valid: false},
		{name: "invalid hex", value: "00000000-0000-4000-8000-00000000000g", valid: false},
		{name: "missing separator", value: "000000000000-4000-8000-000000000001", valid: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := validDarwinAppleRAIDMemberUUID(test.value); got != test.valid {
				t.Fatalf("UUID validity = %t, want %t", got, test.valid)
			}
		})
	}
}
