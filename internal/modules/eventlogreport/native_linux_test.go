//go:build linux

package eventlogreport

import (
	"testing"
	"unsafe"
)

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

func TestReadJournalFieldCopiesNativeBufferBeforeNextLookup(t *testing.T) {
	raw := []byte("SYSLOG_IDENTIFIER=systemd")
	api := journalAPI{
		getData: func(_ uintptr, field string, destination *unsafe.Pointer, length *uintptr) int32 {
			if field != "SYSLOG_IDENTIFIER" {
				t.Fatalf("requested field = %q", field)
			}
			*destination = unsafe.Pointer(&raw[0])
			*length = uintptr(len(raw))
			return 0
		},
	}
	value, status := readJournalField(api, 1, "SYSLOG_IDENTIFIER")
	if status != 0 || value != "systemd" {
		t.Fatalf("value/status = %q/%d", value, status)
	}
	raw[len(raw)-1] = 'X'
	if value != "systemd" {
		t.Fatalf("returned value aliases native memory: %q", value)
	}
}

func TestReadJournalFieldRejectsInvalidNativeBuffers(t *testing.T) {
	for _, tc := range []struct {
		name   string
		data   *byte
		length uintptr
	}{
		{name: "null pointer", data: nil, length: 4},
		{name: "empty buffer", data: nil, length: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := journalAPI{getData: func(_ uintptr, _ string, destination *unsafe.Pointer, length *uintptr) int32 {
				if tc.data != nil {
					*destination = unsafe.Pointer(tc.data)
				}
				*length = tc.length
				return 0
			}}
			if _, status := readJournalField(api, 1, "PRIORITY"); status >= 0 {
				t.Fatalf("invalid buffer status = %d, want negative errno", status)
			}
		})
	}
}
