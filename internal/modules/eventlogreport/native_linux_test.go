//go:build linux

package eventlogreport

import "testing"

func TestParseJournalFieldRequiresExactFieldPrefix(t *testing.T) {
	value, ok := parseJournalField("PRIORITY", []byte("PRIORITY=3"))
	if !ok || value != "3" {
		t.Fatalf("parsed value = %q, ok=%v", value, ok)
	}
	for _, fixture := range [][]byte{
		[]byte("MESSAGE=private text"),
		[]byte("PRIORITY"),
		[]byte("XPRIORITY=3"),
		{},
	} {
		if _, ok := parseJournalField("PRIORITY", fixture); ok {
			t.Errorf("accepted malformed or mismatched field %q", fixture)
		}
	}
}

func TestJournalPrioritySeverityUsesNativeLevels(t *testing.T) {
	cases := map[uint8]string{
		0: "critical", 1: "critical", 2: "critical",
		3: "error", 4: "warning", 5: "information",
		6: "information", 7: "verbose", 8: "unknown",
	}
	for priority, want := range cases {
		if got := journalPrioritySeverity(priority); got != want {
			t.Errorf("priority %d = %q, want %q", priority, got, want)
		}
	}
}

func TestJournalInspectionBoundIsFinite(t *testing.T) {
	for _, tc := range []struct {
		maximum int
		want    int
	}{
		{maximum: 1, want: minJournalScanEntries},
		{maximum: 150, want: 9600},
		{maximum: 500, want: maxJournalScanEntries},
	} {
		if got := journalScanLimit(tc.maximum); got != tc.want {
			t.Errorf("scan limit for %d results = %d, want %d", tc.maximum, got, tc.want)
		}
		if got := journalScanLimit(tc.maximum); got > maxJournalScanEntries {
			t.Errorf("scan limit %d exceeded hard bound", got)
		}
	}
}
