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
