package windowsoptimize

import (
	"reflect"
	"testing"
	"unicode/utf16"
)

func TestParseServiceDependencyMultiSZ(t *testing.T) {
	encoded := append(utf16.Encode([]rune("RpcSs\x00+NetworkProvider\x00")), 0)
	got, ok := parseServiceDependencyMultiSZ(encoded)
	want := []string{"RpcSs", "+NetworkProvider"}
	if !ok || !reflect.DeepEqual(got, want) {
		t.Fatalf("parseServiceDependencyMultiSZ() = %#v, %v; want %#v, true", got, ok, want)
	}
}

func TestParseServiceDependencyMultiSZEmpty(t *testing.T) {
	got, ok := parseServiceDependencyMultiSZ([]uint16{0, 0})
	if !ok || len(got) != 0 {
		t.Fatalf("empty MULTI_SZ = %#v, %v; want empty, true", got, ok)
	}
}

func TestParseServiceDependencyMultiSZRejectsMalformedInput(t *testing.T) {
	cases := []struct {
		name  string
		units []uint16
	}{
		{name: "single terminator", units: []uint16{0}},
		{name: "total input limit", units: oversizedDependencyBuffer()},
		{name: "missing double terminator", units: []uint16{'A', 0}},
		{name: "unpaired high surrogate", units: []uint16{0xD800, 0, 0}},
		{name: "unpaired low surrogate", units: []uint16{0xDC00, 0, 0}},
		{name: "oversized name", units: oversizedDependencyName()},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if _, ok := parseServiceDependencyMultiSZ(test.units); ok {
				t.Fatal("malformed dependency MULTI_SZ was accepted")
			}
		})
	}
}

func oversizedDependencyBuffer() []uint16 {
	return make([]uint16, maxServiceDependencyUnits+1)
}

func oversizedDependencyName() []uint16 {
	units := make([]uint16, maxServiceDependencyNameUnits+3)
	for index := 0; index <= maxServiceDependencyNameUnits; index++ {
		units[index] = 'A'
	}
	return units
}

func TestNormalizeServiceDependenciesBoundsAndDeduplicates(t *testing.T) {
	got, ok := normalizeServiceDependencies([]string{"RpcSs", "rpcss", "+NetworkProvider"})
	if !ok || len(got) != 2 || got[0] != "+NetworkProvider" || got[1] != "RpcSs" {
		t.Fatalf("normalized dependencies = %#v, %v", got, ok)
	}
	if _, ok := normalizeServiceDependencies([]string{"bad\nname"}); ok {
		t.Fatal("control characters were accepted")
	}
}

func FuzzParseServiceDependencyMultiSZ(f *testing.F) {
	f.Add([]byte{'R', 0, 'p', 0, 'c', 0, 'S', 0, 's', 0, 0, 0, 0, 0})
	f.Add([]byte{0, 0, 0, 0})
	f.Add([]byte{0, 0xD8, 0, 0, 0, 0})
	f.Add([]byte{'A', 0, 0, 0, 'B', 0})
	groupUnits := utf16.Encode([]rune("RpcSs\x00+NetworkProvider\x00"))
	groupUnits = append(groupUnits, 0)
	groupSeed := make([]byte, len(groupUnits)*2)
	for index, unit := range groupUnits {
		groupSeed[index*2] = byte(unit)
		groupSeed[index*2+1] = byte(unit >> 8)
	}
	f.Add(groupSeed)

	f.Fuzz(func(t *testing.T, raw []byte) {
		if len(raw) > maxServiceDependencyUnits*2 || len(raw)%2 != 0 {
			return
		}
		units := make([]uint16, len(raw)/2)
		for index := range units {
			units[index] = uint16(raw[index*2]) | uint16(raw[index*2+1])<<8
		}
		dependencies, ok := parseServiceDependencyMultiSZ(units)
		if !ok {
			return
		}
		if len(dependencies) > maxServiceDependencies {
			t.Fatalf("accepted %d dependencies, limit is %d", len(dependencies), maxServiceDependencies)
		}
		for _, dependency := range dependencies {
			if dependency == "" || dependency == "+" || len(dependency) > maxServiceDependencyNameUnits*4 {
				t.Fatalf("accepted an invalid or oversized dependency name: %q", dependency)
			}
		}
	})
}
