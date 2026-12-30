//go:build darwin

package diskinventory

import (
	"testing"
	"unsafe"
)

type fakeDarwinMediaPropertyAPI struct {
	properties map[string]uintptr
	strings    map[uintptr]string
	numbers    map[uintptr]int64
	booleans   map[uintptr]bool
	types      map[uintptr]uintptr
	releases   map[uintptr]int
}

func cStringForDarwinMediaTest(pointer *byte) string {
	if pointer == nil {
		return ""
	}
	buffer := unsafe.Slice(pointer, maxPhysicalIdentityComponentBytes+1)
	for index, value := range buffer {
		if value == 0 {
			return string(buffer[:index])
		}
	}
	return ""
}

func newFakeDarwinMediaPropertyAPI(fake *fakeDarwinMediaPropertyAPI) *darwinStorageAPI {
	if fake.properties == nil {
		fake.properties = map[string]uintptr{}
	}
	if fake.strings == nil {
		fake.strings = map[uintptr]string{}
	}
	if fake.numbers == nil {
		fake.numbers = map[uintptr]int64{}
	}
	if fake.booleans == nil {
		fake.booleans = map[uintptr]bool{}
	}
	if fake.types == nil {
		fake.types = map[uintptr]uintptr{}
	}
	if fake.releases == nil {
		fake.releases = map[uintptr]int{}
	}
	var nextKey uintptr = 100
	return &darwinStorageAPI{
		cfStringCreate: func(_ uintptr, key *byte, _ uint32) uintptr {
			nextKey++
			fake.strings[nextKey] = cStringForDarwinMediaTest(key)
			return nextKey
		},
		registryCreateCFProp: func(_ uint32, key uintptr, _ uintptr, _ uint32) uintptr {
			return fake.properties[fake.strings[key]]
		},
		cfStringGetCString: func(value uintptr, buffer *byte, capacity int64, _ uint32) uint8 {
			content, exists := fake.strings[value]
			if !exists || capacity <= int64(len(content)) {
				return 0
			}
			target := unsafe.Slice(buffer, int(capacity))
			copy(target, content)
			target[len(content)] = 0
			return 1
		},
		cfGetTypeID:       func(value uintptr) uintptr { return fake.types[value] },
		cfStringGetTypeID: func() uintptr { return 1 },
		cfNumberGetTypeID: func() uintptr { return 2 },
		cfNumberGetValue: func(value uintptr, numberType int64, output *int64) uint8 {
			if numberType != 4 {
				return 0
			}
			number, exists := fake.numbers[value]
			if !exists {
				return 0
			}
			*output = number
			return 1
		},
		cfBooleanGetTypeID: func() uintptr { return 3 },
		cfBooleanGetValue: func(value uintptr) uint8 {
			if fake.booleans[value] {
				return 1
			}
			return 0
		},
		cfRelease: func(value uintptr) { fake.releases[value]++ },
	}
}

