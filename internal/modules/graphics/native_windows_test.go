//go:build windows

package graphics

import "testing"

func TestParseWindowsGraphicsPCIIDs(t *testing.T) {
	vendor, device := parseWindowsGraphicsPCIIDs([]string{
		"PCI\\VEN_10DE&DEV_2684&SUBSYS_12345678&REV_A1",
	})
	if vendor != "10de" || device != "2684" {
		t.Fatalf("PCI IDs = %q/%q, want 10de/2684", vendor, device)
	}
	for _, input := range [][]string{
		{"ROOT\\BASICDISPLAY\\0000"},
		{"PCI\\VEN_ZZZZ&DEV_1234"},
		{"PCI\\VEN_1234&DEV_12345"},
	} {
		vendor, device = parseWindowsGraphicsPCIIDs(input)
		if vendor != "" || device != "" {
			t.Errorf("invalid IDs parsed from %v: %q/%q", input, vendor, device)
		}
	}
}

func TestSplitWindowsMultiSZStopsAtDoubleTerminator(t *testing.T) {
	got := splitWindowsMultiSZ([]uint16{'A', 0, 'B', 0, 0, 'C', 0})
	if len(got) != 2 || got[0] != "A" || got[1] != "B" {
		t.Fatalf("splitWindowsMultiSZ() = %#v", got)
	}
}

func TestNormalizeWindowsProblemCodeRequiresExactTypeAndSize(t *testing.T) {
	zero := normalizeWindowsProblemCode(devpropTypeInt32, 4, 0)
	if zero == nil || *zero != 0 {
		t.Fatalf("zero problem code should be preserved: %#v", zero)
	}
	nonzero := normalizeWindowsProblemCode(devpropTypeInt32, 4, 43)
	if nonzero == nil || *nonzero != 43 {
		t.Fatalf("nonzero problem code should be preserved: %#v", nonzero)
	}
	for _, test := range []struct {
		name  string
		kind  uint32
		size  uint32
		value int32
	}{
		{name: "wrong property type", kind: devpropTypeString, size: 4, value: 43},
		{name: "wrong size", kind: devpropTypeInt32, size: 8, value: 43},
		{name: "negative value", kind: devpropTypeInt32, size: 4, value: -1},
	} {
		if got := normalizeWindowsProblemCode(test.kind, test.size, test.value); got != nil {
			t.Errorf("%s unexpectedly returned %#v", test.name, *got)
		}
	}
}
