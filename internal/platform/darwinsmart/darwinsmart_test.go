package darwinsmart

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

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

func TestReadATAIdentifyRejectsPartitionsAndAliases(t *testing.T) {
	for _, input := range []string{"disk0s1", "rdisk0", "/dev/rdisk0"} {
		if _, err := normalizeBSDName(input); err == nil {
			t.Errorf("ATA IDENTIFY input %q unexpectedly accepted", input)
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

func TestNativeSMARTBufferSizesAreNVMeAndATA512Bytes(t *testing.T) {
	if ATADataSize != 512 || NVMeDataSize != 512 || ATAIdentifyDataSize != 512 {
		t.Fatalf("native buffer sizes = ATA SMART %d / NVMe SMART %d / ATA IDENTIFY %d, want 512 each",
			ATADataSize, NVMeDataSize, ATAIdentifyDataSize)
	}
}

func TestATAIdentifyCaptureRedactsRawDeviceIdentity(t *testing.T) {
	var capture ATAIdentifyCapture
	copy(capture.Data[20:40], []byte("PRIVATE-ATA-SERIAL-001"))
	copy(capture.Data[54:74], []byte("PRIVATE-ATA-MODEL-001"))

	for name, formatted := range map[string]string{
		"string":    fmt.Sprint(capture),
		"detail":    fmt.Sprintf("%+v", capture),
		"go-syntax": fmt.Sprintf("%#v", capture),
	} {
		t.Run(name, func(t *testing.T) {
			if strings.Contains(formatted, "PRIVATE-ATA") ||
				!strings.Contains(formatted, "<redacted>") {
				t.Fatalf("capture formatting exposed raw IDENTIFY bytes: %s", formatted)
			}
		})
	}

	encoded, err := json.Marshal(capture)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "PRIVATE-ATA") ||
		strings.Contains(string(encoded), "Data") {
		t.Fatalf("capture JSON exposed raw IDENTIFY bytes: %s", encoded)
	}
}
