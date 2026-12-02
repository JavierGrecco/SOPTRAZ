package darwinsmart

import "testing"

func TestNormalizeBSDNameAcceptsOnlyWholeDisks(t *testing.T) {
	for input, want := range map[string]string{
		"disk0":      "disk0",
		"disk12":     "disk12",
		"/dev/disk3": "disk3",
	} {
		got, err := normalizeBSDName(input)
		if err != nil || got != want {
			t.Errorf("normalizeBSDName(%q) = %q, %v; want %q", input, got, err, want)
		}
	}
}

func TestNormalizeBSDNameRejectsPartitionsAndAliases(t *testing.T) {
	for _, input := range []string{
		"", "disk", "disk0s1", "disk1s2", "/dev/disk0s1",
		"rdisk0", "/dev/rdisk0", "/dev/disk0/../disk1",
		"disk-1", "disk１", "disk0\\n",
	} {
		if got, err := normalizeBSDName(input); err == nil {
			t.Errorf("normalizeBSDName(%q) unexpectedly accepted as %q", input, got)
		}
	}
}