func TestDarwinIOMediaPropertiesReadTypedDirectFieldsAndReleaseReferences(t *testing.T) {
	fake := &fakeDarwinMediaPropertyAPI{
		properties: map[string]uintptr{"BSD Name": 201, "Content": 202, darwinIOKitMediaUUIDKey: 205, "Whole": 203, "Size": 204},
		strings:    map[uintptr]string{201: "disk4s2", 202: darwinAPFSPhysicalStoreContent, 205: "MEDIA-UUID-MUST-REMAIN-REDACTED"},
		numbers:    map[uintptr]int64{204: 1 << 40},
		booleans:   map[uintptr]bool{203: true},
		types:      map[uintptr]uintptr{201: 1, 202: 1, 203: 3, 204: 2, 205: 1},
	}
	got, err := newFakeDarwinMediaPropertyAPI(fake).MediaProperties(1)
	if err != nil {
		t.Fatal(err)
	}
	if !got.BSDName.Present || !got.BSDName.Valid || got.BSDName.Value != "disk4s2" {
		t.Fatalf("BSD Name was not read as a typed CFString: %#v", got.BSDName)
	}
	if !got.Content.Present || !got.Content.Valid || got.Content.Value != darwinAPFSPhysicalStoreContent {
		t.Fatalf("Content was not read as a typed CFString: %#v", got.Content)
	}
	if !got.UUID.Present || !got.UUID.Valid || got.UUID.Value != "MEDIA-UUID-MUST-REMAIN-REDACTED" {
		t.Fatalf("IOMedia UUID was not read as an optional typed CFString: %#v", got.UUID)
	}
	if !got.Whole.Present || !got.Whole.Valid || !got.Whole.Value {
		t.Fatalf("Whole was not read as a typed CFBoolean: %#v", got.Whole)
	}
	if !got.Size.Present || !got.Size.Valid || got.Size.Value != 1<<40 {
		t.Fatalf("Size was not read as a typed CFNumber: %#v", got.Size)
	}
	for _, property := range []uintptr{201, 202, 203, 204, 205} {
		if fake.releases[property] != 1 {
			t.Errorf("CF property %d release count = %d, want 1", property, fake.releases[property])
		}
	}
	if len(fake.releases) != 10 {
		t.Fatalf("expected five property references and five CFString keys to be released, got %#v", fake.releases)
	}
}

func TestDarwinIOMediaPropertiesPreserveMissingAndInvalidFields(t *testing.T) {
	fake := &fakeDarwinMediaPropertyAPI{
		properties: map[string]uintptr{"BSD Name": 0, "Content": 212, darwinIOKitMediaUUIDKey: 215, "Whole": 213, "Size": 214},
		numbers:    map[uintptr]int64{214: -1},
		types:      map[uintptr]uintptr{212: 2, 213: 1, 214: 2, 215: 2},
	}
	got, err := newFakeDarwinMediaPropertyAPI(fake).MediaProperties(1)
	if err != nil {
		t.Fatal(err)
	}
	if got.BSDName.Present || got.BSDName.Valid {
		t.Fatalf("missing BSD Name not preserved as absent: %#v", got.BSDName)
	}
	if !got.Content.Present || got.Content.Valid {
		t.Fatalf("wrong Content type not preserved as invalid: %#v", got.Content)
	}
	if !got.UUID.Present || got.UUID.Valid {
		t.Fatalf("wrong IOMedia UUID type not preserved as present-but-invalid: %#v", got.UUID)
	}
	if !got.Whole.Present || got.Whole.Valid {
		t.Fatalf("wrong Whole type not preserved as invalid: %#v", got.Whole)
	}
	if !got.Size.Present || got.Size.Valid {
		t.Fatalf("negative Size not rejected: %#v", got.Size)
	}
	if fake.releases[212] != 1 || fake.releases[213] != 1 || fake.releases[214] != 1 || fake.releases[215] != 1 {
		t.Fatalf("invalid CF property references not released: %#v", fake.releases)
	}
}

func TestDarwinIOMediaUUIDMayBeAbsent(t *testing.T) {
	api := newFakeDarwinMediaPropertyAPI(&fakeDarwinMediaPropertyAPI{})
	got, err := api.MediaProperties(1)
	if err != nil {
		t.Fatal(err)
	}
	if got.UUID.Present || got.UUID.Valid {
		t.Fatalf("absent IOMedia UUID was not preserved as absent: %#v", got.UUID)
	}
}

func TestDarwinIOMediaPropertiesRejectUnavailableAPIsAndInvalidEntries(t *testing.T) {
	if _, err := (&darwinStorageAPI{}).MediaProperties(1); err == nil {
		t.Fatal("missing APIs were accepted")
	}
	api := newFakeDarwinMediaPropertyAPI(&fakeDarwinMediaPropertyAPI{})
	if _, err := api.MediaProperties(0); err == nil {
		t.Fatal("zero IOMedia entry was accepted")
	}
}
